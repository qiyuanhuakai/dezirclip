// Clipboard operations module
use crate::app::ipc_host::public_code;
use crate::app_state::SettingsState;
use dzc_core::{api::{HistoryService, PrivacyAccessIntent, SensitiveAccess}, ports::ClipboardPayload};
use dzc_host::PasteHistoryChange;
use crate::error::{AppError, AppResult};
use crate::infrastructure::surface_focus::Target;
use base64::{engine::general_purpose, Engine as _};
use chrono::Utc;
#[cfg(target_os = "windows")]
use regex::Regex;
use std::collections::hash_map::DefaultHasher;
use std::hash::{Hash, Hasher};
use std::sync::atomic::Ordering;
use std::sync::Arc;
#[cfg(target_os = "windows")]
use std::sync::OnceLock;
use tauri::{Emitter, Manager, State};
use urlencoding::decode;

const RICH_IMAGE_FALLBACK_PREFIX: &str = "<!--TIEZ_RICH_IMAGE:";
const RICH_IMAGE_FALLBACK_SUFFIX: &str = "-->";

fn split_rich_html_and_image_fallback(html: &str) -> (String, Option<String>) {
    if let Some(start) = html.rfind(RICH_IMAGE_FALLBACK_PREFIX) {
        let marker_start = start + RICH_IMAGE_FALLBACK_PREFIX.len();
        if let Some(end_rel) = html[marker_start..].find(RICH_IMAGE_FALLBACK_SUFFIX) {
            let marker_end = marker_start + end_rel;
            let mut cleaned = String::with_capacity(html.len());
            cleaned.push_str(&html[..start]);
            cleaned.push_str(&html[marker_end + RICH_IMAGE_FALLBACK_SUFFIX.len()..]);

            let payload = html[marker_start..marker_end].trim();
            if payload.is_empty() {
                return (cleaned.trim().to_string(), None);
            }
            // Accept both data URL fallback and persisted local file path fallback.
            return (cleaned.trim().to_string(), Some(payload.to_string()));
        }
    }
    (html.to_string(), None)
}

pub fn resolve_image_bytes(content: &str) -> Option<Vec<u8>> {
    resolve_rich_image_fallback_bytes(content)
}

fn resolve_rich_image_fallback_bytes(payload: &str) -> Option<Vec<u8>> {
    let value = payload.trim();

    if value.starts_with("data:image/") {
        let b64_data = value.split(',').nth(1)?;
        if b64_data.is_empty() {
            return None;
        }
        return general_purpose::STANDARD.decode(b64_data).ok();
    }

    let path_raw = if value.starts_with("file://") {
        value.trim_start_matches("file://")
    } else {
        value
    };

    let path_without_drive_prefix =
        if path_raw.starts_with('/') && path_raw.chars().nth(2) == Some(':') {
            &path_raw[1..]
        } else {
            path_raw
        };

    let decoded_path = decode(path_without_drive_prefix)
        .map(|p| p.into_owned())
        .unwrap_or_else(|_| path_without_drive_prefix.to_string());

    if decoded_path.is_empty() {
        return None;
    }

    std::fs::read(decoded_path).ok()
}

fn convert_image_content_to_base64(content: &str) -> AppResult<String> {
    if let Some(bytes) = resolve_rich_image_fallback_bytes(content) {
        return Ok(general_purpose::STANDARD.encode(bytes));
    }

    let value = content.trim();
    if value.is_empty() {
        return Err(AppError::Validation(
            "图片内容为空，无法转换为 base64".to_string(),
        ));
    }
    if general_purpose::STANDARD.decode(value).is_ok() {
        return Ok(value.to_string());
    }

    Err(AppError::Validation(
        "无法识别图片内容，无法转换为 base64".to_string(),
    ))
}

pub fn copy_image_bytes_to_system_clipboard(bytes: Vec<u8>) -> AppResult<()> {
    let current_time = std::time::SystemTime::now()
        .duration_since(std::time::UNIX_EPOCH)
        .unwrap_or_default()
        .as_secs();
    owned_clipboard_writer()?.release_private_selection().map_err(|error|AppError::Internal(error.to_string()))?;
    let hashes = copy_image_bytes_to_clipboard(bytes, current_time)?;
    crate::LAST_APP_SET_HASH.store(hashes.0, Ordering::SeqCst);
    crate::LAST_APP_SET_HASH_ALT.store(hashes.1, Ordering::SeqCst);
    crate::LAST_APP_SET_TIMESTAMP.store(current_time, Ordering::SeqCst);
    Ok(())
}

#[tauri::command]
pub async fn import_foreground_clipboard(window: tauri::WebviewWindow, expected_privacy_epoch: u64) -> Result<bool, String> {
    #[cfg(not(target_os = "linux"))]
    {
        let _ = (window, expected_privacy_epoch);
        Err("ClipboardForegroundUnavailable".into())
    }
    #[cfg(target_os = "linux")]
    {
        if window.label() != "main" || !window.is_focused().unwrap_or(false) {
            return Err("ClipboardForegroundUnavailable".into());
        }
        let bridge = window.state::<crate::app::ipc_host::DesktopHost>().inner().clone();
        bridge.import_foreground_clipboard(window, expected_privacy_epoch).await
    }
}

#[tauri::command]
pub async fn copy_foreground_clipboard_entry(
    window: tauri::WebviewWindow,
    id: i64,
    expected_host_instance_id: Option<String>,
    expected_privacy_epoch: Option<u64>,
    paste_with_format: Option<bool>,
    paste_image_as_base64: Option<bool>,
) -> Result<(), String> {
    #[cfg(not(target_os = "linux"))]
    {
        let _ = (window, id, expected_host_instance_id, expected_privacy_epoch, paste_with_format, paste_image_as_base64);
        Err("ClipboardForegroundUnavailable".into())
    }
    #[cfg(target_os = "linux")]
    {
        deliver_foreground_entry(window, id, expected_host_instance_id, expected_privacy_epoch,
            paste_with_format, paste_image_as_base64, None).await
    }
}

#[cfg(target_os = "linux")]
async fn deliver_foreground_entry(
    window: tauri::WebviewWindow, id: i64, expected_instance: Option<String>, expected_epoch: Option<u64>,
    with_format: Option<bool>, image_as_base64: Option<bool>, derived_text: Option<String>,
) -> Result<(), String> {
    use dzc_host::wire::{DesktopCopyParams, Method};

    if id == 0 || !window.is_focused().unwrap_or(false) { return Err("ClipboardForegroundUnavailable".into()); }
    let bridge = window.state::<crate::app::ipc_host::DesktopHost>().inner().clone();
    bridge.check_instance(id, expected_instance.as_deref())?;
    let (instance, epoch) = bridge.queue_state()?;
    if expected_instance.as_ref().is_some_and(|expected| expected != &instance) {
        return Err("ClipboardHostInstanceChanged".into());
    }
    let epoch = expected_epoch.unwrap_or(epoch);
    let request = DesktopCopyParams {
        id, service_instance_id: instance.clone(), expected_epoch: epoch, reveal: false, paste: false,
        with_format, derived_text, image_as_base64, delete_after_use: None, move_to_top: None, expected_paste_target: None,
    };
    let offer = bridge.foreground_clipboard_offer(Method::DesktopClipboardOffer, request, &instance, epoch).await?;
    deliver_foreground_offer(window, bridge, instance, epoch, offer).await
}

#[tauri::command]
pub async fn try_insert_wayland_history(
    window: tauri::WebviewWindow, id: i64, expected_host_instance_id: Option<String>,
    expected_privacy_epoch: u64, paste_with_format: bool,
) -> Result<bool, String> {
    #[cfg(target_os = "linux")]
    {
        if window.label() != "main" || !dzc_platform::runtime::is_native_wayland() || id == 0 {
            return Ok(false);
        }
        let app = window.app_handle();
        let (instance, epoch) = app.state::<crate::app::ipc_host::DesktopHost>().queue_state()?;
        if expected_host_instance_id.is_some_and(|expected| expected != instance) || expected_privacy_epoch != epoch {
            return Err("ClipboardHostInstanceChanged".into());
        }
        crate::app::wayland_paste::try_insert(app, crate::app::wayland_paste::Presenter::Main,
            &instance, epoch, id, Some(paste_with_format), || Ok(())).await
    }
    #[cfg(not(target_os = "linux"))]
    {
        let _ = (window, id, expected_host_instance_id, expected_privacy_epoch, paste_with_format);
        Ok(false)
    }
}

#[tauri::command]
pub async fn paste_wayland_history_clipboard(
    window: tauri::WebviewWindow,
    expected_host_instance_id: Option<String>,
    expected_privacy_epoch: Option<u64>,
) -> Result<bool, String> {
    #[cfg(target_os = "linux")]
    {
        if window.label() != "main" || !dzc_platform::runtime::is_native_wayland() {
            return Ok(false);
        }
        let app = window.app_handle();
        let (instance, epoch) = app.state::<crate::app::ipc_host::DesktopHost>().queue_state()?;
        if expected_host_instance_id.is_some_and(|expected| expected != instance)
            || expected_privacy_epoch.is_some_and(|expected| expected != epoch)
        {
            return Ok(false);
        }
        crate::app::wayland_paste::finish(app, crate::app::wayland_paste::Presenter::Main, instance, epoch).await
    }
    #[cfg(not(target_os = "linux"))]
    {
        let _ = (window, expected_host_instance_id, expected_privacy_epoch);
        Ok(false)
    }
}

#[tauri::command]
pub async fn copy_foreground_emoji(
    window: tauri::WebviewWindow,
    content_type: String,
    content: String,
    expected_host_instance_id: String,
    expected_privacy_epoch: u64,
) -> Result<(), String> {
    #[cfg(not(target_os = "linux"))]
    {
        let _ = (window, content_type, content, expected_host_instance_id, expected_privacy_epoch);
        Err("ClipboardForegroundUnavailable".into())
    }
    #[cfg(target_os = "linux")]
    {
        use dzc_host::wire::{Method, WindowEmojiParams};

        if window.label() != "main" || !window.is_focused().unwrap_or(false) {
            return Err("ClipboardForegroundUnavailable".into());
        }
        let bridge = window.state::<crate::app::ipc_host::DesktopHost>().inner().clone();
        let request = WindowEmojiParams {
            service_instance_id: expected_host_instance_id.clone(), expected_epoch: expected_privacy_epoch,
            kind: content_type, content, paste: false,
        };
        let offer = bridge
            .foreground_clipboard_offer(
                Method::DesktopWindowEmojiOffer, request, &expected_host_instance_id, expected_privacy_epoch,
            )
            .await?;
        deliver_foreground_offer(window, bridge, expected_host_instance_id, expected_privacy_epoch, offer).await
    }
}

/// Copy a result derived by the Host from an authorized history entry.
pub(crate) async fn copy_host_result(
    window: tauri::WebviewWindow, scope: dzc_host::wire::LibraryStateParams, reveal: bool,
    method: dzc_host::wire::Method, offer_method: dzc_host::wire::Method,
    request: impl serde::Serialize,
) -> Result<(), String> {
    if window.label() != "main" || !window.is_visible().unwrap_or(false)
        || (reveal && !window.is_focused().unwrap_or(false))
    {
        return Err("ClipboardForegroundUnavailable".into());
    }
    let bridge = window.state::<crate::app::ipc_host::DesktopHost>().inner().clone();
    bridge.check_queue_state(&scope.service_instance_id, scope.expected_epoch)?;
    #[cfg(target_os = "linux")]
    if dzc_platform::runtime::is_native_wayland()
        && tauri::async_runtime::spawn_blocking(dzc_platform::runtime::needs_foreground_clipboard)
            .await.map_err(|_| "ClipboardForegroundUnavailable")?
    {
        let offer = bridge.foreground_clipboard_offer(offer_method, request, &scope.service_instance_id, scope.expected_epoch).await?;
        return deliver_foreground_offer(window, bridge, scope.service_instance_id, scope.expected_epoch, offer).await;
    }
    #[cfg(not(target_os = "linux"))]
    let _ = offer_method;
    let result: dzc_host::wire::OperationResult = bridge.call(method, request, "OperationResult").await?;
    if !result.performed { return Err("ClipboardCopyUnavailable".into()); }
    Ok(())
}

#[cfg(target_os = "linux")]
async fn deliver_foreground_offer(
    window: tauri::WebviewWindow, bridge: crate::app::ipc_host::DesktopHost, instance: String, epoch: u64,
    offer: dzc_host::wire::ClipboardOffer,
) -> Result<(), String> {
    use gtk::prelude::*;

    let mut targets = Vec::with_capacity(offer.representations.len());
    for format in offer.representations {
        let bytes = general_purpose::STANDARD.decode(format.data_base64).map_err(|_| "ClipboardOfferInvalid")?;
        targets.push((format.mime, bytes));
    }
    let (send, receive) = tokio::sync::oneshot::channel();
    let active = window.clone();
    window.run_on_main_thread(move || {
        let result = (|| {
            let gtk = active.gtk_window().map_err(|_| "ClipboardForegroundUnavailable")?;
            if !gtk.is_active() || !gtk.is_visible() { return Err("ClipboardForegroundUnavailable".into()); }
            bridge.check_queue_state(&instance, epoch)?;
            let clipboard = gtk::Clipboard::default(&gtk.display()).ok_or("ClipboardForegroundUnavailable")?;
            let entries: Vec<_> = targets.iter().enumerate().map(|(index, (mime, _))| {
                gtk::TargetEntry::new(mime, gtk::TargetFlags::empty(), index as u32)
            }).collect();
            if !clipboard.set_with_data(&entries, move |_, selection, index| {
                if let Some((_, bytes)) = targets.get(index as usize) {
                    selection.set(&selection.target(), 8, bytes);
                }
            }) {
                return Err("ClipboardForegroundUnavailable".into());
            }
            Ok(())
        })();
        let _ = send.send(result);
    }).map_err(|_| "ClipboardForegroundUnavailable")?;
    receive.await.map_err(|_| "ClipboardForegroundUnavailable")?
}

#[tauri::command]
pub async fn copy_to_clipboard(
    app_handle: tauri::AppHandle,
    window: tauri::WebviewWindow,
    state: State<'_, HistoryService>,
    content: String,
    content_type: String,
    paste: bool,
    id: i64,
    delete_after_use: bool,
    paste_with_format: Option<bool>,
    move_to_top: Option<bool>,
    paste_image_as_base64: Option<bool>,
    expected_privacy_epoch: Option<u64>,
    derived_from_id: Option<i64>,
    foreground_source_id: Option<i64>,
    expected_host_instance_id:Option<String>,
) -> AppResult<()> {
    #[cfg(target_os = "linux")]
    if !paste && dzc_platform::runtime::is_native_wayland() {
        let source = if id == 0 { derived_from_id.or(foreground_source_id) } else { Some(id) };
        if let Some(source) = source {
            if tauri::async_runtime::spawn_blocking(dzc_platform::runtime::needs_foreground_clipboard)
                .await.map_err(|error| AppError::Internal(error.to_string()))?
            {
                let derived = (id == 0).then(|| content.clone());
                if derived.is_some() && !matches!(content_type.as_str(), "text" | "code" | "url" | "rich_text") {
                    return Err(AppError::Validation("DerivedPayloadKindRejected".into()));
                }
                return deliver_foreground_entry(window, source, expected_host_instance_id, expected_privacy_epoch,
                    paste_with_format, paste_image_as_base64, derived).await.map_err(AppError::Validation);
            }
        }
    }
    #[cfg(not(target_os = "linux"))]
    let _ = (window, foreground_source_id);
    // Only an unavailable destination *before* dispatch can downgrade the
    // original intent. Do not retry a changed target or an uncertain send.
    let (paste_target, manual) = match capture_paste_target(paste) {
        Ok(target) => (target, false),
        Err(AppError::Internal(reason)) if paste && reason == "SurfaceTargetUnavailable" => (None, true),
        Err(error) => return Err(error),
    };
    copy_to_clipboard_bound(
        app_handle, state, content, content_type, paste && !manual, id, delete_after_use && !manual,
        paste_with_format, if manual { Some(false) } else { move_to_top },
        paste_image_as_base64, expected_privacy_epoch, derived_from_id, expected_host_instance_id, paste_target,
    ).await?;
    if manual { return Err(AppError::Validation("ManualPasteRequired".into())); }
    Ok(())
}

pub(crate) async fn copy_to_clipboard_bound(
    app_handle: tauri::AppHandle,
    state: State<'_, HistoryService>,
    mut content: String,
    mut content_type: String,
    paste: bool,
    id: i64,
    delete_after_use: bool,
    paste_with_format: Option<bool>,
    move_to_top: Option<bool>,
    paste_image_as_base64: Option<bool>,
    expected_privacy_epoch: Option<u64>,
    derived_from_id: Option<i64>,
    expected_host_instance_id:Option<String>,
    paste_target: Option<Arc<Target>>,
) -> AppResult<()> {
    if paste && dzc_platform::runtime::is_native_wayland() {
        return Err(AppError::Validation("wayland_interaction_unavailable".into()));
    }
    let bridge=app_handle.state::<crate::app::ipc_host::DesktopHost>();
    let source_id=if id!=0 {id}else{derived_from_id.unwrap_or(0)};
    bridge.check_instance(source_id,expected_host_instance_id.as_deref()).map_err(AppError::Validation)?;
    let Some(embedded) = bridge.embedded().map_err(AppError::Validation)? else {
        if paste {handle_window_focus_for_paste(&app_handle, paste_target.as_ref()).await?;}
        if source_id==0 {
            let upload=bridge.begin_generated_copy(expected_privacy_epoch,
                paste_target.as_deref().and_then(Target::windows_paste_target)).await.map_err(AppError::Validation)?;
            let body=generated_copy_body(&content,&content_type,paste_image_as_base64.unwrap_or(false))?;
            if paste {check_paste_target(paste_target.as_deref())?;}
            upload.finish_copy(body,paste).await.map_err(AppError::Validation)?;
            return Ok(());
        }
        let epoch=expected_privacy_epoch.unwrap_or(state.runtime_snapshot(Utc::now().timestamp_millis()).map_err(|error|AppError::Validation(error.to_string()))?.privacy_epoch);
        if paste {check_paste_target(paste_target.as_deref())?;}
        let result=bridge.copy_with_windows_target(dzc_host::wire::DesktopCopyParams {
            id:source_id,service_instance_id:bridge.instance().map_err(AppError::Validation)?,expected_epoch:epoch,reveal:expected_privacy_epoch.is_some(),paste,
            with_format:paste_with_format,derived_text:derived_from_id.filter(|_|id==0).map(|_|content.clone()),image_as_base64:paste_image_as_base64,
            delete_after_use:Some(delete_after_use),move_to_top,expected_paste_target:None,
        },paste_target.as_deref().and_then(Target::windows_paste_target)).await.map_err(AppError::Validation)?;
        if !result.performed && paste {return Err(AppError::Validation("ManualPasteRequired".into()));}
        if !result.performed {return Err(AppError::Internal("Clipboard copy was not performed".into()));}
        return Ok(());
    };
    let history = state.inner();
    let generated_ticket = if paste_image_as_base64.unwrap_or(false) || derived_from_id.is_some() {
        crate::services::clipboard::generated_capture_ticket(&app_handle).await?
    } else {
        None
    };
    let operation_permission = if source_id == 0 {
        Some(history.privacy().authorize_read(
            PrivacyAccessIntent::GeneratedCopy, SensitiveAccess::Denied, expected_privacy_epoch, Utc::now().timestamp_millis(),
        ).map_err(|error| AppError::Validation(error.to_string()))?)
    } else {
        None
    };
    let mut html_content = None;
    let mut private_payload = None;
    let selected_action = if source_id != 0 {
        let derived = if id == 0 {
            if !matches!(content_type.as_str(), "text" | "code" | "url" | "rich_text") {
                return Err(AppError::Validation("DerivedPayloadKindRejected".into()));
            }
            Some(content.clone())
        } else {
            None
        };
        let selected = embedded.prepare_embedded_clipboard_selection(
            source_id, expected_host_instance_id.as_deref(), expected_privacy_epoch, derived,
        ).map_err(|error| AppError::Validation(public_code(error)))?;
        if let Some(entry) = selected.entry {
            content = entry.content;
            content_type = entry.content_type;
            html_content = entry.html_content;
        }
        if matches!(&selected.payload, ClipboardPayload::Private { .. } | ClipboardPayload::ProtectedFiles { .. }) {
            private_payload = Some(selected.payload);
        }
        Some(selected.action)
    } else {
        if derived_from_id.is_some() {
            return Err(AppError::Validation("DerivedPayloadKindRejected".into()));
        }
        None
    };

    let check_operation = || -> AppResult<()> {
        if bridge.instance().map_err(AppError::Validation)? != embedded.instance_id() || embedded.is_stopping() {
            return Err(AppError::Validation("ClipboardHostInstanceChanged".into()));
        }
        if let Some(permit) = &operation_permission {
            history.privacy().check_read(permit, Utc::now().timestamp_millis())
                .map_err(|error| AppError::Validation(error.to_string()))?;
        }
        if let Some(action) = &selected_action {
            embedded.check_embedded_clipboard_action(action)
                .map_err(|error| AppError::Validation(public_code(error)))?;
        }
        Ok(())
    };

    let paste_image_as_base64_requested = paste_image_as_base64.unwrap_or(false);
    let mut effective_content_type = content_type.clone();
    let mut self_insert_label: Option<String> = None;

    if content_type == "image" && paste_image_as_base64_requested {
        if id != 0 {
            // Image-to-Base64 conversion on an existing image entry. Decode the image
            // payload and re-encode as a plain base64 string so the clipboard monitor
            // and downstream consumers see it as TEXT.
            content = convert_image_content_to_base64(&content)?;
            effective_content_type = "text".to_string();
            self_insert_label = Some("DezirClip Image to Base64".to_string());
        } else {
            // Defensive: id=0 with content_type="image" + paste_image_as_base64 may be
            // sent by an OCR-paste caller where the payload is already plain text. Skip
            // the image decoder (it would fail on OCR text) and plan the explicit insert.
            effective_content_type = "text".to_string();
            self_insert_label = Some("DezirClip OCR Paste".to_string());
        }
    }

    if derived_from_id.is_some() && private_payload.is_some() && self_insert_label.is_none() { self_insert_label=Some("DezirClip Protected Derived".into()); }

    // 1. Handle Window Visibility and Focus
    if paste {
        handle_window_focus_for_paste(&app_handle, paste_target.as_ref()).await?;
    }

    // 2. For image-to-Base64 and OCR-paste paths, synchronously insert the resulting
    // TEXT entry via the clipboard pipeline BEFORE writing to the system clipboard.
    // The pipeline assigns a fresh timestamp strictly greater than the source entry's,
    // guaranteeing the new TEXT row lands at the top of history. The subsequent
    // clipboard write below is then marked as a self-copy so the OS clipboard monitor
    // does not race us by creating a duplicate row.
    if let Some(label) = self_insert_label.as_ref() {
        crate::services::clipboard::process_new_entry_with_protection(
            &app_handle,
            crate::services::clipboard::ClipboardData::Text(content.clone()),
            Some(label.clone()),
            None,
            generated_ticket,
            private_payload.is_some(),
        ).await?;
    }

    // 3. Copy to system clipboard. For self-insert paths we force mark_as_self_copy=true
    // to suppress the monitor; otherwise we delegate to the standard decision helper.
    let mark_as_self_copy = if self_insert_label.is_some() {
        true
    } else {
        should_mark_clipboard_write_as_self_copy(id, paste, paste_image_as_base64_requested)
    };

    check_operation()?;
    // Bind once before taking clipboard ownership. Never resolve again after dispatch.
    let method=if paste {resolve_paste_method(&state)?}else{String::new()};
    let kind=if effective_content_type=="rich_text" && paste_with_format==Some(false) {"text"}else{&effective_content_type};
    #[cfg(target_os="linux")]
    let bound=if paste {
        use dzc_platform::runtime::QueueInputTarget;
        QueueInputTarget::foreground().and_then(|focus| QueueInputTarget::prepare(&focus)).ok()
    }else{None};
    #[cfg(target_os="linux")]
    let plan = paste.then(|| bound.as_ref().map_or(dzc_platform::paste::PastePlan::Manual,
        |target| target.resolve(&method, kind, Some(&content), || state.desktop_startup_preferences())));
    #[cfg(target_os="windows")]
    let plan=paste_target.as_deref().map(|target|dzc_platform::windows_input::resolve(target, &method, kind, Some(&content), || state.desktop_startup_preferences()));
    #[cfg(not(any(target_os="windows",target_os="linux")))]
    let plan=None::<dzc_platform::paste::PastePlan>;
    let writes=plan.as_ref().is_none_or(|plan|plan.writes_clipboard());
    if writes {
    if let Some(mut payload) = private_payload {
        if let ClipboardPayload::Private { payload: inner, .. } = &mut payload {
            let formatted = paste_with_format.unwrap_or(effective_content_type == "rich_text" && html_content.is_some());
            if self_insert_label.is_some() || !formatted && matches!(inner.as_ref(), ClipboardPayload::Html { .. }) {
                **inner = ClipboardPayload::Text(content.clone());
            }
        }
        bridge.writer().map_err(AppError::Validation)?.write_suppressing_recapture(payload)
            .map_err(|error| AppError::Internal(error.to_string()))?;
    } else {
        write_content_to_system_clipboard(
            &content,
            ClipboardWriteOptions {
                content_type: &effective_content_type,
                html_content: html_content.as_deref(),
                paste_with_format: paste_with_format.unwrap_or(
                    effective_content_type == "rich_text" && html_content.is_some(),
                ),
                mark_as_self_copy,
            },
        )?;
    }

    }
    if paste {
        if writes {tokio::time::sleep(std::time::Duration::from_millis(40)).await;}
        if plan==Some(dzc_platform::paste::PastePlan::Manual) {return Err(AppError::Validation("ManualPasteRequired".into()));}
        let method=plan.map(|plan|plan.method()).unwrap_or(method);
        check_operation()?;
        #[cfg(target_os = "linux")]
        {
            bound.as_ref().ok_or_else(||AppError::Validation("PasteTargetUnavailable".into()))?
                .send(&method, Some(&content), kind, || check_operation().is_ok())
                .map_err(|error| AppError::Internal(error.to_string()))?;
        }
        #[cfg(not(target_os = "linux"))]
        send_paste_keystroke(paste_target.as_deref(), &method, Some(&content), Some(&effective_content_type))?;
        if let Some(action) = selected_action {
            match embedded.complete_embedded_paste(action, delete_after_use, move_to_top) {
                Ok(PasteHistoryChange::Removed(id)) => { let _ = app_handle.emit("clipboard-removed", id); }
                Ok(PasteHistoryChange::Updated(id)) => { let _ = app_handle.emit("clipboard-updated", serde_json::json!({"id": id})); }
                Ok(PasteHistoryChange::Unchanged) => {}
                Err(error) => eprintln!("[paste] history update failed after sending input: {}", public_code(error)),
            }
        }
        hide_window_after_paste(&app_handle).await;
        play_paste_sound_if_enabled(&app_handle);
    }

    Ok(())
}

fn generated_copy_body(content:&str,kind:&str,image_as_text:bool)->AppResult<dzc_host::wire::GeneratedBody> {
    let (kind,text)=if kind=="image" && !image_as_text {
        let unavailable=||AppError::Validation("GeneratedImageUnavailable".into());
        let maximum=16*1024*1024;
        let value=content.trim();
        let bytes=if value.starts_with("data:image/") {
            if value.len()>maximum*4/3+1024 {return Err(unavailable());}
            let (header,data)=value.split_once(',').ok_or_else(unavailable)?;
            if !header.ends_with(";base64") {return Err(unavailable());}
            general_purpose::STANDARD.decode(data).map_err(|_|unavailable())?
        } else {
            let raw=value.strip_prefix("file://").unwrap_or(value);
            let raw=if raw.starts_with('/') && raw.chars().nth(2)==Some(':') {&raw[1..]}else{raw};
            let path=decode(raw).map_err(|_|unavailable())?;
            dzc_core::filesystem::read_bounded_regular(std::path::Path::new(path.as_ref()),maximum).map_err(|_|unavailable())?
        };
        if bytes.len()>maximum {return Err(unavailable());}
        let format=image::guess_format(&bytes).map_err(|_|unavailable())?;
        ("image",format!("data:{};base64,{}",format.to_mime_type(),general_purpose::STANDARD.encode(bytes)))
    } else if matches!(kind,"text"|"code"|"url"|"rich_text"|"image") {("text",content.into())}
    else {return Err(AppError::Validation("GeneratedPayloadKindRejected".into()));};
    Ok(dzc_host::wire::GeneratedBody{kind:kind.into(),text,html:None})
}

pub(crate) fn capture_paste_target(paste: bool) -> AppResult<Option<Arc<Target>>> {
    if !paste { return Ok(None); }
    #[cfg(target_os = "windows")]
    { Target::capture().map(|target| Some(Arc::new(target))).map_err(AppError::Internal) }
    #[cfg(target_os = "linux")]
    { Ok(None) }
}

pub(crate) fn check_paste_target(target: Option<&Target>) -> AppResult<()> {
    #[cfg(target_os = "windows")]
    {
        if !target.is_some_and(Target::is_current) {
            return Err(AppError::Internal("Paste target changed or unavailable".into()));
        }
    }
    #[cfg(target_os = "linux")]
    let _ = target;
    Ok(())
}

async fn handle_window_focus_for_paste(app_handle: &tauri::AppHandle, target: Option<&Arc<Target>>) -> AppResult<()> {
    let quick_paste_was_visible = hide_quick_paste_before_paste(app_handle);

    #[cfg(target_os = "windows")]
    restore_focus_before_paste(target).await?;
    #[cfg(target_os = "linux")]
    if quick_paste_was_visible || crate::IS_MAIN_WINDOW_FOCUSED.load(Ordering::Relaxed) {
        let _ = restore_focus_before_paste(target).await;
    }
    if quick_paste_was_visible {
        tokio::time::sleep(std::time::Duration::from_millis(80)).await;
    }

    if crate::WINDOW_PINNED.load(Ordering::Relaxed) {
        if let Some(window) = app_handle.get_webview_window("main") {
            let _ = window.set_focusable(false);
        }
        tokio::time::sleep(std::time::Duration::from_millis(50)).await;
    } else {
        if let Some(window) = app_handle.get_webview_window("main") {
            let _ = window.hide();
            crate::app::webview_memory::lower_window_memory(&window, "paste-hide");
            // IS_HIDDEN only means "hidden by edge docking"; paste hides should clear it.
            crate::IS_HIDDEN.store(false, Ordering::Relaxed);
            #[cfg(target_os = "windows")]
            {
                let target = target.ok_or_else(|| AppError::Internal("Paste target unavailable".into()))?;
                crate::infrastructure::windows_api::paste::release_window_keys(target.as_ref()).map_err(AppError::Internal)?;
            }
            #[cfg(target_os = "linux")]
            crate::app::window_manager::release_win_keys();
        }
        tokio::time::sleep(std::time::Duration::from_millis(30)).await;
    }
    Ok(())
}

fn hide_quick_paste_before_paste(app_handle: &tauri::AppHandle) -> bool {
    let Some(window) = app_handle.get_webview_window("quick-paste") else { return false; };
    if !window.is_visible().unwrap_or(false) { return false; }
    let _ = window.set_focusable(false);
    let _ = window.hide();
    crate::app::webview_memory::lower_window_memory(&window, "quick-paste-hide-before-paste");
    true
}

async fn restore_focus_before_paste(target: Option<&Arc<Target>>) -> AppResult<()> {
    #[cfg(target_os = "windows")]
    {
        let target = target.cloned().ok_or_else(|| AppError::Internal("Paste target unavailable".into()))?;
        let deadline = std::time::Instant::now() + std::time::Duration::from_millis(150);
        let restore = tauri::async_runtime::spawn_blocking(move || {
            target.restore_if(deadline, || true, |_| {})
        });
        tokio::time::timeout_at(tokio::time::Instant::from_std(deadline), restore).await
            .map_err(|_| AppError::Internal("Paste focus restore timed out".into()))?
            .map_err(|error| AppError::Internal(error.to_string()))?
            .map_err(AppError::Internal)
    }
    #[cfg(target_os = "linux")]
    {
        let _ = target;
        let last_window = crate::LAST_ACTIVE_HWND.load(Ordering::Relaxed);
        if last_window == 0 { return Err(AppError::Internal("No last active window captured".into())); }
        let _ = crate::infrastructure::linux_api::window_tracker::activate_window_focus(last_window);
        tokio::time::sleep(std::time::Duration::from_millis(150)).await;
        Ok(())
    }
}

fn calculate_content_hash(content: &str) -> (u64, u64) {
    let mut hasher = DefaultHasher::new();
    content.hash(&mut hasher);
    let content_hash = hasher.finish();

    let current_time = std::time::SystemTime::now()
        .duration_since(std::time::UNIX_EPOCH)
        .unwrap_or_default()
        .as_secs();

    (content_hash, current_time)
}

pub(crate) struct ClipboardWriteOptions<'a> {
    pub content_type: &'a str,
    pub html_content: Option<&'a str>,
    pub paste_with_format: bool,
    pub mark_as_self_copy: bool,
}

pub(crate) fn should_mark_clipboard_write_as_self_copy(
    id: i64,
    paste: bool,
    paste_image_as_base64: bool,
) -> bool {
    paste || (id != 0 && !paste_image_as_base64)
}

pub(crate) fn write_content_to_system_clipboard(
    content: &str,
    options: ClipboardWriteOptions<'_>,
) -> AppResult<()> {
    let (content_hash, current_time) = calculate_content_hash(content);

    let clipboard_hashes = if cfg!(target_os="linux") {
        write_native_wayland_content(content, &options)?;
        (content_hash.max(1), 0)
    } else {
        owned_clipboard_writer()?
            .release_private_selection().map_err(|error| AppError::Internal(error.to_string()))?;
        match options.content_type {
        "image" | "video" | "file" => {
            copy_file_like_content(content, options.content_type, current_time, content_hash)?
        }
        ct if ct == "rich_text" || (options.paste_with_format && options.html_content.is_some()) => {
            copy_rich_text_content(
                content,
                options.html_content,
                options.paste_with_format,
                current_time,
            )?
        }
        _ => {
            copy_text_with_retry(content)?;
            (content_hash, 0)
        }
    }};

    if options.mark_as_self_copy {
        crate::LAST_APP_SET_HASH.store(clipboard_hashes.0, Ordering::SeqCst);
        crate::LAST_APP_SET_HASH_ALT.store(clipboard_hashes.1, Ordering::SeqCst);
        crate::LAST_APP_SET_TIMESTAMP.store(current_time, Ordering::SeqCst);
    }

    Ok(())
}

fn write_native_wayland_content(content: &str, options: &ClipboardWriteOptions<'_>) -> AppResult<()> {
    use dzc_core::ports::{ClipboardPayload as Payload, ClipboardWriter};
    let payload = match options.content_type {
        "image" => {
            const LIMIT: usize = 64 * 1024 * 1024;
            let bytes = if content.starts_with('/') || content.starts_with("file://") || content.contains(":\\") {
                let path = dzc_core::filesystem::path_from_uri(content).map_err(AppError::Internal)?;
                dzc_platform::local_file::read_bounded_regular(std::path::Path::new(&path), LIMIT).map_err(AppError::from)?
            } else {
                let encoded = content.split_once(',').filter(|_| content.starts_with("data:image/")).map(|(_, data)| data).unwrap_or(content);
                if encoded.len() > (LIMIT / 3 + 1) * 4 { return Err(AppError::Validation("WaylandTransferBudgetExceeded".into())); }
                general_purpose::STANDARD.decode(encoded).map_err(|_| AppError::Validation("ClipboardImageInvalid".into()))?
            };
            let mime = match image::guess_format(&bytes).map_err(|_| AppError::Validation("ClipboardImageInvalid".into()))? {
                image::ImageFormat::Png => "image/png",
                image::ImageFormat::Jpeg => "image/jpeg",
                image::ImageFormat::Gif => "image/gif",
                image::ImageFormat::WebP => "image/webp",
                image::ImageFormat::Bmp => "image/bmp",
                _ => return Err(AppError::Validation("ClipboardImageInvalid".into())),
            };
            Payload::Image { bytes, mime: mime.into() }
        }
        "file" | "files" | "video" if content.starts_with('/') || content.contains(":\\") => Payload::Files(split_local_paths(content)),
        _ if options.paste_with_format && options.html_content.is_some() => {
            let (html, _) = split_rich_html_and_image_fallback(options.html_content.expect("checked above"));
            Payload::Html { html, text: content.to_string() }
        }
        _ => Payload::Text(content.to_string()),
    };
    let writer = owned_clipboard_writer()?;
    if options.mark_as_self_copy { writer.write_suppressing_recapture(payload) } else { writer.write(payload) }
        .map_err(|error| AppError::Internal(error.to_string()))
}

fn owned_clipboard_writer()->AppResult<dzc_platform::runtime::EmbeddedClipboardWriter> {
    if let Some(app)=crate::global_state::GLOBAL_APP_HANDLE.get() {
        return app.state::<crate::app::ipc_host::DesktopHost>().writer().map_err(AppError::Validation);
    }
    #[cfg(test)]
    return Ok(dzc_platform::runtime::shared_embedded_clipboard_writer().clone());
    #[cfg(not(test))]
    Err(AppError::Validation("ClipboardHostUnavailable".into()))
}

fn copy_file_like_content(
    content: &str,
    content_type: &str,
    current_time: u64,
    content_hash: u64,
) -> AppResult<(u64, u64)> {
    if !content.starts_with("data:") && (content.starts_with('/') || content.contains(":\\")) {
        return copy_local_path_content(content, content_type, current_time);
    }

    if content_type == "image" {
        return copy_inline_image_content(content, current_time);
    }

    copy_text_with_retry(content)?;
    Ok((content_hash.max(1), 0))
}

fn copy_local_path_content(
    content: &str,
    content_type: &str,
    current_time: u64,
) -> AppResult<(u64, u64)> {
    let paths = split_local_paths(content);

    if content_type == "image" {
        let Some(path) = paths.first() else {
            return Err(AppError::Validation(
                "图片文件路径为空，无法复制到剪贴板".to_string(),
            ));
        };

        let bytes = std::fs::read(path).map_err(AppError::from)?;
        return copy_image_bytes_to_clipboard(bytes, current_time);
    }

    #[cfg(target_os = "windows")]
    {
        unsafe {
            crate::infrastructure::windows_api::win_clipboard::set_clipboard_files(vec![
                content.to_string()
            ])
            .map_err(AppError::from)?;
        }
    }
    #[cfg(not(target_os = "windows"))]
    {
        crate::infrastructure::linux_api::clipboard::set_clipboard_files(paths)
            .map_err(AppError::from)?;
    }

    let (path_hash, _) = calculate_content_hash(content);
    Ok((path_hash.max(1), 0))
}

fn copy_inline_image_content(content: &str, current_time: u64) -> AppResult<(u64, u64)> {
    let b64_data = if content.starts_with("data:image") {
        content.split(',').nth(1).unwrap_or(content)
    } else {
        content
    };

    let bytes = general_purpose::STANDARD
        .decode(b64_data)
        .map_err(|e| AppError::Internal(format!("Base64 解码失败: {}", e)))?;

    copy_image_bytes_to_clipboard(bytes, current_time)
}

fn copy_rich_text_content(
    content: &str,
    html_content: Option<&str>,
    paste_with_format: bool,
    _current_time: u64,
) -> AppResult<(u64, u64)> {
    let Some(html) = html_content else {
        copy_text_with_retry(content)?;
        let (content_hash, _) = calculate_content_hash(content);
        return Ok((content_hash.max(1), 0));
    };

    #[cfg(target_os = "linux")]
    if dzc_platform::runtime::is_native_wayland() && paste_with_format {
        let (html, _) = split_rich_html_and_image_fallback(html);
        crate::infrastructure::linux_api::clipboard::set_clipboard_text_and_html(content.to_string(), Some(html))?;
        let (content_hash, _) = calculate_content_hash(content);
        return Ok((content_hash.max(1), 0));
    }

    if !paste_with_format {
        copy_text_with_retry(content)?;
        let (content_hash, _) = calculate_content_hash(content);
        return Ok((content_hash.max(1), 0));
    }

    let (_clean_html, fallback_image_data_url) = split_rich_html_and_image_fallback(html);
    #[cfg(target_os = "windows")]
    let html_for_paste = if _clean_html.trim().is_empty() {
        html
    } else {
        _clean_html.as_str()
    };
    #[cfg(target_os = "windows")]
    let cf_html = generate_cf_html(html_for_paste);

    if let Some(payload) = fallback_image_data_url {
        if let Some(bytes) = resolve_rich_image_fallback_bytes(&payload) {
            #[cfg(target_os = "windows")]
            let image_hashes = copy_image_bytes_to_clipboard(bytes, _current_time)?;
            #[cfg(not(target_os = "windows"))]
            copy_image_bytes_to_clipboard(bytes, _current_time)?;
            let (content_hash, _) = calculate_content_hash(content);
            #[cfg(target_os = "windows")]
            {
                unsafe {
                    crate::infrastructure::windows_api::win_clipboard::append_clipboard_text_and_html(content, &cf_html)
                        .map_err(AppError::from)?;
                }
                return Ok((content_hash.max(1), image_hashes.0.max(image_hashes.1)));
            }
            #[cfg(not(target_os = "windows"))]
            {
                crate::infrastructure::linux_api::clipboard::set_clipboard_text_and_html(
                    content.to_string(),
                    None,
                )?;
                return Ok((content_hash.max(1), 0));
            }
        }
    }

    #[cfg(target_os = "windows")]
    unsafe {
        crate::infrastructure::windows_api::win_clipboard::set_clipboard_text_and_html(
            content, &cf_html,
        )
        .map_err(AppError::from)?;
    }
    #[cfg(not(target_os = "windows"))]
    {
        crate::infrastructure::linux_api::clipboard::set_clipboard_text_and_html(
            content.to_string(),
            None,
        )?;
    }
    let (content_hash, _) = calculate_content_hash(content);
    Ok((content_hash.max(1), 0))
}

#[cfg(target_os = "windows")]
fn generate_cf_html(html: &str) -> String {
    static BODY_OPEN_RE: OnceLock<Regex> = OnceLock::new();
    static BODY_CLOSE_RE: OnceLock<Regex> = OnceLock::new();
    static HTML_TAG_RE: OnceLock<Regex> = OnceLock::new();

    let body_open_re = BODY_OPEN_RE.get_or_init(|| Regex::new(r"(?is)<body\b[^>]*>").unwrap());
    let body_close_re = BODY_CLOSE_RE.get_or_init(|| Regex::new(r"(?is)</body\s*>").unwrap());
    let html_tag_re = HTML_TAG_RE.get_or_init(|| Regex::new(r"(?is)<html\b").unwrap());

    let wrap_with_body = |fragment: &str| {
        format!(
            "<!DOCTYPE html>\n<html>\n<head>\n<meta charset=\"utf-8\">\n</head>\n<body>\n<!--StartFragment-->{}<!--EndFragment-->\n</body>\n</html>",
            fragment
        )
    };

    let mut html_content = html.to_string();
    let has_html_tag = html_tag_re.is_match(&html_content);
    let has_start = html_content.contains("<!--StartFragment-->");
    let has_end = html_content.contains("<!--EndFragment-->");

    if !has_html_tag {
        html_content = wrap_with_body(&html_content);
    } else if !(has_start && has_end) {
        if let Some(open_match) = body_open_re.find(&html_content) {
            let open_end = open_match.end();

            if !has_end {
                if let Some(close_match) = body_close_re.find(&html_content) {
                    if close_match.start() >= open_end {
                        html_content.insert_str(close_match.start(), "<!--EndFragment-->");
                    } else {
                        html_content.push_str("<!--EndFragment-->");
                    }
                } else {
                    html_content.push_str("<!--EndFragment-->");
                }
            }

            if !has_start {
                html_content.insert_str(open_end, "<!--StartFragment-->");
            }
        } else {
            html_content = wrap_with_body(&html_content);
        }
    }

    if !(html_content.contains("<!--StartFragment-->")
        && html_content.contains("<!--EndFragment-->"))
    {
        html_content = wrap_with_body(&html_content);
    }

    let header_placeholder = format!(
        "Version:0.9\r\nStartHTML:{:0>10}\r\nEndHTML:{:0>10}\r\nStartFragment:{:0>10}\r\nEndFragment:{:0>10}\r\n",
        0,
        0,
        0,
        0
    );
    let start_html = header_placeholder.len();
    let start_fragment = start_html
        + html_content.find("<!--StartFragment-->").unwrap()
        + "<!--StartFragment-->".len();
    let end_fragment = start_html + html_content.find("<!--EndFragment-->").unwrap();
    let end_html = start_html + html_content.len();

    let header = format!(
        "Version:0.9\r\nStartHTML:{:0>10}\r\nEndHTML:{:0>10}\r\nStartFragment:{:0>10}\r\nEndFragment:{:0>10}\r\n",
        start_html,
        end_html,
        start_fragment,
        end_fragment
    );
    format!("{}{}", header, html_content)
}
fn copy_image_bytes_to_clipboard(bytes: Vec<u8>, _current_time: u64) -> AppResult<(u64, u64)> {
    // Check if it's a GIF by magic number
    let is_gif = bytes.len() > 3 && &bytes[0..3] == b"GIF";

    // One decode feeds the pixel hash, the clipboard payload and the PNG export.
    // This used to decode a second time just to re-encode, which doubled peak
    // memory on large screenshots.
    let decoded = image::load_from_memory(&bytes)
        .map_err(|e| AppError::Internal(format!("加载图像失败: {}", e)))?;
    // Already-RGBA8 sources (what the clipboard hands us) move instead of being
    // copied by `to_rgba8`.
    let rgba = match decoded {
        image::DynamicImage::ImageRgba8(buffer) => buffer,
        other => other.to_rgba8(),
    };
    let (width, height) = rgba.dimensions();

    let (primary_hash, secondary_hash) = if is_gif {
        let mut hasher = DefaultHasher::new();
        bytes.hash(&mut hasher);
        let byte_hash = hasher.finish();

        // Calculate pixel hash of the first frame as a secondary fingerprint
        let pixels = rgba.as_raw();
        let pixel_count = (width as u64) * (height as u64);
        let mut h = pixel_count;
        if !pixels.is_empty() {
            h = h
                .wrapping_add(pixels[0] as u64)
                .wrapping_add(pixels[pixels.len() / 2] as u64)
                .wrapping_add(pixels[pixels.len() - 1] as u64);
        }
        (byte_hash, h)
    } else {
        // Hash full pixel bytes so the monitor can skip our own image copy
        let mut hasher = DefaultHasher::new();
        rgba.as_raw().as_slice().hash(&mut hasher);
        let byte_hash = hasher.finish();
        (byte_hash, 0)
    };

    #[cfg(target_os = "windows")]
    {
        // Prepare PNG data for better compatibility. Sources that already are a
        // PNG go through untouched instead of paying for another encode.
        let png_buf: Vec<u8> = if crate::services::image_png::is_png(&bytes) {
            bytes.clone()
        } else {
            let mut encoded: Vec<u8> = Vec::new();
            // `write_image` takes the pixel buffer by reference, so encoding the
            // non-PNG case does not need its own copy of the pixels.
            image::ImageEncoder::write_image(
                image::codecs::png::PngEncoder::new(&mut encoded),
                rgba.as_raw(),
                width,
                height,
                image::ExtendedColorType::Rgba8,
            )
            .map_err(|e| AppError::Internal(format!("编码 PNG 失败: {}", e)))?;
            encoded
        };

        let gif_temp_path = unsafe {
            crate::infrastructure::windows_api::win_clipboard::set_clipboard_image_with_formats(
                crate::infrastructure::windows_api::win_clipboard::ImageData {
                    width: width as usize,
                    height: height as usize,
                    bytes: rgba.into_raw(),
                },
                if is_gif { Some(&bytes) } else { None },
                Some(&png_buf),
            )
            .map_err(AppError::from)?
        };

        if let Some(path) = gif_temp_path {
            let mut hasher = DefaultHasher::new();
            path.hash(&mut hasher);
            let path_hash = hasher.finish();
            crate::LAST_APP_SET_HASH.store(path_hash, Ordering::SeqCst);
        }
    }

    #[cfg(target_os = "linux")]
    {
        owned_clipboard_writer()?.write_suppressing_recapture(dzc_core::ports::ClipboardPayload::Image{bytes,mime:if is_gif{"image/gif"}else{"image/png"}.into()})
            .map_err(|error|AppError::Internal(error.to_string()))?;
    }

    Ok((primary_hash, secondary_hash))
}

fn copy_text_with_retry(content: &str) -> AppResult<()> {
    println!("[DEBUG] Copying text to clipboard: {} chars", content.len());
    #[cfg(target_os = "linux")]
    {
        crate::infrastructure::linux_api::clipboard::set_clipboard_text_and_html(
            content.to_string(),
            None,
        )?;
        println!("[DEBUG] Text copied to clipboard successfully");
        return Ok(());
    }

    #[cfg(target_os = "windows")]
    {
        let mut retries = 3;
        while retries > 0 {
            let res = {
                let mut clipboard = arboard::Clipboard::new().map_err(|e| e.to_string())?;
                clipboard.set_text(content.to_string())
            };

            match res {
                Ok(_) => {
                    println!("[DEBUG] Text copied to clipboard successfully");
                    return Ok(());
                }
                Err(_e) if retries > 1 => {
                    retries -= 1;
                    println!(
                        "[DEBUG] Clipboard set failed, retrying... ({} left)",
                        retries
                    );
                    std::thread::sleep(std::time::Duration::from_millis(50));
                }
                Err(e) => return Err(AppError::Internal(format!("Clipboard error: {}", e))),
            }
        }
        Ok(())
    }
}

fn resolve_paste_method(state: &State<'_, HistoryService>) -> AppResult<String> {
    state.queue_preferences()
        .map(|(_, _, method)| method).map_err(|_|AppError::Internal("PasteSettingsUnavailable".into()))
}

async fn hide_window_after_paste(app_handle: &tauri::AppHandle) {
    if crate::WINDOW_PINNED.load(Ordering::Relaxed) {
        // Keep the pinned window non-focusable without reactivating a target after input.
        if let Some(window) = app_handle.get_webview_window("main") {
            let _ = window.set_focusable(false);
        }
        #[cfg(target_os = "linux")]
        let _ = restore_focus_before_paste(None).await;
        return;
    }

    if let Some(window) = app_handle.get_webview_window("main") {
        let _ = window.set_focusable(false);
        let _ = window.hide();
        crate::app::webview_memory::lower_window_memory(&window, "paste-hide-after");
        // IS_HIDDEN only means "hidden by edge docking"; paste hides should clear it.
        crate::IS_HIDDEN.store(false, std::sync::atomic::Ordering::Relaxed);
        crate::NAVIGATION_ENABLED.store(false, Ordering::Relaxed); // Disable navigation like hide_window_cmd does
        #[cfg(target_os = "linux")]
        crate::app::window_manager::release_win_keys();
        tokio::time::sleep(std::time::Duration::from_millis(20)).await;
    }
}

#[cfg(not(target_os = "linux"))]
fn send_paste_keystroke(
    target: Option<&Target>,
    method: &str,
    content: Option<&str>,
    content_type: Option<&str>,
) -> AppResult<()> {
    println!("[DEBUG] Sending paste keystroke using method: {}", method);
    #[cfg(target_os = "windows")]
    {
        let target = target.ok_or_else(|| AppError::Internal("Paste target unavailable".into()))?;
        crate::infrastructure::windows_api::paste::send_paste(target, method, content, content_type)
            .map_err(AppError::Internal)?;
    }

    #[cfg(not(any(target_os = "windows", target_os = "linux")))]
    {
        std::process::Command::new("osascript")
            .args([
                "-e",
                "tell application \"System Events\" to keystroke \"v\" using command down",
            ])
            .spawn()
            .ok();
    }

    Ok(())
}

fn split_local_paths(content: &str) -> Vec<String> {
    content
        .lines()
        .map(|line| line.trim_end_matches('\r'))
        .filter(|line| !line.is_empty())
        .map(|line| line.to_string())
        .collect()
}

pub(crate) fn play_paste_sound_if_enabled(app_handle: &tauri::AppHandle) {
    dzc_platform::sound::play(&app_handle.state::<HistoryService>(), dzc_platform::sound::Cue::Paste);
}

#[tauri::command]
pub fn paste_latest_rich(app_handle: tauri::AppHandle) {
    let paste_target = match capture_paste_target(true) {
        Ok(target) => target,
        Err(error) => { eprintln!("[paste] target capture failed: {error}"); return; }
    };
    let app_handle_clone = app_handle.clone();
    tauri::async_runtime::spawn(async move {
        let delete_after = {
            let settings = app_handle_clone.state::<SettingsState>();
            settings.delete_after_paste.load(Ordering::Relaxed)
        };

        let history = app_handle_clone.state::<crate::app::ipc_host::DesktopHost>()
            .page(1, 0, None, None).await;

        if let Ok(items) = history {
            if let Some(item) = items.first() {
                let _ = copy_to_clipboard_bound(
                    app_handle_clone.clone(),
                    app_handle_clone.state::<HistoryService>(),
                    item.content.clone(),
                    item.content_type.clone(),
                    true, // paste
                    item.id,
                    delete_after, // delete_after_use
                    Some(true),   // paste_with_format
                    None,
                    None,
                    None,
                    None,
                    item.host_instance_id.clone(),
                    paste_target,
                )
                .await;
            }
        }
    });
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn generated_remote_copy_normalizes_favorite_images_and_keeps_ocr_as_text() {
        let emoji=generated_copy_body("🎸","text",false).unwrap();
        assert_eq!((emoji.kind.as_str(),emoji.text.as_str()),("text","🎸"));
        let image="data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVQI12P4z8AAAAMBAQAY3Y2wAAAAAElFTkSuQmCC";
        let directory=std::env::temp_dir().join(format!("dzc-generated-image-{}",uuid::Uuid::new_v4()));
        std::fs::create_dir(&directory).unwrap();
        let path=directory.join("favorite.png");
        std::fs::write(&path,general_purpose::STANDARD.decode(image.split_once(',').unwrap().1).unwrap()).unwrap();
        let favorite=generated_copy_body(path.to_str().unwrap(),"image",false).unwrap();
        assert_eq!(favorite.kind,"image");
        assert_eq!(favorite.text,image);
        assert!(favorite.html.is_none());
        let ocr=generated_copy_body("ordinary OCR result","image",true).unwrap();
        assert_eq!((ocr.kind.as_str(),ocr.text.as_str()),("text","ordinary OCR result"));
        assert!(generated_copy_body("data:image/png,not-base64","image",false).is_err());
        assert!(generated_copy_body("/synthetic/file","files",false).is_err());
        std::fs::remove_file(path).unwrap();
        std::fs::remove_dir(directory).unwrap();
    }
    #[cfg(target_os = "linux")]
    #[test]
    fn isolated_wayland_gui_write_intent_preserves_generated_capture() {
        if std::env::var("DEZIRCLIP_RUN_WAYLAND_SMOKE_TESTS").as_deref() != Ok("1") { return; }
        use dzc_core::capture::*;
        use dzc_core::api::{HistoryQuery, HistoryService};
        use std::collections::VecDeque;
        let runtime = std::path::PathBuf::from(std::env::var_os("XDG_RUNTIME_DIR").unwrap());
        assert!(runtime.join("dezirclip-isolated-wayland-fixture").is_file());
        assert!(std::env::var_os("DISPLAY").is_none());
        let history = HistoryService::open(&runtime.join("gui-write-intent.db")).unwrap();
        let store = history.capture_store(&runtime);
        let session = dzc_core::api::SessionHistoryStore::new(VecDeque::new());
        let context = CaptureContext { source: CaptureSource::default(), timestamp: 12345,
            settings: CaptureSettings { persistent: true, ..Default::default() }, session: &session, paused: false, sequential_echo: None };
        for (id, text) in [(0, "synthetic conversion text"), (0, "synthetic OCR text"), (7, "synthetic existing history copy")] {
            write_content_to_system_clipboard(text, ClipboardWriteOptions { content_type: "text", html_content: None,
                paste_with_format: false, mark_as_self_copy: should_mark_clipboard_write_as_self_copy(id, false, false) }).unwrap();
            let result = CaptureEngine::capture(&context, &mut dzc_platform::capture::NativeCaptureReader::default(), &store, &mut ());
            if id == 0 { assert!(matches!(result, CaptureOutcome::Stored(_))); }
            else { assert!(matches!(result, CaptureOutcome::Skipped(CaptureSkip::OwnClipboard))); }
        }
        let rows = history.query(&HistoryQuery { limit: 10, ..Default::default() }).unwrap();
        assert_eq!(rows.len(), 2);
        assert!(rows.iter().any(|row| row.content == "synthetic conversion text"));
        assert!(rows.iter().any(|row| row.content == "synthetic OCR text"));
    }

    // `copy_image_bytes_to_clipboard` hashes the decoded pixels so the monitor
    // can recognise and skip our own copy. The monitor side hashes the
    // `Vec<u8>` it reads back off the clipboard; the copy side hashes a slice of
    // the decoded buffer. Those two must keep producing the same digest or the
    // app starts re-capturing every image it puts on the clipboard.
    #[test]
    fn pixel_hash_matches_between_vec_and_slice() {
        let pixels: Vec<u8> = vec![7, 11, 13, 17, 19, 23, 29, 31];

        let mut from_vec = DefaultHasher::new();
        pixels.hash(&mut from_vec);

        let mut from_slice = DefaultHasher::new();
        pixels.as_slice().hash(&mut from_slice);

        assert_eq!(from_vec.finish(), from_slice.finish());
    }

    #[test]
    fn self_copy_hash_preserves_whitespace_and_line_endings() {
        let hash = |s: &str| calculate_content_hash(s).0;

        let lf = "hello\nworld";
        let crlf = "hello\r\nworld";
        assert_ne!(hash(crlf), hash(lf));
        assert_ne!(hash("  padded  "), hash("padded"));

        let mixed = "a\r\nb\nc";
        let mut hasher = DefaultHasher::new();
        mixed.hash(&mut hasher);
        assert_eq!(hash(mixed), hasher.finish());

        assert_ne!(hash("alpha"), hash("beta"), "different text must not collide");
    }


    #[test]
    fn test_generated_clipboard_writes_are_not_marked_as_self_copy() {
        assert!(
            should_mark_clipboard_write_as_self_copy(7, true, false),
            "pasting an existing entry must suppress re-capture"
        );
        assert!(
            should_mark_clipboard_write_as_self_copy(7, false, false),
            "copying an existing entry must suppress duplicate history rows"
        );
        assert!(
            !should_mark_clipboard_write_as_self_copy(0, false, false),
            "generated text such as transforms must be visible to the clipboard monitor"
        );
        assert!(
            !should_mark_clipboard_write_as_self_copy(7, false, true),
            "image-to-base64 creates new text and must be visible to the clipboard monitor"
        );
    }

    #[test]
    fn test_should_mark_clipboard_write_as_self_copy_all_eight_combos() {
        // Truth table for should_mark_clipboard_write_as_self_copy: returns true iff
        // the helper would mark the write as a self-copy. Formula:
        //   paste || (id != 0 && !paste_image_as_base64)
        // Note: copy_to_clipboard additionally overrides mark_as_self_copy=true for
        // the image-to-base64 case (id != 0, paste_image_as_base64=true) so the OS
        // clipboard monitor does not race the explicit history insert; that override
        // lives at the call site and is not visible in the helper-function result.
        let cases: &[(i64, bool, bool, bool)] = &[
            (0, false, false, false),
            (0, false, true, false),
            (0, true, false, true),
            (0, true, true, true),
            (7, false, false, true),
            (7, false, true, false),
            (7, true, false, true),
            (7, true, true, true),
        ];
        assert_eq!(cases.len(), 8, "must cover all 2x2x2 combinations");
        for (id, paste, paste_image_as_base64, expected) in cases {
            let actual =
                should_mark_clipboard_write_as_self_copy(*id, *paste, *paste_image_as_base64);
            assert_eq!(
                actual, *expected,
                "should_mark_clipboard_write_as_self_copy(id={}, paste={}, paste_image_as_base64={}) expected {}, got {}",
                id, paste, paste_image_as_base64, expected, actual
            );
        }
    }

    #[test]
    fn test_convert_image_content_to_base64_data_url_round_trip() {
        let bytes = [0u8, 1, 2, 3, 0xFF, 0x80, 0x40, 0x20];
        let b64 = general_purpose::STANDARD.encode(bytes);
        let data_url = format!("data:image/png;base64,{}", b64);
        let result = convert_image_content_to_base64(&data_url);
        let decoded = result.expect("data url must decode");
        assert_eq!(decoded, b64);
    }

    #[test]
    fn test_convert_image_content_to_base64_already_base64_passthrough() {
        let b64 = general_purpose::STANDARD.encode([9u8, 8, 7, 6]);
        let result = convert_image_content_to_base64(&b64);
        let decoded = result.expect("raw base64 must pass through");
        assert_eq!(decoded, b64);
    }

    #[test]
    fn test_convert_image_content_to_base64_empty_errors() {
        let result = convert_image_content_to_base64("");
        assert!(result.is_err(), "empty content must error");
    }

    #[test]
    fn test_convert_image_content_to_base64_unrecognized_errors() {
        let result = convert_image_content_to_base64("not base64 nor data url @@@");
        assert!(result.is_err(), "unrecognized content must error");
    }
}
