use crate::error::AppResult;
use tauri::WebviewWindow;

#[cfg(target_os = "linux")]
use crate::infrastructure::linux_api::layer_panel::LayerPanel;

#[cfg(target_os = "linux")]
async fn on_ui<T: Send + 'static>(
    window: WebviewWindow,
    operation: impl FnOnce(&WebviewWindow) -> T + Send + 'static,
) -> AppResult<T> {
    let (send, receive) = tokio::sync::oneshot::channel();
    let owner = window.clone();
    window.run_on_main_thread(move || {
        let _ = send.send(operation(&owner));
    })?;
    receive
        .await
        .map_err(|error| crate::error::AppError::Internal(error.to_string()))
}

#[tauri::command]
pub async fn begin_native_dialog(window: WebviewWindow) -> AppResult<Option<u32>> {
    #[cfg(target_os = "linux")]
    {
        on_ui(window, LayerPanel::begin_dialog).await
    }
    #[cfg(not(target_os = "linux"))]
    {
        let _ = window;
        Ok(None)
    }
}

#[tauri::command]
pub async fn end_native_dialog(window: WebviewWindow, dialog: u32) -> AppResult<()> {
    #[cfg(target_os = "linux")]
    {
        on_ui(window, move |window| LayerPanel::end_dialog(window, dialog)).await
    }
    #[cfg(not(target_os = "linux"))]
    {
        let _ = (window, dialog);
        Ok(())
    }
}

#[cfg(target_os = "linux")]
pub(crate) fn reset_native_dialogs(window: WebviewWindow) {
    let owner = window.clone();
    let _ = window.run_on_main_thread(move || LayerPanel::reset_dialogs(&owner));
}
