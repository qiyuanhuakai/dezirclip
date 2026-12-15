//! The default desktop uses the shared Host in process. Only an explicitly
//! started service changes history hydration into local IPC.
use crate::app_state::AppDataDir;
use crate::error::{AppError, AppResult};
use dzc_core::{api::{ClipboardEntry, HistoryService}, ports::{ClipboardWriter, PasteController}};
use dzc_host::{wire::*, CaptureManager, Client, ControlFile, Host, HostActions, HostOptions};
use serde::{Serialize, de::DeserializeOwned};
use std::{path::PathBuf, sync::{Arc, Mutex, atomic::{AtomicBool, Ordering}}, time::Duration};
use tauri::{AppHandle, Emitter, Manager};

mod settings;

enum Mode { Starting, Embedded(Arc<Host>), Remote(String), Unavailable }
#[derive(Clone,Copy)]
enum RestoreMode {Embedded,Service{no_capture:bool}}
struct Inner { mode:Mutex<Mode>, startup:tokio::sync::watch::Sender<bool>, history:HistoryService, directory:PathBuf, database:PathBuf,
    session:Arc<dzc_core::api::SessionHistoryStore>, closing:AtomicBool,writer:Mutex<Option<dzc_platform::runtime::EmbeddedClipboardWriter>>,
    server:Mutex<Option<ServerTask>>,restore:Mutex<Option<RestoreMode>>,profile_move:tokio::sync::Mutex<()> }
struct ServerTask {stop:tokio::sync::watch::Sender<bool>,done:std::sync::mpsc::Receiver<()>}
#[derive(Clone)]
pub struct DesktopHost(Arc<Inner>);

#[derive(Clone, Copy)]
pub(crate) enum ScreenDelivery {
    Copy { preview: bool },
    SaveToHistory,
}
pub(crate) struct SurfaceAccess {
    bridge: DesktopHost,
    host_endpoint: dzc_platform::ipc::Endpoint,
    pub endpoint: String,
    pub grant: String,
    pub initial_state: RuntimeState,
}
fn check_surface_control(original:&str,current:&str,hello:&HelloResult)->Result<(),String> {
    if original!=current || original!=hello.state.service_instance_id.as_str() {return Err("ClipboardHostInstanceChanged".into());}
    if !hello.permissions.contains(&Permission::DesktopHistory) || !hello.permissions.contains(&Permission::ServiceManage) {
        return Err("ClipboardHostPermissionDenied".into());
    }
    Ok(())
}
fn confirm_surface_revocation(result:OperationResult)->Result<(),String> {
    if !result.performed {return Err("SurfaceGrantRevocationUnconfirmed".into());} Ok(())
}
fn surface_host_budget(deadline:tokio::time::Instant)->Result<(),String> {
    if tokio::time::Instant::now()>=deadline {return Err("SurfaceHostDeadline".into());} Ok(())
}
async fn surface_host_request<T>(deadline:tokio::time::Instant,work:impl std::future::Future<Output=Result<T,String>>)->Result<T,String> {
    surface_host_budget(deadline)?;
    let result=tokio::time::timeout_at(deadline,work).await.map_err(|_|"SurfaceHostDeadline".to_owned())?;
    surface_host_budget(deadline)?;
    result
}
impl SurfaceAccess {
    async fn connect(&self,deadline:tokio::time::Instant)->Result<Client,String> {
        surface_host_budget(deadline)?;
        if self.bridge.instance()? != self.initial_state.service_instance_id {return Err("ClipboardHostInstanceChanged".into());}
        surface_host_budget(deadline)?;
        // Each operation authenticates again; the Host may have closed an idle
        // connection. Never replay a write after an uncertain transport result.
        let client=Client::control(&self.host_endpoint,ClientRole::Desktop).await.map_err(remote_error)?;
        surface_host_budget(deadline)?;
        check_surface_control(&self.initial_state.service_instance_id,&self.bridge.instance()?,&client.hello)?;
        Ok(client)
    }
    async fn state_request(&self,deadline:tokio::time::Instant)->Result<RuntimeState,String> {
        let mut client=self.connect(deadline).await?;
        surface_host_budget(deadline)?;
        let state:RuntimeState=client.call(Method::Health,serde_json::json!({}),"RuntimeState").await.map_err(remote_error)?;
        surface_host_budget(deadline)?;
        if state.service_instance_id!=self.initial_state.service_instance_id || self.bridge.instance()?!=state.service_instance_id {return Err("ClipboardHostInstanceChanged".into());}
        Ok(state)
    }
    async fn check_request(&self,expected:&RuntimeState,deadline:tokio::time::Instant)->Result<(),String> {
        if !dzc_host::same_surface_state(expected,&self.state_request(deadline).await?) {return Err("SurfaceSelectionChanged".into());} Ok(())
    }
    pub async fn state(&self)->Result<RuntimeState,String> {
        let deadline=tokio::time::Instant::now()+Duration::from_secs(5);
        surface_host_request(deadline,self.state_request(deadline)).await
    }
    pub async fn check(&self,expected:&RuntimeState)->Result<(),String> {
        let deadline=tokio::time::Instant::now()+Duration::from_secs(5);
        surface_host_request(deadline,self.check_request(expected,deadline)).await
    }
    pub async fn copy(&self,entry_id:i64,expected:&RuntimeState)->Result<(),String> {
        let deadline=tokio::time::Instant::now()+Duration::from_secs(5);
        surface_host_request(deadline,async {
            self.check_request(expected,deadline).await?;
            let mut client=self.connect(deadline).await?;
            surface_host_budget(deadline)?;
            let result:OperationResult=client.call(Method::DesktopSurfaceCopy,
                DesktopSurfaceCopyParams{entry_id,state:expected.clone()},"OperationResult").await.map_err(remote_error)?;
            surface_host_budget(deadline)?;
            if !result.performed {return Err("SurfaceCopyFailed".into());}
            self.check_request(expected,deadline).await
        }).await
    }
    pub async fn revoke(&self)->Result<(),String> {
        let deadline=tokio::time::Instant::now()+Duration::from_secs(5);
        surface_host_request(deadline,async {
            let mut client=self.connect(deadline).await?;
            surface_host_budget(deadline)?;
            let result:OperationResult=client.call(Method::ServiceRevoke,GrantRevokeParams{grant:self.grant.clone()},"OperationResult").await.map_err(remote_error)?;
            surface_host_budget(deadline)?;
            check_surface_control(&self.initial_state.service_instance_id,&self.bridge.instance()?,&client.hello)?;
            confirm_surface_revocation(result)
        }).await
    }
}
#[cfg(test)]
mod surface_access_tests {
    use super::*;
    fn hello(instance:&str,permissions:Vec<Permission>)->HelloResult {
        HelloResult{session_id:"synthetic-surface-parent".into(),protocol_version:VERSION,core_version:"synthetic".into(),permissions,
            state:RuntimeState{service_instance_id:instance.into(),history_revision:9,privacy_epoch:4,event_sequence:7},max_frame_bytes:MAX_FRAME_BYTES as u32}
    }
    #[test]
    fn fresh_surface_control_requires_the_original_host_and_private_desktop_permissions() {
        let original=hello("original-host",vec![Permission::DesktopHistory,Permission::ServiceManage]);
        assert!(check_surface_control("original-host","original-host",&original).is_ok());
        assert_eq!(check_surface_control("original-host","replacement-host",&original).unwrap_err(),"ClipboardHostInstanceChanged");
        let replacement=hello("replacement-host",original.permissions.clone());
        assert_eq!(check_surface_control("original-host","original-host",&replacement).unwrap_err(),"ClipboardHostInstanceChanged");
        for permissions in [vec![],vec![Permission::HistoryRead],vec![Permission::ServiceManage],vec![Permission::DesktopHistory]] {
            assert_eq!(check_surface_control("original-host","original-host",&hello("original-host",permissions)).unwrap_err(),"ClipboardHostPermissionDenied");
        }
        let mut changed_epoch=original;
        changed_epoch.state.privacy_epoch+=1;
        assert!(check_surface_control("original-host","original-host",&changed_epoch).is_ok());
    }
    #[test]
    fn a_negative_surface_revocation_receipt_never_confirms_disable() {
        assert!(confirm_surface_revocation(OperationResult{performed:true}).is_ok());
        assert_eq!(confirm_surface_revocation(OperationResult{performed:false}).unwrap_err(),"SurfaceGrantRevocationUnconfirmed");
    }
    #[test]
    fn an_expired_surface_host_deadline_never_polls_the_operation() {
        let called=std::cell::Cell::new(false);
        let deadline=tokio::time::Instant::now();
        let result=tokio::runtime::Builder::new_current_thread().enable_all().build().unwrap().block_on(surface_host_request(deadline,async {
            called.set(true);
            Ok(())
        }));
        assert_eq!(result.unwrap_err(),"SurfaceHostDeadline");
        assert!(!called.get());
    }
}
fn check_queue_state(instance:&str,epoch:u64,actual_instance:&str,actual_epoch:u64)->Result<(),String> {
    if actual_instance!=instance {return Err("ClipboardHostInstanceChanged".into());}
    if actual_epoch!=epoch {return Err("PrivacyEpochChanged".into());} Ok(())
}
fn frozen_capture_request(instance:&str,epoch:u64,actual_instance:&str,actual_epoch:u64)->Result<CaptureBeginParams,String> {
    check_queue_state(instance,epoch,actual_instance,actual_epoch)?;
    Ok(CaptureBeginParams{service_instance_id:instance.into(),expected_epoch:epoch,copy_to_clipboard:Some(false),expected_paste_target:None})
}
#[cfg(test)]
mod frozen_capture_tests {
    use super::*;
    #[test]
    fn frozen_remote_request_keeps_original_host_and_epoch_after_the_selection_wait() {
        let request=frozen_capture_request("original-host",7,"original-host",7).unwrap();
        assert_eq!(request.service_instance_id,"original-host");
        assert_eq!(request.expected_epoch,7);
        assert_eq!(request.copy_to_clipboard,Some(false));
        assert_eq!(frozen_capture_request("original-host",7,"replacement-host",7).err().unwrap(),"ClipboardHostInstanceChanged");
        for current in [8,9] {
            assert_eq!(frozen_capture_request("original-host",7,"original-host",current).err().unwrap(),"PrivacyEpochChanged");
        }
    }
}

pub struct GeneratedUpload {client:Client,id:String,windows_paste_bound:bool}
impl GeneratedUpload {
    pub async fn finish(self,body:GeneratedBody,source:String,protected:bool)->Result<bool,String> {
        self.finish_inner(body,source,protected,None).await
    }
    pub async fn finish_copy(self,body:GeneratedBody,paste:bool)->Result<(),String> {
        if !self.finish_inner(body,"DezirClip Generated".into(),false,Some(paste)).await? {return Err(if paste {"ManualPasteRequired".into()}else{failed()});}
        Ok(())
    }
    async fn finish_inner(mut self,body:GeneratedBody,source:String,protected:bool,paste:Option<bool>)->Result<bool,String> {
        if cfg!(target_os="windows") && paste==Some(true) && !self.windows_paste_bound {
            return Err("WindowsPasteTargetUnavailable".into());
        }
        let bytes=serde_json::to_vec(&body).map_err(|_|failed())?;
        write_desktop_body(&mut self.client, &self.id, &bytes).await?;
        let result:OperationResult=self.client.call(Method::DesktopCaptureFinish,CaptureFinishParams{capture_id:self.id,source_app:source.chars().take(256).collect(),inherited_protection:protected,paste},"OperationResult").await.map_err(remote_error)?;
        Ok(result.performed)
    }
}

#[derive(Serialize)]
pub struct HostedEntry {
    #[serde(flatten)] pub entry:ClipboardEntry,
    #[serde(skip_serializing_if="Option::is_none")] pub host_instance_id:Option<String>,
}
impl HostedEntry { pub fn local(entry:ClipboardEntry)->Self {Self{entry,host_instance_id:None}} }
impl std::ops::Deref for HostedEntry {type Target=ClipboardEntry;fn deref(&self)->&ClipboardEntry {&self.entry}}

fn app()->Option<&'static AppHandle> {crate::global_state::GLOBAL_APP_HANDLE.get()}

fn emit(name:&str,value:impl Serialize+Clone) {
    if matches!(name, "privacy-state-changed" | "clipboard-host-unavailable") {
        if let Some(app) = app() {
            crate::app::commands::screenshot_cmd::cancel_region_capture(app);
            crate::app::commands::screenshot_cmd::clear_capture_feedback(app);
        }
        else { crate::app::commands::screenshot_cmd::clear_region_capture(); }
        if let Some(app)=app() {crate::app::surface_supervisor::invalidate(app,"host_changed");}
    }
    if let Some(app)=app() {let _=app.emit(name,value);}
}
fn failed()->String {"ClipboardHostUnavailable".into()}
fn dispatch_embedded<T:DeserializeOwned>(host:&Host,method:Method,params:impl Serialize)->Result<T,String> {
    let params=serde_json::to_value(params).map_err(|_|failed())?;
    let grant=host.grants().issue_control(ClientRole::Desktop).map_err(|_|failed())?;
    let accepted=host.hello(HelloParams{protocol_version:dzc_host::wire::VERSION,client_version:env!("CARGO_PKG_VERSION").into(),client_role:ClientRole::Desktop,
        capabilities:vec!["desktop.extended_methods".into()],required_capabilities:vec![],grant:Some(grant.token().into())});
    let (session,_)=match accepted {Ok(value)=>value,Err(_)=>{host.grants().revoke(&grant);return Err(failed());}};
    let response=host.dispatch(&session,Request{request_id:"embedded-desktop".into(),method,params});
    host.grants().revoke(&grant);
    if let Some(error)=response.error {return Err(method_error(method, error.code));}
    serde_json::from_value(response.result.ok_or_else(failed)?).map_err(|_|failed())
}
fn method_error(method: Method, code: WireErrorCode) -> String {
    if method == Method::DesktopOcrRecognize {
        match code {
            WireErrorCode::UnsupportedCapability => return "OcrEngineUnavailable".into(),
            WireErrorCode::InvalidRequest => return "OcrImageRequired".into(),
            WireErrorCode::Unavailable => return "OcrRecognitionFailed".into(),
            _ => {}
        }
    }
    if method == Method::PrivacyHotkeySet {
        match code {
            WireErrorCode::InvalidRequest | WireErrorCode::UnsupportedCapability => return "PrivacyHotkeyUnavailable".into(),
            WireErrorCode::Busy => return "PrivacyHotkeyBusy".into(),
            _ => {}
        }
    }
    public_code(code)
}
async fn write_desktop_body(client: &mut Client, id: &str, bytes: &[u8]) -> Result<(), String> {
    use base64::Engine;
    if bytes.len() > 32*1024*1024 { return Err("GeneratedBodyTooLarge".into()); }
    for (index, chunk) in bytes.chunks(192*1024).enumerate() {
        let result: OperationResult = client.call(Method::DesktopCaptureWrite, CaptureWriteParams {
            capture_id: id.into(), offset: (index*192*1024) as u32, data_base64: base64::engine::general_purpose::STANDARD.encode(chunk),
        }, "OperationResult").await.map_err(remote_error)?;
        if !result.performed { return Err(failed()); }
    }
    Ok(())
}

pub(crate) fn public_code(code:WireErrorCode)->String {match code {
    WireErrorCode::PrivacyStateUnavailable=>"PrivacyStateUnavailable",WireErrorCode::PrivacyEpochChanged=>"PrivacyEpochChanged",
    WireErrorCode::PrivacySessionActive=>"PrivacySessionActive",WireErrorCode::SensitiveAccessDenied=>"SensitiveAccessDenied",
    WireErrorCode::ManualPersistenceConfirmationRequired=>"ManualPersistenceConfirmationRequired",WireErrorCode::PrivacyDurationInvalid=>"PrivacyDurationInvalid",
    WireErrorCode::HistoryRevisionChanged=>"HistoryRevisionChanged",
    WireErrorCode::BackupSourceChanged=>"BackupSourceChanged",
    WireErrorCode::NotFound=>"ClipboardRecordUnavailable",WireErrorCode::Busy=>"ClipboardHostBusy",WireErrorCode::PrivacyBlocked=>"SensitiveAccessDenied",
    WireErrorCode::PermissionDenied=>"ClipboardHostPermissionDenied",_=>"ClipboardHostUnavailable",
}.into()}
fn remote_error(error:impl ToString)->String {
    let message=error.to_string();
    serde_json::from_str::<WireErrorCode>(&message).map(public_code).unwrap_or_else(|_|match message.as_str() {
        "PrivacyStateUnavailable"|"PrivacyEpochChanged"|"PrivacySessionActive"|"SensitiveAccessDenied"|"ManualPersistenceConfirmationRequired"|"PrivacyDurationInvalid"|"HistoryRevisionChanged"|"BackupSourceChanged"=>message,
        _=>failed(),
    })
}
fn now()->i64 {chrono::Utc::now().timestamp_millis()}
fn confirmed_fallback<T>(host:&Host,create:impl FnOnce()->Result<T,String>)->Result<T,String> {
    host.shutdown().map_err(|_|"CaptureStopUnconfirmed".to_owned())?;
    create()
}
#[cfg(target_os="windows")]
struct WindowsDesktopPreparedPaste(dzc_platform::runtime::WindowsBoundPaste);
#[cfg(target_os="windows")]
impl dzc_host::PreparedPaste for WindowsDesktopPreparedPaste {
    fn target(&self)->Option<&dzc_platform::runtime::WindowsBoundPaste>{Some(&self.0)}
    fn send(&self)->Result<(),WireErrorCode> {self.0.send().map_err(|_|WireErrorCode::Unavailable)}
}
struct DesktopActions {writer:dzc_platform::runtime::EmbeddedClipboardWriter}
impl HostActions for DesktopActions {
    fn queue_changed(&self, count: usize) { emit("paste-queue-changed", count); }
    fn platform_capabilities(&self)->serde_json::Value {serde_json::to_value(dzc_platform::runtime::standalone_capabilities()).unwrap_or_default()}
    fn can_copy(&self)->bool {self.writer.capability().is_available()}
    fn copy(&self,payload:dzc_core::ports::ClipboardPayload)->Result<(),WireErrorCode> {self.writer.write_suppressing_recapture(payload).map_err(|_|WireErrorCode::Unavailable)}
    fn can_paste(&self)->bool {dzc_platform::runtime::NativePasteController.capability().is_available()}
    fn paste(&self)->Result<(),WireErrorCode> {dzc_platform::runtime::NativePasteController.paste().map_err(|_|WireErrorCode::Unavailable)}
    fn supports_windows_bound_paste(&self)->bool {cfg!(target_os="windows")}
    #[cfg(target_os="windows")]
    fn prepare_windows_paste(&self,target:&WindowsPasteTarget)->Result<Box<dyn dzc_host::PreparedPaste>,WireErrorCode> {
        Ok(Box::new(WindowsDesktopPreparedPaste(dzc_platform::runtime::WindowsBoundPaste::prepare(target).map_err(|_|WireErrorCode::Unavailable)?)))
    }
    fn can_activate(&self)->bool {app().is_some()}
    fn activate(&self,_id:Option<i64>)->Result<(),WireErrorCode> {crate::app::window_manager::focus_clipboard_window(app().ok_or(WireErrorCode::Unavailable)?.clone()).map_err(|_|WireErrorCode::Unavailable)}
    fn dismiss(&self)->Result<(),WireErrorCode> {crate::app::window_manager::hide_window_cmd(app().ok_or(WireErrorCode::Unavailable)?.clone()).map_err(|_|WireErrorCode::Unavailable)}
    fn revoke_private_exports(&self) -> Result<(), WireErrorCode> {
        dzc_platform::runtime::revoke_private_exports().map_err(|_| WireErrorCode::Busy)
    }
    fn stop_helpers(&self)->Result<(),WireErrorCode> {
        if let Some(app)=app() {crate::app::surface_supervisor::stop_blocking(app,"exit",false).map_err(|_|WireErrorCode::Busy)?;}
        self.writer.stop().map_err(|_|WireErrorCode::Busy)
    }
    fn privacy_changed(&self,snapshot:&dzc_core::api::RuntimeSnapshot) {emit("privacy-state-changed",snapshot.clone());}
}

impl DesktopHost {
    #[cfg(test)]
    pub(crate) fn synthetic_fixture(history:HistoryService,session:Arc<dzc_core::api::SessionHistoryStore>)->Self {
        Self::synthetic_fixture_in(history, session, PathBuf::new())
    }

    #[cfg(test)]
    pub(crate) fn synthetic_fixture_in(
        history: HistoryService,
        session: Arc<dzc_core::api::SessionHistoryStore>,
        directory: PathBuf,
    ) -> Self {
        struct Actions;
        impl HostActions for Actions {
            fn platform_capabilities(&self)->serde_json::Value {serde_json::json!({})}
            fn can_copy(&self)->bool {false}
            fn copy(&self,_:dzc_core::ports::ClipboardPayload)->Result<(),WireErrorCode>{Err(WireErrorCode::Unavailable)}
            fn can_paste(&self)->bool {false}
            fn paste(&self)->Result<(),WireErrorCode>{Err(WireErrorCode::Unavailable)}
            fn stop_helpers(&self)->Result<(),WireErrorCode>{Ok(())}
            fn revoke_private_exports(&self) -> Result<(), WireErrorCode> { Ok(()) }
        }
        let host=Host::with_session(HostOptions{mode:HostMode::Embedded,history:history.clone(),directory:directory.clone(),actions:Arc::new(Actions)},session.clone()).unwrap();
        Self(Arc::new(Inner{mode:Mutex::new(Mode::Embedded(host)),startup:tokio::sync::watch::channel(true).0,history,database:PathBuf::from(":memory:"),directory,session,closing:AtomicBool::new(false),writer:Mutex::new(None),server:Mutex::new(None),restore:Mutex::new(None),profile_move:Default::default()}))
    }
    pub(crate) async fn surface_access(&self)->Result<SurfaceAccess,String> {
        let original=self.instance()?;
        let endpoint=dzc_host::controller::endpoint(&self.0.database).map_err(remote_error)?;
        let mut client=Client::control(&endpoint,ClientRole::Desktop).await.map_err(remote_error)?;
        if client.hello.state.service_instance_id!=original || self.instance()?!=original {return Err("ClipboardHostInstanceChanged".into());}
        let capabilities:CapabilityReport=client.call(Method::Capabilities,serde_json::json!({}),"CapabilityReport").await.map_err(remote_error)?;
        if !capabilities.methods.iter().any(|method|method=="desktop.surface.copy") {return Err("SurfaceHostVersionMismatch".into());}
        let initial_state:RuntimeState=client.call(Method::Health,serde_json::json!({}),"RuntimeState").await.map_err(remote_error)?;
        if initial_state.service_instance_id!=original || self.instance()?!=original {return Err("ClipboardHostInstanceChanged".into());}
        let grant:GrantResult=client.call(Method::ServiceGrant,GrantIssueParams{role:ClientRole::Surface,
            permissions:vec!["history_read".into()],lifetime_ms:600_000},"GrantResult").await.map_err(remote_error)?;
        drop(client);
        let access=SurfaceAccess{bridge:self.clone(),endpoint:endpoint.address().to_string_lossy().into_owned(),host_endpoint:endpoint,grant:grant.grant,initial_state};
        if let Err(error)=access.check(&access.initial_state).await {let _=access.revoke().await;return Err(error);}
        Ok(access)
    }
    pub fn start(app:&AppHandle) {
        app.manage(crate::app::surface_supervisor::SurfaceSupervisor::default());
        let directory=app.state::<AppDataDir>().0.lock().unwrap_or_else(std::sync::PoisonError::into_inner).clone();
        let bridge=Self(Arc::new(Inner {mode:Mutex::new(Mode::Starting),startup:tokio::sync::watch::channel(false).0,history:app.state::<HistoryService>().inner().clone(),database:directory.join("clipboard.db"),directory,
            session:Arc::new(dzc_core::api::SessionHistoryStore::default()),closing:AtomicBool::new(false),writer:Mutex::new(None),server:Mutex::new(None),restore:Mutex::new(None),profile_move:Default::default()}));
        app.manage(bridge.clone());
        tauri::async_runtime::spawn(async move {
            if bridge.initialize().await.is_err() {
                bridge.set_mode(Mode::Unavailable);
                emit("clipboard-host-unavailable", ());
            }
            bridge.0.startup.send_replace(true);
        });
    }
    pub(crate) async fn wait_for_startup(&self) -> Result<(), String> {
        let mut startup = self.0.startup.subscribe();
        startup.wait_for(|finished| *finished).await.map_err(|_| failed())?;
        self.instance().map(|_| ())
    }
    fn set_mode(&self,mode:Mode) {
        if let Some(app)=app() {crate::app::surface_supervisor::invalidate(app,"host_changed");}
        crate::app::commands::screenshot_cmd::clear_region_capture();
        if let Ok(mut current)=self.0.mode.lock() {*current=mode;}
    }
    fn invalidate_views(&self) {
        if let Ok(snapshot)=self.0.history.runtime_snapshot(now()) {
            if let Ok(mut value)=serde_json::to_value(snapshot) {
                if let Some(value)=value.as_object_mut() {value.insert("host_instance_id".into(),self.instance().ok().map(serde_json::Value::String).unwrap_or(serde_json::Value::Null));}
                emit("privacy-state-changed",value);
            }
        }
        emit("clipboard-host-changed",self.instance().ok());
        emit("clipboard-changed",());
    }
    pub fn embedded(&self)->Result<Option<Arc<Host>>,String> {match &*self.0.mode.lock().map_err(|_|failed())? {
        Mode::Embedded(host) if !host.is_stopping()=>Ok(Some(host.clone())),Mode::Remote(_)=>Ok(None),_=>Err(failed())}}
    pub(crate) fn refresh_embedded_history(&self) {
        // Service connections already forward history events to the frontend.
        if matches!(self.embedded(), Ok(Some(_))) {
            emit("clipboard-changed", ());
        }
    }
    pub fn instance(&self)->Result<String,String> {match &*self.0.mode.lock().map_err(|_|failed())? {
        Mode::Embedded(host)=>Ok(host.instance_id().into()),Mode::Remote(instance)=>Ok(instance.clone()),_=>Err(failed())}}
    pub(crate) async fn move_remote_profile(&self, destination: &std::path::Path, instance: &str, epoch: u64)
        -> std::io::Result<Option<dzc_host::controller::MoveRecovery>> {
        let _move = self.0.profile_move.lock().await;
        if self.0.closing.load(Ordering::Acquire) || self.embedded().map_err(std::io::Error::other)?.is_some() {
            return Err(std::io::Error::other("The desktop Service changed; reopen Settings"));
        }
        let receipt = dzc_host::controller::move_active_profile(&self.0.database, destination, instance, epoch).await?;
        // The disconnected listener must avoid opening a new Host on the previous profile.
        self.0.closing.store(true, Ordering::Release);
        Ok(receipt)
    }
    pub(crate) fn queue_state(&self)->Result<(String,u64),String> {
        let instance=self.instance()?;
        let epoch=self.0.history.runtime_snapshot(now()).map_err(remote_error)?.privacy_epoch;
        Ok((instance,epoch))
    }
    pub(crate) fn check_queue_state(&self,instance:&str,epoch:u64)->Result<(),String> {
        let (actual_instance,actual_epoch)=self.queue_state()?;
        check_queue_state(instance,epoch,&actual_instance,actual_epoch)
    }
    pub fn writer(&self)->Result<dzc_platform::runtime::EmbeddedClipboardWriter,String> {
        if self.embedded()?.is_none() {return Err("ClipboardWriteRequiresHost".into());}
        self.0.writer.lock().map_err(|_|failed())?.clone().ok_or_else(failed)
    }
    pub fn check_instance(&self,id:i64,expected:Option<&str>)->Result<(),String> {
        if id<0 && expected!=Some(self.instance()?.as_str()) {return Err("ClipboardHostInstanceChanged".into());} Ok(())
    }
    fn entry_instance(&self, id: i64, expected: Option<&str>) -> Result<String, String> {
        let instance = self.instance()?;
        if expected.is_some_and(|expected| expected != instance) || (id < 0 && expected.is_none()) {
            return Err("ClipboardHostInstanceChanged".into());
        }
        Ok(instance)
    }
    pub fn snapshot_after(&self,privacy:PrivacyState)->Result<dzc_core::api::RuntimeSnapshot,String> {
        let snapshot=self.0.history.runtime_snapshot(now()).map_err(remote_error)?;
        if snapshot.privacy_epoch!=privacy.privacy_epoch {return Err("PrivacyEpochChanged".into());}
        Ok(snapshot)
    }
    async fn service_client(&self)->Result<Client,String> {
        let endpoint=dzc_host::controller::endpoint(&self.0.database).map_err(|_|failed())?;
        let mut client=Client::control(&endpoint,ClientRole::Desktop).await.map_err(|_|failed())?;
        let status:ServiceStatus=client.call(Method::ServiceStatus,serde_json::json!({}),"ServiceStatus").await.map_err(|_|failed())?;
        if status.mode!=HostMode::Service {return Err(failed());} Ok(client)
    }

    #[cfg(target_os = "linux")]
    pub(crate) async fn foreground_clipboard_offer(
        &self, method: Method, params: impl Serialize, instance: &str, epoch: u64,
    ) -> Result<ClipboardOffer, String> {
        let mut client = self.desktop_client().await?;
        if client.hello.state.service_instance_id != instance { return Err("ClipboardHostInstanceChanged".into()); }
        let descriptor: BodySnapshot = client.call(method, params, "BodySnapshot").await.map_err(remote_error)?;
        check_queue_state(instance, epoch, &descriptor.state.service_instance_id, descriptor.state.privacy_epoch)?;
        let offer = client.read_snapshot(descriptor, "ClipboardOffer").await.map_err(remote_error)?;
        self.check_queue_state(instance, epoch)?;
        Ok(offer)
    }

    #[cfg(target_os = "linux")]
    pub(crate) async fn import_foreground_clipboard(&self, window: tauri::WebviewWindow, epoch: u64) -> Result<bool, String> {
        let instance = self.instance()?;
        let mut client = self.desktop_client().await?;
        let begin: CaptureBeginResult = client.call(Method::DesktopClipboardImportBegin, LibraryStateParams {
            service_instance_id: instance.clone(), expected_epoch: epoch,
        }, "CaptureBeginResult").await.map_err(remote_error)?;
        check_queue_state(&instance, epoch, &begin.state.service_instance_id, begin.state.privacy_epoch)?;
        let id = begin.capture_id.ok_or("PrivacySessionActive")?;
        let (send, receive) = tokio::sync::oneshot::channel();
        let active = window.clone();
        window.run_on_main_thread(move || {
            if let Ok(widget) = active.gtk_window() {
                gtk::glib::MainContext::default().spawn_local(async move {
                    let read = crate::infrastructure::linux_api::clipboard_import::read(widget.into());
                    let _ = send.send(read.await);
                });
            }
        }).map_err(|_| "ClipboardForegroundUnavailable")?;
        let representations = match tokio::time::timeout(std::time::Duration::from_secs(3), receive).await {
            Ok(Ok(result)) => result,
            _ => Err("ClipboardForegroundUnavailable"),
        };
        let finish = ManualEntryFinish { capture_id: id };
        let representations = match representations {
            Ok(formats) if !formats.is_empty() => formats,
            other => {
                let _: Result<OperationResult, _> = client.call(Method::DesktopClipboardImportFinish, finish, "OperationResult").await;
                return other.map(|_| false).map_err(str::to_owned);
            }
        };
        self.check_queue_state(&instance, epoch)?;
        let data = serde_json::to_vec(&representations).map_err(remote_error)?;
        write_desktop_body(&mut client, &finish.capture_id, &data).await?;
        let result: OperationResult = client.call(Method::DesktopClipboardImportFinish, finish, "OperationResult").await.map_err(remote_error)?;
        if result.performed { self.refresh_embedded_history(); }
        Ok(result.performed)
    }
    pub async fn copy_with_windows_target(&self,mut params:DesktopCopyParams,target:Option<WindowsPasteTarget>)->Result<OperationResult,String> {
        if params.expected_paste_target.is_some() || (!params.paste && target.is_some()) {
            return Err("WindowsPasteTargetUnavailable".into());
        }
        if cfg!(target_os="windows") && params.paste && target.is_none() {
            return Err("WindowsPasteTargetUnavailable".into());
        }
        if !cfg!(target_os="windows") && target.is_some() {return Err("WindowsPasteTargetUnavailable".into());}
        let mut client=self.service_client().await?;
        if client.hello.state.service_instance_id!=self.instance()? || params.service_instance_id!=self.instance()? {
            return Err("ClipboardHostInstanceChanged".into());
        }
        if target.is_some() {
            let build=dzc_core::protocol::build_info::BuildInfo::current_with_host(dzc_core::protocol::build_info::Component::Desktop,dzc_core::api::DATABASE_SCHEMA_VERSION);
            client.require_windows_bound_paste(&build).await.map_err(|_|"ClipboardHostCapabilityUnavailable".to_owned())?;
        }
        params.expected_paste_target=target;
        client.call(Method::DesktopClipboardCopy,params,"OperationResult").await.map_err(remote_error)
    }
    pub(crate) async fn history_qr(&self, request: DesktopEntryParams) -> Result<dzc_host::wire::DesktopQrPreview, String> {
        let instance = request.service_instance_id.clone();
        let epoch = request.expected_epoch;
        self.check_queue_state(&instance, epoch)?;
        let preview = if let Some(host) = self.embedded()? {
            tokio::task::spawn_blocking(move || host.embedded_history_qr(&request))
                .await.map_err(|_| failed())?.map_err(public_code)?
        } else {
            let mut client = self.desktop_client().await?;
            if client.hello.state.service_instance_id != instance {
                return Err("ClipboardHostInstanceChanged".into());
            }
            let body: BodySnapshot = client.call(Method::DesktopHistoryQr, request, "BodySnapshot").await.map_err(remote_error)?;
            check_queue_state(&instance, epoch, &body.state.service_instance_id, body.state.privacy_epoch)?;
            client.read_snapshot(body, "DesktopQrPreview").await.map_err(remote_error)?
        };
        self.check_queue_state(&instance, epoch)?;
        Ok(preview)
    }

    pub async fn manual_ocr(
        &self, method: Method, id: i64, original: Option<&str>, epoch: Option<u64>,
        reveal: bool, max_text_bytes: Option<u32>,
    ) -> Result<ManualOcrText, String> {
        if id <= 0 { return Err("SessionOcrUnavailable".into()); }
        if reveal && epoch.is_none() { return Err("PrivacyEpochRequired".into()); }
        let state: RuntimeState = self.call(Method::Health, serde_json::json!({}), "RuntimeState").await?;
        if original.is_some_and(|instance| instance != state.service_instance_id) {
            return Err("ClipboardHostInstanceChanged".into());
        }
        let params = ManualOcrParams {
            id, service_instance_id: state.service_instance_id.clone(),
            expected_epoch: epoch.unwrap_or(state.privacy_epoch), reveal, max_text_bytes,
        };
        let result = if let Some(host) = self.embedded()? {
            tokio::task::spawn_blocking(move || host.manual_ocr(method, params).map(|(_, output)| output))
                .await.map_err(|_| failed())?.map_err(|code| method_error(method, code))?
        } else {
            let mut client = self.service_client().await?;
            if client.hello.state.service_instance_id != state.service_instance_id { return Err("ClipboardHostInstanceChanged".into()); }
            let body: BodySnapshot = client.call(method, params, "BodySnapshot").await.map_err(|error| {
                serde_json::from_str::<WireErrorCode>(&error.to_string()).map(|code| method_error(method, code)).unwrap_or_else(|_| remote_error(error))
            })?;
            client.read_snapshot(body, "ManualOcrText").await.map_err(remote_error)?
        };
        if self.instance()? != state.service_instance_id { return Err("ClipboardHostInstanceChanged".into()); }
        Ok(result)
    }

    async fn desktop_client(&self) -> Result<Client, String> {
        let instance = self.instance()?;
        let endpoint = dzc_host::controller::endpoint(&self.0.database).map_err(remote_error)?;
        let client = Client::control(&endpoint, ClientRole::Desktop).await.map_err(remote_error)?;
        if client.hello.state.service_instance_id != instance {
            return Err("ClipboardHostInstanceChanged".into());
        }
        Ok(client)
    }

    #[cfg(target_os = "linux")]
    pub(crate) async fn step_wayland_queue(&self) -> Result<QueueStepResult, String> {
        let mut client = self.desktop_client().await?;
        let access = LibraryStateParams {
            service_instance_id: client.hello.state.service_instance_id.clone(),
            expected_epoch: client.hello.state.privacy_epoch,
        };
        let queue: QueueStatus = client.call(Method::DesktopQueueStatus, &access, "QueueStatus").await.map_err(remote_error)?;
        if !queue.preferences.sequential || queue.count == 0 {
            return Ok(QueueStepResult { status: "empty".into(), id: None, remaining: 0 });
        }
        let destination: QueueTarget = client.call(Method::DesktopPasteTarget, &access, "QueueTarget").await.map_err(remote_error)?;
        self.check_queue_state(&access.service_instance_id, access.expected_epoch)?;
        client.call(Method::DesktopQueueNext, QueueNextParams {
            service_instance_id: access.service_instance_id,
            expected_epoch: access.expected_epoch,
            expected_revision: queue.revision,
            target: destination,
        }, "QueueStepResult").await.map_err(remote_error)
    }

    pub(crate) async fn library_snapshot<T: DeserializeOwned>(&self, method: Method, schema: &str) -> Result<T, String> {
        let mut client = self.desktop_client().await?;
        let state = client.hello.state.clone();
        let body: BodySnapshot = client.call(method, LibraryStateParams {
            service_instance_id: state.service_instance_id.clone(), expected_epoch: state.privacy_epoch,
        }, "BodySnapshot").await.map_err(remote_error)?;
        let result = client.read_snapshot(body, schema).await.map_err(remote_error)?;
        if self.instance()? != state.service_instance_id { return Err("ClipboardHostInstanceChanged".into()); }
        Ok(result)
    }

    pub(crate) async fn source_icon(&self, id: i64, instance: &str, epoch: u64) -> Result<Option<String>, String> {
        self.check_queue_state(instance, epoch)?;
        let request = DesktopEntryParams {
            id,
            service_instance_id: instance.into(),
            expected_epoch: epoch,
            reveal: false,
            thumbnail_dimension: None,
            include_video_frame: None,
            omit_ocr_text: None,
        };
        let icon: SourceAppIcon = if let Some(host) = self.embedded()? {
            tauri::async_runtime::spawn_blocking(move || host.embedded_source_icon(&request))
                .await.map_err(remote_error)?.map_err(public_code)?
        } else {
            let mut client = self.service_client().await?;
            check_queue_state(instance, epoch, &client.hello.state.service_instance_id, client.hello.state.privacy_epoch)?;
            let body: BodySnapshot = client.call(Method::DesktopHistorySourceIcon, request, "BodySnapshot")
                .await.map_err(remote_error)?;
            check_queue_state(instance, epoch, &body.state.service_instance_id, body.state.privacy_epoch)?;
            client.read_snapshot(body, "SourceAppIcon").await.map_err(remote_error)?
        };
        self.check_queue_state(instance, epoch)?;
        Ok(icon.src)
    }

    pub(crate) async fn background(&self, expected_path: String) -> Result<Option<String>, String> {
        let state: RuntimeState = self.call(Method::Health, serde_json::json!({}), "RuntimeState").await?;
        let request = BackgroundParams {
            service_instance_id: state.service_instance_id.clone(),
            expected_epoch: state.privacy_epoch,
            expected_path,
        };
        let resource: BackgroundResource = if let Some(host) = self.embedded()? {
            tokio::task::spawn_blocking(move || host.embedded_background(request))
                .await.map_err(|_| failed())?.map_err(public_code)?
        } else {
            let mut client = self.desktop_client().await?;
            if client.hello.state.service_instance_id != state.service_instance_id {
                return Err("ClipboardHostInstanceChanged".into());
            }
            let body: BodySnapshot = client.call(Method::DesktopAppearanceBackground, request, "BodySnapshot")
                .await.map_err(remote_error)?;
            client.read_snapshot(body, "BackgroundResource").await.map_err(remote_error)?
        };
        if self.instance()? != state.service_instance_id { return Err("ClipboardHostInstanceChanged".into()); }
        Ok(resource.src)
    }

    pub(crate) async fn screen_client(&self, require_crop: bool) -> Result<Option<(Client, ScreenDelivery)>, String> {
        self.wait_for_startup().await?;
        let mut client = self.desktop_client().await?;
        let report: CapabilityReport = client.call(Method::Capabilities, serde_json::json!({}), "CapabilityReport").await.map_err(remote_error)?;
        let has = |method: &str| report.methods.iter().any(|name| name == method);
        if !has("desktop.screen.begin") || (require_crop && !has("desktop.screen.crop")) {
            return Ok(None);
        }
        let delivery = if has("desktop.screen.finish") {
            ScreenDelivery::Copy { preview: report.platform["screenshot_preview"].as_bool().unwrap_or(false) }
        } else if has("desktop.screen.save") {
            ScreenDelivery::SaveToHistory
        } else {
            return Ok(None);
        };
        Ok(Some((client, delivery)))
    }

    pub async fn blocking_call<T: DeserializeOwned + Send + 'static>(&self, method: Method, params: impl Serialize, schema: &str) -> Result<T, String> {
        if let Some(host) = self.embedded()? {
            let params = serde_json::to_value(params).map_err(|_| failed())?;
            return tokio::task::spawn_blocking(move || dispatch_embedded(&host, method, params))
                .await.map_err(|_| failed())?;
        }
        self.call(method, params, schema).await
    }

    pub async fn call<T:DeserializeOwned>(&self,method:Method,params:impl Serialize,schema:&str)->Result<T,String> {
        if let Some(host)=self.embedded()? {
            return dispatch_embedded(&host,method,params);
        }
        let mut client=self.service_client().await?;
        if client.hello.state.service_instance_id!=self.instance()? {return Err("ClipboardHostInstanceChanged".into());}
        #[cfg(target_os="windows")]
        if method == Method::DesktopHistoryShare {
            let pid = client.peer.pid().ok_or("ClipboardHostUnavailable")?;
            dzc_platform::apps::grant_windows_share_activation(pid).map_err(|_| "ShareWindowUnavailable")?;
        }
        client.call(method,params,schema).await.map_err(|error| {
            match serde_json::from_str::<WireErrorCode>(&error.to_string()) {
                Ok(code) => method_error(method, code),
                Err(_) => remote_error(error),
            }
        })
    }
    pub async fn page(&self, limit: i32, offset: i32, kind: Option<String>, query: Option<String>) -> AppResult<Vec<HostedEntry>> {
        use dzc_core::api::{DesktopHistoryError, DesktopHistoryQuery};
        let Some(host) = self.embedded().map_err(AppError::Validation)? else {
            return self.remote_page(limit, offset, kind, query).await.map_err(AppError::Validation);
        };
        let read = match &query {
            Some(term) => DesktopHistoryQuery::Search { term },
            None => DesktopHistoryQuery::Page { offset, kind: kind.as_deref() },
        };
        let mut rows = host.embedded_history_page(read, limit).map_err(|error| match error {
            DesktopHistoryError::Storage(error) => AppError::from(error),
            DesktopHistoryError::Privacy(error) => AppError::Validation(error.to_string()),
            DesktopHistoryError::SessionUnavailable => AppError::Internal("SessionHistoryUnavailable".into()),
        })?;
        crate::services::clipboard::cap_history_rows(&mut rows);
        if self.embedded().map_err(AppError::Validation)?.is_none_or(|current| !Arc::ptr_eq(&host, &current)) {
            return Err(AppError::Validation("ClipboardHostInstanceChanged".into()));
        }
        let instance = host.instance_id();
        Ok(rows.into_iter().map(|entry| HostedEntry { entry, host_instance_id: Some(instance.into()) }).collect())
    }

    async fn remote_page(&self,limit:i32,offset:i32,kind:Option<String>,query:Option<String>)->Result<Vec<HostedEntry>,String> {
        let mut client=self.service_client().await?;
        let instance=client.hello.state.service_instance_id.clone();
        if instance!=self.instance()? {return Err("ClipboardHostInstanceChanged".into());}
        let body:BodySnapshot=client.call(Method::DesktopHistoryPage,DesktopPageParams {limit:limit.clamp(1,150) as u16,offset:offset.max(0) as u32,kind,query},"BodySnapshot").await.map_err(remote_error)?;
        let result:DesktopEntries=client.read_snapshot(body,"DesktopEntries").await.map_err(remote_error)?;
        result.entries.into_iter().map(|entry|hosted(entry,&instance)).collect()
    }
    pub async fn tag_page(&self,tag:String,query:String,sort_by:String,limit:usize,offset:usize,epoch:u64)->Result<(dzc_core::api::TagItemsPage,String),String> {
        let instance=self.instance()?;
        self.check_queue_state(&instance,epoch)?;
        let request=DesktopTagPageParams{tag,query,sort_by,kind:None,limit:u16::try_from(limit).map_err(|_|failed())?,
            offset:u32::try_from(offset).map_err(|_|failed())?,service_instance_id:instance.clone(),expected_epoch:epoch};
        let page=if let Some(host)=self.embedded()? {
            tauri::async_runtime::spawn_blocking(move||host.tag_page_owned(request).map_err(public_code)).await.map_err(|_|failed())??
        }else {
            let mut client=self.service_client().await?;
            if client.hello.state.service_instance_id!=instance {return Err("ClipboardHostInstanceChanged".into());}
            let descriptor:BodySnapshot=client.call(Method::DesktopTagsPage,request,"BodySnapshot").await.map_err(remote_error)?;
            if descriptor.state.service_instance_id!=instance || descriptor.state.privacy_epoch!=epoch {return Err("PrivacyEpochChanged".into());}
            client.read_snapshot::<DesktopTagItemsPage>(descriptor,"DesktopTagItemsPage").await.map_err(remote_error)?
        };
        self.check_queue_state(&instance,epoch)?;
        let items=page.items.into_iter().map(|entry|hosted(entry,&instance).map(|entry|entry.entry)).collect::<Result<Vec<_>,_>>()?;
        Ok((dzc_core::api::TagItemsPage{items,total:usize::try_from(page.total).map_err(|_|failed())?,
            has_more:page.has_more,next_offset:page.next_offset.map(|offset|offset as usize)},instance))
    }
    pub async fn entry(
        &self, id: i64, expected_epoch: u64, reveal: bool, thumbnail: Option<u32>,
        expected: Option<&str>, include_video_frame: Option<bool>,
    ) -> Result<HostedEntry, String> {
        let instance = self.entry_instance(id, expected)?;
        let request = DesktopEntryParams {
            id, expected_epoch, reveal, thumbnail_dimension: thumbnail, include_video_frame,
            omit_ocr_text: None, service_instance_id: instance.clone(),
        };
        let result = if let Some(host) = self.embedded()? {
            let entry = host.embedded_preview_entry(&request).map_err(public_code)?;
            HostedEntry { entry, host_instance_id: Some(instance.clone()) }
        } else {
            let mut client = self.service_client().await?;
            if client.hello.state.service_instance_id != instance {
                return Err("ClipboardHostInstanceChanged".into());
            }
            let body: BodySnapshot = client.call(Method::DesktopHistoryGet, request, "BodySnapshot").await.map_err(remote_error)?;
            let result: DesktopEntry = client.read_snapshot(body, "DesktopEntry").await.map_err(remote_error)?;
            hosted(result, &instance)?
        };
        if self.instance()? != instance {
            return Err("ClipboardHostInstanceChanged".into());
        }
        Ok(result)
    }
    pub async fn captured_summary(&self, id: i64, expected: Option<&str>) -> AppResult<HostedEntry> {
        use dzc_core::api::DesktopHistoryError;
        let instance = self.entry_instance(id, expected).map_err(AppError::Validation)?;
        let Some(host) = self.embedded().map_err(AppError::Validation)? else {
            return self.read_remote_summary(id, &instance).await.map_err(AppError::Validation);
        };
        let mut entry = host.embedded_capture_entry(id).map_err(|error| match error {
            DesktopHistoryError::Privacy(error) => AppError::Validation(error.to_string()),
            DesktopHistoryError::Storage(_) | DesktopHistoryError::SessionUnavailable => AppError::Internal("CapturedEntryReadFailed".into()),
        })?.ok_or_else(|| AppError::Validation("CapturedEntryUnavailable".into()))?;
        crate::services::clipboard::cap_history_rows(std::slice::from_mut(&mut entry));
        let entry = crate::services::clipboard::summarize_captured_entry(entry);
        if self.instance().map_err(AppError::Validation)? != instance {
            return Err(AppError::Validation("ClipboardHostInstanceChanged".into()));
        }
        Ok(HostedEntry { entry, host_instance_id: Some(instance) })
    }

    /// The embedded paste operation selects format when it opens the record.
    pub async fn quick_paste_format(&self, id: i64, expected: Option<&str>) -> Result<Option<bool>, String> {
        let instance = self.entry_instance(id, expected)?;
        if self.embedded()?.is_some() {
            return Ok(None);
        }
        let row = self.read_remote_summary(id, &instance).await?;
        Ok(Some(row.entry.content_type == "rich_text"))
    }

    async fn read_remote_summary(&self, id: i64, instance: &str) -> Result<HostedEntry, String> {
        let mut client = self.service_client().await?;
        let state = &client.hello.state;
        if state.service_instance_id != instance {
            return Err("ClipboardHostInstanceChanged".into());
        }
        let request = DesktopEntryParams {
            id, service_instance_id: instance.into(), expected_epoch: state.privacy_epoch,
            reveal: false, thumbnail_dimension: None, include_video_frame: None, omit_ocr_text: None,
        };
        let body: BodySnapshot = client.call(Method::DesktopHistorySummary, request, "BodySnapshot").await.map_err(remote_error)?;
        let result: DesktopEntry = client.read_snapshot(body, "DesktopEntry").await.map_err(remote_error)?;
        if self.instance()? != instance {
            return Err("ClipboardHostInstanceChanged".into());
        }
        hosted(result, instance)
    }
    pub async fn begin_generated(&self)->Result<Option<GeneratedUpload>,String> {
        self.begin_upload(false,None,None).await
    }
    pub(crate) async fn begin_generated_for_snapshot(&self,instance:&str,epoch:u64)->Result<Option<GeneratedUpload>,String> {
        if self.instance()?!=instance {return Err("ClipboardHostInstanceChanged".into());}
        let mut client=self.service_client().await?;
        let request=frozen_capture_request(instance,epoch,&client.hello.state.service_instance_id,client.hello.state.privacy_epoch)?;
        if self.instance()?!=instance {return Err("ClipboardHostInstanceChanged".into());}
        let result:CaptureBeginResult=client.call(Method::DesktopCaptureBegin,request,"CaptureBeginResult").await.map_err(remote_error)?;
        check_queue_state(instance,epoch,&result.state.service_instance_id,result.state.privacy_epoch)?;
        Ok(result.capture_id.map(|id|GeneratedUpload{client,id,windows_paste_bound:false}))
    }
    pub async fn begin_generated_copy(&self,epoch:Option<u64>,target:Option<WindowsPasteTarget>)->Result<GeneratedUpload,String> {
        self.begin_upload(true,epoch,target).await?.ok_or_else(failed)
    }
    async fn begin_upload(&self,copy_to_clipboard:bool,epoch:Option<u64>,target:Option<WindowsPasteTarget>)->Result<Option<GeneratedUpload>,String> {
        let mut client=self.service_client().await?;
        if client.hello.state.service_instance_id!=self.instance()? {return Err("ClipboardHostInstanceChanged".into());}
        if copy_to_clipboard {client.require_generated_copy().await.map_err(|_|"ClipboardHostCapabilityUnavailable".to_owned())?;}
        let windows_paste_bound=target.is_some();
        if windows_paste_bound {
            if !cfg!(target_os="windows") || !copy_to_clipboard {return Err("WindowsPasteTargetUnavailable".into());}
            let build=dzc_core::protocol::build_info::BuildInfo::current_with_host(dzc_core::protocol::build_info::Component::Desktop,dzc_core::api::DATABASE_SCHEMA_VERSION);
            client.require_windows_bound_paste(&build).await.map_err(|_|"ClipboardHostCapabilityUnavailable".to_owned())?;
        }
        let state=client.hello.state.clone();
        let result:CaptureBeginResult=client.call(Method::DesktopCaptureBegin,CaptureBeginParams{service_instance_id:state.service_instance_id,expected_epoch:epoch.unwrap_or(state.privacy_epoch),copy_to_clipboard:Some(copy_to_clipboard),expected_paste_target:target},"CaptureBeginResult").await.map_err(remote_error)?;
        Ok(result.capture_id.map(|id|GeneratedUpload{client,id,windows_paste_bound}))
    }
    pub async fn mutation(&self,request:DesktopMutationParams,expected:Option<&str>)->Result<i64,String> {
        if self.entry_instance(request.id, expected)? != request.service_instance_id {
            return Err("ClipboardHostInstanceChanged".into());
        }
        if let Some(host)=self.embedded()? {return host.mutate_owned(request).map(|result|result.id).map_err(public_code);}
        let result:DesktopMutationResult=self.call(Method::DesktopHistoryMutate,request,"DesktopMutationResult").await?;
        Ok(result.id)
    }

    pub async fn add_manual(
        &self, content: String, content_type: String, tags: Vec<String>, expected_instance: Option<&str>, epoch: Option<u64>, confirmed: bool,
    ) -> Result<i64, String> {
        if confirmed && epoch.is_none() { return Err("PrivacyEpochRequired".into()); }
        let request = ManualEntryParams {
            service_instance_id: self.entry_instance(0, expected_instance)?, expected_epoch: match epoch {
                Some(epoch) => epoch, None => self.0.history.runtime_snapshot(now()).map_err(remote_error)?.privacy_epoch,
            }, content_type, tags, confirm_persistence: confirmed,
        };
        if let Some(host) = self.embedded()? { return host.add_manual_owned(request, content).map_err(public_code); }
        let mut client = self.desktop_client().await?;
        let begin: CaptureBeginResult = client.call(Method::DesktopHistoryManualBegin, request, "CaptureBeginResult").await.map_err(remote_error)?;
        let id = begin.capture_id.ok_or_else(failed)?;
        write_desktop_body(&mut client, &id, content.as_bytes()).await?;
        let saved: DesktopMutationResult = client.call(Method::DesktopHistoryManualFinish, ManualEntryFinish { capture_id: id }, "DesktopMutationResult").await.map_err(remote_error)?;
        if !saved.performed || saved.id <= 0 { return Err(failed()); }
        Ok(saved.id)
    }
    pub fn mutation_request(&self,id:i64,action:&str,epoch:Option<u64>)->Result<DesktopMutationParams,String> {
        Ok(DesktopMutationParams{id,action:action.into(),service_instance_id:self.instance()?,expected_epoch:epoch.unwrap_or(self.0.history.runtime_snapshot(now()).map_err(remote_error)?.privacy_epoch),
            reveal:false,pinned:None,tags:None,content:None,confirm_persistence:None,expected_entry_sha256:None})
    }
    pub async fn feedback(&self,id:i64,action:dzc_core::api::PrivacyFeedbackAction,epoch:u64,expected:Option<&str>,feedback_token:Option<&str>)->Result<dzc_core::api::RuntimeSnapshot,String> {
        let instance = self.entry_instance(id,expected)?;
        if let Some(host)=self.embedded()? {
            if host.instance_id()!=instance {return Err("ClipboardHostInstanceChanged".into());}
            return host.policy_feedback_owned(id,action,epoch,feedback_token).map_err(public_code);
        }
        let action=serde_json::to_value(action).map_err(|_|failed())?.as_str().ok_or_else(failed)?.to_owned();
        let result:DesktopRuntimeValue=self.call(Method::DesktopPrivacyFeedback,DesktopPolicyParams{service_instance_id:instance,expected_epoch:epoch,id:Some(id),action:Some(action),rule_id:None,feedback_token:feedback_token.map(str::to_owned)},"DesktopRuntimeValue").await?;
        self.snapshot_after(result.privacy)
    }
    pub async fn remove_rule(&self,id:String,epoch:u64,instance:&str)->Result<dzc_core::api::RuntimeSnapshot,String> {
        if let Some(host)=self.embedded()? {
            if host.instance_id()!=instance {return Err("ClipboardHostInstanceChanged".into());}
            return host.policy_remove_owned(&id,epoch).map_err(public_code);
        }
        let result:DesktopRuntimeValue=self.call(Method::DesktopPrivacyRemoveRule,DesktopPolicyParams{service_instance_id:instance.into(),expected_epoch:epoch,id:None,action:None,rule_id:Some(id),feedback_token:None},"DesktopRuntimeValue").await?;
        self.snapshot_after(result.privacy)
    }
    pub async fn policy_decision(&self,id:i64,epoch:u64,expected:Option<&str>)->Result<dzc_core::api::PrivacyDecisionReport,String> {
        let instance = self.entry_instance(id,expected)?;
        if let Some(host)=self.embedded()? {
            if host.instance_id()!=instance {return Err("ClipboardHostInstanceChanged".into());}
            return host.policy_decision_owned(id,epoch).map_err(public_code);
        }
        let result:DesktopPolicyDecision=self.call(Method::DesktopPrivacyDecision,DesktopPolicyParams{service_instance_id:instance,expected_epoch:epoch,id:Some(id),action:None,rule_id:None,feedback_token:None},"DesktopPolicyDecision").await?;
        serde_json::from_value(serde_json::to_value(result).map_err(|_|failed())?).map_err(|_|failed())
    }
    pub async fn policy_rules(&self,epoch:u64,instance:&str)->Result<Vec<dzc_core::api::PrivacyRuleSummary>,String> {
        if let Some(host)=self.embedded()? {
            if host.instance_id()!=instance {return Err("ClipboardHostInstanceChanged".into());}
            return host.policy_rules_owned(epoch).map_err(public_code);
        }
        let mut client=self.service_client().await?;
        if client.hello.state.service_instance_id!=instance || self.instance()?!=instance {return Err("ClipboardHostInstanceChanged".into());}
        let descriptor:BodySnapshot=client.call(Method::DesktopPrivacyRules,DesktopPolicyParams{service_instance_id:instance.into(),expected_epoch:epoch,id:None,action:None,rule_id:None,feedback_token:None},"BodySnapshot").await.map_err(remote_error)?;
        let result:DesktopPolicyRules=client.read_snapshot(descriptor,"DesktopPolicyRules").await.map_err(remote_error)?;
        serde_json::from_value(serde_json::to_value(result.rules).map_err(|_|failed())?).map_err(|_|failed())
    }
    async fn initialize(&self)->Result<(),String> {
        if let Ok(client)=self.service_client().await {self.begin_remote(client);return Ok(());}
        self.begin_embedded()
    }
    fn begin_embedded(&self)->Result<(),String> {
        if self.0.closing.load(Ordering::Acquire) {return Err(failed());}
        let endpoint=dzc_host::controller::endpoint(&self.0.database).map_err(|_|failed())?;
        let listener=endpoint.bind().map_err(|_|failed())?;
        let (mut host,mut writer)=self.fresh_embedded()?;
        let unavailable=match CaptureManager::start_with_hooks(&host,Arc::new(crate::services::clipboard::DesktopHooks)) {
            Ok((_,Ok(())))=>None,
            Ok((_,Err(_)))=>Some("native_listener_unavailable"),
            Err(WireErrorCode::Busy)=>Some("capture_ownership_unavailable"),
            Err(_)=>Some("native_listener_unavailable"),
        };
        if let Some(reason)=unavailable {
            (host,writer)=confirmed_fallback(&host,||self.fresh_embedded())?;
            host.set_capture_diagnostic(reason).map_err(public_code)?;
            emit("clipboard-capture-unavailable",reason);
        }else if host.initialize_privacy_shortcut().is_err() {
            let _=host.publish(EventKind::ServiceStateChanged,EventData{entry_id:None,status:Some("PrivacyShortcutUnavailable".into())});
            emit("privacy-shortcut-unavailable",());
        }
        let credentials=match ControlFile::publish(&host,&endpoint) {Ok(credentials)=>credentials,Err(_)=>{host.shutdown().map_err(|_|"CaptureStopUnconfirmed".to_owned())?;return Err(failed());}};
        *self.0.writer.lock().map_err(|_|failed())?=Some(writer);
        self.set_mode(Mode::Embedded(host.clone()));
        self.invalidate_views();
        let bridge=self.clone();
        let (sender,receiver)=tokio::sync::watch::channel(false);
        let (done_sender,done)=std::sync::mpsc::sync_channel(1);
        *self.0.server.lock().map_err(|_|failed())?=Some(ServerTask{stop:sender,done});
        tauri::async_runtime::spawn(async move {
            let _=dzc_host::serve_listener(host.clone(),listener,receiver).await;
            drop(credentials);
            let stopped=host.shutdown();
            let _=done_sender.send(());
            if stopped.is_err() {bridge.set_mode(Mode::Unavailable);return;}
            if bridge.0.closing.load(Ordering::Acquire) {return;}
            bridge.set_mode(Mode::Starting);
            let deadline=tokio::time::Instant::now()+Duration::from_secs(15);
            while tokio::time::Instant::now()<deadline {
                if let Ok(client)=bridge.service_client().await {bridge.begin_remote(client);return;}
                tokio::time::sleep(Duration::from_millis(100)).await;
            }
            if bridge.begin_embedded().is_err() {bridge.set_mode(Mode::Unavailable);emit("clipboard-host-unavailable",());}
        });
        Ok(())
    }
    fn fresh_embedded(&self)->Result<(Arc<Host>,dzc_platform::runtime::EmbeddedClipboardWriter),String> {
        let writer=dzc_platform::runtime::EmbeddedClipboardWriter::default();
        let host=Host::with_session(HostOptions{mode:HostMode::Embedded,history:self.0.history.clone(),directory:self.0.directory.clone(),
            actions:Arc::new(DesktopActions{writer:writer.clone()})},self.0.session.clone()).map_err(public_code)?;
        Ok((host,writer))
    }
    fn begin_remote(&self,mut client:Client) {
        let instance=client.hello.state.service_instance_id.clone();
        let mut after=client.hello.state.event_sequence;
        self.set_mode(Mode::Remote(instance.clone()));
        self.invalidate_views();
        let bridge=self.clone();
        tauri::async_runtime::spawn(async move {
            let mut last_revision=client.hello.state.history_revision;
            let mut last_epoch=client.hello.state.privacy_epoch;
            while !bridge.0.closing.load(Ordering::Acquire) {
                let result:Result<EventsResult,_>=client.call(Method::EventsSubscribe,SubscribeParams{after_sequence:after,wait_ms:Some(1000),settings_only:None},"EventsResult").await;
                let Ok(events)=result else {break;};
                if events.state.service_instance_id!=instance {break;}
                let removals=events.events.iter().filter(|event| event.event==EventKind::EntryDeleted
                    && event.state.service_instance_id==instance && event.state.privacy_epoch==events.state.privacy_epoch)
                    .filter_map(|event|event.data.entry_id).collect::<Vec<_>>();
                let only_removals=!events.resync_required && last_epoch==events.state.privacy_epoch && !removals.is_empty()
                    && events.state.history_revision.checked_sub(last_revision)==Some(removals.len() as u64)
                    && !events.events.iter().any(|event|matches!(event.event,EventKind::EntryAdded|EventKind::EntryUpdated|EventKind::HistoryReset));
                for event in events.events {
                    match event.event {
                        EventKind::EntryAdded|EventKind::EntryUpdated=>{if let Some(id)=event.data.entry_id {emit("clipboard-captured",serde_json::json!({"id":id,"host_instance_id":instance}));}},
                        EventKind::ServiceStateChanged => {
                            match event.data.status.as_deref() {
                                Some("clipboard_monitor_active") => emit("clipboard-monitor-changed", true),
                                Some("clipboard_monitor_inactive") => emit("clipboard-monitor-changed", false),
                                _ => (),
                            }
                            if let Some(count) = event.data.status.as_deref().and_then(|s|s.strip_prefix("paste_queue_changed:")).and_then(|n|n.parse::<usize>().ok()) {
                                emit("paste-queue-changed", count);
                            }
                        }
                        EventKind::EntryDeleted=>{if let Some(id)=event.data.entry_id {emit("clipboard-removed",id);}},
                        EventKind::PrivacyStateChanged=>{if let Ok(snapshot)=bridge.0.history.runtime_snapshot(now()) {emit("privacy-state-changed",snapshot);}},
                        _=>(),
                    }
                }
                if events.resync_required || events.state.history_revision!=last_revision {
                    if only_removals {emit("clipboard-changed",serde_json::json!({"removedIds":removals}));}
                    else {emit("clipboard-changed",());}
                }
                last_revision=events.state.history_revision;last_epoch=events.state.privacy_epoch;after=events.state.event_sequence;
            }
            let _profile_move = bridge.0.profile_move.lock().await;
            if bridge.0.closing.load(Ordering::Acquire) {return;}
            // A broken transport is not proof that the previous worker stopped.
            // Kernel ownership still prevents a recovery listener from doubling it.
            let process=dzc_platform::ipc::ProcessExit::open(&client.peer);
            drop(client);
            let exited=match process {Ok(process)=>tokio::task::spawn_blocking(move||process.wait(Duration::from_secs(5))).await.is_ok_and(|result|result.is_ok()),Err(_)=>false};
            if exited && bridge.begin_embedded().is_ok() {return;}
            bridge.set_mode(Mode::Unavailable);bridge.invalidate_views();emit("clipboard-host-unavailable",());
        });
    }
    pub fn shutdown(&self)->Result<(),String> {
        self.0.closing.store(true,Ordering::Release);
        let host=match &*self.0.mode.lock().map_err(|_|failed())? {
            Mode::Embedded(host)=>Some(host.clone()),Mode::Starting=>return Err("ClipboardTransitionUnconfirmed".into()),_=>None};
        if let Some(host)=host {host.shutdown().map_err(|_|"ClipboardStopUnconfirmed".to_owned())?;}
        let mut server=self.0.server.lock().map_err(|_|failed())?;
        if let Some(task)=server.as_ref() {
            let _=task.stop.send(true);
            task.done.recv_timeout(Duration::from_secs(5)).map_err(|_|"ClipboardListenerStopUnconfirmed")?;
        }
        *server=None;
        Ok(())
    }
    async fn prepare_update(&self)->Result<(),String> {
        if let Some(app)=app() {app.state::<crate::app::surface_supervisor::SurfaceSupervisor>().stop("update",true).await?;}
        let remote=self.embedded()?.is_none();
        let desired=if remote {
            let mut client=self.service_client().await?;
            if client.hello.state.service_instance_id!=self.instance()? {return Err("ClipboardHostInstanceChanged".into());}
            let status:ServiceStatus=client.call(Method::ServiceStatus,serde_json::json!({}),"ServiceStatus").await.map_err(remote_error)?;
            RestoreMode::Service{no_capture:dzc_host::controller::restore_without_capture(&status)}
        }else {RestoreMode::Embedded};
        *self.0.restore.lock().map_err(|_|failed())?=Some(desired);
        self.0.closing.store(true,Ordering::Release);
        if remote {dzc_host::controller::stop(&self.0.database).await.map_err(remote_error)?;Ok(())}
        else {self.shutdown()}
    }
    async fn restore_after_update(&self)->Result<(),String> {
        self.restore_after_update_with(dzc_host::controller::sibling_executable().map_err(|_|failed())?).await
    }
    async fn restore_after_update_with(&self,executable:PathBuf)->Result<(),String> {
        let desired=self.0.restore.lock().map_err(|_|failed())?.take();
        self.0.closing.store(false,Ordering::Release);
        if let Some(RestoreMode::Service{no_capture})=desired {
            dzc_host::controller::start(&self.0.database,&executable,no_capture).await.map_err(remote_error)?;
            let client=self.service_client().await?;self.begin_remote(client);Ok(())
        }else if desired.is_some() {self.begin_embedded()}else{Ok(())}
    }
}
fn hosted(entry:DesktopEntry,instance:&str)->Result<HostedEntry,String> {
    let entry:ClipboardEntry=serde_json::from_value(serde_json::to_value(entry).map_err(|_|failed())?).map_err(|_|failed())?;
    Ok(HostedEntry{entry,host_instance_id:Some(instance.into())})
}

/// The updater calls this only after signature verification. Coordination runs
/// off the Tauri runtime thread and installation waits for actual owner exit.
pub struct DesktopUpdateHost;
pub async fn notify_privacy_change(app:&AppHandle)->Result<dzc_core::api::RuntimeSnapshot,String> {
    let bridge=app.state::<DesktopHost>();
    let privacy:PrivacyState=bridge.call(Method::PrivacyGet,serde_json::json!({}),"PrivacyState").await?;
    bridge.snapshot_after(privacy)
}
fn coordinate(operation:impl FnOnce(DesktopHost)->Result<(),String>+Send+'static)->Result<(),()> {
    let bridge=app().and_then(|app|app.try_state::<DesktopHost>()).map(|bridge|bridge.inner().clone()).ok_or(())?;
    std::thread::Builder::new().name("dzc-update-coordinator".into()).spawn(move||operation(bridge)).map_err(|_|())?.join().map_err(|_|())?.map_err(|_|())
}
impl crate::domain::update_host::UpdateHost for DesktopUpdateHost {
    fn prepare_install(&self)->Result<(),()> {coordinate(|bridge|tokio::runtime::Builder::new_current_thread().enable_all().build().map_err(|_|failed())?.block_on(bridge.prepare_update()))}
    fn install_aborted(&self) {if coordinate(|bridge|tokio::runtime::Builder::new_current_thread().enable_all().build().map_err(|_|failed())?.block_on(bridge.restore_after_update())).is_err() {emit("clipboard-host-unavailable",());}}
}

#[cfg(test)]
mod tests {
    use super::*;

    #[tokio::test]
    async fn manual_add_and_persistent_delete_validate_the_callers_host() {
        let history = HistoryService::open_desktop(std::path::Path::new(":memory:")).unwrap();
        let host = DesktopHost::synthetic_fixture(history, Arc::new(dzc_core::api::SessionHistoryStore::default()));
        let (instance, epoch) = host.queue_state().unwrap();
        let add = |expected| host.add_manual(
            "Tag draft".into(), "text".into(), vec!["work".into()], Some(expected), Some(epoch), false,
        );
        assert_eq!(add("previous-host").await.unwrap_err(), "ClipboardHostInstanceChanged");
        assert_eq!(host.0.history.get_count().unwrap(), 0);
        let id = add(instance.as_str()).await.unwrap();
        assert!(id > 0);
        let request = || host.mutation_request(id, "delete", Some(epoch)).unwrap();
        assert_eq!(host.mutation(request(), Some("previous-host")).await.unwrap_err(), "ClipboardHostInstanceChanged");
        assert_eq!(host.0.history.get_count().unwrap(), 1);
        host.mutation(request(), Some(&instance)).await.unwrap();
        assert_eq!(host.0.history.get_count().unwrap(), 0);
    }

    #[tokio::test]
    async fn policy_feedback_checks_the_original_host_for_persistent_ids() {
        let history = HistoryService::open_desktop(std::path::Path::new(":memory:")).unwrap();
        let host = DesktopHost::synthetic_fixture(history, Arc::new(dzc_core::api::SessionHistoryStore::default()));
        let (_, epoch) = host.queue_state().unwrap();
        let wrong = Some("previous-host");
        assert_eq!(host.policy_decision(1, epoch, wrong).await.err().unwrap(), "ClipboardHostInstanceChanged");
        assert_eq!(
            host.feedback(1, dzc_core::api::PrivacyFeedbackAction::IgnoreSource, epoch, wrong, None).await.err().unwrap(),
            "ClipboardHostInstanceChanged",
        );
    }

    #[tokio::test]
    async fn policy_rule_commands_require_the_list_hosts_identity_and_epoch() {
        let history = HistoryService::open_desktop(std::path::Path::new(":memory:")).unwrap();
        let host = DesktopHost::synthetic_fixture(history, Arc::new(dzc_core::api::SessionHistoryStore::default()));
        let (instance, prior_epoch) = host.queue_state().unwrap();
        let changed: PrivacyState = host.call(Method::PrivacySet, PrivacySetParams {
            active: true, duration_ms: None,
        }, "PrivacyState").await.unwrap();
        let epoch = changed.privacy_epoch;
        assert_eq!(host.policy_rules(prior_epoch, &instance).await.err().unwrap(), "PrivacyEpochChanged");
        assert_eq!(host.policy_rules(epoch, "previous-host").await.err().unwrap(), "ClipboardHostInstanceChanged");
        assert!(host.policy_rules(epoch, &instance).await.unwrap().is_empty());
        let id = "removed-rule".to_owned();
        assert_eq!(host.remove_rule(id.clone(), epoch, "previous-host").await.err().unwrap(), "ClipboardHostInstanceChanged");
        assert_eq!(host.remove_rule(id.clone(), prior_epoch, &instance).await.err().unwrap(), "PrivacyEpochChanged");
        assert_ne!(host.remove_rule(id, epoch, &instance).await.err().unwrap(), "PrivacyEpochChanged");
    }

    #[tokio::test]
    async fn embedded_preview_uses_the_hosts_ram_history_and_caller_epoch() {
        use base64::Engine;
        use dzc_core::api::SessionHistoryStore;
        use std::{collections::VecDeque, io::Cursor};

        let history = HistoryService::open_desktop(std::path::Path::new(":memory:")).unwrap();
        let mut png = Cursor::new(Vec::new());
        image::RgbaImage::from_pixel(160, 100, image::Rgba([3, 4, 5, 255]))
            .write_to(&mut png, image::ImageFormat::Png).unwrap();
        let content = format!("data:image/png;base64,{}", base64::engine::general_purpose::STANDARD.encode(png.into_inner()));
        let ram: ClipboardEntry = serde_json::from_value(serde_json::json!({
            "id": -1, "content_type": "image", "content": content, "source_app": "fixture",
            "timestamp": 1, "preview": "", "is_pinned": false
        })).unwrap();
        let host = DesktopHost::synthetic_fixture(history, Arc::new(SessionHistoryStore::new(VecDeque::from([ram]))));
        let (instance, epoch) = host.queue_state().unwrap();

        for expected in [None, Some("previous-host")] {
            let error = host.entry(-1, epoch, false, Some(64), expected, None).await.err().unwrap();
            assert_eq!(error, "ClipboardHostInstanceChanged");
        }
        let preview = host.entry(-1, epoch, false, Some(64), Some(&instance), None).await.unwrap();
        assert_eq!(preview.host_instance_id.as_deref(), Some(instance.as_str()));
        assert!(!preview.entry.is_external);
        let encoded = preview.entry.content.strip_prefix("data:image/png;base64,").unwrap();
        let bytes = base64::engine::general_purpose::STANDARD.decode(encoded).unwrap();
        let thumbnail = image::load_from_memory(&bytes).unwrap();
        assert_eq!((thumbnail.width(), thumbnail.height()), (64, 40));

        let _: PrivacyState = host.call(Method::PrivacySet, PrivacySetParams {
            active: true, duration_ms: None,
        }, "PrivacyState").await.unwrap();
        let error = host.entry(-1, epoch, false, Some(64), Some(&instance), None).await.err().unwrap();
        assert_eq!(error, "PrivacyEpochChanged");
    }

    #[test]
    fn confirmed_fallback_keeps_history_only_host_behind_confirmed_worker_stop() {
        struct Actions;
        impl HostActions for Actions {
            fn platform_capabilities(&self)->serde_json::Value {serde_json::json!({})}
            fn can_copy(&self)->bool {false}
            fn copy(&self,_:dzc_core::ports::ClipboardPayload)->Result<(),WireErrorCode> {Err(WireErrorCode::Unavailable)}
            fn can_paste(&self)->bool {false}
            fn paste(&self)->Result<(),WireErrorCode> {Err(WireErrorCode::Unavailable)}
            fn stop_helpers(&self)->Result<(),WireErrorCode> {Ok(())}
            fn revoke_private_exports(&self)->Result<(),WireErrorCode> {Ok(())}
        }
        struct Lifecycle {fail:AtomicBool,released:std::sync::atomic::AtomicUsize}
        impl dzc_host::HostLifecycle for Lifecycle {
            fn stop_capture(&self)->Result<(),WireErrorCode> {
                if self.fail.load(Ordering::Acquire) {Err(WireErrorCode::Busy)}else{Ok(())}
            }
            fn release_ownership(&self)->Result<(),WireErrorCode> {self.released.fetch_add(1,Ordering::AcqRel);Ok(())}
            fn capture_active(&self)->bool {self.released.load(Ordering::Acquire)==0}
        }
        let directory=std::env::temp_dir().join(format!("dzc-history-fallback-{}",uuid::Uuid::new_v4()));
        std::fs::create_dir(&directory).unwrap();
        let history=HistoryService::open(&directory.join("clipboard.db")).unwrap();
        let fresh=||Host::new(HostOptions{mode:HostMode::Embedded,history:history.clone(),directory:directory.clone(),actions:Arc::new(Actions)}).map_err(public_code);
        let host=fresh().unwrap();
        let worker=Arc::new(Lifecycle{fail:AtomicBool::new(true),released:std::sync::atomic::AtomicUsize::new(0)});
        host.attach_lifecycle(worker.clone()).unwrap();
        let created=std::sync::atomic::AtomicUsize::new(0);
        let create=||{created.fetch_add(1,Ordering::AcqRel);fresh()};
        assert!(matches!(confirmed_fallback(&host,create),Err(error) if error=="CaptureStopUnconfirmed"));
        assert_eq!(created.load(Ordering::Acquire),0);
        assert_eq!(worker.released.load(Ordering::Acquire),0);
        assert!(!host.capture_stopped());
        worker.fail.store(false,Ordering::Release);
        let passive=confirmed_fallback(&host,create).unwrap();
        assert_eq!(created.load(Ordering::Acquire),1);
        assert_eq!(worker.released.load(Ordering::Acquire),1);
        assert!(host.capture_stopped());
        passive.set_capture_diagnostic("native_listener_unavailable").unwrap();
        assert_eq!(passive.set_capture_diagnostic("untrusted native environment"),Err(WireErrorCode::InvalidRequest));
        let (session,_)=passive.hello(HelloParams{protocol_version:VERSION,client_version:"synthetic-fallback".into(),client_role:ClientRole::Surface,
            capabilities:vec![],required_capabilities:vec![],grant:None}).unwrap();
        let response=passive.dispatch(&session,Request{request_id:"fallback-status".into(),method:Method::ServiceStatus,params:serde_json::json!({})});
        let status=response.result.unwrap();
        assert_eq!(status["capture_owner"],false);
        assert_eq!(status["capture_unavailable_reason"],"native_listener_unavailable");
        assert_ne!(passive.snapshot().unwrap().service_instance_id,host.snapshot().unwrap().service_instance_id);
        passive.shutdown().unwrap();drop(passive);drop(host);drop(history);
        std::fs::remove_dir_all(directory).unwrap();
    }
    struct Cleanup(PathBuf);
    impl Drop for Cleanup {
        fn drop(&mut self) {
            let database=self.0.join("clipboard.db");
            let _=std::thread::spawn(move|| {
                if let Ok(runtime)=tokio::runtime::Builder::new_current_thread().enable_all().build() {
                    let _=runtime.block_on(dzc_host::controller::stop(&database));
                }
            }).join();
            let _=std::fs::remove_dir_all(&self.0);
        }
    }
    #[test]
    #[ignore="requires an explicitly built same-source service helper; no native clipboard is initialized"]
    fn verified_update_prepare_and_abort_restore_the_real_no_capture_service() {
        let executable=PathBuf::from(std::env::var_os("DEZIRCLIP_SERVICE_TEST_BIN").expect("explicit synthetic service helper"));
        assert!(executable.is_file());
        let directory=std::env::temp_dir().join(format!("dzc-update-host-{}",uuid::Uuid::new_v4()));
        std::fs::create_dir(&directory).unwrap();let _cleanup=Cleanup(directory.clone());
        let database=directory.join("clipboard.db");let history=HistoryService::open(&database).unwrap();
        tokio::runtime::Builder::new_current_thread().enable_all().build().unwrap().block_on(async {
            let original=dzc_host::controller::start(&database,&executable,true).await.unwrap();
            assert!(!original.capture_owner);
            let bridge=DesktopHost(Arc::new(Inner{mode:Mutex::new(Mode::Remote(original.state.service_instance_id.clone())),startup:tokio::sync::watch::channel(true).0,history,
                directory,database:database.clone(),session:Arc::new(dzc_core::api::SessionHistoryStore::default()),closing:AtomicBool::new(false),writer:Mutex::new(None),server:Mutex::new(None),restore:Mutex::new(None),profile_move:Default::default()}));
            bridge.prepare_update().await.unwrap();
            assert!(dzc_host::controller::status(&database).await.is_err());
            assert!(matches!(*bridge.0.restore.lock().unwrap(),Some(RestoreMode::Service{no_capture:true})));
            bridge.restore_after_update_with(executable).await.unwrap();
            let restored=dzc_host::controller::status(&database).await.unwrap();
            assert!(!restored.capture_owner);assert_ne!(restored.state.service_instance_id,original.state.service_instance_id);
            bridge.0.closing.store(true,Ordering::Release);
            dzc_host::controller::stop(&database).await.unwrap();
        });
    }
}
