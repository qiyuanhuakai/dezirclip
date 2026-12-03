#[derive(serde::Serialize)]
pub struct DesktopCapabilities {
    #[serde(flatten)]
    session: dzc_platform::runtime::SessionCapabilityReport,
    quick_paste_edge_docking: bool,
}

/// Runtime evidence only: no clipboard body, portal grant or external network.
#[tauri::command]
pub async fn get_platform_capabilities(
    window: tauri::WebviewWindow,
) -> Result<DesktopCapabilities, String> {
    let mut report = tauri::async_runtime::spawn_blocking(dzc_platform::runtime::session_capabilities)
        .await
        .map_err(|_| "PlatformCapabilityProbeFailed".to_string())?;
    let (main_edge_docking, quick_paste_edge_docking) = docking_capabilities(&window).await;
    if let Some(interactions) = report.window_interactions.as_mut().filter(|_| main_edge_docking) {
        interactions.record_layer_shell_docking();
    }
    Ok(DesktopCapabilities { session: report, quick_paste_edge_docking })
}

pub(crate) async fn main_can_dock(window: &tauri::WebviewWindow) -> bool {
    docking_capabilities(window).await.0
}

async fn docking_capabilities(window: &tauri::WebviewWindow) -> (bool, bool) {
    if !dzc_platform::runtime::is_native_wayland() {
        return (true, true);
    }
    #[cfg(target_os = "linux")]
    {
        let main = window.clone();
        let (send, receive) = tokio::sync::oneshot::channel();
        if window.run_on_main_thread(move || {
            let main = crate::app::setup::wayland_main::supports_edge_docking(&main);
            let quick_paste = crate::infrastructure::linux_api::layer_panel::LayerPanel::supported();
            let _ = send.send((main, quick_paste));
        }).is_err() {
            return (false, false);
        }
        receive.await.unwrap_or_default()
    }
    #[cfg(not(target_os = "linux"))]
    {
        let _ = window;
        (false, false)
    }
}

pub(crate) fn require_desktop_interaction() -> Result<(), String> {
    if dzc_platform::runtime::is_native_wayland() {
        Err("wayland_interaction_unavailable".to_string())
    } else {
        Ok(())
    }
}
