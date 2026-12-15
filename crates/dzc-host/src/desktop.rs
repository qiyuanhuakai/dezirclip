//! Explicitly granted Desktop hydration. Surface and MCP never enter this path.
use crate::{Host, Session};
use dzc_core::api::{self, PrivacyReadPermit};
use dzc_protocol::wire::*;
use serde::Serialize;
use serde_json::Value;
use std::{sync::{Arc,Mutex,atomic::{AtomicBool,Ordering}}, time::{Duration, Instant}};
use base64::Engine;

const MAX_BYTES: usize = 32 * 1024 * 1024;
const CHUNK_BYTES: usize = 192 * 1024;
const MAX_INLINE_BYTES: usize = 32 * 1024;
const INLINE_SNAPSHOT_ID: &str = "00000000000000000000000000000000";
struct Snapshot { id: String, owner: String, epoch: u64, expires: Instant, bytes: Vec<u8> }
#[derive(Default)]
pub(crate) struct Snapshots(Arc<Mutex<Vec<Snapshot>>>,Arc<AtomicBool>);
impl Snapshots {
    pub(crate) fn clear(&self) -> Result<(), WireErrorCode> {
        self.0.lock().map_err(|_| WireErrorCode::Unavailable)?.clear();
        Ok(())
    }
    pub(crate) fn disconnect(&self, owner: &str) {
        if let Ok(mut snapshots) = self.0.lock() {
            snapshots.retain(|snapshot| snapshot.owner != owner);
        }
    }

    fn store(&self, owner: &Session, state: RuntimeState, value: &impl Serialize) -> Result<BodySnapshot, WireErrorCode> {
        let bytes = serde_json::to_vec(value).map_err(|_| WireErrorCode::Internal)?;
        if bytes.len() > MAX_BYTES { return Err(WireErrorCode::FrameTooLarge); }
        if owner.inline_snapshots && bytes.len() <= MAX_INLINE_BYTES {
            // Keep the encoding identical to the chunked path so the client checks the
            // same body bytes against the same result schema.
            return Ok(BodySnapshot {
                snapshot_id: INLINE_SNAPSHOT_ID.into(),
                total_bytes: bytes.len() as u32,
                inline_json: Some(String::from_utf8(bytes).map_err(|_| WireErrorCode::Internal)?),
                state,
            });
        }
        let mut snapshots = self.0.lock().map_err(|_| WireErrorCode::Unavailable)?;
        snapshots.retain(|snapshot| snapshot.expires > Instant::now() && snapshot.epoch == state.privacy_epoch);
        if snapshots.len() >= 4 || snapshots.iter().map(|snapshot| snapshot.bytes.len()).sum::<usize>().saturating_add(bytes.len()) > MAX_BYTES {
            return Err(WireErrorCode::Busy);
        }
        let id = uuid::Uuid::new_v4().simple().to_string();
        let total_bytes = bytes.len() as u32;
        snapshots.push(Snapshot { id: id.clone(), owner: owner.id().into(), epoch: state.privacy_epoch, expires: Instant::now() + Duration::from_secs(5), bytes });
        if !self.1.swap(true,Ordering::AcqRel) {
            let storage=self.0.clone();
            let running=self.1.clone();
            if std::thread::Builder::new().name("dzc-snapshot-expiry".into()).spawn(move||loop {
                let delay={
                    let Ok(mut snapshots)=storage.lock() else {running.store(false,Ordering::Release);return;};
                    let now=Instant::now();
                    snapshots.retain(|snapshot|snapshot.expires>now);
                    let Some(expires)=snapshots.iter().map(|snapshot|snapshot.expires).min() else {
                        running.store(false,Ordering::Release);return;
                    };
                    expires.saturating_duration_since(now)
                };
                std::thread::sleep(delay);
            }).is_err() {
                self.1.store(false,Ordering::Release);
                snapshots.retain(|snapshot|snapshot.id!=id);
                return Err(WireErrorCode::Unavailable);
            }
        }
        Ok(BodySnapshot { snapshot_id: id, total_bytes, state, inline_json: None })
    }
    fn read(&self, owner: &Session, state: RuntimeState, request: SnapshotReadParams) -> Result<SnapshotChunk, WireErrorCode> {
        if request.service_instance_id != state.service_instance_id || request.expected_epoch != state.privacy_epoch { return Err(WireErrorCode::PrivacyBlocked); }
        let mut snapshots = self.0.lock().map_err(|_| WireErrorCode::Unavailable)?;
        snapshots.retain(|snapshot| snapshot.expires > Instant::now() && snapshot.epoch == state.privacy_epoch);
        let index = snapshots.iter().position(|snapshot| snapshot.id == request.snapshot_id && snapshot.owner == owner.id()).ok_or(WireErrorCode::NotFound)?;
        let snapshot = &snapshots[index];
        let start = request.offset as usize;
        if start > snapshot.bytes.len() { return Err(WireErrorCode::InvalidRequest); }
        let end = start.saturating_add(CHUNK_BYTES).min(snapshot.bytes.len());
        let chunk = SnapshotChunk { data_base64: base64::engine::general_purpose::STANDARD.encode(&snapshot.bytes[start..end]),
            offset: request.offset, next_offset: end as u32, finished: end == snapshot.bytes.len(), state };
        if chunk.finished { snapshots.remove(index); }
        Ok(chunk)
    }
}

fn blocked<T>(_: T) -> WireErrorCode { WireErrorCode::PrivacyBlocked }
fn value<T: Serialize>(schema: &str, result: T) -> Result<Value, WireErrorCode> {
    let result = serde_json::to_value(result).map_err(|_| WireErrorCode::Internal)?;
    dzc_protocol::wire::validate(schema, &result).map_err(|_| WireErrorCode::Internal)?;
    Ok(result)
}
// Older Mac builds guessed the writer from the frontmost application. Apply
// the same filter to full desktop entries and the summaries used by both
// quick-paste layouts, without rewriting the saved record.
pub(crate) fn history_source(label: String, app_path: Option<&str>) -> String {
    if cfg!(target_os = "macos") && !mac_source_is_local(&label, app_path) {
        return String::new();
    }
    label
}

fn mac_source_is_local(label: &str, app_path: Option<&str>) -> bool {
    app_path.is_none() && (label == "Manual" || dzc_platform::apps::is_builtin_source(label))
}

pub(crate) fn entry(mut entry: api::ClipboardEntry, compact: bool) -> DesktopEntry {
    let source = history_source(entry.source_app, entry.source_app_path.as_deref());
    if compact {
        if matches!(entry.content_type.as_str(), "text" | "code" | "url" | "rich_text") {
            entry.content = entry.content.chars().take(2000).collect();
            entry.preview = entry.preview.chars().take(500).collect();
        }
        // Full resource representations have their own explicit getter. List
        // metadata must not accumulate HTML or image bodies across 150 rows.
        if matches!(entry.content_type.as_str(), "image" | "html") || entry.html_content.is_some() {
            entry.content.clear();
            entry.html_content = None;
        }
        entry.ocr_text = None;
    }
    DesktopEntry { id: entry.id, content_type: entry.content_type, content: entry.content, html_content: entry.html_content,
        source_app: source.chars().take(256).collect(), timestamp: entry.timestamp, preview: entry.preview,
        is_pinned: entry.is_pinned, tags: entry.tags, use_count: i64::from(entry.use_count), is_external: false,
        pinned_order: entry.pinned_order, file_preview_exists: entry.file_preview_exists, content_kinds: entry.content_kinds,
        ocr_text: entry.ocr_text, ocr_status: entry.ocr_status }
}

impl Host {
    /// An embedded adapter owns the caller's window context. The local Host
    /// provides its selected repository and RAM history as one pair.
    pub fn embedded_history_page(
        &self, query: api::DesktopHistoryQuery<'_>, limit: i32,
    ) -> Result<Vec<api::ClipboardEntry>, api::DesktopHistoryError> {
        self.history.embedded_history_page(&self.session, query, limit)
    }

    pub fn embedded_capture_entry(&self, id: i64) -> Result<Option<api::ClipboardEntry>, api::DesktopHistoryError> {
        self.history.embedded_capture_entry(&self.session, id)
    }

    /// Read through the same repositories and privacy permits as the framed Desktop route.
    pub fn embedded_preview_entry(&self, request: &DesktopEntryParams) -> Result<api::ClipboardEntry, WireErrorCode> {
        if request.service_instance_id != self.instance_id() {
            return Err(WireErrorCode::PrivacyBlocked);
        }
        let now = crate::router::now_ms()?;
        let permit = self.preview_permit(request, now).map_err(crate::router::privacy_error)?;
        let row = self.read_preview_entry(request, &permit, now).map_err(crate::router::privacy_error)?
            .ok_or(WireErrorCode::NotFound)?;
        self.history.privacy().check_read(&permit, crate::router::now_ms()?).map_err(crate::router::privacy_error)?;
        Ok(row)
    }

    #[cfg(any(target_os = "linux", target_os = "windows"))]
    pub fn embedded_source_icon(&self, request: &DesktopEntryParams) -> Result<SourceAppIcon, WireErrorCode> {
        if self.mode != HostMode::Embedded || self.is_stopping() {
            return Err(WireErrorCode::Unavailable);
        }
        if request.service_instance_id != self.instance_id() {
            return Err(WireErrorCode::PrivacyBlocked);
        }
        let now = crate::router::now_ms()?;
        let permit = self.preview_permit(request, now).map_err(blocked)?;
        self.source_icon(request, &permit, now)
    }

    fn resource_entry(&self, id: i64, permit: &PrivacyReadPermit, now: i64) -> Result<api::ClipboardEntry, WireErrorCode> {
        if id < 0 {
            let entries = self.session.lock().map_err(|_| WireErrorCode::Unavailable)?;
            let entry = entries.iter().find(|entry| entry.id == id).ok_or(WireErrorCode::NotFound)?;
            self.history.authorize_session_entry(entry, permit, now).map_err(blocked)
        } else {
            self.history.get_entry_authorized(id, permit, now).map_err(blocked)?.ok_or(WireErrorCode::NotFound)
        }
    }

    fn source_icon(&self, request: &DesktopEntryParams, permit: &PrivacyReadPermit, now: i64) -> Result<SourceAppIcon, WireErrorCode> {
        if request.reveal || request.thumbnail_dimension.is_some() {
            return Err(WireErrorCode::InvalidRequest);
        }
        let row = self.resource_entry(request.id, permit, now)?;
        #[cfg(target_os = "macos")]
        let src = if row.source_app_path.is_none() { dzc_platform::apps::builtin_source_icon(&row.source_app) } else { None };
        #[cfg(not(target_os = "macos"))]
        let src = if let Some(icon) = dzc_platform::apps::builtin_source_icon(&row.source_app) {
            Some(icon)
        } else {
            #[cfg(target_os = "linux")]
            let icon = dzc_platform::apps::history_source_app_icon(row.source_app_path.as_deref(), Some(&row.source_app));
            #[cfg(target_os = "windows")]
            let icon = row.source_app_path.map_or(Ok(None), dzc_platform::apps::get_source_app_icon);
            icon.map_err(|_| WireErrorCode::Unavailable)?
        };
        self.history.privacy().check_read(permit, crate::router::now_ms()?).map_err(blocked)?;
        Ok(SourceAppIcon { src })
    }

    fn preview_permit(&self, request: &DesktopEntryParams, now: i64) -> api::PrivacyResult<PrivacyReadPermit> {
        let access = if request.reveal { api::SensitiveAccess::ExplicitUserAction } else { api::SensitiveAccess::Denied };
        self.history.privacy().authorize_read(
            api::PrivacyAccessIntent::InteractiveRead, access, Some(request.expected_epoch), now,
        )
    }

    fn read_preview_entry(
        &self, request: &DesktopEntryParams, permit: &PrivacyReadPermit, now: i64,
    ) -> api::PrivacyResult<Option<api::ClipboardEntry>> {
        let video_frame = request.include_video_frame.unwrap_or(false);
        let mut row = if request.id < 0 {
            let row = self.session.lock().map_err(|_| api::PrivacyError::PrivacyStateUnavailable)?
                .iter().find(|row| row.id == request.id).cloned();
            row.map(|row| match request.thumbnail_dimension {
                Some(maximum) => self.history.session_entry_thumbnail_authorized(&row, permit, now, maximum, video_frame),
                None => self.history.session_entry_for_preview_authorized(&row, permit, now),
            }).transpose()?
        } else {
            match request.thumbnail_dimension {
                Some(maximum) => self.history.get_entry_thumbnail_authorized(request.id, permit, now, maximum, video_frame),
                None => self.history.get_entry_for_preview_authorized(request.id, permit, now),
            }?
        };
        if let Some(row) = row.as_mut().filter(|_| request.omit_ocr_text == Some(true)) {
            row.ocr_text = None;
        }
        Ok(row)
    }

    pub fn tag_page_owned(&self, request: DesktopTagPageParams) -> Result<DesktopTagItemsPage, WireErrorCode> {
        value("DesktopTagPageParams", &request)?;
        if request.service_instance_id != self.snapshot()?.service_instance_id { return Err(WireErrorCode::PrivacyBlocked); }
        let now = crate::router::now_ms()?;
        let permit = self.history.privacy().authorize_read(api::PrivacyAccessIntent::InteractiveRead,
            api::SensitiveAccess::Denied, Some(request.expected_epoch), now).map_err(blocked)?;
        let page = self.history.tag_page_with_kind(&request.tag, &request.query, &request.sort_by,
            usize::from(request.limit), request.offset as usize, request.kind.as_deref()).map_err(|_| WireErrorCode::Unavailable)?;
        let items = self.history.entries_metadata_for_gui(&page.items, true, now).map_err(blocked)?;
        let result = DesktopTagItemsPage { items: items.into_iter().map(|row| entry(row, true)).collect(),
            total: page.total as u64, has_more: page.has_more, next_offset: page.next_offset.map(|offset| offset as u32) };
        self.history.privacy().check_read(&permit, crate::router::now_ms()?).map_err(blocked)?;
        value("DesktopTagItemsPage", &result)?;
        Ok(result)
    }

    pub(crate) fn desktop_tag_page(&self, session: &Session, parameters: Value) -> Result<Value, WireErrorCode> {
        let request: DesktopTagPageParams = serde_json::from_value(parameters).map_err(|_| WireErrorCode::InvalidRequest)?;
        self.desktop_permission(session, &request.service_instance_id)?;
        let permit = self.history.privacy().authorize_read(api::PrivacyAccessIntent::InteractiveRead,
            api::SensitiveAccess::Denied, Some(request.expected_epoch), crate::router::now_ms()?).map_err(blocked)?;
        let result = self.tag_page_owned(request)?;
        self.history.privacy().check_read(&permit, crate::router::now_ms()?).map_err(blocked)?;
        self.authorized_snapshot(session, &permit, &result)
    }

    pub(crate) fn desktop(&self, session: &Session, method: Method, parameters: Value) -> Result<Value, WireErrorCode> {
        session.require(Permission::DesktopHistory)?;
        if session.role() != ClientRole::Desktop { return Err(WireErrorCode::PermissionDenied); }
        let now = crate::router::now_ms()?;
        if method == Method::DesktopSnapshotRead {
            let request: SnapshotReadParams = serde_json::from_value(parameters).map_err(|_| WireErrorCode::InvalidRequest)?;
            let permit = self.history.privacy().authorize_read(api::PrivacyAccessIntent::InteractiveRead, api::SensitiveAccess::Denied, Some(request.expected_epoch), now).map_err(blocked)?;
            let chunk = self.snapshots.read(session, self.snapshot()?, request)?;
            self.history.privacy().check_read(&permit, crate::router::now_ms()?).map_err(blocked)?;
            return value("SnapshotChunk", chunk);
        }
        if method == Method::DesktopHistoryPage {
            let page: DesktopPageParams = serde_json::from_value(parameters).map_err(|_| WireErrorCode::InvalidRequest)?;
            let permit = self.history.privacy().authorize_read(api::PrivacyAccessIntent::InteractiveRead, api::SensitiveAccess::Denied, None, now).map_err(blocked)?;
            let entries = self.desktop_page(page, &permit, now)?;
            let entries = DesktopEntries { entries: entries.into_iter().map(|row| entry(row, true)).collect() };
            value("DesktopEntries", &entries)?;
            self.history.privacy().check_read(&permit, crate::router::now_ms()?).map_err(blocked)?;
            return self.authorized_snapshot(session, &permit, &entries);
        }
        let request: DesktopEntryParams = serde_json::from_value(parameters).map_err(|_| WireErrorCode::InvalidRequest)?;
        if request.service_instance_id != self.snapshot()?.service_instance_id { return Err(WireErrorCode::PrivacyBlocked); }
        let permit = self.preview_permit(&request, now).map_err(blocked)?;
        if method == Method::DesktopHistorySourceIcon {
            let icon = self.source_icon(&request, &permit, now)?;
            value("SourceAppIcon", &icon)?;
            return self.authorized_snapshot(session, &permit, &icon);
        }
        if method == Method::DesktopHistoryLocalVideo {
            if request.reveal || request.thumbnail_dimension.is_some() {
                return Err(WireErrorCode::InvalidRequest);
            }
            let before = self.snapshot()?;
            let row = self.resource_entry(request.id, &permit, now)?;
            let path = dzc_core::media_preview::local_video_path(&row).ok_or(WireErrorCode::NotFound)?;
            dzc_platform::local_file::open_preview_file(&path).ok_or(WireErrorCode::NotFound)?;
            self.history.privacy().check_read(&permit, crate::router::now_ms()?).map_err(blocked)?;
            let state = self.snapshot()?;
            if state.history_revision != before.history_revision || state.privacy_epoch != before.privacy_epoch {
                return Err(WireErrorCode::PrivacyBlocked);
            }
            return value("LocalVideoSource", LocalVideoSource {
                path: path.into_os_string().into_string().map_err(|_| WireErrorCode::NotFound)?,
                state,
            });
        }
        let row = self.read_preview_entry(&request, &permit, now).map_err(blocked)?.ok_or(WireErrorCode::NotFound)?;
        let row = entry(row, false);
        value("DesktopEntry", &row)?;
        self.history.privacy().check_read(&permit, crate::router::now_ms()?).map_err(blocked)?;
        self.authorized_snapshot(session, &permit, &row)
    }

    pub(crate) fn authorized_snapshot(&self,session:&Session,permit:&PrivacyReadPermit,result:&impl Serialize)->Result<Value,WireErrorCode> {
        let state=self.snapshot()?;
        if state.privacy_epoch!=permit.epoch() {return Err(WireErrorCode::PrivacyBlocked);}
        value("BodySnapshot",self.snapshots.store(session,state,result)?)
    }

    fn desktop_page(&self, page: DesktopPageParams, permit: &PrivacyReadPermit, now: i64) -> Result<Vec<api::ClipboardEntry>, WireErrorCode> {
        let owned_session=self.session.lock().map_err(|_|WireErrorCode::Unavailable)?;
        let original:Vec<_>=owned_session.iter().cloned().collect();
        let mut session=self.history.entries_metadata_for_gui(&original,true,now).map_err(blocked)?;
        session.retain(|entry|page.kind.as_ref().is_none_or(|kind|kind==&entry.content_type));
        if let Some(query) = page.query.as_deref().filter(|query| !query.is_empty()) {
            let restricted = self.history.privacy().authorize_read(api::PrivacyAccessIntent::RestrictedSummary, api::SensitiveAccess::Denied, Some(permit.epoch()), now).map_err(blocked)?;
            let found = self.history.search_summaries_for_session_authorized(&original, &api::SearchRequest { query: query.into(), mode: api::SummarySearchMode::Contains,
                page: api::SummaryQuery {limit:1000, offset:0, kind:page.kind.clone(), tag:None, pinned:false} }, &restricted, now).map_err(blocked)?;
            session.retain(|entry| found.entries.iter().any(|summary| summary.id == entry.id));
        }
        drop(owned_session);
        let start = page.offset.saturating_sub(session.len() as u32);
        let rows = self.history.query(&api::HistoryQuery { limit:i32::from(page.limit) + session.len() as i32, offset:start as i32,metadata:true,
            kind:page.kind.as_deref(), search:page.query.as_deref().filter(|query| !query.is_empty()).map(|query| (query,api::HistorySearchMode::Contains)),
            exclude_sensitive:page.query.is_some(), ..Default::default() }).map_err(|_| WireErrorCode::Unavailable)?;
        let mut rows=self.history.entries_metadata_for_gui(&rows,true,now).map_err(blocked)?;
        rows.append(&mut session);
        rows.sort_by(|a,b| b.is_pinned.cmp(&a.is_pinned).then_with(||b.pinned_order.cmp(&a.pinned_order)).then_with(||b.timestamp.cmp(&a.timestamp)).then_with(||b.id.cmp(&a.id)));
        Ok(rows.into_iter().skip((page.offset-start) as usize).take(page.limit as usize).collect())
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn mac_history_source_is_consistent_in_desktop_and_quick_paste() {
        assert!(mac_source_is_local("Manual", None));
        assert!(mac_source_is_local("DezirClip Screenshot", None));
        assert!(!mac_source_is_local("Manual", Some("com.example.writer")));
        assert!(!mac_source_is_local("Previous frontmost app", None));
        let old = "Previous frontmost app";
        let record = serde_json::from_value(serde_json::json!({
            "id": 4, "content_type": "text", "content": "sample", "preview": "sample",
            "source_app": old, "source_app_path": "com.example.writer", "timestamp": 1,
            "is_pinned": false, "tags": []
        })).unwrap();
        let quick = crate::router::summary(api::EntrySummary {
            id: 4, kind: "text".into(), preview: None, tags: vec![], pinned: false,
            timestamp: 1, source_app: old.into(),
        });
        let expected = if cfg!(target_os = "macos") { "" } else { old };
        assert_eq!(entry(record, true).source_app, expected);
        assert_eq!(quick.source_app, expected);
    }

    fn session(host:&Host,role:ClientRole,granted:bool)->Session {
        let grant=granted.then(||host.grants().issue_control(role).unwrap());
        host.hello(HelloParams{protocol_version:dzc_protocol::wire::VERSION,client_version:"synthetic".into(),client_role:role,
            capabilities:vec![],required_capabilities:vec![],grant:grant.map(|grant|grant.token().into())}).unwrap().0
    }
    fn call(host:&Host,session:&Session,method:Method,parameters:Value)->Response {
        host.dispatch(session,Request{request_id:"synthetic-desktop".into(),method,params:parameters})
    }
    fn insert(host:&Host,text:&str,protected:bool)->i64 {
        let entry=serde_json::from_value(serde_json::json!({"id":0,"content_type":"text","content":text,"preview":text,"source_app":"Synthetic","source_app_path":"/synthetic/private/process.exe","timestamp":1,"is_pinned":false,"tags":if protected {vec!["sensitive"]} else {vec![]}})).unwrap();
        host.history.save(&entry,None).unwrap()
    }
    fn get(host:&Host,session:&Session,id:i64,reveal:bool)->Response {
        let state=host.snapshot().unwrap();
        call(host,session,Method::DesktopHistoryGet,serde_json::json!({"id":id,"reveal":reveal,"expected_epoch":state.privacy_epoch,"service_instance_id":state.service_instance_id}))
    }
    #[test]
    fn inline_snapshot_requires_permission_and_preserves_large_snapshot_fallback() {
        let host = crate::fixtures::synthetic_host();
        let id = insert(&host, "synthetic UTF-8 fixture 示例", false);
        let mut hello = HelloParams {
            protocol_version: dzc_protocol::wire::VERSION, client_version: "synthetic".into(),
            client_role: ClientRole::Desktop, capabilities: vec!["desktop.inline_snapshot".into()],
            required_capabilities: vec![], grant: None,
        };
        let ungranted = host.hello(hello.clone()).unwrap().0;
        assert_eq!(get(&host, &ungranted, id, false).error.unwrap().code, WireErrorCode::PermissionDenied);
        hello.grant = Some(host.grants().issue_control(ClientRole::Desktop).unwrap().token().into());
        let owner = host.hello(hello).unwrap().0;
        let descriptor: BodySnapshot = serde_json::from_value(get(&host, &owner, id, false).result.unwrap()).unwrap();
        let body = descriptor.inline_json.unwrap();
        assert_eq!(descriptor.snapshot_id, INLINE_SNAPSHOT_ID);
        assert_eq!(descriptor.total_bytes as usize, body.len());
        assert_eq!(descriptor.state, host.snapshot().unwrap());
        let item = dzc_protocol::wire::decode::<DesktopEntry>("DesktopEntry", body.as_bytes()).unwrap();
        assert_eq!(item.id, id);

        let legacy = session(&host, ClientRole::Desktop, true);
        let old: BodySnapshot = serde_json::from_value(get(&host, &legacy, id, false).result.unwrap()).unwrap();
        assert!(old.inline_json.is_none());
        let large = host.snapshots.store(&owner, descriptor.state, &"x".repeat(MAX_INLINE_BYTES)).unwrap();
        assert!(large.inline_json.is_none());
        assert_ne!(large.snapshot_id, INLINE_SNAPSHOT_ID);
    }
    #[test]
    fn tag_pages_are_owner_scoped_metadata_and_keep_content_search_private() {
        let host = crate::fixtures::synthetic_host();
        let ordinary = insert(&host, "ordinary searchable tag text", false);
        host.history.update_entry_tags(ordinary, vec!["work".into()]).unwrap();
        let protected = insert(&host, "private tag secret", true);
        host.history.update_entry_tags(protected, vec!["work".into(), "sensitive".into()]).unwrap();
        let state = host.snapshot().unwrap();
        let request = DesktopTagPageParams { tag: "work".into(), query: String::new(), sort_by: "time".into(), kind: None,
            limit: 1, offset: 0, service_instance_id: state.service_instance_id.clone(), expected_epoch: state.privacy_epoch };
        for role in [ClientRole::Desktop, ClientRole::Surface, ClientRole::Mcp, ClientRole::Cli] {
            let ungranted = session(&host, role, false);
            assert_eq!(call(&host, &ungranted, Method::DesktopTagsPage, serde_json::to_value(&request).unwrap()).error.unwrap().code, WireErrorCode::PermissionDenied);
        }
        let desktop = session(&host, ClientRole::Desktop, true);
        let descriptor: BodySnapshot = serde_json::from_value(call(&host, &desktop, Method::DesktopTagsPage, serde_json::to_value(&request).unwrap()).result.unwrap()).unwrap();
        let chunk = host.snapshots.read(&desktop, state.clone(), SnapshotReadParams { snapshot_id: descriptor.snapshot_id,
            offset: 0, expected_epoch: state.privacy_epoch, service_instance_id: state.service_instance_id.clone() }).unwrap();
        let bytes = base64::engine::general_purpose::STANDARD.decode(chunk.data_base64).unwrap();
        let page: DesktopTagItemsPage = serde_json::from_slice(&bytes).unwrap();
        assert_eq!(page.total, 2);
        assert!(page.has_more);
        assert_eq!(page.next_offset, Some(1));
        assert_eq!(page.items[0].id, protected);
        assert!(page.items[0].content.is_empty() && page.items[0].preview.is_empty());
        assert!(!String::from_utf8(bytes).unwrap().contains("private tag secret"));
        let mut query = request.clone(); query.query = "searchable".into();
        let ordinary_page = host.tag_page_owned(query.clone()).unwrap();
        assert_eq!(ordinary_page.total, 1);
        assert_eq!(ordinary_page.items[0].id, ordinary);
        assert!(ordinary_page.items[0].preview.contains("ordinary searchable"));
        query.query = "private tag secret".into();
        assert_eq!(host.tag_page_owned(query).unwrap().total, 0);
        let mut typed = request.clone();
        typed.kind = Some("image".into());
        let typed = host.tag_page_owned(typed).unwrap();
        assert_eq!(typed.total, 0);
        assert!(typed.items.is_empty() && !typed.has_more);
        let mut stale = request.clone(); stale.service_instance_id = "replaced-owner".into();
        assert_eq!(host.tag_page_owned(stale).unwrap_err(), WireErrorCode::PrivacyBlocked);
        let mut stale = request; stale.expected_epoch += 1;
        assert_eq!(host.tag_page_owned(stale).unwrap_err(), WireErrorCode::PrivacyBlocked);
    }
    #[test]
    fn desktop_grants_do_not_follow_claimed_roles_or_cli_control_and_sensitive_reveal_is_explicit() {
        let host=crate::fixtures::synthetic_host();
        let id=insert(&host,"synthetic protected body",true);
        for role in [ClientRole::Desktop,ClientRole::Surface,ClientRole::Mcp,ClientRole::Cli] {
            assert_eq!(get(&host,&session(&host,role,false),id,true).error.unwrap().code,WireErrorCode::PermissionDenied);
        }
        assert_eq!(get(&host,&session(&host,ClientRole::Cli,true),id,true).error.unwrap().code,WireErrorCode::PermissionDenied);
        let desktop=session(&host,ClientRole::Desktop,true);
        assert_eq!(get(&host,&desktop,id,false).error.unwrap().code,WireErrorCode::NotFound);
        let snapshot:BodySnapshot=serde_json::from_value(get(&host,&desktop,id,true).result.unwrap()).unwrap();
        let chunk=host.snapshots.read(&desktop,host.snapshot().unwrap(),SnapshotReadParams{snapshot_id:snapshot.snapshot_id,offset:0,
            expected_epoch:snapshot.state.privacy_epoch,service_instance_id:snapshot.state.service_instance_id}).unwrap();
        let bytes=base64::engine::general_purpose::STANDARD.decode(chunk.data_base64).unwrap();
        let entry:Value=serde_json::from_slice(&bytes).unwrap();
        assert_eq!(entry["content"],"synthetic protected body");
        assert!(entry.get("source_app_path").is_none());
        assert!(!String::from_utf8(bytes).unwrap().contains("process.exe"));
    }
    #[cfg(any(target_os = "linux", target_os = "windows"))]
    #[test]
    fn source_icons_require_desktop_authority_and_never_reveal_protected_rows_or_paths() {
        let host = crate::fixtures::synthetic_host();
        let ordinary = insert(&host, "ordinary icon fixture", false);
        let sensitive = insert(&host, "protected icon fixture", true);
        let desktop = session(&host, ClientRole::Desktop, true);
        let cli = session(&host, ClientRole::Cli, true);
        let state = host.snapshot().unwrap();
        let params = |id, reveal| serde_json::json!({
            "id": id, "reveal": reveal, "expected_epoch": state.privacy_epoch,
            "service_instance_id": state.service_instance_id
        });
        assert_eq!(call(&host, &cli, Method::DesktopHistorySourceIcon, params(ordinary, false)).error.unwrap().code, WireErrorCode::PermissionDenied);
        assert_eq!(call(&host, &desktop, Method::DesktopHistorySourceIcon, params(sensitive, false)).error.unwrap().code, WireErrorCode::NotFound);
        assert_eq!(call(&host, &desktop, Method::DesktopHistorySourceIcon, params(sensitive, true)).error.unwrap().code, WireErrorCode::InvalidRequest);
        let response = call(&host, &desktop, Method::DesktopHistorySourceIcon, params(ordinary, false));
        let snapshot: BodySnapshot = serde_json::from_value(response.result.unwrap()).unwrap();
        let chunk = host.snapshots.read(&desktop, state.clone(), SnapshotReadParams {
            snapshot_id: snapshot.snapshot_id, offset: 0,
            expected_epoch: state.privacy_epoch, service_instance_id: state.service_instance_id.clone()
        }).unwrap();
        let bytes = base64::engine::general_purpose::STANDARD.decode(chunk.data_base64).unwrap();
        assert_eq!(serde_json::from_slice::<Value>(&bytes).unwrap(), serde_json::json!({"src": null}));
        let mut stale = params(ordinary, false);
        stale["expected_epoch"] = serde_json::json!(state.privacy_epoch + 1);
        assert_eq!(call(&host, &desktop, Method::DesktopHistorySourceIcon, stale).error.unwrap().code, WireErrorCode::PrivacyBlocked);
    }

    #[test]
    fn completed_snapshots_release_quota_while_incomplete_snapshots_remain_bounded() {
        let host=crate::fixtures::synthetic_host();
        let desktop=session(&host,ClientRole::Desktop,true);
        let id=insert(&host,"ordinary completed snapshot",false);
        for _ in 0..5 {
            let descriptor:BodySnapshot=serde_json::from_value(get(&host,&desktop,id,false).result.unwrap()).unwrap();
            let request=SnapshotReadParams{snapshot_id:descriptor.snapshot_id,offset:0,
                expected_epoch:descriptor.state.privacy_epoch,service_instance_id:descriptor.state.service_instance_id};
            let response=call(&host,&desktop,Method::DesktopSnapshotRead,serde_json::to_value(&request).unwrap());
            let chunk:SnapshotChunk=serde_json::from_value(response.result.unwrap()).unwrap();
            assert!(chunk.finished);
            assert!(host.snapshots.0.lock().unwrap().is_empty());
            assert_eq!(call(&host,&desktop,Method::DesktopSnapshotRead,serde_json::to_value(request).unwrap()).error.unwrap().code,WireErrorCode::NotFound);
        }
        let large="x".repeat(CHUNK_BYTES+1);
        for _ in 0..4 {
            let descriptor=host.snapshots.store(&desktop,host.snapshot().unwrap(),&large).unwrap();
            let chunk=host.snapshots.read(&desktop,host.snapshot().unwrap(),SnapshotReadParams{snapshot_id:descriptor.snapshot_id,offset:0,
                expected_epoch:descriptor.state.privacy_epoch,service_instance_id:descriptor.state.service_instance_id}).unwrap();
            assert!(!chunk.finished);
        }
        assert_eq!(host.snapshots.0.lock().unwrap().len(),4);
        assert_eq!(host.snapshots.store(&desktop,host.snapshot().unwrap(),&"still bounded").unwrap_err(),WireErrorCode::Busy);
    }
    #[test]
    fn snapshots_are_bound_to_connection_instance_epoch_expiry_and_total_budget() {
        let host=crate::fixtures::synthetic_host();
        let desktop=session(&host,ClientRole::Desktop,true);
        let other=session(&host,ClientRole::Desktop,true);
        let id=insert(&host,"ordinary synthetic",false);
        let descriptor:BodySnapshot=serde_json::from_value(get(&host,&desktop,id,false).result.unwrap()).unwrap();
        let request=SnapshotReadParams{snapshot_id:descriptor.snapshot_id.clone(),offset:0,expected_epoch:descriptor.state.privacy_epoch,service_instance_id:descriptor.state.service_instance_id.clone()};
        assert_eq!(host.snapshots.read(&other,host.snapshot().unwrap(),request.clone()).unwrap_err(),WireErrorCode::NotFound);
        let mut changed=request.clone();changed.service_instance_id="another-instance".into();
        assert_eq!(host.snapshots.read(&desktop,host.snapshot().unwrap(),changed).unwrap_err(),WireErrorCode::PrivacyBlocked);
        host.history.privacy().toggle(crate::router::now_ms().unwrap()).unwrap();
        assert_eq!(call(&host,&desktop,Method::DesktopSnapshotRead,serde_json::to_value(request).unwrap()).error.unwrap().code,WireErrorCode::PrivacyBlocked);
        assert!(host.snapshots.0.lock().unwrap().is_empty());
        let descriptor=host.snapshots.store(&desktop,host.snapshot().unwrap(),&"expired").unwrap();
        host.snapshots.0.lock().unwrap()[0].expires=Instant::now()-Duration::from_secs(1);
        assert_eq!(host.snapshots.read(&desktop,host.snapshot().unwrap(),SnapshotReadParams{snapshot_id:descriptor.snapshot_id,offset:0,expected_epoch:descriptor.state.privacy_epoch,service_instance_id:descriptor.state.service_instance_id}).unwrap_err(),WireErrorCode::NotFound);
        let bytes="x".repeat(9*1024*1024);
        for _ in 0..3 {host.snapshots.store(&desktop,host.snapshot().unwrap(),&bytes).unwrap();}
        assert_eq!(host.snapshots.store(&desktop,host.snapshot().unwrap(),&bytes).unwrap_err(),WireErrorCode::Busy);
        assert_eq!(host.snapshots.store(&desktop,host.snapshot().unwrap(),&"x".repeat(MAX_BYTES+1)).unwrap_err(),WireErrorCode::FrameTooLarge);
    }
}
