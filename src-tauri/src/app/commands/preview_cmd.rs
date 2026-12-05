use std::sync::atomic::{AtomicU64, Ordering};

use tauri::{AppHandle, Manager, WebviewWindow};
use crate::infrastructure::preview_activation;

#[tauri::command]
pub async fn show_compact_preview_without_activation(
    app: AppHandle,
    window: WebviewWindow,
    anchor: Option<[i32; 4]>,
    size: Option<[i32; 2]>,
) -> Result<(), String> {
    if !preview_activation::caller_allowed(window.label()) {
        return Err("MainWindowRequired".into());
    }
    let (send, receive) = tokio::sync::oneshot::channel();
    let handle = app.clone();
    app.run_on_main_thread(move || {
        let result = handle.get_webview_window("compact-preview")
            .ok_or_else(|| "CompactPreviewUnavailable".to_string())
            .and_then(|preview| preview_activation::show(&preview, &window, anchor, size));
        let _ = send.send(result);
    }).map_err(|error| error.to_string())?;
    receive.await.map_err(|_| "PreviewShowDispatchUnavailable".to_string())?
}

#[tauri::command]
pub async fn is_wayland_preview_hovered(window: WebviewWindow, anchor: [i32; 4]) -> bool {
    if !preview_activation::caller_allowed(window.label()) || !dzc_platform::runtime::is_native_wayland() {
        return false;
    }
    #[cfg(target_os = "linux")]
    {
        let (send, receive) = tokio::sync::oneshot::channel();
        let app = window.app_handle().clone();
        let handle = app.clone();
        if app.run_on_main_thread(move || {
            let inside = handle.get_webview_window("compact-preview")
                .is_some_and(|preview| preview_activation::wayland_preview_hovered(&preview, &window, anchor));
            let _ = send.send(inside);
        }).is_ok() {
            return receive.await.unwrap_or(false);
        }
    }
    #[cfg(not(target_os = "linux"))]
    let _ = anchor;
    false
}

static PREVIEW_DOCUMENT_INSTANCE: AtomicU64 = AtomicU64::new(0);

#[tauri::command]
pub async fn prepare_compact_preview_document(
    app: AppHandle,
    window: WebviewWindow,
    imported: bool,
) -> Result<Option<String>, String> {
    if !preview_activation::caller_allowed(window.label()) {
        return Err("MainWindowRequired".into());
    }
    tauri::async_runtime::spawn_blocking(move || {
        let preview = app
            .get_webview_window("compact-preview")
            .ok_or_else(|| "CompactPreviewUnavailable".to_string())?;
        let url = preview.url().map_err(|error| error.to_string())?;
        let route = if imported { "index.html" } else { "compact-preview.html" };
        let on_preview_page = url.query_pairs().any(|(key, value)| key == "window" && value == "compact-preview");
        let on_requested_route = url.path().rsplit('/').next() == Some(route);
        if on_preview_page && on_requested_route {
            return Ok(url.query_pairs().find(|(key, _)| key == "instance")
                .map(|(_, instance)| instance.into_owned()));
        }

        let instance = (PREVIEW_DOCUMENT_INSTANCE.fetch_add(1, Ordering::Relaxed) + 1).to_string();
        // A new WebView2 can still be reporting about:blank while its first navigation starts.
        let base = window.url().map_err(|error| error.to_string())?;
        let mut next = base.join(route).map_err(|error| error.to_string())?;
        next.query_pairs_mut()
            .append_pair("window", "compact-preview")
            .append_pair("instance", &instance);
        preview.hide().map_err(|error| error.to_string())?;
        preview.navigate(next).map_err(|error| error.to_string())?;
        Ok(Some(instance))
    })
    .await
    .map_err(|error| error.to_string())?
}
