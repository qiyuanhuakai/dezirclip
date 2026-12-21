use crate::app::webview_memory;
use crate::app_state::SettingsState;
use dzc_core::api::HistoryService;
#[cfg(target_os = "windows")]
use crate::error::AppError;
use crate::error::AppResult;
use serde::Serialize;
#[cfg(target_os = "linux")]
use std::process::Command;
use tauri::{AppHandle, Emitter, Manager, State, WebviewWindow};
#[cfg(target_os = "windows")]
use tauri::Theme;

#[derive(Debug, Serialize)]
pub struct PlatformInfo {
    pub platform: String,
    pub is_windows_10: bool,
    pub is_windows_11: bool,
    pub is_linux: bool,
    pub native_wayland: bool,
    pub paste_options: Vec<&'static str>,
}

#[derive(Debug, Clone, Serialize)]
struct ThemeChangedPayload {
    theme: String,
    color_mode: String,
}

#[tauri::command]
pub fn notify_auxiliary_window_ready(window: WebviewWindow, generation: u64) -> bool {
    crate::app::auxiliary_windows::mark_ready(window.label(), generation)
}

#[tauri::command]
pub fn get_platform_info() -> PlatformInfo {
    #[cfg(target_os = "windows")]
    {
        let build = windows_version::OsVersion::current().build;
        let is_windows_11 = build >= 22000;
        let is_windows_10 = build >= 10240 && build < 22000;
        PlatformInfo {
            platform: "windows".to_string(),
            is_windows_10,
            is_windows_11,
            paste_options: dzc_platform::paste::capabilities(),
            is_linux: false,
            native_wayland: false,
        }
    }

    #[cfg(not(target_os = "windows"))]
    {
        PlatformInfo {
            platform: "linux".to_string(),
            is_windows_10: false,
            is_windows_11: false,
            paste_options: dzc_platform::paste::capabilities(),
            is_linux: true,
            native_wayland: dzc_platform::runtime::is_native_wayland(),
        }
    }
}

#[tauri::command]
pub fn get_system_theme_mode() -> String {
    #[cfg(target_os = "linux")]
    {
        if let Ok(output) = Command::new("gsettings")
            .args(["get", "org.gnome.desktop.interface", "color-scheme"])
            .output()
        {
            let value = String::from_utf8_lossy(&output.stdout).to_lowercase();
            if value.contains("dark") {
                return "dark".to_string();
            }
            if value.contains("light") {
                return "light".to_string();
            }
        }

        if let Ok(output) = Command::new("gsettings")
            .args(["get", "org.gnome.desktop.interface", "gtk-theme"])
            .output()
        {
            let value = String::from_utf8_lossy(&output.stdout).to_lowercase();
            if value.contains("dark") {
                return "dark".to_string();
            }
        }
    }

    "system".to_string()
}

#[cfg(any(target_os = "windows", test))]
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum WindowsBackdropEffect {
    None,
    Mica,
    Acrylic,
}

#[cfg(any(target_os = "windows", test))]
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
struct WindowsThemePlan {
    effect: WindowsBackdropEffect,
    clear_native_backdrop: bool,
    force_transparent_webview: bool,
    shadow: bool,
}

#[cfg(any(target_os = "windows", test))]
fn windows_native_frame(label: &str, show_border: bool) -> bool {
    show_border && label != "quick-paste"
}

#[cfg(any(target_os = "windows", test))]
fn windows_theme_plan(theme: &str, build: u32, show_border: bool) -> WindowsThemePlan {
    let is_win11 = build >= 22000;
    let is_win10_1803 = build >= 17134;
    let backdrop = dzc_core::domain::theme::builtin_windows_backdrop(theme);
    let effect = match backdrop {
        Some("mica") if is_win11 => WindowsBackdropEffect::Mica,
        Some("acrylic") if is_win10_1803 => WindowsBackdropEffect::Acrylic,
        _ => WindowsBackdropEffect::None,
    };

    WindowsThemePlan {
        effect,
        clear_native_backdrop: true,
        force_transparent_webview: true,
        shadow: theme != "blur" && show_border && (backdrop.is_none() || is_win11),
    }
}

#[cfg(target_os = "windows")]
pub(super) fn clear_windows_backdrop(window: &WebviewWindow) {
    let _ = window_vibrancy::clear_mica(window);
    let _ = window_vibrancy::clear_acrylic(window);
}

#[cfg(target_os = "windows")]
pub(super) fn set_windows_quick_paste_frame(window: &WebviewWindow, ring: bool) {
    use windows::Win32::{
        Foundation::HWND,
        Graphics::Dwm::{
            DwmSetWindowAttribute, DWMNCRP_DISABLED, DWMNCRP_USEWINDOWSTYLE,
            DWMWA_BORDER_COLOR, DWMWA_NCRENDERING_POLICY, DWMWA_WINDOW_CORNER_PREFERENCE,
            DWMWCP_DONOTROUND, DWMWCP_ROUND,
        },
    };
    // The transparent WebView paints its own rounded edge. An undecorated
    // Windows shadow adds a straight non-client strip above that edge.
    let _ = window.set_shadow(false);
    let Ok(hwnd) = window.hwnd() else { return };
    let hwnd = HWND(hwnd.0 as _);
    let policy = if ring { DWMNCRP_DISABLED } else { DWMNCRP_USEWINDOWSTYLE };
    let corners = if ring { DWMWCP_DONOTROUND } else { DWMWCP_ROUND };
    let no_border = 0xffff_fffe_u32;
    unsafe {
        let _ = DwmSetWindowAttribute(hwnd, DWMWA_NCRENDERING_POLICY, (&raw const policy).cast(), 4);
        let _ = DwmSetWindowAttribute(hwnd, DWMWA_WINDOW_CORNER_PREFERENCE, (&raw const corners).cast(), 4);
        let _ = DwmSetWindowAttribute(hwnd, DWMWA_BORDER_COLOR, (&raw const no_border).cast(), 4);
    }
    if ring {
        crate::app::backdrop::apply(window, None);
        clear_windows_backdrop(window);
        webview_memory::force_transparent_background(window);
    }
}

#[tauri::command]
pub fn set_theme(
    app: AppHandle,
    window: WebviewWindow,
    state: State<'_, SettingsState>,
    db_state: State<'_, HistoryService>,
    theme: String,
    color_mode: Option<String>,
    show_app_border: Option<bool>,
) -> AppResult<()> {
    let mut effective_color_mode = color_mode.clone();
    if effective_color_mode
        .as_deref()
        .map(|v| v.trim().is_empty())
        .unwrap_or(true)
    {
        effective_color_mode = db_state
.desktop_setting("app.color_mode")
            .unwrap_or(Some("system".to_string()));
    }
    let mut effective_show_app_border = show_app_border;
    if effective_show_app_border.is_none() {
        effective_show_app_border = db_state
.desktop_setting("app.show_app_border")
            .unwrap_or(Some("true".to_string()))
            .map(|v| v != "false");
    }
    let show_border = effective_show_app_border.unwrap_or(true);
    #[cfg(not(target_os = "windows"))]
    let _ = show_border;

    let main = window.label() == "main";
    if main {
        if let Ok(mut guard) = state.theme.lock() {
            *guard = theme.clone();
        }
    }

    #[cfg(target_os = "windows")]
    let resolved_color_mode = match effective_color_mode.as_deref() {
        Some("light") => "light",
        Some("dark") => "dark",
        _ => {
            if window.theme().unwrap_or(Theme::Dark) == Theme::Dark {
                "dark"
            } else {
                "light"
            }
        }
    };

    #[cfg(target_os = "windows")]
    let (effective_base_theme, blur_radius) =
        super::theme_cmd::window_theme(&db_state, &theme, resolved_color_mode);
    #[cfg(not(target_os = "windows"))]
    let (effective_base_theme, _) = super::theme_cmd::window_theme(&db_state, &theme, "light");

    #[cfg(target_os = "windows")]
    use windows::core::BOOL;
    #[cfg(target_os = "windows")]
    use windows::Win32::Foundation::HWND;
    #[cfg(target_os = "windows")]
    use windows::Win32::Graphics::Dwm::{
        DwmSetWindowAttribute, DWMWA_BORDER_COLOR, DWMWA_USE_IMMERSIVE_DARK_MODE,
        DWMWA_WINDOW_CORNER_PREFERENCE, DWMWCP_DONOTROUND, DWMWCP_ROUND,
        DWMWA_NCRENDERING_POLICY, DWMNCRP_DISABLED, DWMNCRP_USEWINDOWSTYLE,
    };

    #[cfg(target_os = "windows")]
    {
        let show_border = windows_native_frame(window.label(), show_border);
        if window.label() == "quick-paste" && crate::app::surface_supervisor::quick_paste_presentation(&app).ring {
            set_windows_quick_paste_frame(&window, true);
            return Ok(());
        }
        let hwnd = window
            .hwnd()
            .map_err(|e| AppError::Internal(e.to_string()))?;
        let hwnd = HWND(hwnd.0 as _);

        let is_dark = resolved_color_mode == "dark";

        let dark_mode = BOOL::from(is_dark);
        unsafe {
            let _ = DwmSetWindowAttribute(
                hwnd,
                DWMWA_USE_IMMERSIVE_DARK_MODE,
                &dark_mode as *const _ as _,
                std::mem::size_of::<BOOL>() as u32,
            );
            // Toggle native DWM border visibility while preserving the window frame/corners.
            const DWMWA_COLOR_DEFAULT: u32 = 0xFFFFFFFF;
            const DWMWA_COLOR_NONE: u32 = 0xFFFFFFFE;
            let border_color: u32 = if show_border && blur_radius.is_none() {
                DWMWA_COLOR_DEFAULT
            } else {
                DWMWA_COLOR_NONE
            };
            let _ = DwmSetWindowAttribute(
                hwnd,
                DWMWA_BORDER_COLOR,
                &border_color as *const _ as _,
                std::mem::size_of::<u32>() as u32,
            );
            // Frost clips both the backdrop and foreground in recipe DIPs.
            let (corner_pref, policy) = if blur_radius.is_some() {
                (DWMWCP_DONOTROUND, DWMNCRP_DISABLED)
            } else {
                (DWMWCP_ROUND, DWMNCRP_USEWINDOWSTYLE)
            };
            let _ = DwmSetWindowAttribute(hwnd, DWMWA_NCRENDERING_POLICY, (&raw const policy).cast(), 4);
            let _ = DwmSetWindowAttribute(
                hwnd,
                DWMWA_WINDOW_CORNER_PREFERENCE,
                &corner_pref as *const _ as _,
                4,
            );
        }

        let build = windows_version::OsVersion::current().build;
        let plan = windows_theme_plan(&effective_base_theme, build, show_border);

        if plan.clear_native_backdrop {
            clear_windows_backdrop(&window);
        }
        crate::app::backdrop::apply(&window, blur_radius);

        match plan.effect {
            WindowsBackdropEffect::Mica => {
                let _ = window_vibrancy::apply_mica(&window, Some(is_dark));
                let _ = window.set_shadow(plan.shadow);
            }
            WindowsBackdropEffect::Acrylic => {
                let _ = window_vibrancy::apply_acrylic(
                    &window,
                    Some(if is_dark {
                        (30, 30, 30, 40)
                    } else {
                        (240, 240, 240, 40)
                    }),
                );
                let _ = window.set_shadow(plan.shadow);
            }
            WindowsBackdropEffect::None => {
                let _ = window.set_shadow(plan.shadow);
            }
        }

        if plan.force_transparent_webview {
            webview_memory::force_transparent_background(&window);
        }
    }

    #[cfg(not(target_os = "windows"))]
    {
        let _ = window_vibrancy::clear_vibrancy(&window);
        let material = match effective_base_theme.as_str() {
            "mica" => window_vibrancy::NSVisualEffectMaterial::HudWindow,
            "acrylic" => window_vibrancy::NSVisualEffectMaterial::UnderWindowBackground,
            _ => window_vibrancy::NSVisualEffectMaterial::HudWindow,
        };
        if effective_base_theme == "mica" || effective_base_theme == "acrylic" {
            let _ = window_vibrancy::apply_vibrancy(&window, material, None, None);
        }
    }

    if main {
        let _ = app.emit(
            "theme-changed",
            ThemeChangedPayload {
                theme,
                color_mode: match effective_color_mode.as_deref() {
                    Some("light") => "light",
                    Some("dark") => "dark",
                    _ => "system",
                }
                .to_string(),
            },
        );
    }

    #[cfg(not(target_os = "windows"))]
    webview_memory::force_transparent_background(&window);

    Ok(())
}

/// Whether the Tauri window with the given label is currently the topmost
/// window of this application. Used by the React frontend to detect the
/// compact-preview overlay sitting over the cursor position so it can fall
/// back to the anchor rect for context menu placement. Bug: B6.
#[tauri::command]
pub fn is_window_topmost(app: AppHandle, label: String) -> bool {
    is_window_topmost_for_platform(&app, &label)
}

#[cfg(target_os = "linux")]
fn is_window_topmost_for_platform(app: &AppHandle, label: &str) -> bool {
    use x11rb::connection::Connection;
    use x11rb::protocol::xproto;
    use x11rb::protocol::xproto::ConnectionExt;

    let Ok((conn, screen_num)) = x11rb::connect(None) else {
        return false;
    };
    let root = conn.setup().roots[screen_num].root;

    let Ok(intern_reply) = conn.intern_atom(false, b"_NET_ACTIVE_WINDOW") else {
        return false;
    };
    let Ok(reply) = intern_reply.reply() else {
        return false;
    };
    let net_active_window_atom = reply.atom;

    let Ok(property_reply) = conn.get_property(
        false,
        root,
        net_active_window_atom,
        xproto::AtomEnum::WINDOW,
        0,
        1,
    ) else {
        return false;
    };
    let Ok(reply) = property_reply.reply() else {
        return false;
    };
    if reply.format != 32 || reply.value.len() < 4 {
        return false;
    }
    let active_wid = u32::from_ne_bytes([
        reply.value[0],
        reply.value[1],
        reply.value[2],
        reply.value[3],
    ]);
    if active_wid == 0 {
        return false;
    }

    let Ok(intern_reply) = conn.intern_atom(false, b"_NET_WM_PID") else {
        return false;
    };
    let Ok(reply) = intern_reply.reply() else {
        return false;
    };
    let net_wm_pid_atom = reply.atom;

    let Ok(property_reply) = conn.get_property(
        false,
        active_wid,
        net_wm_pid_atom,
        xproto::AtomEnum::CARDINAL,
        0,
        1,
    ) else {
        return false;
    };
    let Ok(reply) = property_reply.reply() else {
        return false;
    };
    let active_pid = if reply.format == 32 && reply.value.len() >= 4 {
        u32::from_ne_bytes([
            reply.value[0],
            reply.value[1],
            reply.value[2],
            reply.value[3],
        ])
    } else {
        0
    };

    if active_pid != std::process::id() {
        return false;
    }

    app.get_webview_window(label)
        .and_then(|w| w.is_focused().ok())
        .unwrap_or(false)
}

#[cfg(target_os = "windows")]
fn is_window_topmost_for_platform(app: &AppHandle, label: &str) -> bool {
    app.get_webview_window(label)
        .and_then(|w| w.is_focused().ok())
        .unwrap_or(false)
}

#[cfg(not(any(target_os = "linux", target_os = "windows")))]
fn is_window_topmost_for_platform(_app: &AppHandle, _label: &str) -> bool {
    false
}

#[cfg(test)] 

mod tests {
    use super::*;

    #[test]
    fn quick_paste_theme_changes_never_restore_the_native_frame() {
        for theme in ["mica", "acrylic", "macos", "liquid-glass", "retro", "scifi"] {
            for show in [true, false] {
                let frame = windows_native_frame("quick-paste", show);
                assert!(!frame);
                let plan = windows_theme_plan(theme, 22631, frame);
                assert!(!plan.shadow);
                assert_eq!(plan.effect, windows_theme_plan(theme, 22631, show).effect);
                assert_eq!(windows_native_frame("main", show), show);
                assert_eq!(windows_native_frame("compact-preview", show), show);
            }
        }
    }

    #[test]
    fn windows_blur_has_no_second_outline_or_system_acrylic() {
        for build in [19045, 22631] {
            for show in [false, true] {
                let plan = windows_theme_plan("blur", build, show);
                assert_eq!(plan.effect, WindowsBackdropEffect::None);
                assert!(plan.clear_native_backdrop && plan.force_transparent_webview);
                assert!(!plan.shadow);
                assert_eq!(windows_theme_plan("acrylic", build, show).effect, WindowsBackdropEffect::Acrylic);
            }
        }
    }

    #[test]
    fn windows_liquid_glass_clears_previous_native_backdrop() {
        let plan = windows_theme_plan("liquid-glass", 22631, true);

        assert_eq!(plan.effect, WindowsBackdropEffect::None);
        assert!(plan.clear_native_backdrop);
        assert!(plan.force_transparent_webview);
        assert!(plan.shadow);
    }

    #[test]
    fn windows_mica_on_win11_keeps_webview_transparent_for_material_pass_through() {
        let plan = windows_theme_plan("mica", 22631, true);

        assert_eq!(plan.effect, WindowsBackdropEffect::Mica);
        assert!(plan.clear_native_backdrop);
        assert!(plan.force_transparent_webview);
        assert!(plan.shadow);
    }

    #[test]
    fn windows_acrylic_on_win10_clears_existing_backdrop_before_applying_acrylic() {
        let plan = windows_theme_plan("acrylic", 19045, true);

        assert_eq!(plan.effect, WindowsBackdropEffect::Acrylic);
        assert!(plan.clear_native_backdrop);
        assert!(plan.force_transparent_webview);
        assert!(!plan.shadow);
    }
}
#[tauri::command]
pub fn main_uses_layer_shell(window: tauri::WebviewWindow) -> bool {
    #[cfg(target_os = "linux")]
    { crate::app::setup::wayland_main::uses_layer_shell(&window) }
    #[cfg(not(target_os = "linux"))]
    { let _ = window; false }
}

#[tauri::command]
pub fn move_wayland_main(window: tauri::WebviewWindow, dx: f64, dy: f64) -> bool {
    #[cfg(target_os = "linux")]
    { crate::app::setup::wayland_main::move_window(&window, dx, dy) }
    #[cfg(not(target_os = "linux"))]
    { let _ = (window, dx, dy); false }
}

#[tauri::command]
pub fn start_wayland_main_drag(window: tauri::WebviewWindow, x: f64, y: f64) -> Option<u32> {
    #[cfg(target_os = "linux")]
    { crate::app::setup::wayland_main::start_drag(&window, x, y) }
    #[cfg(not(target_os = "linux"))]
    { let _ = (window, x, y); None }
}

#[tauri::command]
pub fn finish_wayland_main_drag(window: tauri::WebviewWindow, ticket: u32, cancelled: bool) -> bool {
    #[cfg(target_os = "linux")]
    { crate::app::setup::wayland_main::finish_drag(&window, ticket, cancelled) }
    #[cfg(not(target_os = "linux"))]
    { let _ = (window, ticket, cancelled); false }
}
