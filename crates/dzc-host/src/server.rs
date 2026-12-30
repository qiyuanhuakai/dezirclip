use crate::{Host, Session};
use dzc_platform::ipc::{self, Endpoint, Stream};
use dzc_protocol::wire::{self, Method, Request, Response, WireErrorCode};
use std::{io, sync::Arc, time::Duration};
use tokio::{sync::{watch, Semaphore}, task::JoinSet};

struct Connections {
    draining: watch::Sender<bool>,
    dispatch_slots: Arc<Semaphore>,
    #[cfg(test)]
    before_ack: std::sync::Mutex<Option<(tokio::sync::oneshot::Sender<()>, tokio::sync::oneshot::Receiver<()>)>>,
    #[cfg(test)]
    finished: std::sync::atomic::AtomicUsize,
    #[cfg(test)]
    entering_hello: tokio::sync::Notify,
}
impl Connections {
    fn new() -> Arc<Self> {
        let (draining, _) = watch::channel(false);
        Arc::new(Self { draining, dispatch_slots: Arc::new(Semaphore::new(1)),
            #[cfg(test)] before_ack: std::sync::Mutex::new(None),
            #[cfg(test)] finished: std::sync::atomic::AtomicUsize::new(0),
            #[cfg(test)] entering_hello: tokio::sync::Notify::new(),
        })
    }
    async fn before_response(&self, _method: Method) {
        #[cfg(test)]
        if matches!(_method, Method::ServiceStop | Method::ServiceHandoff) {
            let barrier = self.before_ack.lock().unwrap().take();
            if let Some((reached, resume)) = barrier { let _ = reached.send(()); let _ = resume.await; }
        }
    }
}

/// The caller owns the runtime; no process or worker is started by constructing
/// a Host. Start this future only when embedded IPC or service mode is enabled.
pub async fn serve(host: Arc<Host>, endpoint: Endpoint, shutdown: watch::Receiver<bool>) -> io::Result<()> {
    serve_listener(host, endpoint.bind()?, shutdown).await
}
pub async fn serve_listener(host: Arc<Host>, listener: ipc::Listener, shutdown: watch::Receiver<bool>) -> io::Result<()> {
    tokio::select! {
        result = serve_connections(host.clone(), listener, shutdown, Connections::new()) => result,
        never = crate::idle_memory::reclaim_when_idle(&host) => match never {},
    }
}
async fn serve_connections(host: Arc<Host>, mut listener: ipc::Listener, mut shutdown: watch::Receiver<bool>, state: Arc<Connections>) -> io::Result<()> {
    // NamedPipe reserves an additional listening instance below its kernel cap.
    let connections = Arc::new(Semaphore::new(16));
    let mut draining = state.draining.subscribe();
    let mut workers = JoinSet::new();
    let mut accept_error = None;
    loop {
        if *shutdown.borrow() || *draining.borrow() || host.is_stopping() && host.capture_stopped() { break; }
        let permit = tokio::select! {
            _ = draining.changed() => break,
            changed = shutdown.changed() => { if changed.is_err() || *shutdown.borrow() { break; } else { continue; } },
            permit = connections.clone().acquire_owned() => permit.map_err(|_| io::Error::from(io::ErrorKind::BrokenPipe))?,
            Some(_) = workers.join_next(), if !workers.is_empty() => continue,
        };
        let stream = tokio::select! {
            _ = draining.changed() => break,
            changed = shutdown.changed() => { if changed.is_err() || *shutdown.borrow() { break; } else { continue; } },
            stream = listener.accept() => match stream { Ok(stream) => stream, Err(error) if error.kind() == io::ErrorKind::PermissionDenied => continue, Err(error) => { accept_error = Some(error); break; } },
            Some(_) = workers.join_next(), if !workers.is_empty() => continue,
        };
        let host = host.clone();
        let state = state.clone();
        workers.spawn(async move {
            let _permit = permit;
            let _ = connection(host, stream, state.clone()).await;
            #[cfg(test)] state.finished.fetch_add(1, std::sync::atomic::Ordering::SeqCst);
        });
    }
    drop(listener);
    let _ = state.draining.send(true);
    // Cancel only idle/partial frame reads. Every fully admitted request keeps
    // its dispatch and bounded response write until completion, including ACKs.
    while workers.join_next().await.is_some() {}
    if let Some(error) = accept_error { Err(error) } else { Ok(()) }
}

async fn send(stream: &mut Stream, response: Response) -> io::Result<()> {
    let bytes = wire::encode("Response", &response).map_err(|_| io::Error::from(io::ErrorKind::InvalidData))?;
    ipc::write_frame(stream, &bytes, Duration::from_secs(5)).await
}

async fn read_request(stream: &mut Stream, stopped: &mut watch::Receiver<bool>, timeout: Duration) -> io::Result<Vec<u8>> {
    if *stopped.borrow() { return Err(io::Error::from(io::ErrorKind::Interrupted)); }
    tokio::select! {
        _ = stopped.changed() => Err(io::Error::from(io::ErrorKind::Interrupted)),
        frame = ipc::read_frame(stream, timeout) => frame,
    }
}

async fn connection(host: Arc<Host>, mut stream: Stream, state: Arc<Connections>) -> io::Result<()> {
    let mut stopped = state.draining.subscribe();
    let bytes = read_request(&mut stream, &mut stopped, Duration::from_secs(5)).await?;
    let peer = stream.authenticate_after_read()?;
    let request: Request = wire::decode("Request", &bytes).map_err(|_| io::Error::from(io::ErrorKind::InvalidData))?;
    if request.method != Method::Hello {
        send(&mut stream, Response::failure(request.request_id, WireErrorCode::HandshakeRequired)).await?;
        return Ok(());
    }
    let id = request.request_id;
    let hello = serde_json::from_value(request.params).map_err(|_| io::Error::from(io::ErrorKind::InvalidData))?;
    #[cfg(test)]
    state.entering_hello.notify_one();
    // Hello reads the privacy and history snapshots. A cold database or
    // contended revision lock must not stall the sole I/O loop, including
    // responses and disconnects on other pipes. The connection permit
    // remains held, and peer authentication stays on the original stream.
    let worker = host.clone();
    let accepted = tokio::task::spawn_blocking(move || worker.hello_with_peer(hello, Some(peer)))
        .await.map_err(|_| io::Error::from(io::ErrorKind::Other))?;
    let (session, hello) = match accepted {
        Ok(accepted) => accepted,
        Err(code) => { send(&mut stream, Response::failure(id, code)).await?; return Ok(()); },
    };
    #[cfg(target_os = "macos")]
    host.actions.prepare_capture_before_reply();
    send(&mut stream, Response::success(id, serde_json::to_value(hello)?)).await?;
    requests(host, session, stream, state, stopped).await
}

// A cancelled connection can still have a blocking dispatch in flight.
// Reclaim transfers only after that last worker can no longer create one.
struct ConnectionSession {
    host: Arc<Host>,
    session: Session,
}

impl Drop for ConnectionSession {
    fn drop(&mut self) {
        let owner = self.session.id();
        self.host.snapshots.disconnect(owner);
        self.host.uploads.disconnect(owner);
        #[cfg(any(target_os = "linux", target_os = "windows"))]
        self.host.recording.disconnect(owner);
        #[cfg(all(feature = "native-screen", any(target_os = "linux", target_os = "windows")))]
        self.host.screen.disconnect(owner);
    }
}

async fn requests(host: Arc<Host>, session: Session, mut stream: Stream, state: Arc<Connections>, mut stopped: watch::Receiver<bool>) -> io::Result<()> {
    let connection = Arc::new(ConnectionSession { host: host.clone(), session });
    let session = &connection.session;
    loop {
        let timeout = Duration::from_secs(30);
        let timeout = if session.quick.active() { crate::quick::TIMEOUT } else { timeout };
        #[cfg(all(feature = "native-screen", any(target_os = "linux", target_os = "windows")))]
        let timeout = if host.screen.owns(session.id()) { crate::screen::SELECTION_TIMEOUT } else { timeout };
        let bytes = read_request(&mut stream, &mut stopped, timeout).await?;
        let request: Request = wire::decode("Request", &bytes).map_err(|_| io::Error::from(io::ErrorKind::InvalidData))?;
        let method = request.method;
        // Include queueing, response serialization and delivery in a burst.
        let _activity = host.idle_memory.request(method);
        let permit = if method == Method::EventsSubscribe || Host::independent_dispatch(method) { None } else {
            match tokio::time::timeout(Duration::from_secs(5), state.dispatch_slots.clone().acquire_owned()).await {
                Ok(Ok(permit)) => Some(permit),
                _ => { send(&mut stream, Response::failure(request.request_id, WireErrorCode::Busy)).await?; continue; },
            }
        };
        let worker = connection.clone();
        let response = tokio::task::spawn_blocking(move || { let _permit = permit; worker.host.dispatch(&worker.session, request) }).await.map_err(|_| io::Error::from(io::ErrorKind::Other))?;
        if host.is_stopping() && host.capture_stopped() { let _ = state.draining.send(true); }
        // Back on the Darwin helper's main loop, outside the request locks.
        #[cfg(target_os = "macos")]
        host.actions.prepare_capture_before_reply();
        state.before_response(method).await;
        send(&mut stream, response).await?;
        if host.is_stopping() && host.capture_stopped() { return Ok(()); }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::{Client, ControlFile};
    use crate::fixtures::socket_directory as directory;
    use dzc_protocol::wire::*;

    #[test]
    fn cold_hello_snapshot_leaves_other_connections_responsive() {
        tokio::runtime::Builder::new_current_thread().enable_all().build().unwrap().block_on(async {
            let directory = directory();
            let host = crate::fixtures::synthetic_host();
            let endpoint = Endpoint::in_directory(&directory).unwrap();
            let listener = endpoint.bind().unwrap();
            let credentials = ControlFile::publish(&host, &endpoint).unwrap();
            let state = Connections::new();
            let (shutdown, receiver) = watch::channel(false);
            let server = tokio::spawn(serve_connections(host.clone(), listener, receiver, state.clone()));
            let existing = Client::connect(&endpoint, ClientRole::Surface, None).await.unwrap();
            state.entering_hello.notified().await;

            // Hold the same revision lock used by Hello's snapshot. A real
            // thread bounds the stall even if the only I/O thread is blocked.
            let (entered, locked) = tokio::sync::oneshot::channel();
            let (release, wait) = std::sync::mpsc::channel();
            let holder = tokio::task::spawn_blocking(move || {
                let _rows = host.session.lock().unwrap();
                entered.send(()).unwrap();
                wait.recv_timeout(Duration::from_secs(2)).is_ok()
            });
            locked.await.unwrap();
            let opening = tokio::spawn(async move { Client::control(&endpoint, ClientRole::Desktop).await });
            tokio::time::timeout(Duration::from_secs(5), state.entering_hello.notified()).await.unwrap();
            drop(existing);
            tokio::time::timeout(Duration::from_secs(5), async {
                while state.finished.load(std::sync::atomic::Ordering::SeqCst) == 0 {
                    tokio::task::yield_now().await;
                }
            }).await.unwrap();
            let _ = release.send(());
            let responsive = holder.await.unwrap();
            let opened = opening.await.unwrap().is_ok();
            shutdown.send(true).unwrap();
            server.await.unwrap().unwrap();
            drop(credentials);
            std::fs::remove_dir_all(directory).unwrap();
            assert!(responsive, "a cold desktop handshake blocked the Host I/O thread");
            assert!(opened);
        });
    }

    #[test]
    #[ignore = "requires the prebuilt Go Host fixture in a private native namespace"]
    fn same_go_client_reads_real_core_hosts_in_both_modes_and_resynchronizes_a_dropped_window() {
        let executable=std::path::PathBuf::from(std::env::var_os("DEZIRCLIP_GO_HOST_FIXTURE").expect("prebuilt fixture executable"));
        tokio::runtime::Builder::new_current_thread().enable_all().build().unwrap().block_on(async {
            for mode in [HostMode::Embedded,HostMode::Service] {
                let directory=directory();
                let original=crate::fixtures::synthetic_host();
                let entry=serde_json::from_value(serde_json::json!({"id":0,"content_type":"text","content":"ordinary synthetic Go Host fixture","preview":"synthetic metadata","source_app":"Fixture","timestamp":1,"is_pinned":false,"tags":[]})).unwrap();
                let id=original.history.save(&entry,None).unwrap();
                let host=Host::new(crate::HostOptions{mode,history:original.history.clone(),directory:directory.clone(),actions:original.actions.clone()}).unwrap();
                for _ in 0..300 {host.publish(EventKind::EntryUpdated,EventData{entry_id:Some(id),status:None}).unwrap();}
                let endpoint=Endpoint::in_directory(&directory).unwrap();
                let listener=endpoint.bind().unwrap();
                let (stop,receiver)=watch::channel(false);
                let server=tokio::spawn(serve_listener(host.clone(),listener,receiver));
                let executable=executable.clone();
                let address=endpoint.address().to_string_lossy().into_owned();
                let mode_name=if mode==HostMode::Embedded {"embedded"}else{"service"};
                let output=tokio::task::spawn_blocking(move||ipc::inspect_helper(&executable,&[&address,mode_name],Duration::from_secs(15),16_384)).await.unwrap().unwrap();
                let report:serde_json::Value=serde_json::from_slice(&output).unwrap();
                assert_eq!(report["mode"],mode_name);
                assert_eq!(report["entries"],1);
                assert_eq!(report["resync_required"],true);
                assert_eq!(report["same_client_reconnect"],true);
                assert_eq!(report["state"]["service_instance_id"],host.snapshot().unwrap().service_instance_id);
                host.shutdown().unwrap();stop.send(true).unwrap();server.await.unwrap().unwrap();
                std::fs::remove_dir_all(directory).unwrap();
            }
        });
    }

    #[test]
    fn concurrent_native_subscriptions_do_not_queue_privacy_revocation_or_stop() {
        tokio::runtime::Builder::new_current_thread().enable_all().build().unwrap().block_on(async {
            for operation in [Method::PrivacySet, Method::ServiceRevoke, Method::ServiceStop] {
                let directory = directory();
                let host = crate::fixtures::synthetic_host();
                let endpoint = Endpoint::in_directory(&directory).unwrap();
                let listener = endpoint.bind().unwrap();
                let credentials = ControlFile::publish(&host, &endpoint).unwrap();
                let (_shutdown, receiver) = watch::channel(false);
                let server = tokio::spawn(serve_listener(host.clone(), listener, receiver));
                let mut control = Client::control(&endpoint, ClientRole::Cli).await.unwrap();
                let grant = host.grants().issue(ClientRole::Mcp, vec![Permission::HistoryRead], Duration::from_secs(30)).unwrap();
                let mut waiters = Vec::new();
                for _ in 0..6 {
                    let mut client = Client::connect(&endpoint, ClientRole::Mcp, Some(grant.token().into())).await.unwrap();
                    waiters.push(tokio::spawn(async move { client.call::<EventsResult>(Method::EventsSubscribe,
                        serde_json::json!({"after_sequence":0,"wait_ms":1000}), "EventsResult").await }));
                }
                tokio::time::timeout(Duration::from_millis(800), async {
                    while host.waiting_subscriptions() != 6 { tokio::time::sleep(Duration::from_millis(1)).await; }
                }).await.expect("six independent waits must coexist before mutation");
                let parameters = match operation {
                    Method::PrivacySet => serde_json::json!({"active":true}),
                    Method::ServiceRevoke => serde_json::json!({"grant":grant.token()}),
                    _ => serde_json::json!({}),
                };
                if operation == Method::PrivacySet {
                    let result = tokio::time::timeout(Duration::from_millis(500), control.call::<PrivacyState>(operation, parameters, "PrivacyState")).await.unwrap().unwrap();
                    assert!(result.active);
                } else {
                    let result = tokio::time::timeout(Duration::from_millis(500), control.call::<OperationResult>(operation, parameters, "OperationResult")).await.unwrap().unwrap();
                    assert!(result.performed);
                }
                for waiter in waiters {
                    let result = tokio::time::timeout(Duration::from_millis(500), waiter).await.unwrap().unwrap();
                    if operation == Method::PrivacySet {
                        let result = result.unwrap();
                        assert!(result.events.iter().any(|event| event.event == EventKind::PrivacyStateChanged));
                        assert_eq!(result.state.privacy_epoch, host.snapshot().unwrap().privacy_epoch);
                    } else { assert!(result.is_err(), "revoked/stopped subscriptions must not return stale success"); }
                }
                if operation != Method::ServiceStop { let _: OperationResult = control.call(Method::ServiceStop, serde_json::json!({}), "OperationResult").await.unwrap(); }
                tokio::time::timeout(Duration::from_secs(2), server).await.unwrap().unwrap().unwrap();
                drop(credentials);
                std::fs::remove_dir_all(directory).unwrap();
            }
        });
    }

    #[cfg(any(target_os = "linux", target_os = "windows"))]
    #[test]
    fn blocked_system_fonts_leave_privacy_and_other_connections_responsive() {
        struct SlowFonts {
            entered: std::sync::Mutex<Option<tokio::sync::oneshot::Sender<()>>>,
            resume: std::sync::Mutex<std::sync::mpsc::Receiver<()>>,
        }
        impl crate::HostActions for SlowFonts {
            fn system_fonts(&self) -> Vec<DesktopFont> {
                self.entered.lock().unwrap().take().unwrap().send(()).unwrap();
                self.resume.lock().unwrap().recv_timeout(Duration::from_secs(8)).unwrap();
                vec![DesktopFont { family: "Fixture".into(), is_mono: false, path: "fixture.ttf".into() }]
            }
            fn platform_capabilities(&self) -> serde_json::Value { serde_json::json!({}) }
            fn can_copy(&self) -> bool { false }
            fn copy(&self, _: dzc_core::ports::ClipboardPayload) -> Result<(), WireErrorCode> { unreachable!() }
            fn can_paste(&self) -> bool { false }
            fn paste(&self) -> Result<(), WireErrorCode> { unreachable!() }
            fn stop_helpers(&self) -> Result<(), WireErrorCode> { Ok(()) }
            fn revoke_private_exports(&self) -> Result<(), WireErrorCode> { Ok(()) }
        }
        tokio::runtime::Builder::new_current_thread().enable_all().build().unwrap().block_on(async {
            let directory = directory();
            let original = crate::fixtures::synthetic_host();
            let (entered, waiting) = tokio::sync::oneshot::channel();
            let (resume, paused) = std::sync::mpsc::channel();
            let host = Host::new(crate::HostOptions { mode: HostMode::Service, history: original.history.clone(),
                directory: directory.clone(), actions: Arc::new(SlowFonts { entered: Some(entered).into(), resume: paused.into() }) }).unwrap();
            let endpoint = Endpoint::in_directory(&directory).unwrap();
            let listener = endpoint.bind().unwrap();
            let credentials = ControlFile::publish(&host, &endpoint).unwrap();
            let (shutdown, receiver) = watch::channel(false);
            let server = tokio::spawn(serve_listener(host.clone(), listener, receiver));
            let mut desktop = Client::control(&endpoint, ClientRole::Desktop).await.unwrap();
            let mut second = Client::control(&endpoint, ClientRole::Desktop).await.unwrap();
            let scan = tokio::spawn(async move { desktop.call::<DesktopFontList>(Method::DesktopSettingsFonts, serde_json::json!({}), "DesktopFontList").await });
            tokio::time::timeout(Duration::from_secs(3), waiting).await.unwrap().unwrap();
            let busy = tokio::time::timeout(Duration::from_secs(1), second.call::<DesktopFontList>(
                Method::DesktopSettingsFonts, serde_json::json!({}), "DesktopFontList")).await.unwrap().unwrap_err();
            assert_eq!(serde_json::from_str::<WireErrorCode>(&busy.to_string()).unwrap(), WireErrorCode::Busy);
            let privacy = tokio::time::timeout(Duration::from_secs(1), second.call::<PrivacyState>(
                Method::PrivacySet, serde_json::json!({"active":true}), "PrivacyState")).await.unwrap().unwrap();
            assert!(privacy.active);
            assert!(host.try_toggle_privacy().unwrap());
            resume.send(()).unwrap();
            assert_eq!(scan.await.unwrap().unwrap().fonts[0].family, "Fixture");
            shutdown.send(true).unwrap();
            server.await.unwrap().unwrap();
            drop(credentials);
            std::fs::remove_dir_all(directory).unwrap();
        });
    }

    #[cfg(any(target_os = "linux", target_os = "windows"))]
    #[test]
    fn explorer_restart_does_not_block_transaction_heartbeat() {
        tokio::runtime::Builder::new_current_thread().enable_all().build().unwrap().block_on(async {
            let directory = directory();
            let host = crate::fixtures::synthetic_host();
            let endpoint = Endpoint::in_directory(&directory).unwrap();
            let listener = endpoint.bind().unwrap();
            let credentials = ControlFile::publish(&host, &endpoint).unwrap();
            let (shutdown, receiver) = watch::channel(false);
            let server = tokio::spawn(serve_listener(host.clone(), listener, receiver));
            let mut desktop = Client::control(&endpoint, ClientRole::Desktop).await.unwrap();
            let mut transaction = Client::control(&endpoint, ClientRole::Desktop).await.unwrap();
            let (entered, waiting) = tokio::sync::oneshot::channel();
            let (resume, paused) = std::sync::mpsc::channel();
            *host.explorer_restart_pause.lock().unwrap() = Some((entered, paused));
            let restart = tokio::spawn(async move {
                desktop.call::<WindowsSettingResult>(Method::DesktopSystemExplorerRestart, serde_json::json!({}), "WindowsSettingResult").await
            });
            tokio::time::timeout(Duration::from_secs(3), waiting).await.unwrap().unwrap();
            let heartbeat = tokio::time::timeout(Duration::from_secs(1), transaction.call::<RuntimeState>(
                Method::Health, serde_json::json!({}), "RuntimeState")).await;
            resume.send(()).unwrap();
            assert_eq!(heartbeat.unwrap().unwrap().service_instance_id, host.instance_id());
            assert!(restart.await.unwrap().unwrap().value);
            let next: RuntimeState = transaction.call(Method::Health, serde_json::json!({}), "RuntimeState").await.unwrap();
            assert_eq!(next.service_instance_id, host.instance_id());
            shutdown.send(true).unwrap();
            server.await.unwrap().unwrap();
            drop(credentials);
            std::fs::remove_dir_all(directory).unwrap();
        });
    }

    #[test]
    fn privacy_switch_on_second_connection_invalidates_inflight_backup() {
        tokio::runtime::Builder::new_current_thread().enable_all().build().unwrap().block_on(async {
            let directory = directory();
            let host = crate::fixtures::synthetic_host();
            let endpoint = Endpoint::in_directory(&directory).unwrap();
            let listener = endpoint.bind().unwrap();
            let credentials = ControlFile::publish(&host, &endpoint).unwrap();
            let (shutdown, receiver) = watch::channel(false);
            let server = tokio::spawn(serve_listener(host.clone(), listener, receiver));
            let mut desktop = Client::control(&endpoint, ClientRole::Desktop).await.unwrap();
            let mut control = Client::control(&endpoint, ClientRole::Cli).await.unwrap();
            let initial = host.snapshot().unwrap();
            let (reached, waiting) = tokio::sync::oneshot::channel();
            let (resume, paused) = std::sync::mpsc::channel();
            *host.after_backup_ticket.lock().unwrap() = Some((reached, paused));
            let request = BackupPreviewParams { service_instance_id: initial.service_instance_id,
                expected_epoch: initial.privacy_epoch, path: directory.join("backup.json").to_str().unwrap().into() };
            let preview = tokio::spawn(async move { desktop.call::<BackupInspection>(Method::DesktopBackupInspect, request, "BackupInspection").await });
            tokio::time::timeout(Duration::from_secs(3), waiting).await.unwrap().unwrap();
            let privacy = tokio::time::timeout(Duration::from_secs(1), control.call::<PrivacyState>(
                Method::PrivacySet, serde_json::json!({"active":true}), "PrivacyState")).await.unwrap().unwrap();
            assert!(privacy.active && privacy.privacy_epoch > initial.privacy_epoch);
            resume.send(()).unwrap();
            let err = preview.await.unwrap().unwrap_err();
            assert_eq!(serde_json::from_str::<WireErrorCode>(&err.to_string()).unwrap(), WireErrorCode::PrivacySessionActive);
            shutdown.send(true).unwrap();
            server.await.unwrap().unwrap();
            drop(credentials);
            std::fs::remove_dir_all(directory).unwrap();
        });
    }

    #[test]
    fn admitted_stop_and_handoff_ack_survive_another_connection_finishing_during_drain() {
        tokio::runtime::Builder::new_current_thread().enable_all().build().unwrap().block_on(async {
            let methods = [Method::ServiceStop,
                #[cfg(any(target_os = "linux", target_os = "windows"))]
                Method::ServiceHandoff];
            for method in methods {
                let directory = directory();
                let host = crate::fixtures::synthetic_host();
                let endpoint = Endpoint::in_directory(&directory).unwrap();
                let listener = endpoint.bind().unwrap();
                let credentials = ControlFile::publish(&host, &endpoint).unwrap();
                let state = Connections::new();
                let (reached, at_ack) = tokio::sync::oneshot::channel();
                let (resume, resumed) = tokio::sync::oneshot::channel();
                *state.before_ack.lock().unwrap() = Some((reached, resumed));
                let (_shutdown, receiver) = watch::channel(false);
                let server = tokio::spawn(serve_connections(host.clone(), listener, receiver, state.clone()));
                let mut a = Client::control(&endpoint, ClientRole::Cli).await.unwrap();
                let b = Client::connect(&endpoint, ClientRole::Surface, None).await.unwrap();
                let ack = tokio::spawn(async move { a.call::<OperationResult>(method, serde_json::json!({}), "OperationResult").await });
                tokio::time::timeout(Duration::from_secs(2), at_ack).await.unwrap().unwrap();
                assert!(host.capture_stopped());
                drop(b);
                tokio::time::timeout(Duration::from_secs(2), async {
                    while state.finished.load(std::sync::atomic::Ordering::SeqCst) != 1 { tokio::task::yield_now().await; }
                }).await.expect("the other native connection must finish while A is paused");
                assert!(!server.is_finished(), "the admitted ACK must still own its connection");
                assert!(!ack.is_finished());
                resume.send(()).unwrap();
                assert!(tokio::time::timeout(Duration::from_secs(2), ack).await.unwrap().unwrap().unwrap().performed);
                tokio::time::timeout(Duration::from_secs(2), server).await.unwrap().unwrap().unwrap();
                assert!(endpoint.connect(Duration::from_millis(100)).await.is_err());
                drop(credentials);
                std::fs::remove_dir_all(directory).unwrap();
            }
        });
    }
    #[test]
    fn real_local_client_requires_explicit_grants_and_revocation_applies_to_live_connections() {
        let directory = directory();
        tokio::runtime::Builder::new_current_thread().enable_all().build().unwrap().block_on(async {
            let host = crate::fixtures::synthetic_host();
            let endpoint = Endpoint::in_directory(&directory).unwrap();
            let listener = endpoint.bind().unwrap();
            let credentials = ControlFile::publish(&host, &endpoint).unwrap();
            let (_shutdown, receiver) = watch::channel(false);
            let server = tokio::spawn(serve_listener(host.clone(), listener, receiver));
            let mut untrusted = Client::connect(&endpoint, ClientRole::Desktop, None).await.unwrap();
            assert_eq!(untrusted.peer.pid(), Some(std::process::id()));
            let denied: io::Result<PrivacyState> = untrusted.call(Method::PrivacySet, serde_json::json!({"active":true}), "PrivacyState").await;
            assert!(denied.is_err());
            let mut control = Client::control(&endpoint, ClientRole::Cli).await.unwrap();
            let grant: GrantResult = control.call(Method::ServiceGrant, serde_json::json!({"role":"surface","permissions":["clipboard_copy"],"lifetime_ms":30000}), "GrantResult").await.unwrap();
            let mut surface = Client::connect(&endpoint, ClientRole::Surface, Some(grant.grant.clone())).await.unwrap();
            assert!(!surface.hello.permissions.contains(&Permission::HistoryBody));
            let invalid: io::Result<GrantResult> = control.call(Method::ServiceGrant, serde_json::json!({"role":"surface","permissions":["history_body"],"lifetime_ms":30000}), "GrantResult").await;
            assert!(invalid.is_err());
            let _: OperationResult = control.call(Method::ServiceRevoke, serde_json::json!({"grant":grant.grant}), "OperationResult").await.unwrap();
            let denied: io::Result<ServiceStatus> = surface.call(Method::ServiceStatus, serde_json::json!({}), "ServiceStatus").await;
            assert!(denied.is_err(), "revocation must apply without reconnect");
            let _: OperationResult = control.call(Method::ServiceStop, serde_json::json!({}), "OperationResult").await.unwrap();
            tokio::time::timeout(Duration::from_secs(3), server).await.unwrap().unwrap().unwrap();
            drop(credentials);
            assert!(!endpoint.control_path().exists());
        });
        std::fs::remove_dir_all(directory).unwrap();
    }

    #[test]
    fn disconnected_queries_release_only_their_snapshot_capacity() {
        let directory = directory();
        tokio::runtime::Builder::new_current_thread().enable_all().build().unwrap().block_on(async {
            let host = crate::fixtures::synthetic_host();
            let text = "独立连接快照".repeat(20_000);
            let entry = serde_json::from_value(serde_json::json!({
                "id": 0, "content_type": "text", "content": text, "preview": "snapshot capacity fixture",
                "source_app": "Fixture", "timestamp": 1, "is_pinned": false, "tags": []
            })).unwrap();
            let id = host.history.save(&entry, None).unwrap();
            let endpoint = Endpoint::in_directory(&directory).unwrap();
            let listener = endpoint.bind().unwrap();
            let (shutdown, receiver) = watch::channel(false);
            let state = Connections::new();
            let server = tokio::spawn(serve_connections(host.clone(), listener, receiver, state.clone()));
            let grant = host.grants().issue(
                ClientRole::Desktop, vec![Permission::HistoryRead, Permission::DesktopHistory],
                Duration::from_secs(30),
            ).unwrap();
            let connect = || Client::connect(&endpoint, ClientRole::Desktop, Some(grant.token().into()));
            tokio::time::timeout(Duration::from_secs(3), async {
                let mut reader = connect().await.unwrap();
                let mut abandoned = connect().await.unwrap();
                let params = DesktopEntryParams {
                    id, service_instance_id: reader.hello.state.service_instance_id.clone(),
                    expected_epoch: reader.hello.state.privacy_epoch, reveal: false,
                    thumbnail_dimension: None, include_video_frame: None, omit_ocr_text: None,
                };
                let live: BodySnapshot = reader.call(Method::DesktopHistoryGet, &params, "BodySnapshot").await.unwrap();
                for _ in 0..3 {
                    let snapshot: BodySnapshot = abandoned.call(Method::DesktopHistoryGet, &params, "BodySnapshot").await.unwrap();
                    assert!(snapshot.inline_json.is_none());
                }
                let mut full = connect().await.unwrap();
                let busy = full.call::<BodySnapshot>(Method::DesktopHistoryGet, &params, "BodySnapshot").await.unwrap_err();
                assert_eq!(busy.to_string(), serde_json::to_string(&WireErrorCode::Busy).unwrap());
                // Wait until the server observes this EOF, without reaching the expiry deadline.
                drop(full);
                drop(abandoned);
                while state.finished.load(std::sync::atomic::Ordering::SeqCst) < 2 {
                    tokio::time::sleep(Duration::from_millis(1)).await;
                }
                let mut replacement = connect().await.unwrap();
                let recovered: BodySnapshot = replacement.call(Method::DesktopHistoryGet, &params, "BodySnapshot").await.unwrap();
                for (client, snapshot) in [(&mut reader, live), (&mut replacement, recovered)] {
                    let row: DesktopEntry = client.read_snapshot(snapshot, "DesktopEntry").await.unwrap();
                    assert_eq!(row.id, id);
                    assert_eq!(row.content, text);
                }
            }).await.expect("snapshot capacity must return before expiry");
            shutdown.send(true).unwrap();
            server.await.unwrap().unwrap();
        });
        std::fs::remove_dir_all(directory).unwrap();
    }

    #[test]
    fn shared_host_serves_authorized_history_and_events_over_native_transport() {
        let directory = directory();
        let actions = Arc::new(crate::fixtures::Actions::default());
        let history = crate::fixtures::synthetic_host().history.clone();
        let host = Host::new(crate::HostOptions {
            mode: HostMode::Service, history, directory: directory.clone(), actions: actions.clone(),
        }).unwrap();
        tokio::runtime::Builder::new_current_thread().enable_all().build().unwrap().block_on(async {
            let endpoint = Endpoint::in_directory(&directory).unwrap();
            let listener = endpoint.bind().unwrap();
            let (shutdown, receiver) = watch::channel(false);
            let server = tokio::spawn(serve_listener(host.clone(), listener, receiver));
            let grant = host.grants().issue(ClientRole::Desktop, vec![
                Permission::DesktopHistory, Permission::HistoryBody, Permission::ClipboardCopy,
            ], Duration::from_secs(30)).unwrap();
            let mut desktop = Client::connect(&endpoint, ClientRole::Desktop, Some(grant.token().into())).await.unwrap();
            let mut unrelated = Client::connect(&endpoint, ClientRole::Desktop, None).await.unwrap();
            assert!(!endpoint.control_path().exists());
            assert!(desktop.hello.permissions.contains(&Permission::DesktopHistory));
            assert!(!desktop.hello.permissions.contains(&Permission::ClipboardPaste));
            let caps: CapabilityReport = desktop.call(Method::Capabilities, serde_json::json!({}), "CapabilityReport").await.unwrap();
            assert!(caps.methods.iter().any(|method| method == "desktop.history.get"));
            assert!(!caps.methods.iter().any(|method| method == "surface.paste"));
            #[cfg(target_os = "macos")]
            {
                assert!(!caps.methods.iter().any(|method| method == "desktop.window.target" || method == "desktop.settings.fonts"));
                let unavailable = desktop.call::<Vec<DesktopFont>>(Method::DesktopSettingsFonts, serde_json::json!({}), "DesktopFonts").await.unwrap_err();
                assert_eq!(unavailable.to_string(), serde_json::to_string(&WireErrorCode::UnsupportedCapability).unwrap());
            }

            let text = "Local Host transport fixture 示例";
            let entry = serde_json::from_value(serde_json::json!({
                "id": 0, "content_type": "text", "content": text, "preview": text,
                "source_app": "Fixture", "timestamp": 1, "is_pinned": false, "tags": []
            })).unwrap();
            let id = host.history.save(&entry, None).unwrap();
            host.publish(EventKind::EntryAdded, EventData { entry_id: Some(id), status: None }).unwrap();
            let events: EventsResult = desktop.call(Method::EventsSubscribe, SubscribeParams {
                after_sequence: desktop.hello.state.event_sequence, wait_ms: None, settings_only: None,
            }, "EventsResult").await.unwrap();
            assert!(events.events.iter().any(|event| event.event == EventKind::EntryAdded && event.data.entry_id == Some(id)));
            let input = serde_json::json!({
                "id": id, "service_instance_id": events.state.service_instance_id,
                "expected_epoch": events.state.privacy_epoch, "reveal": false
            });
            assert!(unrelated.call::<BodySnapshot>(Method::DesktopHistoryGet, &input, "BodySnapshot").await.is_err());
            let snapshot: BodySnapshot = desktop.call(Method::DesktopHistoryGet, &input, "BodySnapshot").await.unwrap();
            let mut second_desktop = Client::connect(&endpoint, ClientRole::Desktop, Some(grant.token().into())).await.unwrap();
            assert!(second_desktop.call::<SnapshotChunk>(Method::DesktopSnapshotRead, SnapshotReadParams {
                snapshot_id: snapshot.snapshot_id.clone(), offset: 0,
                expected_epoch: snapshot.state.privacy_epoch, service_instance_id: snapshot.state.service_instance_id.clone(),
            }, "SnapshotChunk").await.is_err());
            let row: DesktopEntry = desktop.read_snapshot(snapshot, "DesktopEntry").await.unwrap();
            assert_eq!(row.id, id);
            assert_eq!(row.content, text);
            let copy: OperationResult = desktop.call(Method::ClipboardCopy, serde_json::json!({"id": id}), "OperationResult").await.unwrap();
            assert!(copy.performed);
            assert_eq!(actions.copied(), vec![text]);

            host.grants().revoke(&grant);
            assert!(desktop.call::<RuntimeState>(Method::Health, serde_json::json!({}), "RuntimeState").await.is_err());
            shutdown.send(true).unwrap();
            server.await.unwrap().unwrap();
        });
        std::fs::remove_dir_all(directory).unwrap();
    }
}
