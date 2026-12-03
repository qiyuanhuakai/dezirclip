#[derive(serde::Serialize)]
pub struct DesktopCapabilities {
    #[serde(flatten)]
    session: dzc_platform::runtime::SessionCapabilityReport,
    quick_paste_edge_docking: bool,
    main_follow_mouse: bool,
}

#[derive(Default)]
struct WindowCapabilities {
    main_edge_docking: bool,
    quick_paste_edge_docking: bool,
    main_follow_mouse: bool,
}

/// Runtime evidence only: no clipboard body, portal grant or external network.
#[tauri::command]
pub async fn get_platform_capabilities(
    window: tauri::WebviewWindow,
) -> Result<DesktopCapabilities, String> {
    let mut report = tauri::async_runtime::spawn_blocking(dzc_platform::runtime::session_capabilities)
        .await
        .map_err(|_| "PlatformCapabilityProbeFailed".to_string())?;
    let window_capabilities = window_capabilities(&window).await;
    if let Some(interactions) = report.window_interactions.as_mut().filter(|_| window_capabilities.main_edge_docking) {
        interactions.record_layer_shell_docking();
    }
    Ok(DesktopCapabilities {
        session: report,
        quick_paste_edge_docking: window_capabilities.quick_paste_edge_docking,
        main_follow_mouse: window_capabilities.main_follow_mouse,
    })
}

pub(crate) async fn main_can_dock(window: &tauri::WebviewWindow) -> bool {
    window_capabilities(window).await.main_edge_docking
}

async fn window_capabilities(window: &tauri::WebviewWindow) -> WindowCapabilities {
    if !dzc_platform::runtime::is_native_wayland() {
        return WindowCapabilities { main_edge_docking: true, quick_paste_edge_docking: true, main_follow_mouse: true };
    }
    #[cfg(target_os = "linux")]
    {
        let main = window.clone();
        let (send, receive) = tokio::sync::oneshot::channel();
        if window.run_on_main_thread(move || {
            use crate::app::setup::wayland_main;
            let _ = send.send(WindowCapabilities {
                main_edge_docking: wayland_main::supports_edge_docking(&main),
                quick_paste_edge_docking: crate::infrastructure::linux_api::layer_panel::LayerPanel::supported(),
                main_follow_mouse: wayland_main::uses_layer_shell(&main),
            });
        }).is_err() {
            return WindowCapabilities::default();
        }
        receive.await.unwrap_or_default()
    }
    #[cfg(not(target_os = "linux"))]
    {
        let _ = window;
        WindowCapabilities::default()
    }
}

pub(crate) fn require_desktop_interaction() -> Result<(), String> {
    if dzc_platform::runtime::is_native_wayland() {
        Err("wayland_interaction_unavailable".to_string())
    } else {
        Ok(())
    }
}
