/// Runtime evidence only: no clipboard body, portal grant or external network.
#[tauri::command]
pub async fn get_platform_capabilities(
    window: tauri::WebviewWindow,
) -> Result<dzc_platform::runtime::SessionCapabilityReport, String> {
    let mut report = tauri::async_runtime::spawn_blocking(dzc_platform::runtime::session_capabilities)
        .await
        .map_err(|_| "PlatformCapabilityProbeFailed".to_string())?;
    if let Some(interactions) = report.window_interactions.as_mut() {
        if main_can_dock(&window).await {
            interactions.record_layer_shell_docking();
        }
    }
    Ok(report)
}

pub(crate) async fn main_can_dock(window: &tauri::WebviewWindow) -> bool {
    if !dzc_platform::runtime::is_native_wayland() {
        return true;
    }
    #[cfg(target_os = "linux")]
    {
        let main = window.clone();
        let (send, receive) = tokio::sync::oneshot::channel();
        if window.run_on_main_thread(move || {
            let _ = send.send(crate::app::setup::wayland_main::supports_edge_docking(&main));
        }).is_err() {
            return false;
        }
        receive.await.unwrap_or(false)
    }
    #[cfg(not(target_os = "linux"))]
    {
        let _ = window;
        false
    }
}

pub(crate) fn require_desktop_interaction() -> Result<(), String> {
    if dzc_platform::runtime::is_native_wayland() {
        Err("wayland_interaction_unavailable".to_string())
    } else {
        Ok(())
    }
}
