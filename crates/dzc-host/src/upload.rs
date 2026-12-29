//! Generated actions retain an opaque original Core ticket before any body is produced.
mod png_upload;

use crate::{Host, Session};
use dzc_core::{api::{CaptureTicket, PrivacyError, PrivacyReadPermit, PrivacyAccessIntent, SensitiveAccess}, capture::{CaptureData, CaptureFrame, CaptureReadMetadata, CaptureSource}};
use dzc_protocol::wire::*;
use base64::Engine;
use serde_json::Value;
use std::{sync::{Arc,Mutex},time::{Duration,Instant}};

struct Upload { png_bytes: Option<u32>, id:String, owner:String, ticket:Option<CaptureTicket>, copy_permit:Option<PrivacyReadPermit>, epoch:u64, timestamp:i64, expires:Instant, bytes:Vec<u8>, paste_target:Option<Box<dyn crate::PreparedPaste>>, manual:Option<(ManualEntryParams, PrivacyReadPermit)>, clipboard_import: bool }
#[derive(Default)]
pub(crate) struct Uploads(Arc<Mutex<Vec<Upload>>>);
impl Uploads {
    pub(crate) fn disconnect(&self, owner: &str) {
        if let Ok(mut uploads) = self.0.lock() {
            uploads.retain(|upload| upload.owner != owner);
        }
    }

    pub(crate) fn clear(&self) -> Result<(),WireErrorCode> { self.0.lock().map_err(|_|WireErrorCode::Unavailable)?.clear(); Ok(()) }
}
impl Host {
    fn register_upload(&self, uploads: &mut Vec<Upload>, upload: Upload, state: RuntimeState) -> Result<Value, WireErrorCode> {
        let id = upload.id.clone();
        let png_bytes = upload.png_bytes;
        let storage = self.uploads.0.clone();
        let expired_id = id.clone();
        uploads.push(upload);
        if std::thread::Builder::new().name("dzc-upload-expiry".into()).spawn(move || {
            std::thread::sleep(Duration::from_secs(5));
            if let Ok(mut uploads) = storage.lock() { uploads.retain(|upload| upload.id != expired_id); }
        }).is_err() { uploads.retain(|upload| upload.id != id); return Err(WireErrorCode::Unavailable); }
        serde_json::to_value(CaptureBeginResult { capture_id: Some(id), state, png_bytes }).map_err(|_| WireErrorCode::Internal)
    }

    fn manual_permit(&self, request: &ManualEntryParams, now: i64) -> Result<PrivacyReadPermit, WireErrorCode> {
        if request.service_instance_id != self.instance_id() { return Err(WireErrorCode::PrivacyBlocked); }
        self.history.privacy().authorize_read(PrivacyAccessIntent::InteractiveRead, SensitiveAccess::Denied,
            Some(request.expected_epoch), now).map_err(crate::router::privacy_error)
    }

    /// All callers use the same manual write and event.
    pub fn add_manual_owned(&self, request: ManualEntryParams, content: String) -> Result<i64, WireErrorCode> {
        let _guard = self.requests.lock().map_err(|_| WireErrorCode::Unavailable)?;
        let permit = self.manual_permit(&request, crate::router::now_ms()?)?;
        self.save_manual(request, content, &permit)
    }

    fn save_manual(&self, request: ManualEntryParams, content: String, permit: &PrivacyReadPermit) -> Result<i64, WireErrorCode> {
        if self.is_stopping() { return Err(WireErrorCode::Busy); }
        let now = crate::router::now_ms()?;
        let preview = match content.char_indices().nth(200) {
            Some((end, _)) => format!("{}...", &content[..end]),
            None => content.clone(),
        };
        let entry = dzc_core::api::ClipboardEntry {
            id: 0, content_type: request.content_type, content, html_content: None, source_app: "Manual".into(),
            source_app_path: None, timestamp: now, preview, is_pinned: false, tags: request.tags, use_count: 0,
            is_external: false, pinned_order: 0, file_preview_exists: true, content_kinds: Vec::new(), ocr_text: None, ocr_status: None,
        };
        let intent = if request.confirm_persistence { dzc_core::api::ManualPersistenceIntent::ConfirmedDuringPrivacySession }
            else { dzc_core::api::ManualPersistenceIntent::Ordinary };
        let id = self.history.save_manual_authorized(&entry, Some(&self.directory), intent, permit, now).map_err(crate::router::privacy_error)?;
        self.publish(EventKind::EntryAdded, EventData { entry_id: Some(id), status: None })?;
        Ok(id)
    }

    pub(crate) fn upload(&self, session:&Session, method:Method, parameters:Value) -> Result<Value,WireErrorCode> {
        session.require(Permission::DesktopHistory)?;
        if session.role()!=ClientRole::Desktop {return Err(WireErrorCode::PermissionDenied);}
        let now=crate::router::now_ms()?;
        let mut uploads=self.uploads.0.lock().map_err(|_|WireErrorCode::Unavailable)?;
        let epoch=self.snapshot()?.privacy_epoch;
        uploads.retain(|upload|upload.expires>Instant::now() && upload.epoch==epoch);
        if method == Method::DesktopHistoryManualBegin {
            if uploads.len() >= 4 { return Err(WireErrorCode::Busy); }
            let request: ManualEntryParams = serde_json::from_value(parameters).map_err(|_| WireErrorCode::InvalidRequest)?;
            let permit = self.manual_permit(&request, now)?;
            if !request.confirm_persistence && self.history.privacy().status(now).map_err(crate::router::privacy_error)?.session.active {
                return Err(WireErrorCode::ManualPersistenceConfirmationRequired);
            }
            let state = self.snapshot()?;
            if state.privacy_epoch != request.expected_epoch { return Err(WireErrorCode::PrivacyEpochChanged); }
            let upload = Upload { png_bytes: None, id: uuid::Uuid::new_v4().simple().to_string(), owner: session.id().into(), ticket: None,
                copy_permit: None, epoch: request.expected_epoch, timestamp: now, expires: Instant::now() + Duration::from_secs(5),
                bytes: Vec::new(), paste_target: None, manual: Some((request, permit)), clipboard_import: false };
            return self.register_upload(&mut uploads, upload, state);
        }
        if matches!(method, Method::DesktopCaptureBegin | Method::DesktopClipboardImportBegin) {
            let clipboard_import = method == Method::DesktopClipboardImportBegin;
            let request: CaptureBeginParams = if clipboard_import {
                session.require(Permission::ClipboardCopy)?;
                #[cfg(not(target_os = "linux"))]
                return Err(WireErrorCode::UnsupportedCapability);
                #[cfg(target_os = "linux")]
                {
                    if !self.can_record_without_clipboard() { return Err(WireErrorCode::UnsupportedCapability); }
                    let state: LibraryStateParams = serde_json::from_value(parameters).map_err(|_| WireErrorCode::InvalidRequest)?;
                    CaptureBeginParams { service_instance_id: state.service_instance_id, expected_epoch: state.expected_epoch,
                        copy_to_clipboard: None, expected_paste_target: None, png_bytes: None }
                }
            } else {
                serde_json::from_value(parameters).map_err(|_| WireErrorCode::InvalidRequest)?
            };
            let state=self.snapshot()?;
            if request.service_instance_id!=state.service_instance_id || request.expected_epoch!=state.privacy_epoch {return Err(WireErrorCode::PrivacyBlocked);}
            if uploads.len()>=4 {return Err(WireErrorCode::Busy);}
            let copying=request.copy_to_clipboard.unwrap_or(false);
            if request.png_bytes.is_some_and(|n| !(1..=png_upload::LIMIT).contains(&n)
                || !copying || request.expected_paste_target.is_some() || clipboard_import) {
                return Err(WireErrorCode::InvalidRequest);
            }
            if copying && !self.actions.can_copy() {return Err(WireErrorCode::UnsupportedCapability);}
            if !copying && request.expected_paste_target.is_some() {return Err(WireErrorCode::InvalidRequest);}
            let paste_target=if request.expected_paste_target.is_some() {
                self.prepare_desktop_paste(true,request.expected_paste_target.as_ref())?
            } else {None};
            let copy_permit=if copying {Some(self.history.privacy().authorize_read(PrivacyAccessIntent::GeneratedCopy,SensitiveAccess::Denied,Some(request.expected_epoch),now).map_err(crate::router::privacy_error)?)}else{None};
            let ticket=match self.history.privacy().capture_ticket(now) {
                Ok(ticket)=>Some(ticket),
                Err(PrivacyError::PrivacySessionActive) if copying=>None,
                Err(PrivacyError::PrivacySessionActive)=>return serde_json::to_value(CaptureBeginResult{capture_id:None,state,png_bytes:None}).map_err(|_|WireErrorCode::Internal),
                Err(_)=>return Err(WireErrorCode::PrivacyBlocked),
            };
            let id=uuid::Uuid::new_v4().simple().to_string();
            if ticket.as_ref().is_some_and(|ticket|ticket.epoch()!=request.expected_epoch) {return Err(WireErrorCode::PrivacyBlocked);}
            let upload = Upload{png_bytes:request.png_bytes,id,owner:session.id().into(),ticket,copy_permit,epoch:request.expected_epoch,timestamp:now,expires:Instant::now()+Duration::from_secs(5),bytes:Vec::new(),paste_target,manual:None,clipboard_import};
            return self.register_upload(&mut uploads, upload, state);
        }
        if method==Method::DesktopCaptureWrite {
            let request:CaptureWriteParams=serde_json::from_value(parameters).map_err(|_|WireErrorCode::InvalidRequest)?;
            let total=uploads.iter().map(|upload|upload.bytes.len()).sum::<usize>();
            let index = uploads.iter().position(|u| u.id == request.capture_id && u.owner == session.id())
                .ok_or(WireErrorCode::NotFound)?;
            let upload = &mut uploads[index];
            let write = self.check_upload(upload, now).and_then(|_| {
                if request.offset as usize != upload.bytes.len() {
                    return Err(WireErrorCode::InvalidRequest);
                }
                let bytes = base64::engine::general_purpose::STANDARD.decode(request.data_base64)
                    .map_err(|_| WireErrorCode::InvalidRequest)?;
                if bytes.len() > 192 * 1024 || total.saturating_add(bytes.len()) > 32 * 1024 * 1024 {
                    return Err(WireErrorCode::FrameTooLarge);
                }
                if upload.png_bytes.is_some_and(|n| bytes.is_empty() || upload.bytes.len() + bytes.len() > n as usize) {
                    return Err(WireErrorCode::InvalidRequest);
                }
                upload.bytes.extend(bytes);
                Ok(())
            });
            if let Err(error) = write {
                // Never continue a negotiated stream after its owner sent a bad chunk.
                if upload.png_bytes.is_some() { uploads.remove(index); }
                return Err(error);
            }
            return serde_json::to_value(OperationResult{performed:true}).map_err(|_|WireErrorCode::Internal);
        }
        if method == Method::DesktopHistoryManualFinish {
            let finish: ManualEntryFinish = serde_json::from_value(parameters).map_err(|_| WireErrorCode::InvalidRequest)?;
            let index = uploads.iter().position(|u| u.id == finish.capture_id && u.owner == session.id() && u.manual.is_some())
                .ok_or(WireErrorCode::NotFound)?;
            let upload = uploads.remove(index);
            drop(uploads);
            let (request, permit) = upload.manual.ok_or(WireErrorCode::InvalidRequest)?;
            let content = String::from_utf8(upload.bytes).map_err(|_| WireErrorCode::InvalidRequest)?;
            let id = self.save_manual(request, content, &permit)?;
            return serde_json::to_value(DesktopMutationResult { id, performed: true }).map_err(|_| WireErrorCode::Internal);
        }
        if method == Method::DesktopClipboardImportFinish {
            #[cfg(not(target_os = "linux"))]
            return Err(WireErrorCode::UnsupportedCapability);
            #[cfg(target_os = "linux")]
            {
                session.require(Permission::ClipboardCopy)?;
                let finish: ManualEntryFinish = serde_json::from_value(parameters).map_err(|_| WireErrorCode::InvalidRequest)?;
                let index = uploads.iter().position(|upload| upload.id == finish.capture_id && upload.owner == session.id() && upload.clipboard_import)
                    .ok_or(WireErrorCode::NotFound)?;
                let upload = uploads.remove(index);
                drop(uploads);
                self.check_upload(&upload, now)?;
                if upload.bytes.is_empty() {
                    return serde_json::to_value(OperationResult { performed: false }).map_err(|_| WireErrorCode::Internal);
                }
                if !self.can_record_without_clipboard() { return Err(WireErrorCode::UnsupportedCapability); }
                if !self.grants.still_valid(session) || self.is_stopping() { return Err(WireErrorCode::PermissionDenied); }
                let settings = self.history.capture_settings_snapshot().map_err(|_| WireErrorCode::Unavailable)?;
                let format_request = dzc_core::capture::CaptureReadRequest { files: settings.capture_files, rich_text: settings.capture_rich_text };
                let formats = decode_clipboard_import(&upload.bytes)?;
                let frame = dzc_platform::capture::decode_foreground_clipboard(formats, format_request).map_err(|failure| {
                    if failure.code == "WaylandExplicitPrivacyExclusion" { WireErrorCode::PrivacyBlocked } else { WireErrorCode::InvalidRequest }
                })?;
                let performed = if let Some(mut frame) = frame {
                    frame.metadata.privacy_hints_checked = true;
                    crate::capture::record_desktop_capture(self, frame, "Wayland", upload.ticket.ok_or(WireErrorCode::PrivacyBlocked)?, upload.timestamp, true)?
                } else { false };
                return serde_json::to_value(OperationResult { performed }).map_err(|_| WireErrorCode::Internal);
            }
        }
        if parameters.get("expected_paste_target").is_some() {return Err(WireErrorCode::InvalidRequest);}
        let request:CaptureFinishParams=serde_json::from_value(parameters).map_err(|_|WireErrorCode::InvalidRequest)?;
        let index=uploads.iter().position(|upload|upload.id==request.capture_id && upload.owner==session.id() && upload.manual.is_none() && !upload.clipboard_import).ok_or(WireErrorCode::NotFound)?;
        let upload=uploads.remove(index);
        drop(uploads);
        self.check_upload(&upload,now)?;
        let value: Value = match upload.png_bytes {
            Some(_) if request.paste == Some(true) => return Err(WireErrorCode::InvalidRequest),
            Some(expected) => png_upload::finish(&upload.bytes, expected)?,
            None => serde_json::from_slice(&upload.bytes).map_err(|_| WireErrorCode::InvalidRequest)?,
        };
        dzc_protocol::wire::validate("GeneratedBody",&value).map_err(|_|WireErrorCode::InvalidRequest)?;
        let body:GeneratedBody=serde_json::from_value(value).map_err(|_|WireErrorCode::InvalidRequest)?;
        if let Some(permit)=upload.copy_permit {
            if request.inherited_protection {return Err(WireErrorCode::InvalidRequest);}
            if request.paste==Some(true) && (!self.actions.can_paste()
                || (cfg!(target_os="windows") || self.actions.supports_windows_bound_paste()) && upload.paste_target.is_none()) {
                return Err(WireErrorCode::UnsupportedCapability);
            }
            #[cfg(target_os="windows")]
            if let Some(target) = upload.paste_target.as_ref().and_then(|target|target.target()).filter(|_|request.paste==Some(true)) {
                let method = self.history.queue_preferences().map_err(|_|WireErrorCode::Unavailable)?.2;
                let kind = body.kind.clone();
                let plan = dzc_platform::windows_input::resolve(target, &method, &kind, Some(&body.text), || self.history.desktop_startup_preferences());
                let text = (!plan.writes_clipboard()).then(||body.text.clone());
                self.commit_generated_action(body, &request.source_app, upload.timestamp, upload.ticket, &permit, plan.writes_clipboard())?;
                let current = || !self.is_stopping() && self.grants.still_valid(session)
                    && crate::router::now_ms().is_ok_and(|now| self.history.privacy().check_read(&permit,now).is_ok());
                if !current(){return Err(WireErrorCode::PrivacyBlocked);}
                if plan==dzc_platform::paste::PastePlan::Manual {return Ok(serde_json::json!(OperationResult{performed:false}));}
                target.send_queue(&plan.method(),text.as_deref(),&kind,&current).map_err(|_|WireErrorCode::Unavailable)?;
                self.play_feedback(dzc_platform::sound::Cue::Paste);
                return Ok(serde_json::json!(OperationResult{performed:true}));
            }
            self.commit_generated_copy(body, &request.source_app, upload.timestamp, upload.ticket, &permit)?;
            if request.paste==Some(true) {
                self.history.privacy().check_read(&permit,crate::router::now_ms()?).map_err(crate::router::privacy_error)?;
                if let Some(target)=upload.paste_target { target.send()?; } else { self.actions.paste()?; }
                #[cfg(any(target_os = "linux", target_os = "windows"))]
                self.play_feedback(dzc_platform::sound::Cue::Paste);
            }
            return serde_json::to_value(OperationResult{performed:true}).map_err(|_|WireErrorCode::Internal);
        }
        if request.paste==Some(true) {return Err(WireErrorCode::InvalidRequest);}
        let data=generated_data(body)?;
        let ticket=upload.ticket.ok_or(WireErrorCode::PrivacyBlocked)?;
        let frame=CaptureFrame{data,metadata:CaptureReadMetadata{privacy_ticket:Some(ticket),inherited_protection:request.inherited_protection,..Default::default()}};
        let lifecycle=self.lifecycle.lock().map_err(|_|WireErrorCode::Unavailable)?.clone().ok_or(WireErrorCode::Unavailable)?;
        let performed=lifecycle.capture_generated(frame,CaptureSource{app_name:request.source_app,process_path:None},upload.timestamp)?;
        serde_json::to_value(OperationResult{performed}).map_err(|_|WireErrorCode::Internal)
    }
    pub(crate) fn generated_copy_payload(
        &self, body: &GeneratedBody, source_app: &str, timestamp: i64, permit: &PrivacyReadPermit,
    ) -> Result<dzc_core::ports::ClipboardPayload, WireErrorCode> {
        // This entry contains only the caller's new payload. It is never
        // resolved as a history/session ID or allowed to name a local file.
        if body.kind=="image" && !body.text.starts_with("data:image/") {return Err(WireErrorCode::InvalidRequest);}
        let entry=dzc_core::api::ClipboardEntry {id:0,content_type:body.kind.clone(),content:body.text.clone(),html_content:body.html.clone(),
            source_app:source_app.to_owned(),source_app_path:None,timestamp,preview:String::new(),is_pinned:false,tags:vec![],
            use_count:0,is_external:false,pinned_order:0,file_preview_exists:true,content_kinds:vec![],ocr_text:None,ocr_status:None};
        self.history.generated_clipboard_payload_authorized(&entry,permit,crate::router::now_ms()?).map_err(crate::router::privacy_error)
    }

    pub(crate) fn commit_generated_copy(&self, body: GeneratedBody, source_app: &str, timestamp: i64,
        ticket: Option<CaptureTicket>, permit: &PrivacyReadPermit) -> Result<bool, WireErrorCode> {
        self.commit_generated_action(body,source_app,timestamp,ticket,permit,true)
    }

    pub(crate) fn commit_generated_action(&self, body: GeneratedBody, source_app: &str, timestamp: i64,
        ticket: Option<CaptureTicket>, permit: &PrivacyReadPermit, write:bool) -> Result<bool, WireErrorCode> {
        let payload = self.generated_copy_payload(&body, source_app, timestamp, permit)?;
        let mut recorded = false;
        if self.capture_owner.load(std::sync::atomic::Ordering::Acquire) {
            if let Some(ticket)=ticket {
                let frame=CaptureFrame{data:generated_data(body)?,metadata:CaptureReadMetadata{privacy_ticket:Some(ticket),..Default::default()}};
                recorded = self.capture_generated(frame,CaptureSource{app_name:source_app.to_owned(),process_path:None},timestamp)?;
            }
        }
        self.history.privacy().check_read(permit,crate::router::now_ms()?).map_err(crate::router::privacy_error)?;
        if write {self.copy_payload(payload)?;}
        Ok(recorded)
    }
    fn check_upload(&self,upload:&Upload,now:i64)->Result<(),WireErrorCode> {
        if let Some((_, permit)) = &upload.manual {
            self.history.privacy().check_read(permit, now).map_err(crate::router::privacy_error)?;
        }
        if let Some(ticket)=&upload.ticket {self.history.privacy().check_capture(ticket,now).map_err(|_|WireErrorCode::PrivacyBlocked)?;}
        if let Some(permit)=&upload.copy_permit {self.history.privacy().check_read(permit,now).map_err(crate::router::privacy_error)?;}
        Ok(())
    }
}

#[cfg(target_os = "linux")]
fn decode_clipboard_import(bytes: &[u8]) -> Result<std::collections::BTreeMap<String, Vec<u8>>, WireErrorCode> {
    let representations: Vec<ClipboardRepresentation> = serde_json::from_slice(bytes).map_err(|_| WireErrorCode::InvalidRequest)?;
    if representations.is_empty() || representations.len() > 4 { return Err(WireErrorCode::InvalidRequest); }
    let mut formats = std::collections::BTreeMap::new();
    for representation in representations {
        if representation.mime.eq_ignore_ascii_case(dzc_platform::wayland::PASSWORD_HINT_MIME) {
            return Err(WireErrorCode::PrivacyBlocked);
        }
        if !matches!(representation.mime.as_str(), "text/plain" | "text/html" | "text/uri-list"
            | "image/png" | "image/jpeg" | "image/gif" | "image/webp" | "image/bmp") {
            return Err(WireErrorCode::InvalidRequest);
        }
        let bytes = base64::engine::general_purpose::STANDARD.decode(representation.data_base64).map_err(|_| WireErrorCode::InvalidRequest)?;
        if formats.insert(representation.mime, bytes).is_some() { return Err(WireErrorCode::InvalidRequest); }
    }
    Ok(formats)
}

fn generated_data(body:GeneratedBody)->Result<CaptureData,WireErrorCode> {
        let data=match body.kind.as_str() {
            "text"=>CaptureData::Text(body.text),
            "html"=>CaptureData::RichText{text:body.text,html:body.html.ok_or(WireErrorCode::InvalidRequest)?},
            "image"=>CaptureData::Image{data_url:body.text},
            _=>return Err(WireErrorCode::InvalidRequest),
        };
        Ok(data)
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::{HostActions,HostOptions};
    use dzc_core::ports::ClipboardPayload;
    #[derive(Default)]
    struct Actions {copied:Mutex<Vec<String>>,pastes:Arc<std::sync::atomic::AtomicUsize>,target_generation:Arc<std::sync::atomic::AtomicUsize>}
    impl HostActions for Actions {
        fn platform_capabilities(&self)->Value {serde_json::json!({"synthetic":true})}
        fn can_copy(&self)->bool {true}
        fn copy(&self,payload:ClipboardPayload)->Result<(),WireErrorCode> {
            let label=match payload {
                ClipboardPayload::Text(text)=>format!("text:{}",text.len()),
                ClipboardPayload::Html{html,text}=>format!("html:{}:{}",html.len(),text.len()),
                ClipboardPayload::Image{bytes,mime}=>{assert!(!bytes.is_empty());assert_eq!(mime,"image/png");"image".into()},
                _=>return Err(WireErrorCode::InvalidRequest),
            };
            self.copied.lock().unwrap().push(label);Ok(())
        }
        fn can_paste(&self)->bool {true}
        fn paste(&self)->Result<(),WireErrorCode> {panic!("bound generated paste cannot use unbound fallback")}
        fn supports_windows_bound_paste(&self)->bool {true}
        fn prepare_windows_paste(&self,target:&WindowsPasteTarget)->Result<Box<dyn crate::PreparedPaste>,WireErrorCode> {
            assert_eq!(*target,crate::fixtures::windows_target());
            struct Fixed {pastes:Arc<std::sync::atomic::AtomicUsize>,generation:Arc<std::sync::atomic::AtomicUsize>,original:usize}
            impl crate::PreparedPaste for Fixed {
                fn send(&self)->Result<(),WireErrorCode> {
                    if self.generation.load(std::sync::atomic::Ordering::SeqCst)!=self.original {return Err(WireErrorCode::Unavailable);}
                    self.pastes.fetch_add(1,std::sync::atomic::Ordering::SeqCst);Ok(())
                }
            }
            Ok(Box::new(Fixed{pastes:self.pastes.clone(),generation:self.target_generation.clone(),
                original:self.target_generation.load(std::sync::atomic::Ordering::SeqCst)}))
        }
        fn stop_helpers(&self)->Result<(),WireErrorCode> {Ok(())}
        fn revoke_private_exports(&self) -> Result<(), WireErrorCode> { Ok(()) }
    }
    fn session(host:&Host,role:ClientRole,grant:bool)->Session {
        let token=grant.then(||host.grants().issue_control(role).unwrap().token().to_owned());
        host.hello(HelloParams{protocol_version:dzc_protocol::wire::VERSION,client_version:"synthetic".into(),client_role:role,
            capabilities:vec![],required_capabilities:vec![],grant:token}).unwrap().0
    }
    fn call(host:&Host,session:&Session,method:Method,params:Value)->Response {
        host.dispatch(session,Request{request_id:"generated-copy".into(),method,params})
    }
    fn begin(host:&Host,session:&Session,copy:bool)->Response {
        let state=host.snapshot().unwrap();
        let mut params=serde_json::json!({"service_instance_id":state.service_instance_id,"expected_epoch":state.privacy_epoch,"copy_to_clipboard":copy});
        if copy {params["expected_paste_target"]=serde_json::to_value(crate::fixtures::windows_target()).unwrap();}
        call(host,session,Method::DesktopCaptureBegin,params)
    }
    fn upload(host:&Host,session:&Session,body:Value)->String {
        let id=begin(host,session,true).result.unwrap()["capture_id"].as_str().unwrap().to_owned();
        for (index,chunk) in serde_json::to_vec(&body).unwrap().chunks(192*1024).enumerate() {
            assert!(call(host,session,Method::DesktopCaptureWrite,serde_json::json!({"capture_id":id,"offset":index*192*1024,
                "data_base64":base64::engine::general_purpose::STANDARD.encode(chunk)})).error.is_none());
        }
        id
    }
    fn finish(host:&Host,session:&Session,id:&str)->Response {
        call(host,session,Method::DesktopCaptureFinish,serde_json::json!({"capture_id":id,"source_app":"Synthetic Emoji","inherited_protection":false,"paste":true}))
    }
    #[test]
    fn negotiated_png_is_single_owner_exact_length_and_commits_at_most_once() {
        let original = crate::fixtures::synthetic_host();
        let actions = Arc::new(Actions::default());
        let host = Host::new(HostOptions { mode: HostMode::Service, history: original.history.clone(),
            directory: original.directory.clone(), actions: actions.clone() }).unwrap();
        let owner = session(&host, ClientRole::Desktop, true);
        let foreign = session(&host, ClientRole::Desktop, true);
        let png = include_bytes!("../../../frontends/dzc-surface/cmd/dzc-desktop/testdata/ocr-clipboard.png");
        let start = || {
            let state = host.snapshot().unwrap();
            let result = call(&host, &owner, Method::DesktopCaptureBegin, serde_json::json!({
                "service_instance_id":state.service_instance_id, "expected_epoch":state.privacy_epoch,
                "copy_to_clipboard":true, "png_bytes":png.len()
            })).result.unwrap();
            assert_eq!(result["png_bytes"], png.len());
            result["capture_id"].as_str().unwrap().to_owned()
        };
        let write = |client: &Session, id: &str, offset: usize, data: &[u8]| {
            call(&host, client, Method::DesktopCaptureWrite, serde_json::json!({
                "capture_id":id,"offset":offset,"data_base64":base64::engine::general_purpose::STANDARD.encode(data)
            }))
        };
        let complete = |id: &str| call(&host,&owner,Method::DesktopCaptureFinish,
            serde_json::json!({"capture_id":id,"source_app":"Synthetic","inherited_protection":false}));
        let id = start();
        assert!(write(&foreign,&id,0,png).error.is_some());
        host.uploads.disconnect(foreign.id());
        assert!(write(&owner,&id,0,&png[..1]).error.is_none());
        assert!(complete(&id).error.is_some());
        assert!(write(&owner,&id,1,&png[1..]).error.is_some());
        let id = start();
        assert!(write(&owner,&id,0,&png[..1]).error.is_none());
        host.uploads.disconnect(owner.id());
        assert!(write(&owner,&id,1,&png[1..]).error.is_some());
        let id = start();
        assert!(write(&owner,&id,1,png).error.is_some());
        assert!(write(&owner,&id,0,png).error.is_some());
        assert!(actions.copied.lock().unwrap().is_empty());
        let id = start();
        assert!(write(&owner,&id,0,&png[..1]).error.is_none());
        assert!(write(&owner,&id,1,&png[1..]).error.is_none());
        assert_eq!(complete(&id).result.unwrap()["performed"],true);
        assert!(complete(&id).error.is_some());
        assert_eq!(*actions.copied.lock().unwrap(), ["image"]);
        assert!(begin(&host,&owner,false).result.unwrap().get("png_bytes").is_none());
    }

    #[test]
    fn frozen_remote_selection_longer_than_upload_ttl_starts_transport_with_original_epoch() {
        let original=crate::fixtures::synthetic_host();
        let actions=Arc::new(Actions::default());
        let host=Host::new(HostOptions{mode:HostMode::Service,history:original.history.clone(),directory:original.directory.clone(),actions:actions.clone()}).unwrap();
        let desktop=session(&host,ClientRole::Desktop,true);
        let frozen=host.snapshot().unwrap();
        // Waiting for a selection creates no upload or upload-expiry deadline.
        std::thread::sleep(Duration::from_millis(5_100));
        let response=call(&host,&desktop,Method::DesktopCaptureBegin,serde_json::json!({
            "service_instance_id":frozen.service_instance_id,"expected_epoch":frozen.privacy_epoch,"copy_to_clipboard":true,"expected_paste_target":crate::fixtures::windows_target()}));
        let id=response.result.unwrap()["capture_id"].as_str().unwrap().to_owned();
        let body=serde_json::json!({"kind":"text","text":"synthetic frozen screenshot transfer"});
        assert!(call(&host,&desktop,Method::DesktopCaptureWrite,serde_json::json!({"capture_id":id,"offset":0,
            "data_base64":base64::engine::general_purpose::STANDARD.encode(serde_json::to_vec(&body).unwrap())})).error.is_none());
        assert_eq!(finish(&host,&desktop,&id).result.unwrap()["performed"],true);
        assert_eq!(actions.copied.lock().unwrap().len(),1);
        let now=crate::router::now_ms().unwrap();
        host.history.privacy().toggle(now).unwrap();
        host.history.privacy().toggle(now+1).unwrap();
        let stale=call(&host,&desktop,Method::DesktopCaptureBegin,serde_json::json!({
            "service_instance_id":frozen.service_instance_id,"expected_epoch":frozen.privacy_epoch,"copy_to_clipboard":true,"expected_paste_target":crate::fixtures::windows_target()}));
        assert_eq!(stale.error.unwrap().code,WireErrorCode::PrivacyBlocked);
        assert_eq!(actions.copied.lock().unwrap().len(),1);
    }
    #[test]
    fn generated_original_target_is_frozen_at_begin_not_reselected_at_finish() {
        let original=crate::fixtures::synthetic_host();
        let actions=Arc::new(Actions::default());
        let host=Host::new(HostOptions{mode:HostMode::Service,history:original.history.clone(),directory:original.directory.clone(),actions:actions.clone()}).unwrap();
        let desktop=session(&host,ClientRole::Desktop,true);
        let id=upload(&host,&desktop,serde_json::json!({"kind":"text","text":"synthetic frozen target"}));
        actions.target_generation.fetch_add(1,std::sync::atomic::Ordering::SeqCst);
        assert_eq!(finish(&host,&desktop,&id).error.unwrap().code,WireErrorCode::Unavailable);
        assert_eq!(actions.pastes.load(std::sync::atomic::Ordering::SeqCst),0);
        assert_eq!(actions.copied.lock().unwrap().len(),1,"an authorized clipboard copy is not rolled back after a guarded paste rejection");
        assert_eq!(finish(&host,&desktop,&id).error.unwrap().code,WireErrorCode::NotFound);
        assert_eq!(actions.pastes.load(std::sync::atomic::Ordering::SeqCst),0);
    }
    #[test]
    fn generated_finish_cannot_add_or_replace_an_original_target() {
        let original=crate::fixtures::synthetic_host();
        let actions=Arc::new(Actions::default());
        let host=Host::new(HostOptions{mode:HostMode::Service,history:original.history.clone(),directory:original.directory.clone(),actions:actions.clone()}).unwrap();
        let desktop=session(&host,ClientRole::Desktop,true);
        let id=upload(&host,&desktop,serde_json::json!({"kind":"text","text":"synthetic original target"}));
        let changed=call(&host,&desktop,Method::DesktopCaptureFinish,serde_json::json!({"capture_id":id,"source_app":"Synthetic","inherited_protection":false,"paste":true,"expected_paste_target":crate::fixtures::windows_target()}));
        assert_eq!(changed.error.unwrap().code,WireErrorCode::InvalidRequest);
        assert_eq!(actions.pastes.load(std::sync::atomic::Ordering::SeqCst),0);
        let state=host.snapshot().unwrap();
        let start=call(&host,&desktop,Method::DesktopCaptureBegin,serde_json::json!({"service_instance_id":state.service_instance_id,"expected_epoch":state.privacy_epoch,"copy_to_clipboard":true}));
        let missing=start.result.unwrap()["capture_id"].as_str().unwrap().to_owned();
        let body=serde_json::to_vec(&serde_json::json!({"kind":"text","text":"synthetic missing target"})).unwrap();
        assert!(call(&host,&desktop,Method::DesktopCaptureWrite,serde_json::json!({"capture_id":missing,"offset":0,"data_base64":base64::engine::general_purpose::STANDARD.encode(body)})).error.is_none());
        assert_eq!(finish(&host,&desktop,&missing).error.unwrap().code,WireErrorCode::UnsupportedCapability);
        assert_eq!(actions.pastes.load(std::sync::atomic::Ordering::SeqCst),0);
        assert!(actions.copied.lock().unwrap().is_empty());
    }
    #[cfg(any(target_os = "linux", target_os = "windows"))]
    #[test]
    fn emoji_copy_checks_grant_epoch_managed_path_and_original_target_before_writing() {
        let original = crate::fixtures::synthetic_host();
        let actions = Arc::new(Actions::default());
        let host = Host::new(HostOptions { mode: HostMode::Service, history: original.history.clone(),
            directory: original.directory.clone(), actions: actions.clone() }).unwrap();
        let desktop = session(&host, ClientRole::Desktop, true);
        let state = host.snapshot().unwrap();
        let send = |user, kind, content, paste, epoch| call(&host, user, Method::DesktopWindowEmoji, serde_json::json!({
            "service_instance_id": state.service_instance_id, "expected_epoch": epoch, "kind": kind, "content": content, "paste": paste
        }));
        let outsider = session(&host, ClientRole::Desktop, false);
        assert_eq!(send(&outsider,"text","🎸",false,state.privacy_epoch).error.unwrap().code, WireErrorCode::PermissionDenied);
        assert_eq!(send(&desktop,"text","🎸",true,state.privacy_epoch).error.unwrap().code, WireErrorCode::NotFound);
        assert_eq!(send(&desktop,"text","🎸",false,state.privacy_epoch + 1).error.unwrap().code, WireErrorCode::PrivacyEpochChanged);
        assert_eq!(send(&desktop,"image","/unmanaged/image.png",false,state.privacy_epoch).error.unwrap().code, WireErrorCode::InvalidRequest);
        assert!(actions.copied.lock().unwrap().is_empty());
        assert!(send(&desktop,"text","🎸",false,state.privacy_epoch).error.is_none());
        let root = host.directory.join("emoji_favorites");
        std::fs::create_dir_all(&root).unwrap();
        let image = root.join("fav_ab.png");
        std::fs::write(&image, base64::engine::general_purpose::STANDARD.decode("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVQI12P4z8AAAAMBAQAY3Y2wAAAAAElFTkSuQmCC").unwrap()).unwrap();
        assert!(send(&desktop,"image",image.to_str().unwrap(),false,state.privacy_epoch).error.is_none());
        assert_eq!(actions.copied.lock().unwrap().as_slice(), ["text:4", "image"]);
        assert_eq!(actions.pastes.load(std::sync::atomic::Ordering::SeqCst), 0);
        std::fs::remove_file(image).unwrap();
        std::fs::remove_dir(root).unwrap();
    }

    #[test]
    fn generated_copy_uses_desktop_owner_for_emoji_image_and_large_unpersisted_content() {
        let original=crate::fixtures::synthetic_host();
        let actions=Arc::new(Actions::default());
        let host=Host::new(HostOptions{mode:HostMode::Service,history:original.history.clone(),directory:original.directory.clone(),actions:actions.clone()}).unwrap();
        for role in [ClientRole::Desktop,ClientRole::Mcp,ClientRole::Surface,ClientRole::Cli] {
            assert_eq!(begin(&host,&session(&host,role,false),true).error.unwrap().code,WireErrorCode::PermissionDenied);
        }
        assert_eq!(begin(&host,&session(&host,ClientRole::Cli,true),true).error.unwrap().code,WireErrorCode::PermissionDenied);
        let desktop=session(&host,ClientRole::Desktop,true);
        let other=session(&host,ClientRole::Desktop,true);
        let capabilities=call(&host,&desktop,Method::Capabilities,serde_json::json!({})).result.unwrap();
        assert_eq!(capabilities["platform"]["desktop_generated_copy"],serde_json::json!({"supported":true,"version":1}));
        let capabilities=call(&host,&session(&host,ClientRole::Cli,true),Method::Capabilities,serde_json::json!({})).result.unwrap();
        assert!(capabilities["platform"].get("desktop_generated_copy").is_none());
        let bodies=[serde_json::json!({"kind":"text","text":"🎸"}),
            serde_json::json!({"kind":"image","text":"data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVQI12P4z8AAAAMBAQAY3Y2wAAAAAElFTkSuQmCC"}),
            serde_json::json!({"kind":"html","text":"plain","html":"<b>plain</b>"}),
            serde_json::json!({"kind":"text","text":"x".repeat(1024*1024+1)})];
        for body in bodies {
            let kind=body["kind"].as_str().unwrap().to_owned();
            let id=upload(&host,&desktop,body);
            assert_eq!(finish(&host,&other,&id).error.unwrap().code,WireErrorCode::NotFound);
            let response=finish(&host,&desktop,&id);
            assert!(response.error.is_none(),"{kind}: {:?}",response.error);
            assert_eq!(response.result.unwrap()["performed"],true);
        }
        host.history.privacy().set_session(dzc_core::api::PrivacySessionCommand::On{duration_ms:None},crate::router::now_ms().unwrap()).unwrap();
        assert!(begin(&host,&desktop,false).result.unwrap().get("capture_id").is_none());
        let id=upload(&host,&desktop,serde_json::json!({"kind":"text","text":"active private session emoji"}));
        assert_eq!(finish(&host,&desktop,&id).result.unwrap()["performed"],true);
        assert_eq!(actions.copied.lock().unwrap().len(),5);
        assert_eq!(actions.pastes.load(std::sync::atomic::Ordering::SeqCst),5);
        assert!(host.history.query(&dzc_core::api::HistoryQuery{limit:20,..Default::default()}).unwrap().is_empty());
        let id=upload(&host,&desktop,serde_json::json!({"kind":"image","text":"/synthetic/forbidden/local-file.png"}));
        assert_eq!(finish(&host,&desktop,&id).error.unwrap().code,WireErrorCode::InvalidRequest);
        let id=upload(&host,&desktop,serde_json::json!({"kind":"text","text":"stale generated upload"}));
        host.history.privacy().set_session(dzc_core::api::PrivacySessionCommand::Off,crate::router::now_ms().unwrap()).unwrap();
        assert!(finish(&host,&desktop,&id).error.is_some());
        assert_eq!(actions.copied.lock().unwrap().len(),5);
    }
}
