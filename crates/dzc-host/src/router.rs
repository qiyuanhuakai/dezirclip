use crate::{authorization::{GrantAuthority, Session}, events::Events};
use dzc_core::api::{self, ClipboardEntry, HistoryService, PrivacyAccessIntent, PrivacySessionCommand, SensitiveAccess};
use dzc_protocol::wire::{self, *};
use serde::Serialize;
use serde_json::Value;
use std::{collections::VecDeque, path::PathBuf, sync::{Arc, Mutex, atomic::{AtomicBool, Ordering}}, time::{Duration, SystemTime, UNIX_EPOCH}};

pub trait PreparedPaste: Send {
    #[cfg(target_os="windows")]
    fn target(&self)->Option<&dzc_platform::runtime::WindowsBoundPaste>{None}
    fn send(&self) -> Result<(), WireErrorCode>;
}
pub trait HostActions: Send + Sync {
    #[cfg(any(target_os = "linux", target_os = "windows"))]
    fn system_fonts(&self) -> Vec<DesktopFont> { dzc_platform::fonts::list_system_fonts() }
    fn platform_capabilities(&self) -> Value;
    fn can_copy(&self) -> bool;
    fn copy(&self, payload: dzc_core::ports::ClipboardPayload) -> Result<(), WireErrorCode>;
    fn can_paste(&self) -> bool;
    fn paste(&self) -> Result<(), WireErrorCode>;
    #[cfg(target_os = "macos")]
    fn paste_to(&self, _target: dzc_platform::darwin_paste::PasteTarget) -> Result<(),WireErrorCode> {
        Err(WireErrorCode::UnsupportedCapability)
    }
    fn supports_windows_bound_paste(&self) -> bool { false }
    fn prepare_windows_paste(&self, _target: &WindowsPasteTarget) -> Result<Box<dyn PreparedPaste>, WireErrorCode> {
        Err(WireErrorCode::UnsupportedCapability)
    }
    fn can_activate(&self) -> bool { false }
    fn activate(&self, _entry_id: Option<i64>) -> Result<(), WireErrorCode> { Err(WireErrorCode::Unavailable) }
    fn dismiss(&self) -> Result<(), WireErrorCode> { Err(WireErrorCode::Unavailable) }
    fn stop_helpers(&self) -> Result<(), WireErrorCode>;
    fn revoke_private_exports(&self) -> Result<(), WireErrorCode>;
    fn queue_changed(&self, _count: usize) {}
    fn privacy_changed(&self, _snapshot: &api::RuntimeSnapshot) {}
    #[cfg(target_os = "macos")]
    fn prepare_capture_before_reply(&self) {}
}

impl Host {
    pub(crate) fn play_feedback(&self, cue: dzc_platform::sound::Cue) {
        dzc_platform::sound::play(&self.history, cue);
    }
}

pub trait HostLifecycle: Send + Sync {
    fn stop_capture(&self) -> Result<(), WireErrorCode>;
    fn release_ownership(&self) -> Result<(), WireErrorCode> { Ok(()) }
    fn capture_lease(&self) -> Option<Arc<dzc_platform::ipc::CaptureLease>> { None }
    fn capture_generated(&self, _frame:dzc_core::capture::CaptureFrame, _source:dzc_core::capture::CaptureSource, _timestamp:i64) -> Result<bool,WireErrorCode> {Err(WireErrorCode::Unavailable)}
    fn capture_active(&self) -> bool { false }
    fn begin_work(&self)->Result<crate::CaptureWork,WireErrorCode> {Err(WireErrorCode::Unavailable)}
}

pub struct HostOptions {
    pub mode: HostMode,
    pub history: HistoryService,
    pub directory: PathBuf,
    pub actions: Arc<dyn HostActions>,
}

pub struct Host {
    pub(crate) idle_memory: crate::idle_memory::IdleMemory,
    pub(crate) history: HistoryService,
    pub(crate) directory: PathBuf,
    pub(crate) session: Arc<api::SessionHistoryStore>,
    pub(crate) grants: GrantAuthority,
    pub(crate) actions: Arc<dyn HostActions>,
    pub(crate) mode: HostMode,
    instance: String,
    events: Events,
    pub(crate) stop_requested: AtomicBool,
    pub(crate) capture_owner: AtomicBool,
    pub(crate) lifecycle: Mutex<Option<Arc<dyn HostLifecycle>>>,
    pub(crate) requests: Mutex<()>,
    pub(crate) backup_operation: Mutex<()>,
    #[cfg(test)]
    pub(crate) after_backup_ticket: Mutex<Option<(tokio::sync::oneshot::Sender<()>, std::sync::mpsc::Receiver<()>)>>,
    #[cfg(all(test, any(target_os = "linux", target_os = "windows")))]
    pub(crate) explorer_restart_pause: Mutex<Option<(tokio::sync::oneshot::Sender<()>, std::sync::mpsc::Receiver<()>)>>,
    pub(crate) manual_ocr_operation: Mutex<()>,
    #[cfg(any(target_os = "linux", target_os = "windows"))]
    font_scan: Mutex<()>,
    pub(crate) background_read: Mutex<()>,
    application_selection: Mutex<()>,
    pub(crate) external: crate::external::ExternalEdits,
    stopped: AtomicBool,
    pub(crate) snapshots: crate::desktop::Snapshots,
    observed_epoch: Mutex<u64>,
    settings_reset_pending: Mutex<bool>,
    #[cfg(any(target_os = "linux", target_os = "windows"))]
    hotkey: Mutex<Option<crate::hotkey::Hotkey>>,
    #[cfg(any(target_os = "linux", target_os = "windows"))]
    pub(crate) recording: crate::recording::Recording,
    pub(crate) queue: crate::paste_queue::Queue,
    delivery: Mutex<()>,
    pub(crate) uploads: crate::upload::Uploads,
    #[cfg(all(feature = "native-screen", any(target_os = "linux", target_os = "windows")))]
    pub(crate) screen: crate::screen::Screens,
    #[cfg(any(target_os = "linux", target_os = "windows"))]
    copy_echo:Mutex<Option<(dzc_platform::capture::ClipboardEcho,i64)>>,
    capture_diagnostic:Mutex<Option<String>>,
    history_version:Mutex<crate::history_version::HistoryVersion>,
}

pub fn now_ms() -> Result<i64, WireErrorCode> {
    i64::try_from(SystemTime::now().duration_since(UNIX_EPOCH).map_err(|_| WireErrorCode::Unavailable)?.as_millis()).map_err(|_| WireErrorCode::Unavailable)
}
fn unavailable<T>(_: T) -> WireErrorCode { WireErrorCode::Unavailable }
pub(crate) fn privacy_error(error:impl ToString) -> WireErrorCode {
    match error.to_string().as_str() {
        "PrivacyStateUnavailable"=>WireErrorCode::PrivacyStateUnavailable,"PrivacyEpochChanged"=>WireErrorCode::PrivacyEpochChanged,
        "PrivacySessionActive"=>WireErrorCode::PrivacySessionActive,"SensitiveAccessDenied"=>WireErrorCode::SensitiveAccessDenied,
        "ManualPersistenceConfirmationRequired"=>WireErrorCode::ManualPersistenceConfirmationRequired,"PrivacyDurationInvalid"=>WireErrorCode::PrivacyDurationInvalid,
        "HistoryRevisionChanged"=>WireErrorCode::HistoryRevisionChanged,
        "ProtectedRecordUnavailable"=>WireErrorCode::Unavailable,
        _=>WireErrorCode::PrivacyBlocked,
    }
}
fn result<T: Serialize>(schema: &str, value: T) -> Result<Value, WireErrorCode> {
    let value = serde_json::to_value(value).map_err(|_| WireErrorCode::Internal)?;
    wire::validate(schema, &value).map_err(|_| WireErrorCode::Internal)?;
    Ok(value)
}
fn params<T: serde::de::DeserializeOwned>(value: Value) -> Result<T, WireErrorCode> {
    serde_json::from_value(value).map_err(|_| WireErrorCode::InvalidRequest)
}

impl Host {
    pub fn new(options: HostOptions) -> Result<Arc<Self>, WireErrorCode> {
        Self::with_session(options, Arc::new(api::SessionHistoryStore::default()))
    }
    pub fn with_session(options: HostOptions, session: Arc<api::SessionHistoryStore>) -> Result<Arc<Self>, WireErrorCode> {
        let epoch = options.history.runtime_snapshot(now_ms()?).map_err(unavailable)?.privacy_epoch;
        let host = Arc::new_cyclic(|_owner| Self {
            idle_memory: Default::default(),
            history: options.history, directory: options.directory, session, mode: options.mode, actions: options.actions,
            grants: GrantAuthority::default(), instance: uuid::Uuid::new_v4().to_string(), events: Events::new(),
            #[cfg(test)] after_backup_ticket: Mutex::new(None),
            #[cfg(all(test, any(target_os = "linux", target_os = "windows")))] explorer_restart_pause: Mutex::new(None),
            stop_requested: AtomicBool::new(false), capture_owner: AtomicBool::new(false), lifecycle: Mutex::new(None),
            backup_operation: Mutex::new(()), requests: Mutex::new(()), stopped: AtomicBool::new(false),
            snapshots: Default::default(), observed_epoch: Mutex::new(epoch), settings_reset_pending: Mutex::new(false),
            delivery: Mutex::new(()), uploads: Default::default(), capture_diagnostic: Mutex::new(None),
            history_version: Mutex::new(Default::default()),
            manual_ocr_operation: Mutex::new(()),
            #[cfg(any(target_os = "linux", target_os = "windows"))] font_scan: Mutex::new(()),
            background_read: Mutex::new(()),
            application_selection: Mutex::new(()),
            external: crate::external::ExternalEdits::new(_owner.clone()),
            #[cfg(any(target_os = "linux", target_os = "windows"))] hotkey: Mutex::new(None),
            #[cfg(any(target_os = "linux", target_os = "windows"))] recording: Default::default(),
            queue: Default::default(),
            #[cfg(any(target_os = "linux", target_os = "windows"))] copy_echo: Mutex::new(None),
            #[cfg(all(feature = "native-screen", any(target_os = "linux", target_os = "windows")))]
            screen: Default::default(),
        });
        #[cfg(any(target_os = "linux", target_os = "windows"))]
        { *host.hotkey.lock().map_err(unavailable)? = Some(crate::hotkey::Hotkey::new(Arc::downgrade(&host))); }
        Ok(host)
    }
    pub fn attach_lifecycle(&self, lifecycle: Arc<dyn HostLifecycle>) -> Result<(), WireErrorCode> {
        let mut current = self.lifecycle.lock().map_err(unavailable)?;
        if current.is_some() || self.is_stopping() { return Err(WireErrorCode::Busy); }
        *current = Some(lifecycle);
        Ok(())
    }
    pub fn grants(&self) -> &GrantAuthority { &self.grants }
    /// Immutable identity needs no history/database locks or state observation.
    pub fn instance_id(&self)->&str {&self.instance}
    #[cfg(test)]
    pub(crate) fn waiting_subscriptions(&self) -> usize { self.events.waiters() }
    pub fn is_stopping(&self) -> bool { self.stop_requested.load(Ordering::Acquire) }
    pub fn capture_stopped(&self) -> bool { self.stopped.load(Ordering::Acquire) }
    pub fn set_capture_diagnostic(&self,reason:&str)->Result<(),WireErrorCode> {
        if !matches!(reason,"native_listener_unavailable"|"capture_ownership_unavailable"|"disabled_by_request") {return Err(WireErrorCode::InvalidRequest);}
        *self.capture_diagnostic.lock().map_err(unavailable)?=Some(reason.into());Ok(())
    }
    #[cfg(any(target_os = "linux", target_os = "windows"))]
    pub(crate) fn monitor_availability_changed(&self, active: bool) {
        let reason = (!active).then(|| "native_listener_unavailable".to_owned());
        {
            let Ok(mut current) = self.capture_diagnostic.lock() else { return; };
            if current.as_deref().is_some_and(|value| value != "native_listener_unavailable") || *current == reason {
                return;
            }
            *current = reason;
        }
        let status = if active { "clipboard_monitor_active" } else { "clipboard_monitor_inactive" };
        let _ = self.publish(EventKind::ServiceStateChanged, EventData { entry_id: None, status: Some(status.into()) });
    }
    fn capture_active(&self) -> bool {
        self.capture_owner.load(Ordering::Acquire) && self.lifecycle.lock().ok().and_then(|slot|slot.as_ref().map(|lifecycle|lifecycle.capture_active())).unwrap_or(false)
    }
    pub(crate) fn capture_disabled_by_request(&self) -> Result<bool, WireErrorCode> {
        Ok(self.capture_diagnostic.lock().map_err(unavailable)?.as_deref() == Some("disabled_by_request"))
    }
    /// Trusted in-process lifecycle entry; the IPC router separately checks its grant.
    pub fn shutdown(&self) -> Result<(), WireErrorCode> {
        let _serial = self.requests.lock().map_err(unavailable)?;
        self.stop()
    }
    fn stop(&self) -> Result<(), WireErrorCode> {
        if self.stopped.load(Ordering::Acquire) {return Ok(());}
        let _delivery = self.delivery.try_lock().map_err(|_| WireErrorCode::Busy)?;
        let _ocr = self.manual_ocr_operation.try_lock().map_err(|_| WireErrorCode::Busy)?;
        let _backup = self.backup_operation.try_lock().map_err(|_| WireErrorCode::Busy)?;
        self.stop_locked()
    }
    // Caller owns the delivery, OCR and backup guards.
    fn stop_locked(&self) -> Result<(), WireErrorCode> {
        self.stop_requested.store(true, Ordering::Release);
        self.events.interrupt();
        if let Some(lifecycle) = self.lifecycle.lock().map_err(unavailable)?.as_ref() { lifecycle.stop_capture()?; }
        #[cfg(any(target_os = "linux", target_os = "windows"))]
        if let Some(hotkey) = self.hotkey.lock().map_err(unavailable)?.as_mut() { hotkey.stop()?; }
        self.actions.revoke_private_exports()?;
        self.snapshots.clear()?;
        self.uploads.clear()?;
        #[cfg(all(feature = "native-screen", any(target_os = "linux", target_os = "windows")))]
        self.screen.clear()?;
        self.actions.stop_helpers()?;
        if let Some(lifecycle) = self.lifecycle.lock().map_err(unavailable)?.as_ref() { lifecycle.release_ownership()?; }
        self.stopped.store(true, Ordering::Release);
        Ok(())
    }
    #[cfg(any(target_os = "linux", target_os = "windows"))]
    fn move_installed_profile(&self, session: &Session, request: BackupPreviewParams) -> Result<Value, WireErrorCode> {
        session.require(Permission::ServiceManage)?;
        self.check_library_state(session, &request.service_instance_id, request.expected_epoch)?;
        if self.mode != HostMode::Service { return Err(WireErrorCode::UnsupportedCapability); }
        if self.history.runtime_snapshot(now_ms()?).map_err(unavailable)?.session.active {
            return Err(WireErrorCode::PrivacySessionActive);
        }
        let destination = std::path::Path::new(&request.path);
        if !destination.is_absolute() { return Err(WireErrorCode::InvalidRequest); }
        let database = crate::data::database_path().map_err(unavailable)?;
        let (source, target) = crate::data::installed_move_directories(&database, destination).map_err(|_| WireErrorCode::InvalidRequest)?;
        if source != self.directory { return Err(WireErrorCode::Unavailable); }
        if source == target { return result("ProfileMoveResult", ProfileMoveResult { moved:false, service_stopped:false }); }
        let _target = crate::data::reserve_profile(&target).map_err(|_| WireErrorCode::Busy)?;
        let redirect = crate::data::move_redirect(&database).map_err(unavailable)?;
        let _delivery = self.delivery.try_lock().map_err(|_| WireErrorCode::Busy)?;
        let _ocr = self.manual_ocr_operation.try_lock().map_err(|_| WireErrorCode::Busy)?;
        let _backup = self.backup_operation.try_lock().map_err(|_| WireErrorCode::Busy)?;
        self.history.migrate_profile_at_epoch(database.parent().ok_or(WireErrorCode::InvalidRequest)?, destination, &redirect, request.expected_epoch)
            .map_err(|error| match error {
                dzc_core::api::MigrationError::Validation(ref code) if code == "PrivacySessionActive" || code == "PrivacyEpochChanged" => privacy_error(code),
                dzc_core::api::MigrationError::Validation(_) => WireErrorCode::InvalidRequest,
                _ => WireErrorCode::Unavailable,
            })?;
        // The redirect is committed. Report this even if draining the old Service must be retried.
        let service_stopped = self.stop_locked().is_ok();
        result("ProfileMoveResult", ProfileMoveResult { moved: true, service_stopped })
    }
    pub fn snapshot(&self) -> Result<RuntimeState, WireErrorCode> {
        // No RAM guard is held while acquiring the database lock here. A RAM
        // mutation during this observation rejects the mixed snapshot.
        // A pasteboard notification may land during an IPC handshake. Only
        // repeat the read, never the caller's potentially mutating request.
        for _ in 0..3 {
            let before = self.session.revision().map_err(unavailable)?;
            let snapshot = self.history.runtime_snapshot(now_ms()?).map_err(unavailable)?;
            let after = self.session.revision().map_err(unavailable)?;
            if before == after { return self.versioned_snapshot(snapshot, after); }
        }
        Err(WireErrorCode::Busy)
    }
    pub(crate) fn snapshot_with_session(&self,session:&api::SessionHistoryGuard<'_>)->Result<RuntimeState,WireErrorCode> {
        let snapshot = self.history.runtime_snapshot(now_ms()?).map_err(unavailable)?;
        self.versioned_snapshot(snapshot,session.revision().map_err(unavailable)?)
    }
    fn versioned_snapshot(&self,snapshot:api::RuntimeSnapshot,session_revision:u64)->Result<RuntimeState,WireErrorCode> {
        let revision=self.history_version.lock().map_err(unavailable)?.observe(snapshot.history_revision,session_revision)?;
        let state = RuntimeState { service_instance_id: self.instance.clone(), history_revision: revision,
            privacy_epoch: snapshot.privacy_epoch, event_sequence: self.events.sequence().map_err(unavailable)? };
        result("RuntimeState", &state)?;
        Ok(state)
    }
    /// Observe committed cross-process Core policy changes before acknowledging
    /// a request. Failed native revocation leaves the old observed epoch so the
    /// next request retries; no successful ACK or privacy event is published.
    pub(crate) fn synchronize_privacy(&self) -> Result<(), WireErrorCode> {
        let mut observed = self.observed_epoch.lock().map_err(unavailable)?;
        let mut reset = self.settings_reset_pending.lock().map_err(unavailable)?;
        let snapshot = self.history.runtime_snapshot(now_ms()?).map_err(unavailable)?;
        if *observed == snapshot.privacy_epoch && !*reset { return Ok(()); }
        self.actions.revoke_private_exports()?;
        self.snapshots.clear()?;
        self.uploads.clear()?;
        #[cfg(all(feature = "native-screen", any(target_os = "linux", target_os = "windows")))]
        self.screen.clear()?;
        self.queue.invalidate()?;
        let state = self.snapshot()?;
        self.events.push(EventKind::PrivacyStateChanged, state, EventData { entry_id: None, status: None }).map_err(unavailable)?;
        if *reset {
            self.queue.clear()?;
            self.actions.queue_changed(0);
            for status in ["paste_queue_changed:0", "PrivacyHotkeyChanged", "view_settings_changed", "application_settings_reset"] {
                self.events.push(EventKind::ServiceStateChanged, self.snapshot()?, EventData { entry_id: None, status: Some(status.into()) }).map_err(unavailable)?;
            }
            *reset = false;
        }
        *observed = snapshot.privacy_epoch;
        self.actions.privacy_changed(&snapshot);
        Ok(())
    }
    #[cfg(any(target_os = "linux", target_os = "windows"))]
    pub fn initialize_privacy_shortcut(&self) -> Result<(), WireErrorCode> {
        #[cfg(target_os = "linux")]
        if dzc_platform::runtime::is_native_wayland() {
            // The Host's grab belongs to Win32 or X11. Preserve the saved chord
            // for a later X11 session, even when Wayland capture is available.
            return Ok(());
        }
        let configured = self.history.privacy().hotkey().map_err(privacy_error)?;
        if configured.is_empty() { return Ok(()); }
        self.hotkey.lock().map_err(unavailable)?.as_mut().ok_or(WireErrorCode::Unavailable)?.set(&configured)?;
        Ok(())
    }
    /// In-process generated actions carry the same opaque ticket as IPC uploads.
    pub fn capture_generated(&self, frame:dzc_core::capture::CaptureFrame, source:dzc_core::capture::CaptureSource, timestamp:i64)->Result<bool,WireErrorCode> {
        if self.is_stopping() {return Err(WireErrorCode::Busy);}
        let lifecycle=self.lifecycle.lock().map_err(unavailable)?.clone().ok_or(WireErrorCode::Unavailable)?;
        lifecycle.capture_generated(frame,source,timestamp)
    }
    pub fn begin_work(&self)->Result<crate::CaptureWork,WireErrorCode> {
        if self.is_stopping() {return Err(WireErrorCode::Busy);}
        self.lifecycle.lock().map_err(unavailable)?.as_ref().ok_or(WireErrorCode::Unavailable)?.begin_work()
    }
    #[cfg(any(target_os = "linux", target_os = "windows"))]
    pub(crate) fn try_toggle_privacy(&self) -> Result<bool, WireErrorCode> {
        let _request = match self.requests.try_lock() {
            Ok(request) => request,
            Err(std::sync::TryLockError::WouldBlock) => return Ok(false),
            Err(_) => return Err(WireErrorCode::Unavailable),
        };
        if self.is_stopping() { return Err(WireErrorCode::Busy); }
        if self.recording.active()? {
            let hotkey = self.history.privacy().hotkey().map_err(privacy_error)?;
            self.publish(EventKind::ServiceStateChanged, EventData {entry_id: None, status: Some(format!("hotkey_recorded:{hotkey}"))})?;
            return Ok(true);
        }
        self.history.privacy().toggle(now_ms()?).map_err(privacy_error)?;
        self.synchronize_privacy()?;
        Ok(true)
    }
    pub fn publish(&self, event: EventKind, data: EventData) -> Result<(), WireErrorCode> {
        // Captures and OCR can allocate large buffers without an IPC request.
        self.idle_memory.changed();
        self.synchronize_privacy()?;
        result("EventData", &data)?;
        self.events.push(event, self.snapshot()?, data).map_err(unavailable)
    }
    pub(crate) fn copy_payload(&self,payload:dzc_core::ports::ClipboardPayload)->Result<(),WireErrorCode> {
        #[cfg(any(target_os = "linux", target_os = "windows"))]
        {
            let hint=dzc_platform::capture::clipboard_echo(&payload).map_err(|_| {
                eprintln!("Clipboard copy failed while preparing echo fingerprint");
                WireErrorCode::Unavailable
            })?;
            let timestamp=now_ms()?;
            *self.copy_echo.lock().map_err(unavailable)?=hint.map(|hint|(hint,timestamp));
        }
        let result=self.actions.copy(payload);
        if result.is_err() {
            eprintln!("Clipboard copy failed in platform writer");
            #[cfg(any(target_os = "linux", target_os = "windows"))]
            self.clear_copy_echo();
        }
        result
    }
    #[cfg(any(target_os = "linux", target_os = "windows"))]
    pub(crate) fn own_copy(&self,timestamp:i64)->dzc_core::capture::OwnClipboardCopy {
        self.copy_echo.lock().ok().and_then(|hint|*hint).map(|(hint,time)|dzc_core::capture::OwnClipboardCopy{
            primary:hint.primary,alternative:hint.alternative,age_seconds:timestamp.saturating_sub(time).max(0) as u64/1000}).unwrap_or_default()
    }
    #[cfg(any(target_os = "linux", target_os = "windows"))]
    pub(crate) fn clear_copy_echo(&self) {if let Ok(mut hint)=self.copy_echo.lock(){*hint=None;}}
    fn privacy_state(&self) -> Result<PrivacyState, WireErrorCode> {
        let snapshot = self.history.runtime_snapshot(now_ms()?).map_err(unavailable)?;
        Ok(PrivacyState { active: snapshot.session.active, expires_at_ms: snapshot.session.expires_at_ms, privacy_epoch: snapshot.privacy_epoch })
    }
    pub fn hello(&self, hello: HelloParams) -> Result<(Session, HelloResult), WireErrorCode> {
        self.hello_with_peer(hello, None)
    }
    pub(crate) fn hello_with_peer(&self, hello: HelloParams, peer: Option<dzc_platform::ipc::PeerIdentity>) -> Result<(Session, HelloResult), WireErrorCode> {
        self.synchronize_privacy()?;
        if hello.protocol_version.major != wire::VERSION.major { return Err(WireErrorCode::ProtocolMismatch); }
        let mut session = self.grants.accept(&hello)?;
        session.peer = peer;
        // Most short-lived desktop reads only require desktop.history.page.
        // Resolve those after grant authentication without probing unrelated
        // platform resources. Never cache a grant or a dynamic capability.
        let base = Self::desktop_methods(&session).unwrap_or_default();
        if !hello.required_capabilities.iter().all(|name| base.contains(&name.as_str())) {
            let available = self.capabilities(&session);
            if hello.required_capabilities.iter().any(|capability| !available.methods.contains(capability)
                && !available.permissions.iter().any(|permission| serde_json::to_value(permission).ok().and_then(|value| value.as_str().map(str::to_owned)).as_ref() == Some(capability))) {
                return Err(WireErrorCode::UnsupportedCapability);
            }
        }
        let response = HelloResult { session_id: session.id().into(), protocol_version: wire::VERSION,
            core_version: env!("CARGO_PKG_VERSION").into(), permissions: session.permissions().to_vec(), state: self.snapshot()?, max_frame_bytes: wire::MAX_FRAME_BYTES as u32 };
        result("HelloResult", &response)?;
        Ok((session, response))
    }
    // This is the exact subset of the catalog that needs neither a platform
    // capability check nor extended-method negotiation. Keep catalog order.
    fn desktop_methods(session: &Session) -> Option<&'static [&'static str]> {
        const METHODS: &[&str] = &[
            "desktop.history.page", "desktop.tags.page", "desktop.history.get",
            "desktop.history.summary", "desktop.history.qr", "desktop.history.mutate",
            "desktop.snapshot.read", "desktop.capture.begin", "desktop.capture.write", "desktop.capture.finish",
        ];
        (session.role() == ClientRole::Desktop && session.permissions().contains(&Permission::DesktopHistory))
            .then_some(METHODS)
    }

    fn capabilities(&self, session: &Session) -> CapabilityReport {
        let service_transition = dzc_platform::ipc::ProcessExit::ensure_supported().is_ok();
        let mut methods = vec!["capabilities", "health", "history.list", "history.search", "privacy.get", "events.subscribe", "service.status", "surface.capabilities", "surface.history.list", "surface.history.search"];
        let can = |permission| session.permissions().contains(&permission);
        if can(Permission::HistoryBody) { methods.push("history.get"); }
        if can(Permission::ClipboardCopy) && self.actions.can_copy() { methods.extend(["clipboard.copy", "surface.copy"]); }
        #[cfg(not(target_os = "macos"))]
        if can(Permission::ClipboardPaste) && self.actions.can_copy() && self.actions.can_paste() { methods.push("surface.paste"); }
        if can(Permission::PrivacyWrite) {
            methods.extend(["privacy.set", "privacy.toggle"]);
            methods.extend(["privacy.hotkey.get", "privacy.hotkey.set"]);
        }
        if session.theme_control() {
            methods.extend(["desktop.themes.list", "desktop.themes.reset_layout", "desktop.themes.get", "desktop.themes.inspect", "desktop.themes.import", "desktop.themes.export"]);
        }
        if let Some(desktop_methods) = Self::desktop_methods(session) {
            methods.push("desktop.settings.capture.get");
            if can(Permission::PrivacyWrite) { methods.push("desktop.settings.capture.set"); }
            #[cfg(all(feature = "native-screen", any(target_os = "linux", target_os = "windows")))]
            if crate::screen::supported() {
                methods.extend(["desktop.screen.begin", "desktop.screen.read", "desktop.screen.crop", "desktop.screen.cancel"]);
                if self.actions.can_copy() {
                    methods.push("desktop.screen.finish");
                } else if self.can_record_without_clipboard() {
                    methods.push("desktop.screen.save");
                }
            }
            methods.extend(["desktop.ocr.recognize", "desktop.ocr.status", "desktop.ocr.engine"]);
            methods.extend(["desktop.backup.preview", "desktop.backup.inspect", "desktop.backup.inspect_source",
                "desktop.backup.import", "desktop.backup.export"]);
            methods.extend(["desktop.tools.catalog", "desktop.tools.classify", "desktop.tools.transform", "desktop.tools.qr"]);
            if session.extended_methods {
                #[cfg(any(target_os = "linux", target_os = "windows"))]
                methods.push("desktop.hotkey.recording");
                methods.push("desktop.hotkey.main.set");
                methods.push("desktop.hotkey.panel.set");
                methods.push("desktop.hotkey.action.set");
                methods.push("desktop.settings.view.set");
                if can(Permission::PrivacyWrite) { methods.push("desktop.settings.reset"); }
                #[cfg(any(target_os = "linux", target_os = "windows"))]
                if can(Permission::PrivacyWrite) && dzc_platform::desktop_system::supported() {
                    methods.extend(["desktop.system.win_v.get", "desktop.system.win_v.begin", "desktop.system.win_v.finish", "desktop.system.clipboard_history.set", "desktop.system.explorer.restart", "desktop.system.admin.get"]);
                }
                #[cfg(any(target_os = "linux", target_os = "windows"))]
                methods.push("desktop.settings.fonts");
                methods.extend(["desktop.window.pin", "desktop.window.resize"]);
                methods.push("desktop.emoji.favorites");
                #[cfg(any(target_os = "linux", target_os = "windows"))]
                if self.actions.can_copy() { methods.push("desktop.window.emoji"); }
                methods.extend(["desktop.history.manual.begin", "desktop.history.manual.finish"]);
                #[cfg(any(target_os = "linux", target_os = "windows"))]
                if can(Permission::ClipboardPaste) && self.actions.can_paste() && self.actions.can_copy() {
                    methods.extend(["desktop.window.target", "desktop.window.paste"]);
                        if session.peer.is_some() {
                            methods.extend(["desktop.paste.target", "desktop.queue.next"]);
                        }
                }
                #[cfg(target_os = "linux")]
                if can(Permission::ClipboardPaste) && dzc_platform::runtime::is_native_wayland() {
                    methods.extend(["desktop.window.target", "desktop.window.paste-current", "desktop.window.can-insert", "desktop.window.paste", "desktop.quick.insert"]);
                }
                methods.push("desktop.platform.probe");
                methods.push("desktop.profile.info");
                #[cfg(any(target_os = "linux", target_os = "windows"))]
                if self.mode == HostMode::Service && can(Permission::ServiceManage) {
                    methods.push("desktop.profile.move");
                }
                methods.push("desktop.appearance.background");
                methods.extend(["desktop.applications.select", "desktop.history.source_icon"]);
                methods.push("desktop.history.open");
                #[cfg(any(target_os = "linux", target_os = "windows"))]
                methods.push("desktop.history.share");
                methods.push("desktop.files.drag");
                if self.actions.can_copy() { methods.push("desktop.files.drop"); }
                #[cfg(target_os = "linux")]
                if can(Permission::ClipboardCopy) && self.can_record_without_clipboard() {
                    methods.extend(["desktop.files.import", "desktop.clipboard.import.begin", "desktop.clipboard.import.finish"]);
                }
                #[cfg(target_os = "macos")]
                if self.actions.can_copy() {
                    methods.push("desktop.window.emoji");
                    if session.peer.is_some() && can(Permission::ClipboardCopy) {
                        methods.extend(["desktop.quick.begin", "desktop.quick.dismiss", "desktop.quick.paste"]);
                    }
                    if can(Permission::ClipboardPaste) && self.actions.can_paste() {
                        methods.extend(["desktop.window.target", "desktop.window.paste"]);
                        if session.peer.is_some() {
                            methods.extend(["desktop.paste.target", "desktop.queue.next"]);
                        }
                    }
                }
                methods.push("desktop.settings.preferences");
                methods.push("desktop.quick.preferences");
                methods.push("desktop.screen.preferences");
                methods.extend(["desktop.themes.list", "desktop.themes.reset_layout", "desktop.themes.get", "desktop.themes.inspect", "desktop.themes.import", "desktop.themes.export", "desktop.themes.chunk", "desktop.themes.remove"]);
                methods.extend(["desktop.queue.get", "desktop.queue.status", "desktop.queue.set", "desktop.queue.configure"]);
                #[cfg(any(target_os = "linux", target_os = "windows"))]
                if can(Permission::ClipboardPaste) && (self.actions.can_copy() && self.actions.can_paste()
                    || (session.peer.is_some() && dzc_platform::runtime::is_native_wayland())) {
                    methods.extend(["desktop.paste.target", "desktop.queue.next"]);
                }
                #[cfg(any(target_os = "linux", target_os = "windows"))]
                if session.peer.is_some() {
                    let wayland = dzc_platform::runtime::is_native_wayland();
                    if self.actions.can_copy() && (self.actions.can_paste() || wayland) {
                        methods.extend(["desktop.quick.begin", "desktop.quick.dismiss", "desktop.quick.paste"]);
                    } else if can(Permission::ClipboardCopy) && dzc_platform::runtime::needs_foreground_clipboard() {
                        methods.extend(["desktop.quick.begin", "desktop.quick.dismiss", "desktop.quick.offer"]);
                    }
                }
                methods.extend(["desktop.tags.counts", "desktop.tags.colors", "desktop.tags.color", "desktop.tags.delete_contents",
                    "desktop.tags.delete_entries", "desktop.history.count"]);
                methods.extend(["desktop.history.clear", "desktop.history.reorder", "desktop.tags.create", "desktop.tags.rename", "desktop.tags.remove"]);
            }
            methods.extend_from_slice(desktop_methods);
            if self.actions.can_copy() {methods.extend(["desktop.clipboard.copy", "desktop.clipboard.transform_copy", "desktop.clipboard.qr_copy", "desktop.clipboard.ocr_copy", "desktop.surface.copy"]);}
            #[cfg(target_os = "linux")]
            if can(Permission::ClipboardCopy) && dzc_platform::runtime::needs_foreground_clipboard() {
                methods.extend(["desktop.clipboard.offer", "desktop.clipboard.transform_offer", "desktop.clipboard.qr_offer",
                    "desktop.clipboard.ocr_offer", "desktop.window.emoji.offer"]);
            }
            if can(Permission::PrivacyWrite) {methods.extend(["desktop.privacy.set", "desktop.privacy.rules", "desktop.privacy.decision", "desktop.privacy.feedback", "desktop.privacy.remove_rule"]);}
        }
        if can(Permission::ServiceManage) {
            methods.extend(["service.stop", "service.grant", "service.revoke"]);
            if service_transition { methods.push("service.handoff"); }
        }
        if can(Permission::SurfaceControl) && self.actions.can_activate() { methods.extend(["surface.activate", "surface.dismiss"]); }
        let mut platform = self.actions.platform_capabilities();
        if session.surface_reader() {
            methods.push("surface.history.page");
            if let Some(platform) = platform.as_object_mut() {
                platform.insert("surface_page_v1".into(), self.surface_capability());
            }
        }
        if let Some(platform) = platform.as_object_mut() {
            if can(Permission::DesktopHistory) && session.role()==ClientRole::Desktop {
                platform.insert("desktop_generated_copy".into(),serde_json::json!({"supported":self.actions.can_copy(),"version":1}));
                platform.insert("desktop_queue_completion".into(),serde_json::json!({"supported":true,"version":1}));
                let component = if self.mode == HostMode::Service {
                    dzc_protocol::build_info::Component::Service
                } else { dzc_protocol::build_info::Component::Desktop };
                platform.insert("windows_bound_paste_target".into(),serde_json::json!({
                    "supported":cfg!(target_os="windows") && self.actions.supports_windows_bound_paste()
                        && self.actions.can_copy() && self.actions.can_paste(),
                    "version":1,
                    "build":crate::build_info(component, api::DATABASE_SCHEMA_VERSION)
                }));
            }
            if methods.contains(&"desktop.screen.finish") {
                platform.insert("screenshot_preview".into(), serde_json::Value::Bool(true));
            }
            platform.insert("service_start".into(),serde_json::json!({"supported":service_transition,
                "reason":if service_transition {"available"} else {"process_exit_observation_unavailable"}}));
        }
        CapabilityReport { methods: methods.into_iter().map(str::to_owned).collect(), permissions: session.permissions().to_vec(), platform }
    }
    pub fn dispatch(&self, session: &Session, request: Request) -> Response {
        let id = request.request_id.clone();
        if serde_json::to_value(&request).ok().and_then(|value| wire::validate("Request", &value).ok()).is_none() {
            return Response::failure(id, WireErrorCode::InvalidRequest);
        }
        // Waiting for events owns neither the mutation lock nor the server's
        // mutation permit. Revalidate a delegated grant after the wait as well.
        if request.method == Method::EventsSubscribe {
            return match self.subscribe(session, request.params) { Ok(value) => Response::success(id, value), Err(code) => Response::failure(id, code) };
        }
        // File IO, key derivation and Explorer restart can take seconds. Keep
        // privacy controls and transaction heartbeat connections responsive.
        if Self::independent_dispatch(request.method) {
            return match self.route(session, request) {
                Ok(value) => Response::success(id, value),
                Err(code) => Response::failure(id, code),
            };
        }
        let Ok(_serial) = self.requests.lock() else { return Response::failure(id, WireErrorCode::Unavailable); };
        match self.route(session, request) { Ok(value) => Response::success(id, value), Err(code) => Response::failure(id, code) }
    }
    pub(crate) fn independent_dispatch(method: Method) -> bool {
        // IconServices can take seconds to render a cold application icon.
        // The read validates its privacy permit before and after lookup and
        // must not hold the serial dispatch slot needed to resume history.
        #[cfg(target_os = "macos")]
        if method == Method::DesktopHistorySourceIcon { return true; }
        matches!(method, Method::Health | Method::ServiceStatus | Method::PrivacyGet |
            Method::DesktopScreenBegin | Method::DesktopScreenRead | Method::DesktopScreenCrop | Method::DesktopScreenCancel | Method::DesktopScreenFinish | Method::DesktopScreenSave |
            Method::DesktopHistoryOpen | Method::DesktopHistoryShare | Method::DesktopFilesDrop | Method::DesktopFilesImport | Method::DesktopFilesDrag | Method::DesktopApplicationsSelect | Method::DesktopAppearanceBackground | Method::DesktopSettingsFonts | Method::DesktopWindowEmoji | Method::DesktopEmojiFavorites |
            Method::DesktopWindowTarget | Method::DesktopWindowCanInsert | Method::DesktopWindowPaste | Method::DesktopWindowPasteCurrent | Method::DesktopPlatformProbe | Method::DesktopQuickInsert | Method::DesktopQuickPaste | Method::DesktopPasteTarget | Method::DesktopQueueNext | Method::DesktopOcrRecognize |
            Method::DesktopOcrEngine | Method::DesktopBackupImport | Method::DesktopBackupExport | Method::DesktopBackupPreview | Method::DesktopBackupInspect | Method::DesktopBackupInspectSource | Method::DesktopSystemExplorerRestart)
    }
    fn subscribe(&self, session: &Session, parameters: Value) -> Result<Value, WireErrorCode> {
        if !self.grants.still_valid(session) { return Err(WireErrorCode::PermissionDenied); }
        if self.is_stopping() { return Err(WireErrorCode::Busy); }
        self.synchronize_privacy()?;
        let request: SubscribeParams = params(parameters)?;
        let snapshot = self.snapshot()?;
        let wait = Duration::from_millis(u64::from(request.wait_ms.unwrap_or(0)));
        let mut events = if request.settings_only == Some(true) {
            self.events.settings_after(request.after_sequence, wait, snapshot)
        } else {
            self.events.after(request.after_sequence, wait, snapshot)
        }.map_err(unavailable)?;
        if !self.grants.still_valid(session) { return Err(WireErrorCode::PermissionDenied); }
        if self.is_stopping() { return Err(WireErrorCode::Busy); }
        self.synchronize_privacy()?;
        let latest = self.snapshot()?;
        events.state.history_revision = latest.history_revision;
        events.state.privacy_epoch = latest.privacy_epoch;
        result("EventsResult", events)
    }
    fn route(&self, session: &Session, request: Request) -> Result<Value, WireErrorCode> {
        if !self.grants.still_valid(session) { return Err(WireErrorCode::PermissionDenied); }
        self.synchronize_privacy()?;
        if self.is_stopping() && !matches!(request.method, Method::ServiceStatus | Method::Health | Method::ServiceStop | Method::ServiceHandoff) { return Err(WireErrorCode::Busy); }
        // Keep another IPC writer from replacing the clipboard between copy and input.
        let _delivery = if (cfg!(target_os="macos") && request.method==Method::DesktopWindowEmoji) || matches!(request.method, Method::DesktopWindowPaste | Method::DesktopWindowPasteCurrent | Method::DesktopQuickInsert | Method::DesktopQuickPaste | Method::DesktopQueueNext |
            Method::DesktopClipboardCopy | Method::DesktopClipboardTransformCopy | Method::DesktopClipboardQrCopy | Method::DesktopClipboardOcrCopy |
            Method::DesktopSurfaceCopy | Method::SurfaceCopy | Method::ClipboardCopy |
            Method::SurfacePaste | Method::DesktopFilesDrop | Method::DesktopFilesImport | Method::DesktopScreenFinish | Method::DesktopScreenSave |
            Method::DesktopCaptureFinish | Method::DesktopClipboardImportFinish) {
            Some(self.delivery.try_lock().map_err(|_| WireErrorCode::Busy)?)
        } else { None };
        if _delivery.is_some() && self.is_stopping() { return Err(WireErrorCode::Busy); }
        let now = now_ms()?;
        match request.method {
            Method::Hello => Err(WireErrorCode::InvalidRequest),
            Method::Capabilities | Method::SurfaceCapabilities => {
                let mut report=self.capabilities(session);
                if session.role()==ClientRole::Desktop {
                    if let Some(platform)=report.platform.as_object_mut() {
                        platform.insert("paste_options".into(),serde_json::json!(dzc_platform::paste::capabilities()));
                    }
                }
                result("CapabilityReport",report)
            },
            Method::Health => result("RuntimeState", self.snapshot()?),
            Method::ServiceStatus => {
                let before = self.session.revision().map_err(unavailable)?;
                let snapshot = self.history.runtime_snapshot(now_ms()?).map_err(unavailable)?;
                let after = self.session.revision().map_err(unavailable)?;
                if before != after { return Err(WireErrorCode::Busy); }
                let privacy = PrivacyState { active: snapshot.session.active,
                    expires_at_ms: snapshot.session.expires_at_ms, privacy_epoch: snapshot.privacy_epoch };
                let state = self.versioned_snapshot(snapshot, after)?;
                let capture_unavailable_reason = self.capture_diagnostic.lock().map_err(unavailable)?.clone();
                let capture_owner = capture_unavailable_reason.is_none() && self.capture_active();
                result("ServiceStatus", ServiceStatus { mode: self.mode, capture_owner,
                    state, privacy, capture_unavailable_reason })
            }
            Method::PrivacyGet => result("PrivacyState", self.privacy_state()?),
            Method::ServiceGrant => {
                session.require(Permission::ServiceManage)?;
                let request: GrantIssueParams = params(request.params)?;
                if !matches!(request.role, ClientRole::Surface | ClientRole::Mcp) { return Err(WireErrorCode::PermissionDenied); }
                let permissions = request.permissions.into_iter().map(|permission| match permission.as_str() {
                    "history_read" => Ok(Permission::HistoryRead),
                    "history_body" => Ok(Permission::HistoryBody),
                    "clipboard_copy" => Ok(Permission::ClipboardCopy),
                    "clipboard_paste" => Ok(Permission::ClipboardPaste),
                    "surface_control" => Ok(Permission::SurfaceControl),
                    _ => Err(WireErrorCode::PermissionDenied),
                }).collect::<Result<Vec<_>,_>>()?;
                let grant = self.grants.issue(request.role, permissions, Duration::from_millis(request.lifetime_ms))?;
                result("GrantResult", GrantResult { grant: grant.token().into(), expires_at_ms: now.checked_add(request.lifetime_ms as i64).ok_or(WireErrorCode::InvalidRequest)? })
            }
            Method::ServiceRevoke => {
                session.require(Permission::ServiceManage)?;
                let request: GrantRevokeParams = params(request.params)?;
                self.grants.revoke_delegated(&request.grant)?;
                self.events.interrupt();
                result("OperationResult", OperationResult { performed: true })
            }
            Method::PrivacySet => {
                session.require(Permission::PrivacyWrite)?;
                let request: PrivacySetParams = params(request.params)?;
                if !request.active && request.duration_ms.is_some() { return Err(WireErrorCode::InvalidRequest); }
                self.history.privacy().set_session(if request.active { PrivacySessionCommand::On { duration_ms: request.duration_ms } } else { PrivacySessionCommand::Off }, now).map_err(privacy_error)?;
                self.synchronize_privacy()?;
                result("PrivacyState", self.privacy_state()?)
            }
            Method::DesktopPrivacySet => {
                let request: DesktopPrivacySetParams = params(request.params)?;
                self.desktop_permission(session, &request.service_instance_id)?;
                session.require(Permission::PrivacyWrite)?;
                if !request.active && request.duration_ms.is_some() {
                    return Err(WireErrorCode::InvalidRequest);
                }
                let command = if request.active {
                    PrivacySessionCommand::On { duration_ms: request.duration_ms }
                } else {
                    PrivacySessionCommand::Off
                };
                let changed = self.history.privacy().set_session_if_epoch(command, now, request.expected_epoch).map_err(privacy_error)?;
                self.synchronize_privacy()?;
                let state = self.snapshot()?;
                if state.privacy_epoch != changed.privacy_epoch {
                    return Err(WireErrorCode::PrivacyEpochChanged);
                }
                let privacy = PrivacyState {
                    active: changed.session.active,
                    expires_at_ms: changed.session.expires_at_ms,
                    privacy_epoch: changed.privacy_epoch,
                };
                result("DesktopRuntimeValue", DesktopRuntimeValue { state, privacy })
            }
            Method::PrivacyToggle => {
                session.require(Permission::PrivacyWrite)?;
                self.history.privacy().toggle(now).map_err(privacy_error)?;
                self.synchronize_privacy()?;
                result("PrivacyState", self.privacy_state()?)
            }
            Method::PrivacyHotkeyGet => {
                session.require(Permission::PrivacyWrite)?;
                result("PrivacyHotkey", PrivacyHotkey { hotkey: self.history.privacy().hotkey().map_err(privacy_error)? })
            }
            Method::PrivacyHotkeySet => {
                session.require(Permission::PrivacyWrite)?;
                let request: PrivacyHotkey = params(request.params)?;
                #[cfg(any(target_os = "linux", target_os = "windows"))]
                let hotkey = self.hotkey.lock().map_err(unavailable)?.as_mut().ok_or(WireErrorCode::Unavailable)?.set(&request.hotkey)?;
                #[cfg(target_os = "macos")]
                let hotkey = self.save_bundled_privacy_hotkey(&request.hotkey)?;
                result("PrivacyHotkey", PrivacyHotkey { hotkey })
            }
            Method::DesktopHistoryPage | Method::DesktopHistoryGet | Method::DesktopSnapshotRead => self.desktop(session, request.method, request.params),
            Method::DesktopHistorySourceIcon => self.desktop(session, request.method, request.params),
            Method::DesktopHistoryLocalVideo => self.desktop(session, request.method, request.params),
            Method::DesktopAppearanceBackground => {
                self.read_background(session, params(request.params)?)
            }
            #[cfg(any(target_os = "linux", target_os = "windows"))]
            Method::DesktopProfileMove => {
                let request: BackupPreviewParams = params(request.params)?;
                self.move_installed_profile(session, request)
            }
            Method::DesktopProfileInfo => {
                self.desktop_permission(session, self.instance_id())?;
                let directory = self.directory.to_str().ok_or(WireErrorCode::Unavailable)?;
                result("DesktopProfileInfo", DesktopProfileInfo {
                    data_directory: directory.to_owned(),
                    database_schema_version: dzc_core::api::DATABASE_SCHEMA_VERSION as u32,
                })
            }
            Method::DesktopPlatformProbe => {
                self.desktop_permission(session, self.instance_id())?;
                #[cfg(target_os = "macos")]
                let report = crate::darwin_desktop::platform_report(self.actions.as_ref());
                #[cfg(any(target_os = "linux", target_os = "windows"))]
                let report = dzc_platform::runtime::session_capabilities();
                result("DesktopPlatformReport", serde_json::json!({ "report": report }))
            }
            #[cfg(any(target_os = "linux", target_os = "windows"))]
            Method::DesktopSettingsFonts => {
                self.desktop_permission(session, self.instance_id())?;
                let _scan = self.font_scan.try_lock().map_err(|_| WireErrorCode::Busy)?;
                let fonts = self.actions.system_fonts();
                if !self.grants.still_valid(session) { return Err(WireErrorCode::PermissionDenied); }
                crate::tools::bounded(serde_json::json!({ "fonts": fonts }))
            }
            Method::DesktopToolsCatalog | Method::DesktopToolsClassify | Method::DesktopToolsTransform | Method::DesktopToolsQr => {
                self.desktop_permission(session, self.instance_id())?;
                crate::tools::run(request.method, request.params)
            }
            Method::DesktopSettingsPreferences | Method::DesktopTagsCounts | Method::DesktopTagsColors | Method::DesktopHistoryCount =>
                self.library_summary(session, request.method, request.params),
            Method::DesktopTagsDeleteContents | Method::DesktopTagsDeleteEntries =>
                self.delete_library_entries(session, request.method, request.params),
            Method::DesktopTagsColor | Method::DesktopHistoryClear | Method::DesktopHistoryReorder | Method::DesktopTagsCreate
            | Method::DesktopTagsRename | Method::DesktopTagsRemove => self.edit_library(session, request.method, request.params),
            Method::DesktopBackupImport | Method::DesktopBackupExport | Method::DesktopBackupPreview | Method::DesktopBackupInspect | Method::DesktopBackupInspectSource =>
                self.backup(session, request.method, request.params),
            Method::DesktopThemesList | Method::DesktopThemesResetLayout | Method::DesktopThemesChunk | Method::DesktopThemesGet | Method::DesktopThemesInspect | Method::DesktopThemesImport |
            Method::DesktopThemesExport | Method::DesktopThemesRemove => self.theme_request(session, request.method, request.params),
            Method::DesktopSettingsCaptureGet => {
                let input: LibraryStateParams = params(request.params)?;
                self.check_library_state(session, &input.service_instance_id, input.expected_epoch)?;
                let settings = self.history.capture_settings_snapshot().map_err(unavailable)?;
                self.check_library_state(session, &input.service_instance_id, input.expected_epoch)?;
                result("CaptureSettingValues", settings)
            }
            Method::DesktopSettingsCaptureSet => {
                let input: CaptureSettingParams = params(request.params)?;
                self.check_library_state(session, &input.service_instance_id, input.expected_epoch)?;
                session.require(Permission::PrivacyWrite)?;
                self.history.update_capture_setting_checked(&input.key, &input.value, input.expected_epoch, input.expected_value.as_deref()).map_err(|error| match error.code {
                    dzc_core::api::CoreErrorCode::Validation => WireErrorCode::InvalidRequest,
                    dzc_core::api::CoreErrorCode::PrivacyEpochChanged => WireErrorCode::PrivacyEpochChanged,
                    _ if error.to_string() == "HistoryRevisionChanged" => WireErrorCode::HistoryRevisionChanged,
                    _ => WireErrorCode::Unavailable,
                })?;
                self.publish(EventKind::ServiceStateChanged, EventData { entry_id: None, status: Some("capture_settings_changed".into()) })?;
                result("OperationResult", OperationResult { performed: true })
            }
            Method::DesktopHistoryOpen => {
                self.open_history_item(session, params(request.params)?)?;
                result("OperationResult", OperationResult { performed: true })
            }
            Method::DesktopHistoryShare => {
                let performed = self.share_history_item(session, params(request.params)?)?;
                result("OperationResult", OperationResult { performed })
            }
            Method::DesktopFilesDrop => {
                self.drop_files(session, params(request.params)?)?;
                result("OperationResult", OperationResult { performed: true })
            }
            #[cfg(target_os = "linux")]
            Method::DesktopFilesImport => {
                let performed = self.import_dropped_files(session, params(request.params)?)?;
                result("OperationResult", OperationResult { performed })
            }
            #[cfg(not(target_os = "linux"))]
            Method::DesktopFilesImport => Err(WireErrorCode::UnsupportedCapability),
            Method::DesktopFilesDrag => result("FileDragResult", self.drag_files(session, params(request.params)?)?),
            Method::DesktopApplicationsSelect => {
                let input: ApplicationSelection = params(request.params)?;
                self.check_library_state(session, &input.service_instance_id, input.expected_epoch)?;
                let _selection = self.application_selection.try_lock().map_err(|_| WireErrorCode::Busy)?;
                if !input.value.is_empty() {
                    let installed = dzc_platform::apps::scan_installed_apps().map_err(unavailable)?;
                    if !installed.iter().any(|app| app.path == input.value) { return Err(WireErrorCode::InvalidRequest); }
                }
                if !self.grants.still_valid(session) { return Err(WireErrorCode::PermissionDenied); }
                self.check_library_state(session, &input.service_instance_id, input.expected_epoch)?;
                self.history.set_default_application(&input.key, &input.value, input.expected_epoch).map_err(|e| match e.code {
                    dzc_core::api::CoreErrorCode::PrivacyEpochChanged => WireErrorCode::PrivacyEpochChanged,
                    dzc_core::api::CoreErrorCode::Validation => WireErrorCode::InvalidRequest,
                    _ => WireErrorCode::Unavailable,
                })?;
                self.publish(EventKind::ServiceStateChanged, EventData { entry_id: None, status: Some("view_settings_changed".into()) })?;
                result("OperationResult", OperationResult { performed: true })
            }
            #[cfg(any(target_os = "linux", target_os = "windows"))]
            Method::DesktopHotkeyRecording => {
                session.require(Permission::PrivacyWrite)?;
                let input: RecordingParams = params(request.params)?;
                if input.enabled {
                    self.check_library_state(session, &input.service_instance_id, input.expected_epoch)?;
                } else {
                    self.desktop_permission(session, &input.service_instance_id)?;
                }
                self.recording.set(session.id(), input.enabled)?;
                result("OperationResult", OperationResult { performed: true })
            }
            Method::DesktopHotkeyMainSet => {
                let input: MainHotkeyParams = params(request.params)?;
                self.check_library_state(session, &input.service_instance_id, input.expected_epoch)?;
                let normalize = dzc_platform::shortcut::normalize_main_shortcut;
                let keys = input.hotkeys.split(['\r', '\n']).map(str::trim).filter(|key| !key.is_empty())
                    .map(normalize).collect::<Result<Vec<_>, _>>().map_err(|_| WireErrorCode::InvalidRequest)?;
                if keys.len() > 16 || keys.iter().collect::<std::collections::HashSet<_>>().len() != keys.len() {
                    return Err(WireErrorCode::InvalidRequest);
                }
                self.check_shortcut_conflicts("app.hotkey", &keys)?;
                self.history.set_main_hotkeys(&keys, input.expected_epoch).map_err(|error| match error.code {
                    dzc_core::api::CoreErrorCode::PrivacyEpochChanged => WireErrorCode::PrivacyEpochChanged,
                    dzc_core::api::CoreErrorCode::Validation => WireErrorCode::InvalidRequest,
                    _ => WireErrorCode::Unavailable,
                })?;
                self.publish(EventKind::ServiceStateChanged, EventData { entry_id: None, status: Some("view_settings_changed".into()) })?;
                result("OperationResult", OperationResult { performed: true })
            }
            Method::DesktopHotkeyPanelSet => {
                let input: PanelHotkeyParams = params(request.params)?;
                self.check_library_state(session, &input.service_instance_id, input.expected_epoch)?;
                if !matches!(input.key.as_str(), "app.quick_paste_hotkey" | "app.screenshot_hotkey" | "app.screenshot_full_hotkey") {
                    return Err(WireErrorCode::InvalidRequest);
                }
                let key = if input.hotkey.is_empty() { String::new() } else {
                    dzc_platform::shortcut::normalize_shortcut(&input.hotkey).map_err(|_| WireErrorCode::InvalidRequest)?
                };
                self.check_shortcut_conflicts(&input.key, std::slice::from_ref(&key))?;
                self.history.set_panel_hotkey(&input.key, &key, input.expected_epoch).map_err(|error| match error.code {
                    dzc_core::api::CoreErrorCode::PrivacyEpochChanged => WireErrorCode::PrivacyEpochChanged,
                    dzc_core::api::CoreErrorCode::Validation => WireErrorCode::InvalidRequest,
                    _ => WireErrorCode::Unavailable,
                })?;
                self.publish(EventKind::ServiceStateChanged, EventData { entry_id: None, status: Some("view_settings_changed".into()) })?;
                result("OperationResult", OperationResult { performed: true })
            }
            Method::DesktopHotkeyActionSet => {
                let input: ActionHotkeyParams = params(request.params)?;
                self.check_library_state(session, &input.service_instance_id, input.expected_epoch)?;
                if !matches!(input.key.as_str(), "app.sequential_hotkey" | "app.rich_paste_hotkey" | "app.search_hotkey") {
                    return Err(WireErrorCode::InvalidRequest);
                }
                let key = if input.hotkey.is_empty() { String::new() } else {
                    dzc_platform::shortcut::normalize_main_shortcut(&input.hotkey).map_err(|_| WireErrorCode::InvalidRequest)?
                };
                self.check_shortcut_conflicts(&input.key, std::slice::from_ref(&key))?;
                self.history.set_action_hotkey(&input.key, &key, input.expected_epoch).map_err(|error| match error.code {
                    dzc_core::api::CoreErrorCode::PrivacyEpochChanged => WireErrorCode::PrivacyEpochChanged,
                    dzc_core::api::CoreErrorCode::Validation => WireErrorCode::InvalidRequest,
                    _ => WireErrorCode::Unavailable,
                })?;
                self.publish(EventKind::ServiceStateChanged, EventData { entry_id: None, status: Some("view_settings_changed".into()) })?;
                result("OperationResult", OperationResult { performed: true })
            }
            Method::DesktopSettingsViewSet => {
                let input: ViewSettingParams = params(request.params)?;
                self.check_library_state(session, &input.service_instance_id, input.expected_epoch)?;
                self.history.update_view_setting(&input.key, &input.value, input.expected_epoch).map_err(|error| match error.code {
                    dzc_core::api::CoreErrorCode::Validation => WireErrorCode::InvalidRequest,
                    dzc_core::api::CoreErrorCode::PrivacyEpochChanged => WireErrorCode::PrivacyEpochChanged,
                    _ => WireErrorCode::Unavailable,
                })?;
                self.publish(EventKind::ServiceStateChanged, EventData { entry_id: None, status: Some("view_settings_changed".into()) })?;
                result("OperationResult", OperationResult { performed: true })
            }
            Method::DesktopSettingsReset => {
                session.require(Permission::PrivacyWrite)?;
                let input: LibraryStateParams = params(request.params)?;
                self.check_library_state(session, &input.service_instance_id, input.expected_epoch)?;
                #[cfg(any(target_os = "linux", target_os = "windows"))]
                let (previous, mut native) = {
                    let previous = self.history.privacy().hotkey().map_err(privacy_error)?;
                    let mut native = self.hotkey.lock().map_err(unavailable)?;
                    native.as_mut().ok_or(WireErrorCode::Unavailable)?.stop()?;
                    (previous, native)
                };
                let mut pending = self.settings_reset_pending.lock().map_err(unavailable)?;
                if let Err(error) = self.history.reset_application_preferences(input.expected_epoch) {
                    #[cfg(any(target_os = "linux", target_os = "windows"))]
                    native.as_mut().ok_or(WireErrorCode::Unavailable)?.set(&previous)?;
                    return Err(match error.code {
                        dzc_core::api::CoreErrorCode::PrivacyEpochChanged => WireErrorCode::PrivacyEpochChanged,
                        _ => WireErrorCode::Unavailable,
                    });
                }
                *pending = true;
                drop(pending);
                #[cfg(any(target_os = "linux", target_os = "windows"))]
                drop(native);
                self.synchronize_privacy()?;
                result("OperationResult", OperationResult { performed: true })
            }
            #[cfg(any(target_os = "linux", target_os = "windows"))]
            Method::DesktopSystemAdminGet | Method::DesktopSystemExplorerRestart | Method::DesktopSystemWinVGet | Method::DesktopSystemWinVBegin | Method::DesktopSystemWinVFinish |
            Method::DesktopSystemClipboardHistorySet => self.system_settings_request(session, request.method, request.params),
            Method::DesktopScreenBegin | Method::DesktopScreenRead | Method::DesktopScreenCrop |
            Method::DesktopScreenFinish | Method::DesktopScreenSave | Method::DesktopScreenCancel => {
                #[cfg(all(feature = "native-screen", any(target_os = "linux", target_os = "windows")))]
                { self.screen_request(session, request.method, request.params) }
                #[cfg(not(all(feature = "native-screen", any(target_os = "linux", target_os = "windows"))))]
                { Err(WireErrorCode::UnsupportedCapability) }
            }
            Method::DesktopScreenPreferences => {
                self.desktop_permission(session, self.instance_id())?;
                let (enabled, region, full) = self.history.screen_preferences().map_err(unavailable)?;
                result("ScreenPreferences", ScreenPreferences { enabled, region, full })
            }
            Method::DesktopQuickPreferences => {
                self.desktop_permission(session, self.instance_id())?;
                let prefs = self.history.quick_preferences().map_err(unavailable)?;
                let panel = prefs.presentation;
                result("QuickPreferences", QuickPreferences {
                    enabled: prefs.enabled, hotkey: prefs.hotkey, layout: Some(panel.layout().into()),
                    full_sectors: panel.entry_slots(false), half_sectors: panel.entry_slots(true),
                    window: prefs.window.map(|shape| serde_json::json!(shape)),
                })
            }
            Method::DesktopQuickBegin | Method::DesktopQuickDismiss | Method::DesktopQuickInsert | Method::DesktopQuickPaste | Method::DesktopQuickOffer => self.quick_request(session, request.method, request.params),
            Method::DesktopPasteTarget | Method::DesktopQueueGet | Method::DesktopQueueStatus | Method::DesktopQueueSet |
            Method::DesktopQueueConfigure | Method::DesktopQueueNext => self.queue_request(session, request.method, request.params),
            Method::DesktopOcrEngine => {
                self.desktop_permission(session, self.instance_id())?;
                result("OcrEngineInfo", crate::ocr::engine_info())
            }
            Method::DesktopOcrRecognize | Method::DesktopOcrStatus => {
                let params: ManualOcrParams = params(request.params)?;
                self.desktop_permission(session, &params.service_instance_id)?;
                let (permit, output) = self.manual_ocr(request.method, params)?;
                if !self.grants.still_valid(session) { return Err(WireErrorCode::PermissionDenied); }
                self.authorized_snapshot(session, &permit, &output)
            }
            Method::DesktopHistorySummary => self.desktop_summary(session,request.params),
            Method::DesktopHistoryQr => self.desktop_qr_preview(session, request.params),
            Method::DesktopTagsPage => self.desktop_tag_page(session,request.params),
            Method::DesktopClipboardCopy => self.desktop_copy(session,request.params),
            Method::DesktopClipboardOffer => self.desktop_clipboard_offer(session, serde_json::from_value(request.params).map_err(|_| WireErrorCode::InvalidRequest)?),
            Method::DesktopClipboardTransformCopy | Method::DesktopClipboardTransformOffer => self.desktop_transform_copy(session, request.params, request.method == Method::DesktopClipboardTransformOffer),
            Method::DesktopClipboardQrCopy | Method::DesktopClipboardQrOffer => self.desktop_qr_copy(session, request.params, request.method == Method::DesktopClipboardQrOffer),
            Method::DesktopClipboardOcrCopy | Method::DesktopClipboardOcrOffer => self.desktop_ocr_copy(session, request.params, request.method == Method::DesktopClipboardOcrOffer),
            Method::DesktopEmojiFavorites => self.emoji_favorites(session, params(request.params)?),
            #[cfg(any(target_os = "linux", target_os = "windows"))]
            Method::DesktopWindowEmoji | Method::DesktopWindowEmojiOffer => self.send_window_emoji(session, params(request.params)?, request.method == Method::DesktopWindowEmojiOffer),
            #[cfg(any(target_os = "linux", target_os = "windows"))]
            Method::DesktopWindowTarget => self.remember_window_target(session, request.params),
            #[cfg(target_os = "macos")]
            Method::DesktopWindowTarget => {
                self.desktop_permission(session,self.instance_id())?;
                session.require(Permission::ClipboardPaste)?;
                let request:WindowTargetParams=params(request.params)?;
                let launcher=session.peer.as_ref().and_then(|p|p.pid()).ok_or(WireErrorCode::PermissionDenied)?;
                let mut slot=session.darwin_target.lock().map_err(|_|WireErrorCode::Unavailable)?;
                let previous=slot.take().filter(|_| request.allow_previous == Some(true));
                *slot=dzc_platform::darwin_paste::PasteTarget::refresh(launcher,previous);
                result("OperationResult", OperationResult { performed: slot.is_some() })
            }
            #[cfg(target_os = "macos")]
            Method::DesktopWindowPaste => {
                let request:DesktopCopyParams=params(request.params)?;
                if !request.paste || request.id==0 {return Err(WireErrorCode::InvalidRequest);}
                self.desktop_copy(session,serde_json::to_value(request).map_err(|_|WireErrorCode::InvalidRequest)?)
            }
            #[cfg(target_os = "macos")]
            Method::DesktopWindowEmoji => self.send_window_emoji(session, params(request.params)?, false),
            Method::DesktopWindowResize => {
                let input: WindowSizeParams = params(request.params)?;
                self.check_library_state(session, &input.service_instance_id, input.expected_epoch)?;
                self.history.set_window_size(input.width, input.height, input.expected_epoch).map_err(privacy_error)?;
                result("OperationResult", OperationResult { performed: true })
            }
            Method::DesktopWindowPin => {
                let input: WindowPinParams = params(request.params)?;
                self.check_library_state(session, &input.service_instance_id, input.expected_epoch)?;
                self.history.set_window_pinned(input.pinned, input.expected_epoch).map_err(privacy_error)?;
                result("OperationResult", OperationResult { performed: true })
            }
            #[cfg(any(target_os = "linux", target_os = "windows"))]
            Method::DesktopWindowPaste => self.paste_from_window(session, params(request.params)?),
            #[cfg(target_os = "linux")]
            Method::DesktopWindowCanInsert => self.wayland_insert(session, params(request.params)?, false),
            #[cfg(not(target_os = "linux"))]
            Method::DesktopWindowCanInsert => Err(WireErrorCode::UnsupportedCapability),
            #[cfg(target_os = "linux")]
            Method::DesktopWindowPasteCurrent => self.paste_wayland_current(session, params(request.params)?),
            #[cfg(not(target_os = "linux"))]
            Method::DesktopWindowPasteCurrent => Err(WireErrorCode::UnsupportedCapability),
            Method::DesktopHistoryMutate => self.desktop_mutate(session,request.params),
            Method::DesktopPrivacyRules|Method::DesktopPrivacyDecision|Method::DesktopPrivacyFeedback|Method::DesktopPrivacyRemoveRule=>self.desktop_policy(session,request.method,request.params),
            Method::DesktopCaptureBegin | Method::DesktopCaptureWrite | Method::DesktopCaptureFinish
            | Method::DesktopClipboardImportBegin | Method::DesktopClipboardImportFinish
            | Method::DesktopHistoryManualBegin | Method::DesktopHistoryManualFinish => self.upload(session, request.method, request.params),
            Method::SurfaceHistoryPage => self.surface_page(session, params(request.params)?),
            Method::DesktopSurfaceCopy => self.desktop_surface_copy(session, params(request.params)?),
            Method::HistoryList | Method::SurfaceHistoryList => {
                session.require(Permission::HistoryRead)?;
                let query: HistoryPageParams = params(request.params)?;
                let permit = self.history.privacy().authorize_read(PrivacyAccessIntent::RestrictedSummary, SensitiveAccess::Denied, None, now).map_err(privacy_error)?;
                let entries = self.history_page(summary_query(query), None, &permit, now)?;
                result("HistoryResult", HistoryResult { entries: entries.into_iter().map(summary).collect() })
            }
            Method::HistorySearch | Method::SurfaceHistorySearch => {
                session.require(Permission::HistoryRead)?;
                let request: HistorySearchParams = params(request.params)?;
                let permit = self.history.privacy().authorize_read(PrivacyAccessIntent::RestrictedSummary, SensitiveAccess::Denied, None, now).map_err(privacy_error)?;
                let query = api::SearchRequest { query: request.query, page: summary_query(request.page), mode: match request.mode {
                    SearchMode::Contains => api::SummarySearchMode::Contains, SearchMode::Fuzzy => api::SummarySearchMode::Fuzzy,
                    SearchMode::Regex => api::SummarySearchMode::Regex, SearchMode::Fts5 => api::SummarySearchMode::Fts5 } };
                let entries = self.history_page(query.page.clone(), Some(query), &permit, now)?;
                result("HistoryResult", HistoryResult { entries: entries.into_iter().map(summary).collect() })
            }
            Method::HistoryGet => {
                session.require(Permission::HistoryBody)?;
                let request: EntryIdParams = params(request.params)?;
                if request.id<0 && request.service_instance_id.as_deref()!=Some(self.instance.as_str()) {return Err(WireErrorCode::PrivacyBlocked);}
                let permit = self.history.privacy().authorize_read(PrivacyAccessIntent::AutomationRead, SensitiveAccess::Denied, None, now).map_err(privacy_error)?;
                let entry = self.entry_authorized(request.id, &permit, now)?;
                // Bodies are bounded ordinary text only; attachments and HTML stay
                // behind the explicit service-local clipboard copy operation.
                let text = if matches!(entry.content_type.as_str(), "text" | "code" | "url") && entry.html_content.is_none() && !entry.is_external {
                    Some(entry.content.chars().take(65_536).collect::<String>())
                } else { None };
                let truncated = text.as_ref().is_some_and(|text| text.len() < entry.content.len());
                let summary = EntrySummary { id: entry.id, kind: entry.content_type, preview: None,
                    tags: entry.tags, pinned: entry.is_pinned, timestamp: entry.timestamp, source_app: String::new(), privacy_visibility: "ordinary".into() };
                result("EntryResult", EntryResult { entry: summary, text, truncated })
            }
            Method::ClipboardCopy | Method::SurfaceCopy | Method::SurfacePaste => {
                session.require(Permission::ClipboardCopy)?;
                if !self.actions.can_copy() { return Err(WireErrorCode::Unavailable); }
                #[cfg(target_os = "macos")]
                if request.method == Method::SurfacePaste {return Err(WireErrorCode::UnsupportedCapability);}
                if request.method == Method::SurfacePaste { session.require(Permission::ClipboardPaste)?; if !self.actions.can_paste() { return Err(WireErrorCode::Unavailable); } }
                let request_body: ClipboardCopyParams = params(request.params)?;
                if request_body.id<0 && request_body.service_instance_id.as_deref()!=Some(self.instance.as_str()) {return Err(WireErrorCode::PrivacyBlocked);}
                let permit = self.history.privacy().authorize_selected_copy(request_body.id, request_body.service_instance_id.as_deref(), SensitiveAccess::Denied, None, now).map_err(privacy_error)?;
                let payload = if request_body.id < 0 {
                    let entries = self.session.lock().map_err(unavailable)?;
                    let entry = entries.iter().find(|entry| entry.id == request_body.id).ok_or(WireErrorCode::NotFound)?;
                    self.history.session_clipboard_payload_for_host_authorized(entry, &self.instance, &permit, now).map_err(privacy_error)?
                } else { self.history.clipboard_payload_authorized(request_body.id, &permit, now).map_err(privacy_error)? };
                self.history.privacy().check_read(&permit, now_ms()?).map_err(privacy_error)?;
                self.copy_payload(payload)?;
                if request.method == Method::SurfacePaste {
                    self.history.privacy().check_read(&permit, now_ms()?).map_err(privacy_error)?;
                    self.actions.paste()?;
                    #[cfg(any(target_os = "linux", target_os = "windows"))]
                    self.play_feedback(dzc_platform::sound::Cue::Paste);
                }
                result("OperationResult", OperationResult { performed: true })
            }
            Method::SurfaceActivate | Method::SurfaceDismiss => {
                session.require(Permission::SurfaceControl)?;
                if !self.actions.can_activate() { return Err(WireErrorCode::Unavailable); }
                let action: SurfaceActionParams = params(request.params)?;
                if action.entry_id.is_some_and(|id|id<0) && action.service_instance_id.as_deref()!=Some(self.instance.as_str()) {return Err(WireErrorCode::PrivacyBlocked);}
                if request.method == Method::SurfaceActivate { self.actions.activate(action.entry_id)?; } else { self.actions.dismiss()?; }
                result("OperationResult", OperationResult { performed: true })
            }
            Method::EventsSubscribe => Err(WireErrorCode::InvalidRequest),
            Method::ServiceStop | Method::ServiceHandoff => {
                session.require(Permission::ServiceManage)?;
                if request.method == Method::ServiceHandoff { dzc_platform::ipc::ProcessExit::ensure_supported().map_err(unavailable)?; }
                self.stop()?;
                result("OperationResult", OperationResult { performed: true })
            }
            #[cfg(not(any(target_os = "linux", target_os = "windows")))]
            _ => Err(WireErrorCode::UnsupportedCapability),
        }
    }
    pub(super) fn entry_authorized(&self, id: i64, permit: &api::PrivacyReadPermit, now: i64) -> Result<ClipboardEntry, WireErrorCode> {
        if id < 0 {
            let session = self.session.lock().map_err(unavailable)?;
            let entry = session.iter().find(|entry| entry.id == id).ok_or(WireErrorCode::NotFound)?;
            self.history.authorize_session_entry(entry, permit, now).map_err(privacy_error)
        } else { self.history.get_entry_authorized(id, permit, now).map_err(privacy_error)?.ok_or(WireErrorCode::NotFound) }
    }
    pub(crate) fn history_page(&self, page: api::SummaryQuery, search: Option<api::SearchRequest>, permit: &api::PrivacyReadPermit, now: i64) -> Result<Vec<api::EntrySummary>, WireErrorCode> {
        let session=self.session.lock().map_err(unavailable)?;
        self.history_page_with_session(page,search,permit,now,&session)
    }
    pub(crate) fn history_page_with_session(&self,page:api::SummaryQuery,search:Option<api::SearchRequest>,permit:&api::PrivacyReadPermit,now:i64,session:&VecDeque<ClipboardEntry>)->Result<Vec<api::EntrySummary>,WireErrorCode> {
        let session: Vec<_> = session.iter().cloned().collect();
        let all_session = api::SummaryQuery { limit: 1000, offset: 0, ..page.clone() };
        let mut entries = if let Some(query) = &search {
            self.history.search_summaries_for_session_authorized(&session, &api::SearchRequest { page: all_session, ..query.clone() }, permit, now)
        } else { self.history.summaries_for_session_authorized(&session, &all_session, permit, now) }.map_err(privacy_error)?.entries;
        let start = page.offset.saturating_sub(entries.len() as u32);
        let persistent_page = api::SummaryQuery { limit: page.limit.saturating_add(entries.len() as u16).min(1000), offset: start, ..page.clone() };
        let persistent = if let Some(query) = search {
            self.history.search_summaries_authorized(&api::SearchRequest { page: persistent_page, ..query }, permit, now)
        } else { self.history.summaries_authorized(&persistent_page, permit, now) }.map_err(privacy_error)?.entries;
        entries.extend(persistent);
        // Core orders pinned entries by a private pinned_order field. Preserve
        // that order instead of reconstructing it from the external summary.
        entries.sort_by(|a,b| if a.pinned && b.pinned { std::cmp::Ordering::Equal } else {
            b.pinned.cmp(&a.pinned).then_with(|| b.timestamp.cmp(&a.timestamp)).then_with(|| if a.id < 0 && b.id < 0 { a.id.cmp(&b.id) } else { b.id.cmp(&a.id) })
        });
        Ok(entries.into_iter().skip((page.offset-start) as usize).take(page.limit as usize).collect())
    }
}
fn summary_query(query: HistoryPageParams) -> api::SummaryQuery {
    api::SummaryQuery { limit: query.limit, offset: query.offset, kind: query.kind, tag: query.tag, pinned: query.pinned.unwrap_or(false) }
}
pub(crate) fn summary(entry: api::EntrySummary) -> EntrySummary {
    EntrySummary { id: entry.id, kind: entry.kind, preview: entry.preview, tags: entry.tags, pinned: entry.pinned,
        timestamp: entry.timestamp, source_app: crate::desktop::history_source(entry.source_app, None), privacy_visibility: "ordinary".into() }
}

#[cfg(all(test, any(target_os = "linux", target_os = "windows")))]
pub(crate) mod tests {
    use super::*;
    use crate::fixtures::synthetic_host;

    fn hello(role: ClientRole) -> HelloParams {
        HelloParams { protocol_version: wire::VERSION, client_version: "fixture".into(), client_role: role, capabilities: vec![], required_capabilities: vec![], grant: None }
    }
    fn dispatch(host: &Host, session: &Session, method: Method, params: Value) -> Response {
        host.dispatch(session, Request { request_id: "synthetic-request".into(), method, params })
    }

    #[test]
    fn quick_paste_layout_and_sector_counts_round_trip_through_desktop_protocol() {
        let host = synthetic_host();
        let grant = host.grants.issue_control(ClientRole::Desktop).unwrap();
        let (desktop, state) = host.hello(HelloParams {
            grant: Some(grant.token().into()), ..hello(ClientRole::Desktop)
        }).unwrap();
        let save = |key, value| dispatch(&host, &desktop, Method::DesktopSettingsViewSet,
            serde_json::json!({
                "service_instance_id": state.state.service_instance_id,
                "expected_epoch": state.state.privacy_epoch,
                "key": key, "value": value,
            }));
        let read = || dispatch(&host, &desktop, Method::DesktopQuickPreferences,
            serde_json::json!({})).result.unwrap();
        let layout = "app.quick_paste_layout";
        assert_eq!(read()["layout"], "list");
        for (key, value) in [(layout, "ring"), ("app.quick_paste_full_sectors", "12"),
            ("app.quick_paste_half_sectors", "8")] {
            assert_eq!(save(key, value).result.unwrap()["performed"], true);
        }
        assert_eq!(save("app.quick_paste_half_sectors", "9").error.unwrap().code, WireErrorCode::InvalidRequest);
        let preferences = read();
        assert_eq!(preferences["layout"], "ring");
        assert_eq!(preferences["full_sectors"], 12);
        assert_eq!(preferences["half_sectors"], 8);
        assert_eq!(save(layout, "single-ring").result.unwrap()["performed"], true);
        let single = read();
        assert_eq!(single["layout"], "single-ring");
        assert_eq!(single["full_sectors"], 12);
        assert_eq!(single["half_sectors"], 8);
        assert_eq!(save(layout, "other").error.unwrap().code, WireErrorCode::InvalidRequest);
        assert_eq!(read()["layout"], "single-ring");
        assert_eq!(save(layout, "list").result.unwrap()["performed"], true);
        assert_eq!(read()["layout"], "list");
    }

    #[test]
    fn desktop_source_exclusion_setting_applies_to_the_next_capture() {
        use dzc_core::capture::{
            CaptureContext, CaptureData, CaptureEngine, CaptureFailure, CaptureOutcome,
            CaptureReadRequest, CaptureReader, CaptureSkip, CaptureSource,
        };

        struct Reader<'a> {
            source: &'a str,
            read: bool,
        }
        impl CaptureReader for Reader<'_> {
            fn read(&mut self, _: CaptureReadRequest) -> Result<Option<CaptureData>, CaptureFailure> {
                self.read = true;
                Ok(Some(CaptureData::Text(format!("source exclusion fixture {}", self.source))))
            }
        }

        let host = synthetic_host();
        let grant = host.grants.issue_control(ClientRole::Desktop).unwrap();
        let (desktop, _) = host.hello(HelloParams {
            grant: Some(grant.token().into()), ..hello(ClientRole::Desktop)
        }).unwrap();
        let state = host.snapshot().unwrap();
        let save = |value, expected_epoch| dispatch(&host, &desktop, Method::DesktopSettingsCaptureSet,
            serde_json::json!({
                "service_instance_id": state.service_instance_id, "expected_epoch": expected_epoch,
                "key": "app.excluded_source_apps", "value": value,
            }));

        let simulate = |app: &str| {
            let context = CaptureContext {
                source: CaptureSource { app_name: app.into(), process_path: None },
                timestamp: now_ms().unwrap(),
                settings: host.history.capture_settings_snapshot().unwrap(),
                session: &host.session,
                paused: false,
                sequential_echo: None,
            };
            let mut reader = Reader { source: app, read: false };
            let outcome = CaptureEngine::capture(
                &context, &mut reader, &host.history.capture_store(&host.directory), &mut (),
            );
            (outcome, reader.read)
        };

        let rules = "Example Editor.exe\nAnother app";
        assert_eq!(save(rules, state.privacy_epoch).result.unwrap()["performed"], true);
        assert_eq!(host.history.desktop_preferences().unwrap()["app.excluded_source_apps"], rules);
        let current_epoch = host.snapshot().unwrap().privacy_epoch;
        assert!(current_epoch > state.privacy_epoch);
        assert_eq!(save("", state.privacy_epoch).error.unwrap().code, WireErrorCode::PrivacyEpochChanged);
        assert!(matches!(simulate("example editor.exe"), (CaptureOutcome::Skipped(CaptureSkip::ExcludedSource), false)));
        assert!(matches!(simulate("Allowed app"), (CaptureOutcome::Stored(_), true)));
        assert_eq!(save("", current_epoch).result.unwrap()["performed"], true);
        assert!(matches!(simulate("Example Editor.exe"), (CaptureOutcome::Stored(_), true)));
    }

    #[test]
    fn status_reads_complete_while_a_mutation_is_blocked() {
        let host = synthetic_host();
        let (session, _) = host.hello(hello(ClientRole::Cli)).unwrap();
        let held = host.requests.lock().unwrap();
        let worker_host = host.clone();
        let (send, receive) = std::sync::mpsc::channel();
        let worker = std::thread::spawn(move || {
            for method in [Method::Health, Method::ServiceStatus, Method::PrivacyGet] {
                let result = dispatch(&worker_host, &session, method, serde_json::json!({}));
                assert!(result.error.is_none(), "{method:?}: {:?}", result.error);
            }
            send.send(()).unwrap();
        });
        let result = receive.recv_timeout(Duration::from_secs(2));
        drop(held);
        worker.join().unwrap();
        assert!(result.is_ok(), "status reads were blocked behind a mutation");
    }
    #[test]
    fn desktop_hello_only_probes_the_platform_for_dynamic_requirements() {
        struct Probe(AtomicBool);
        impl HostActions for Probe {
            fn platform_capabilities(&self) -> Value {
                self.0.store(true, Ordering::SeqCst);
                serde_json::json!({})
            }
            fn can_copy(&self) -> bool { false }
            fn copy(&self, _: dzc_core::ports::ClipboardPayload) -> Result<(), WireErrorCode> { Err(WireErrorCode::Unavailable) }
            fn can_paste(&self) -> bool { false }
            fn paste(&self) -> Result<(), WireErrorCode> { Err(WireErrorCode::Unavailable) }
            fn stop_helpers(&self) -> Result<(), WireErrorCode> { Ok(()) }
            fn revoke_private_exports(&self) -> Result<(), WireErrorCode> { Ok(()) }
        }
        let original = synthetic_host();
        let probe = Arc::new(Probe(AtomicBool::new(false)));
        let host = Host::new(HostOptions {
            mode: HostMode::Service, history: original.history.clone(),
            directory: original.directory.clone(), actions: probe.clone(),
        }).unwrap();
        let grant = host.grants.issue_control(ClientRole::Desktop).unwrap();
        let mut request = hello(ClientRole::Desktop);
        request.required_capabilities.push("desktop.history.page".into());
        assert!(matches!(host.hello(request.clone()), Err(WireErrorCode::UnsupportedCapability)));
        request.grant = Some(grant.token().into());
        probe.0.store(false, Ordering::SeqCst);
        let (desktop, _) = host.hello(request.clone()).unwrap();
        assert!(!probe.0.load(Ordering::SeqCst));
        let report = host.capabilities(&desktop);
        assert!(probe.0.swap(false, Ordering::SeqCst));
        for &name in Host::desktop_methods(&desktop).unwrap() {
            assert!(report.methods.iter().any(|method| method == name));
        }
        request.required_capabilities.push("desktop.clipboard.copy".into());
        assert!(matches!(host.hello(request), Err(WireErrorCode::UnsupportedCapability)));
        assert!(probe.0.load(Ordering::SeqCst));
    }

    #[test]
    fn extended_catalog_is_negotiated_within_each_clients_schema_limit() {
        let host = synthetic_host();
        let grant = host.grants().issue_control(ClientRole::Desktop).unwrap();
        for extended in [false, true] {
            let mut hello = hello(ClientRole::Desktop);
            hello.grant = Some(grant.token().into());
            if extended { hello.capabilities.push("desktop.extended_methods".into()); }
            let (session, _) = host.hello(hello).unwrap();
            let result = dispatch(&host, &session, Method::Capabilities, serde_json::json!({})).result.unwrap();
            let report: CapabilityReport = serde_json::from_value(result).unwrap();
            assert_eq!(report.methods.iter().any(|name|name == "desktop.queue.get"), extended);
            assert_eq!(report.methods.iter().any(|name|name == "desktop.queue.status"), extended);
            assert!(report.methods.iter().any(|name|name == "desktop.history.page"));
            assert!(report.methods.len() <= if extended {256} else {64});
        }
    }

    #[test]
    fn windows_settings_reject_other_roles_and_unowned_receipts() {
        let host = synthetic_host();
        let grant = host.grants.issue_control(ClientRole::Desktop).unwrap();
        let mut request = hello(ClientRole::Desktop);
        request.grant = Some(grant.token().into());
        let (desktop, _) = host.hello(request).unwrap();
        let grant = host.grants.issue_control(ClientRole::Cli).unwrap();
        let mut request = hello(ClientRole::Cli);
        request.grant = Some(grant.token().into());
        let (cli, _) = host.hello(request).unwrap();
        let (reader, _) = host.hello(hello(ClientRole::Desktop)).unwrap();
        let receipt = serde_json::json!({"token":"00000000-0000-0000-0000-000000000000","rollback":true});
        for session in [&cli, &reader] {
            for (method, params) in [
                (Method::DesktopSystemWinVGet, serde_json::json!({})),
                (Method::DesktopSystemExplorerRestart, serde_json::json!({})),
                (Method::DesktopSystemAdminGet, serde_json::json!({})),
                (Method::DesktopSystemWinVBegin, serde_json::json!({"enabled":true})),
                (Method::DesktopSystemWinVFinish, receipt.clone()),
                (Method::DesktopSystemClipboardHistorySet, serde_json::json!({"enabled":false})),
            ] {
                assert_eq!(dispatch(&host, session, method, params).error.unwrap().code, WireErrorCode::PermissionDenied);
            }
        }
        assert_eq!(dispatch(&host, &desktop, Method::DesktopSystemWinVFinish, receipt).error.unwrap().code, WireErrorCode::NotFound);
        assert!(desktop.system_change.lock().unwrap().is_none());
    }

    #[test]
    fn settings_reset_retries_post_commit_revocation_before_completing_queue_and_events() {
        struct Revocation { busy: AtomicBool }
        impl HostActions for Revocation {
            fn platform_capabilities(&self) -> Value { serde_json::json!({}) }
            fn can_copy(&self) -> bool { false }
            fn copy(&self, _: dzc_core::ports::ClipboardPayload) -> Result<(), WireErrorCode> { Err(WireErrorCode::Unavailable) }
            fn can_paste(&self) -> bool { false }
            fn paste(&self) -> Result<(), WireErrorCode> { Err(WireErrorCode::Unavailable) }
            fn stop_helpers(&self) -> Result<(), WireErrorCode> { Ok(()) }
            fn revoke_private_exports(&self) -> Result<(), WireErrorCode> {
                if self.busy.load(Ordering::SeqCst) { Err(WireErrorCode::Busy) } else { Ok(()) }
            }
        }
        let original = synthetic_host();
        let actions = Arc::new(Revocation { busy: AtomicBool::new(false) });
        let host = Host::new(HostOptions { mode: HostMode::Service, history: original.history.clone(), directory: original.directory.clone(), actions: actions.clone() }).unwrap();
        let grant = host.grants.issue_control(ClientRole::Desktop).unwrap();
        let mut request = hello(ClientRole::Desktop);
        request.grant = Some(grant.token().into());
        let (desktop, _) = host.hello(request).unwrap();
        let id = insert(&host, "queued reset fixture", &[]);
        let epoch = host.snapshot().unwrap().privacy_epoch;
        host.history.update_view_setting("app.theme", "retro", epoch).unwrap();
        assert!(dispatch(&host, &desktop, Method::DesktopQueueSet, serde_json::json!({"service_instance_id":host.instance_id(),"expected_epoch":epoch,"ids":[id]})).error.is_none());
        let sequence = host.snapshot().unwrap().event_sequence;
        actions.busy.store(true, Ordering::SeqCst);
        let response = dispatch(&host, &desktop, Method::DesktopSettingsReset, serde_json::json!({"service_instance_id":host.instance_id(),"expected_epoch":epoch}));
        assert_eq!(response.error.unwrap().code, WireErrorCode::Busy);
        assert_eq!(host.history.desktop_preferences().unwrap()["app.theme"], "mica");
        assert!(*host.settings_reset_pending.lock().unwrap());
        assert_eq!(host.queue_length().unwrap(), 1);
        assert_eq!(dispatch(&host, &desktop, Method::Health, serde_json::json!({})).error.unwrap().code, WireErrorCode::Busy);
        actions.busy.store(false, Ordering::SeqCst);
        assert!(dispatch(&host, &desktop, Method::Health, serde_json::json!({})).error.is_none());
        assert!(!*host.settings_reset_pending.lock().unwrap());
        assert_eq!(host.queue_length().unwrap(), 0);
        let events = host.events.after(sequence, Duration::ZERO, host.snapshot().unwrap()).unwrap();
        for expected in ["paste_queue_changed:0", "PrivacyHotkeyChanged", "view_settings_changed", "application_settings_reset"] {
            assert_eq!(events.events.iter().filter(|event| event.data.status.as_deref() == Some(expected)).count(), 1);
        }
        let completed = host.snapshot().unwrap().event_sequence;
        host.synchronize_privacy().unwrap();
        assert_eq!(host.snapshot().unwrap().event_sequence, completed);
    }

    #[test]
    fn settings_reset_requires_current_desktop_authority() {
        let host = synthetic_host();
        let grant = host.grants.issue_control(ClientRole::Desktop).unwrap();
        let mut request = hello(ClientRole::Desktop);
        request.grant = Some(grant.token().into());
        let (desktop, _) = host.hello(request).unwrap();
        let (cli, _) = host.hello(hello(ClientRole::Cli)).unwrap();
        let epoch = host.snapshot().unwrap().privacy_epoch;
        host.history.update_view_setting("app.theme", "retro", epoch).unwrap();
        host.history.set_main_hotkeys(&["Ctrl+Shift+F8".into()], epoch).unwrap();
        let input = |stamp| serde_json::json!({"service_instance_id":host.instance_id(),"expected_epoch":stamp});
        assert!(dispatch(&host, &cli, Method::DesktopSettingsReset, input(epoch)).error.is_some());
        assert_eq!(dispatch(&host, &desktop, Method::DesktopSettingsReset, input(epoch + 1)).error.unwrap().code, WireErrorCode::PrivacyEpochChanged);
        assert_eq!(host.history.desktop_preferences().unwrap()["app.theme"], "retro");
        assert!(dispatch(&host, &desktop, Method::DesktopSettingsReset, input(epoch)).error.is_none());
        let preferences = host.history.desktop_preferences().unwrap();
        assert_eq!(preferences["app.theme"], "mica");
        assert_eq!(preferences["app.hotkey"], dzc_core::api::DEFAULT_MAIN_HOTKEY);
        assert_eq!(preferences["app.quick_paste_hotkey"], "Alt+C");
        assert!(host.history.privacy().hotkey().unwrap().is_empty());
        let queue = dispatch(&host, &desktop, Method::DesktopQueueGet, input(host.snapshot().unwrap().privacy_epoch)).result.unwrap();
        assert_eq!(queue["ids"], serde_json::json!([]));
        assert!(host.snapshot().unwrap().privacy_epoch > epoch);
    }

    #[test]
    fn panel_hotkeys_preserve_settings_on_conflict_or_stale_epoch() {
        let host = synthetic_host();
        let grant = host.grants.issue_control(ClientRole::Desktop).unwrap();
        let mut request = hello(ClientRole::Desktop);
        request.grant = Some(grant.token().into());
        let (desktop, _) = host.hello(request).unwrap();
        let (cli, _) = host.hello(hello(ClientRole::Cli)).unwrap();
        let epoch = host.snapshot().unwrap().privacy_epoch;
        host.history.set_main_hotkeys(&["Ctrl+Alt+F21".into(), "Ctrl+Alt+F22".into()], epoch).unwrap();
        host.history.privacy().set_registered_hotkey("Ctrl+Alt+F23").unwrap();
        let input = |key: &str, hotkey: &str, expected_epoch| serde_json::json!({"service_instance_id":host.instance_id(),"expected_epoch":expected_epoch,"key":key,"hotkey":hotkey});
        assert!(dispatch(&host, &cli, Method::DesktopHotkeyPanelSet, input("app.quick_paste_hotkey", "Ctrl+Shift+F9", epoch)).error.is_some());
        assert_eq!(dispatch(&host, &desktop, Method::DesktopHotkeyPanelSet, input("app.hotkey", "Ctrl+Shift+F9", epoch)).error.unwrap().code, WireErrorCode::InvalidRequest);
        for key in ["app.quick_paste_hotkey", "app.screenshot_hotkey", "app.screenshot_full_hotkey"] {
            assert!(dispatch(&host, &desktop, Method::DesktopHotkeyPanelSet, input(key, "Control+Shift+F9", epoch)).error.is_none());
            assert!(dispatch(&host, &desktop, Method::DesktopHotkeyPanelSet, input(key, "Ctrl+Shift+F9", epoch)).error.is_none());
            for (value, stamp, code) in [
                ("Ctrl+Alt+F22", epoch, WireErrorCode::Busy),
                ("Ctrl+Alt+F23", epoch, WireErrorCode::Busy),
                ("Ctrl+Shift+F8", epoch + 1, WireErrorCode::PrivacyEpochChanged),
                ("invalid-key", epoch, WireErrorCode::InvalidRequest),
            ] {
                assert_eq!(dispatch(&host, &desktop, Method::DesktopHotkeyPanelSet, input(key, value, stamp)).error.unwrap().code, code);
                assert_eq!(host.history.desktop_preferences().unwrap()[key], "Ctrl+Shift+F9");
            }
            assert!(dispatch(&host, &desktop, Method::DesktopHotkeyPanelSet, input(key, "", epoch)).error.is_none());
            assert_eq!(host.history.desktop_preferences().unwrap()[key], "");
        }
    }

    #[test]
    fn action_hotkeys_require_desktop_authority_and_preserve_previous_binding() {
        let host = synthetic_host();
        let grant = host.grants.issue_control(ClientRole::Desktop).unwrap();
        let mut request = hello(ClientRole::Desktop);
        request.grant = Some(grant.token().into());
        let (desktop, _) = host.hello(request).unwrap();
        let (cli, _) = host.hello(hello(ClientRole::Cli)).unwrap();
        let epoch = host.snapshot().unwrap().privacy_epoch;
        host.history.set_main_hotkeys(&["Ctrl+Alt+F22".into()], epoch).unwrap();
        let input = |key: &str, hotkey: &str, expected_epoch| serde_json::json!({"service_instance_id":host.instance_id(),"expected_epoch":expected_epoch,"key":key,"hotkey":hotkey});
        assert!(dispatch(&host, &cli, Method::DesktopHotkeyActionSet, input("app.search_hotkey", "Ctrl+Shift+F9", epoch)).error.is_some());
        assert_eq!(dispatch(&host, &desktop, Method::DesktopHotkeyActionSet, input("app.hotkey", "Ctrl+Shift+F9", epoch)).error.unwrap().code, WireErrorCode::InvalidRequest);
        for key in ["app.sequential_hotkey", "app.rich_paste_hotkey", "app.search_hotkey"] {
            assert!(dispatch(&host, &desktop, Method::DesktopHotkeyActionSet, input(key, "Control+Shift+F9", epoch)).error.is_none());
            assert!(dispatch(&host, &desktop, Method::DesktopHotkeyActionSet, input(key, "Ctrl+Shift+F9", epoch)).error.is_none());
            for (value, stamp, code) in [
                ("Ctrl+Alt+F22", epoch, WireErrorCode::Busy),
                ("Alt+C", epoch, WireErrorCode::Busy),
                ("Ctrl+Shift+F8", epoch + 1, WireErrorCode::PrivacyEpochChanged),
                ("invalid-key", epoch, WireErrorCode::InvalidRequest),
            ] {
                assert_eq!(dispatch(&host, &desktop, Method::DesktopHotkeyActionSet, input(key, value, stamp)).error.unwrap().code, code);
                assert_eq!(host.history.desktop_preferences().unwrap()[key], "Ctrl+Shift+F9");
            }
            assert!(dispatch(&host, &desktop, Method::DesktopHotkeyActionSet, input(key, "", epoch)).error.is_none());
            assert_eq!(host.history.desktop_preferences().unwrap()[key], "");
        }
    }

    #[test]
    fn main_hotkeys_validate_authority_conflicts_duplicates_and_epoch() {
        let host = synthetic_host();
        host.history.privacy().set_registered_hotkey("Ctrl+Alt+F23").unwrap();
        let grant = host.grants.issue_control(ClientRole::Desktop).unwrap();
        let mut request = hello(ClientRole::Desktop);
        request.grant = Some(grant.token().into());
        let (desktop, _) = host.hello(request).unwrap();
        let (cli, _) = host.hello(hello(ClientRole::Cli)).unwrap();
        let epoch = host.snapshot().unwrap().privacy_epoch;
        let input = |hotkeys: &str, expected_epoch| serde_json::json!({"service_instance_id":host.instance_id(),"expected_epoch":expected_epoch,"hotkeys":hotkeys});
        assert!(dispatch(&host, &cli, Method::DesktopHotkeyMainSet, input("Ctrl+Alt+F22", epoch)).error.is_some());
        assert!(dispatch(&host, &desktop, Method::DesktopHotkeyMainSet, input("Control+Alt+F22\nCtrl+Alt+F21", epoch)).error.is_none());
        let saved = "Ctrl+Alt+F22\nCtrl+Alt+F21";
        for (value, expected_epoch, code) in [
            ("Alt+C", epoch, WireErrorCode::Busy),
            ("Ctrl+Alt+F23", epoch, WireErrorCode::Busy),
            ("Ctrl+Alt+F22\nControl+Alt+F22", epoch, WireErrorCode::InvalidRequest),
            ("not-a-key", epoch, WireErrorCode::InvalidRequest),
            ("Ctrl+Alt+F20", epoch + 1, WireErrorCode::PrivacyEpochChanged),
        ] {
            assert_eq!(dispatch(&host, &desktop, Method::DesktopHotkeyMainSet, input(value, expected_epoch)).error.unwrap().code, code);
            assert_eq!(host.history.desktop_preferences().unwrap()["app.hotkey"], saved);
        }
        assert!(dispatch(&host, &desktop, Method::DesktopHotkeyMainSet, input("", epoch)).error.is_none());
        assert_eq!(host.history.desktop_preferences().unwrap()["app.hotkey"], "");
        assert!(dispatch(&host, &desktop, Method::DesktopHotkeyMainSet, input("MButton", epoch)).error.is_none());
        assert_eq!(host.history.desktop_preferences().unwrap()["app.hotkey"], "MouseMiddle");
        assert_eq!(dispatch(&host, &desktop, Method::DesktopHotkeyMainSet, input("MButton\nMouseMiddle", epoch)).error.unwrap().code, WireErrorCode::InvalidRequest);
        let action = serde_json::json!({"service_instance_id":host.instance_id(),"expected_epoch":epoch,"key":"app.search_hotkey","hotkey":"mbutton"});
        assert_eq!(dispatch(&host, &desktop, Method::DesktopHotkeyActionSet, action.clone()).error.unwrap().code, WireErrorCode::Busy);
        assert!(dispatch(&host, &desktop, Method::DesktopHotkeyMainSet, input("", epoch)).error.is_none());
        assert!(dispatch(&host, &desktop, Method::DesktopHotkeyActionSet, action).error.is_none());
        assert_eq!(host.history.desktop_preferences().unwrap()["app.search_hotkey"], "MouseMiddle");
        assert_eq!(dispatch(&host, &desktop, Method::DesktopHotkeyMainSet, input("MButton", epoch)).error.unwrap().code, WireErrorCode::Busy);
    }

    #[test]
    fn desktop_recording_routes_privacy_chords_without_toggling_the_session() {
        let host = synthetic_host();
        host.history.privacy().set_registered_hotkey("Ctrl+Alt+F23").unwrap();
        let grant = host.grants.issue_control(ClientRole::Desktop).unwrap();
        let mut request = hello(ClientRole::Desktop);
        request.grant = Some(grant.token().into());
        let (desktop, _) = host.hello(request).unwrap();
        let epoch = host.snapshot().unwrap().privacy_epoch;
        let input = serde_json::json!({"service_instance_id":host.instance_id(),"expected_epoch":epoch,"enabled":true});
        let (cli, _) = host.hello(hello(ClientRole::Cli)).unwrap();
        assert!(dispatch(&host, &cli, Method::DesktopHotkeyRecording, input.clone()).error.is_some());
        assert!(dispatch(&host, &desktop, Method::DesktopHotkeyRecording, input).error.is_none());
        let sequence = host.snapshot().unwrap().event_sequence;
        assert!(host.try_toggle_privacy().unwrap());
        assert_eq!(host.snapshot().unwrap().privacy_epoch, epoch);
        assert!(host.snapshot().unwrap().event_sequence > sequence);
        assert_eq!(host.history.privacy().hotkey().unwrap(), "Ctrl+Alt+F23");
        host.recording.disconnect(desktop.id());
        assert!(host.try_toggle_privacy().unwrap());
        assert!(host.snapshot().unwrap().privacy_epoch > epoch);
    }

    #[test]
    fn standalone_desktop_tools_use_shared_implementations_and_require_a_grant() {
        let host = synthetic_host();
        let (untrusted, _) = host.hello(hello(ClientRole::Desktop)).unwrap();
        let grant = host.grants().issue_control(ClientRole::Desktop).unwrap();
        let (desktop, _) = host.hello(HelloParams {
            grant: Some(grant.token().into()), ..hello(ClientRole::Desktop)
        }).unwrap();
        for (method, input, schema) in [
            (Method::DesktopSettingsFonts, serde_json::json!({}), "DesktopFontList"),
            (Method::DesktopToolsCatalog, serde_json::json!({}), "ToolCatalog"),
            (Method::DesktopToolsClassify, serde_json::json!({"text": "https://example.com"}), "ToolClassification"),
            (Method::DesktopToolsTransform, serde_json::json!({"text": "Hello", "kind": "to_uppercase"}), "ToolText"),
            (Method::DesktopToolsQr, serde_json::json!({"content": "Hello", "format": "png"}), "ToolText"),
        ] {
            let denied = dispatch(&host, &untrusted, method, input.clone());
            assert_eq!(denied.error.unwrap().code, WireErrorCode::PermissionDenied);
            let result = dispatch(&host, &desktop, method, input).result.unwrap();
            wire::validate(schema, &result).unwrap();
            match method {
                Method::DesktopSettingsFonts => assert!(result["fonts"].is_array()),
                Method::DesktopToolsCatalog => assert_eq!(result["transforms"].as_array().unwrap().len(), 17),
                Method::DesktopToolsClassify => assert_eq!(result["kinds"], serde_json::json!(["url"])),
                Method::DesktopToolsTransform => assert_eq!(result["text"], "HELLO"),
                Method::DesktopToolsQr => assert!(result["text"].as_str().unwrap().starts_with("data:image/png;base64,iVBOR")),
                _ => unreachable!(),
            }
        }
    }
    fn insert(host: &Host, text: &str, tags: &[&str]) -> i64 {
        let entry: ClipboardEntry = serde_json::from_value(serde_json::json!({"id":0,"content_type":"text","content":text,
            "preview":text,"source_app":"fixture","timestamp":1,"is_pinned":false,"tags":tags})).unwrap();
        host.history.save(&entry, None).unwrap()
    }
    #[test]
    fn desktop_library_operations_bind_the_host_and_keep_session_and_database_consistent() {
        let host = synthetic_host();
        let grant = host.grants().issue_control(ClientRole::Desktop).unwrap();
        let (desktop, _) = host.hello(HelloParams { grant: Some(grant.token().into()), ..hello(ClientRole::Desktop) }).unwrap();
        let (untrusted, _) = host.hello(hello(ClientRole::Desktop)).unwrap();
        let state = host.snapshot().unwrap();
        let params = serde_json::json!({"service_instance_id":state.service_instance_id, "expected_epoch":state.privacy_epoch});
        let mut create = params.clone();
        create["name"] = "keep".into();
        assert_eq!(dispatch(&host, &untrusted, Method::DesktopTagsCreate, create.clone()).error.unwrap().code, WireErrorCode::PermissionDenied);
        assert!(dispatch(&host, &desktop, Method::DesktopTagsCreate, create.clone()).error.is_none());
        let persistent = insert(&host, "preserved tagged text", &["keep"]);
        insert(&host, "transient text", &[]);
        let row = |id, tags: &[&str]| serde_json::from_value::<ClipboardEntry>(serde_json::json!({
            "id":id,"content_type":"text","content":"RAM", "preview":"RAM", "source_app":"fixture", "timestamp":1,"is_pinned":false,"tags":tags
        })).unwrap();
        host.session.lock().unwrap().extend([row(-1,&["keep"]),row(-2,&[])]);
        let mut rename = create.clone();
        rename["new_name"] = "retained".into();
        for (method, input) in [
            (Method::DesktopTagsCreate, &create),
            (Method::DesktopTagsRename, &rename),
            (Method::DesktopTagsRemove, &create),
            (Method::DesktopTagsDeleteContents, &create),
        ] {
            let mut wrong_host = input.clone();
            wrong_host["service_instance_id"] = "retired-host".into();
            assert_eq!(dispatch(&host, &desktop, method, wrong_host).error.unwrap().code, WireErrorCode::PrivacyBlocked);
            let mut stale_epoch = input.clone();
            stale_epoch["expected_epoch"] = (state.privacy_epoch + 1).into();
            assert_eq!(dispatch(&host, &desktop, method, stale_epoch).error.unwrap().code, WireErrorCode::PrivacyEpochChanged);
        }
        assert_eq!(host.history.get_entries_by_tag("keep").unwrap()[0].id, persistent);
        assert!(dispatch(&host, &desktop, Method::DesktopTagsRename, rename).error.is_none());
        let mut stale = params.clone();
        stale["expected_epoch"] = (state.privacy_epoch + 1).into();
        assert_eq!(dispatch(&host, &desktop, Method::DesktopHistoryClear, stale).error.unwrap().code, WireErrorCode::PrivacyEpochChanged);
        assert_eq!(host.history.get_count().unwrap(), 2);
        assert!(dispatch(&host, &desktop, Method::DesktopHistoryClear, params.clone()).error.is_none());
        assert_eq!(host.history.get_count().unwrap(), 1);
        assert_eq!(host.history.get_entries_by_tag("retained").unwrap()[0].id, persistent);
        {
            let rows = host.session.lock().unwrap();
            assert_eq!(rows.len(), 1);
            assert_eq!(rows[0].tags, ["retained"]);
        }
        create["name"] = "retained".into();
        assert!(dispatch(&host, &desktop, Method::DesktopTagsRemove, create).error.is_none());
        assert_eq!(host.history.get_count().unwrap(), 1);
        assert!(host.session.lock().unwrap()[0].tags.is_empty());
        let mut order = params;
        order["orders"] = serde_json::json!([{"id":-1,"order":0}]);
        assert_eq!(dispatch(&host, &desktop, Method::DesktopHistoryReorder, order).error.unwrap().code, WireErrorCode::InvalidRequest);
    }

    #[test]
    fn desktop_relative_pin_order_preserves_filtered_entries_and_handles_old_ranks() {
        let host = synthetic_host();
        let grant = host.grants().issue_control(ClientRole::Desktop).unwrap();
        let (desktop, _) = host.hello(HelloParams { grant: Some(grant.token().into()), ..hello(ClientRole::Desktop) }).unwrap();
        let first = insert(&host, "first tagged fixture", &["work"]);
        let hidden = insert(&host, "pinned fixture outside the filter", &[]);
        let third = insert(&host, "third tagged fixture", &["work"]);
        let unpinned = insert(&host, "unpinned tagged fixture", &["work"]);
        for id in [first, hidden, third] { host.history.toggle_pin(id, true).unwrap(); }
        host.history.update_pinned_order(vec![(first, 0), (hidden, 0), (third, 0)]).unwrap();
        let state = host.snapshot().unwrap();
        let request = |id, anchor_id, before| serde_json::json!({
            "service_instance_id": state.service_instance_id, "expected_epoch": state.privacy_epoch,
            "orders": [], "relative_order": {"id": id, "anchor_id": anchor_id, "before": before}
        });
        let ordered = || host.history.query(&api::HistoryQuery {limit: 20, ..Default::default()})
            .unwrap().into_iter().map(|row| row.id).collect::<Vec<_>>();
        assert_eq!(ordered(), [third, hidden, first, unpinned]);
        let move_first = request(first, third, true);
        assert!(dispatch(&host, &desktop, Method::DesktopHistoryReorder, move_first.clone()).error.is_none());
        assert_eq!(ordered(), [first, third, hidden, unpinned]);
        let newer = host.snapshot().unwrap();
        assert!(newer.history_revision > state.history_revision);
        assert!(dispatch(&host, &desktop, Method::DesktopHistoryReorder, move_first).error.is_none());
        assert_eq!(host.snapshot().unwrap().history_revision, newer.history_revision);
        let tags = host.tag_page_owned(DesktopTagPageParams {
            tag: "work".into(), query: String::new(), sort_by: "pinned".into(), kind: Some("text".into()),
            limit: 20, offset: 0, service_instance_id: state.service_instance_id.clone(), expected_epoch: state.privacy_epoch,
        }).unwrap();
        assert_eq!(tags.items.into_iter().map(|row| row.id).collect::<Vec<_>>(), [first, third, unpinned]);
        assert!(dispatch(&host, &desktop, Method::DesktopHistoryReorder, request(first, unpinned, false)).error.is_some());
        let mut stale = request(third, first, true);
        stale["expected_epoch"] = (state.privacy_epoch + 1).into();
        assert_eq!(dispatch(&host, &desktop, Method::DesktopHistoryReorder, stale).error.unwrap().code, WireErrorCode::PrivacyEpochChanged);
        let mut replaced = request(third, first, true);
        replaced["service_instance_id"] = "retired-host".into();
        assert_eq!(dispatch(&host, &desktop, Method::DesktopHistoryReorder, replaced).error.unwrap().code, WireErrorCode::PrivacyBlocked);
        let mut mixed = request(third, first, true);
        mixed["orders"] = serde_json::json!([{"id":third,"order":6}]);
        assert_eq!(dispatch(&host, &desktop, Method::DesktopHistoryReorder, mixed).error.unwrap().code, WireErrorCode::InvalidRequest);
        assert_eq!(ordered(), [first, third, hidden, unpinned]);
    }

    #[test]
    fn core_visibility_applies_to_summaries_and_service_local_copy() {
        let host = synthetic_host();
        let ordinary = insert(&host, "ordinary synthetic entry", &[]);
        let protected = insert(&host, "private synthetic payload", &["sensitive"]);
        let mut hello = hello(ClientRole::Surface);
        let grant = host.grants.issue(ClientRole::Surface, vec![Permission::ClipboardCopy], Duration::from_secs(30)).unwrap();
        hello.grant = Some(grant.token().into());
        let (session, _) = host.hello(hello).unwrap();
        let response = dispatch(&host, &session, Method::SurfaceHistoryList, serde_json::json!({"limit":20,"offset":0}));
        let result: HistoryResult = serde_json::from_value(response.result.unwrap()).unwrap();
        assert_eq!(result.entries.iter().map(|entry| entry.id).collect::<Vec<_>>(), vec![ordinary]);
        assert!(!serde_json::to_string(&result).unwrap().contains("private synthetic"));
        let response = dispatch(&host, &session, Method::SurfaceCopy, serde_json::json!({"id":protected}));
        assert_eq!(response.error.unwrap().code, WireErrorCode::SensitiveAccessDenied);
        let response = dispatch(&host, &session, Method::SurfaceCopy, serde_json::json!({"id":ordinary}));
        assert_eq!(response.result.unwrap()["performed"], true);
        let response = dispatch(&host, &session, Method::HistoryGet, serde_json::json!({"id":ordinary}));
        assert_eq!(response.error.unwrap().code, WireErrorCode::PermissionDenied);
    }
    #[test]
    fn authenticated_role_labels_do_not_grant_management_or_body_access() {
        let host = synthetic_host();
        for role in [ClientRole::Desktop, ClientRole::Cli, ClientRole::Mcp, ClientRole::Surface] {
            let (session, _) = host.hello(hello(role)).unwrap();
            let response = dispatch(&host, &session, Method::PrivacySet, serde_json::json!({"active":true}));
            assert_eq!(response.error.unwrap().code, WireErrorCode::PermissionDenied);
            assert!(!host.privacy_state().unwrap().active);
        }
        let mut request = hello(ClientRole::Cli);
        request.required_capabilities.push("sql.execute".into());
        assert!(matches!(host.hello(request), Err(WireErrorCode::UnsupportedCapability)));
        let mut request = hello(ClientRole::Cli); request.protocol_version.major = 2;
        assert!(matches!(host.hello(request), Err(WireErrorCode::ProtocolMismatch)));
    }
    #[cfg(target_os = "windows")]
    #[test]
    fn desktop_can_register_replace_and_clear_the_native_privacy_shortcut() {
        use dzc_platform::ipc::CaptureLease;
        struct Owner(Arc<CaptureLease>);
        impl HostLifecycle for Owner {
            fn stop_capture(&self) -> Result<(), WireErrorCode> { Ok(()) }
            fn capture_lease(&self) -> Option<Arc<CaptureLease>> { Some(self.0.clone()) }
        }

        let _serial = crate::work::native_test_guard();
        let host = synthetic_host();
        host.attach_lifecycle(Arc::new(Owner(CaptureLease::acquire().unwrap()))).unwrap();
        let grant = host.grants.issue_control(ClientRole::Desktop).unwrap();
        let mut request = hello(ClientRole::Desktop);
        request.grant = Some(grant.token().into());
        let (session, _) = host.hello(request).unwrap();
        for value in ["Ctrl+Alt+F23", "Ctrl+Alt+F24", "Ctrl+Alt+F24", ""] {
            let changed = dispatch(&host, &session, Method::PrivacyHotkeySet, serde_json::json!({"hotkey":value}));
            assert_eq!(changed.result.unwrap()["hotkey"], value);
            let stored = dispatch(&host, &session, Method::PrivacyHotkeyGet, serde_json::json!({}));
            assert_eq!(stored.result.unwrap()["hotkey"], value);
        }
        host.shutdown().unwrap();
    }

    #[test]
    fn failed_stop_is_not_acknowledged_and_can_be_retried() {
        struct Lifecycle(AtomicBool);
        impl HostLifecycle for Lifecycle { fn stop_capture(&self) -> Result<(), WireErrorCode> {
            if self.0.load(Ordering::Acquire) { Ok(()) } else { Err(WireErrorCode::Busy) }
        } }
        let host = synthetic_host();
        let lifecycle = Arc::new(Lifecycle(AtomicBool::new(false)));
        host.attach_lifecycle(lifecycle.clone()).unwrap();
        let grant = host.grants.issue_control(ClientRole::Cli).unwrap();
        let mut request = hello(ClientRole::Cli); request.grant = Some(grant.token().into());
        let (session, _) = host.hello(request).unwrap();
        assert_eq!(dispatch(&host, &session, Method::ServiceStop, serde_json::json!({})).error.unwrap().code, WireErrorCode::Busy);
        assert!(!host.capture_stopped());
        lifecycle.0.store(true, Ordering::Release);
        assert_eq!(dispatch(&host, &session, Method::ServiceStop, serde_json::json!({})).result.unwrap()["performed"], true);
        assert!(host.capture_stopped());
    }
    #[test]
    fn explicit_copy_records_the_shared_native_echo_before_write_and_clears_failure() {
        struct EchoActions {host:Mutex<std::sync::Weak<Host>>,fail:AtomicBool}
        impl HostActions for EchoActions {
            fn platform_capabilities(&self)->Value {serde_json::json!({})}
            fn can_copy(&self)->bool {true}
            fn copy(&self,payload:dzc_core::ports::ClipboardPayload)->Result<(),WireErrorCode> {
                let host=self.host.lock().unwrap().upgrade().unwrap();
                let expected=dzc_platform::capture::clipboard_echo(&payload).unwrap().unwrap();
                assert_eq!(host.own_copy(now_ms().unwrap()).primary,expected.primary,"the notification may arrive during the native write");
                if self.fail.load(Ordering::SeqCst) {Err(WireErrorCode::Unavailable)}else{Ok(())}
            }
            fn can_paste(&self)->bool {false}
            fn paste(&self)->Result<(),WireErrorCode> {Err(WireErrorCode::Unavailable)}
            fn stop_helpers(&self)->Result<(),WireErrorCode> {Ok(())}
            fn revoke_private_exports(&self) -> Result<(), WireErrorCode> { Ok(()) }
        }
        let original=synthetic_host();
        let actions=Arc::new(EchoActions{host:Mutex::new(std::sync::Weak::new()),fail:AtomicBool::new(true)});
        let host=Host::new(HostOptions{mode:HostMode::Service,history:original.history.clone(),directory:original.directory.clone(),actions:actions.clone()}).unwrap();
        *actions.host.lock().unwrap()=Arc::downgrade(&host);
        let payload=||dzc_core::ports::ClipboardPayload::Text("synthetic selected copy".into());
        assert_eq!(host.copy_payload(payload()),Err(WireErrorCode::Unavailable));
        assert_eq!(host.own_copy(now_ms().unwrap()).primary,0);
        actions.fail.store(false,Ordering::SeqCst);host.copy_payload(payload()).unwrap();
        assert_ne!(host.own_copy(now_ms().unwrap()).primary,0);
        host.clear_copy_echo();assert_eq!(host.own_copy(now_ms().unwrap()).primary,0);
    }
}
