use tauri::{AppHandle, Manager, WebviewWindow};
use crate::infrastructure::preview_activation;

#[tauri::command]
pub async fn show_compact_preview_without_activation(app: AppHandle, window: WebviewWindow, anchor: Option<[i32; 4]>) -> Result<(), String> {
    if !preview_activation::caller_allowed(window.label()) {
        return Err("MainWindowRequired".into());
    }
    let (send, receive) = tokio::sync::oneshot::channel();
    let handle = app.clone();
    app.run_on_main_thread(move || {
        let result = handle.get_webview_window("compact-preview")
            .ok_or_else(|| "CompactPreviewUnavailable".to_string())
            .and_then(|preview| preview_activation::show(&preview, &window, anchor));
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
