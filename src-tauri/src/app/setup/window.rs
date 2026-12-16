use super::tray;
use crate::app_state::SettingsState;
use crate::global_state::*;
use dzc_core::api::{DesktopStartupPreferences, HistoryService};
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::sync::{Mutex, OnceLock};
use tauri::{App, AppHandle, Manager};
#[cfg(target_os = "windows")]
use windows::Win32::Foundation::{HWND, POINT};
#[cfg(target_os = "windows")]
use crate::infrastructure::windows_ext::WindowExt;

static WINDOW_SIZE_SAVE_PENDING: AtomicBool = AtomicBool::new(false);
static LAST_WINDOW_SIZE_EVENT_MS: AtomicU64 = AtomicU64::new(0);
static LAST_WINDOW_SIZE: OnceLock<Mutex<(u32, u32)>> = OnceLock::new();

fn apply_saved_size(window: &tauri::WebviewWindow, size: Option<(u32, u32)>) {
    if let Some((width, height)) = size {
        let _ = window.set_size(tauri::PhysicalSize::new(width, height));
    }
}

#[cfg(target_os = "linux")]
fn prepare_native_wayland_main(window: &tauri::WebviewWindow) {
    if dzc_platform::runtime::is_native_wayland() {
        if crate::app::idle_destroyer::runs_on_main_thread() {
            super::wayland_main::prepare(window);
        } else {
            let main = window.clone();
            let _ = window.run_on_main_thread(move || super::wayland_main::prepare(&main));
        }
    }
}

pub(in crate::app) fn restore_recreated_appearance(app: &AppHandle, window: &tauri::WebviewWindow) {
    #[cfg(target_os = "linux")]
    prepare_native_wayland_main(window);
    let db = app.state::<HistoryService>();
    apply_saved_size(window, db.saved_window_size().ok().flatten());
    apply_initial_theme(app);
}

pub(crate) fn is_background_launch(args: &[String]) -> bool {
    args.iter().skip(1).any(|arg| matches!(arg.as_str(), "--autostart" | "--minimized"))
}

pub(super) fn setup_main_window(app: &App, s: &DesktopStartupPreferences, background: bool) {
    let native_wayland = dzc_platform::runtime::is_native_wayland();
    let effective_pinned = s.window_pinned && !native_wayland;
    WINDOW_PINNED.store(s.window_pinned, Ordering::Relaxed);

    if let Some(window) = app.get_webview_window("main") {
        #[cfg(target_os = "linux")]
        prepare_native_wayland_main(&window);
        apply_saved_size(&window, s.window_size);
        if !native_wayland {
            let _ = window.set_always_on_top(effective_pinned);
        }
        #[cfg(not(windows))]
        let _ = window.set_focusable(!effective_pinned);
        #[cfg(windows)]
        {
            let _ = window.set_focusable(false);
            if let Ok(hwnd) = window.hwnd() {
                let _ = WindowExt::prevent_activation(HWND(hwnd.0));
            }
        }
    }

    // A Wayland desktop launch must work even with no tray host or shortcut portal.
    let should_show_window = (!native_wayland && cfg!(debug_assertions))
        || (!background && (native_wayland || !s.silent_start));
    if should_show_window {
        if let Some(window) = app.get_webview_window("main") {
            crate::app::webview_memory::restore_window_memory(&window, "startup-show");
            #[cfg(target_os = "linux")]
            if native_wayland {
                let handle = app.handle().clone();
                let target = crate::app::wayland_paste::MainTargetProbe::start(app.handle());
                let request = crate::app::idle_destroyer::begin_show_request();
                crate::app::idle_destroyer::complete_main_show(app.handle(), request, move || {
                    let _ = window.show();
                    crate::app::idle_destroyer::notify_main_window_shown(&handle);
                }, target);
                return;
            }
            let _ = window.show();
            crate::app::idle_destroyer::notify_main_window_shown(app.handle());
        }
    }
}

pub(super) fn apply_initial_theme(app: &AppHandle) {
    let db_state = app.state::<HistoryService>();
    let theme = db_state
.desktop_setting("app.theme")
        .unwrap_or(Some("retro".to_string()))
        .unwrap_or("retro".to_string());
    let mode = db_state
.desktop_setting("app.color_mode")
        .unwrap_or(Some("system".to_string()));

    if let Some(window) = app.get_webview_window("main") {
        let _ = crate::app::commands::set_theme(
            app.clone(),
            window,
            app.state::<SettingsState>(),
            db_state,
            theme,
            mode,
            None,
        );
    }
}

pub fn handle_window_event(window: &tauri::Window, event: &tauri::WindowEvent) {
    match event {
        tauri::WindowEvent::Destroyed if window.label() == "main" => {
            crate::app::commands::qr_cmd::zoom::clear();
        }
        tauri::WindowEvent::Destroyed if window.label() == "region-select" => {
            crate::app::commands::screenshot_cmd::clear_region_capture();
        }
        tauri::WindowEvent::Focused(focused) => {
            if window.label() != "main" {
                return;
            }
            IS_MAIN_WINDOW_FOCUSED.store(*focused, Ordering::Relaxed);
            if *focused {
                #[cfg(target_os = "windows")]
                unsafe {
                    let hwnd = windows::Win32::UI::WindowsAndMessaging::GetForegroundWindow();
                    if !hwnd.0.is_null() {
                        if let Ok(h) = window.hwnd() {
                            if hwnd.0 != h.0 {
                                crate::LAST_ACTIVE_HWND.store(hwnd.0 as usize, Ordering::Relaxed);
                            }
                        }
                    }
                }
            } else {
                // A passive history click must leave the current input active.
                // Search, editing and keyboard dialogs explicitly enable focus.
                #[cfg(windows)]
                if let Ok(hwnd) = window.hwnd() {
                    let _ = window.set_focusable(false);
                    let _ = WindowExt::prevent_activation(HWND(hwnd.0));
                }
                #[cfg(target_os = "linux")]
                if !dzc_platform::runtime::is_native_wayland() && !window.is_focused().unwrap_or(true) {
                    let _ = window.set_focusable(false);
                }
                handle_blur(window);
            }
        }
        tauri::WindowEvent::Resized(size) => {
            // The region overlay is sized to a monitor, so a size change here
            // can be tao's WM_DPICHANGED handling undoing the geometry we
            // asked for. Spending the correction from `Resized` rather than
            // only from `ScaleFactorChanged` is what makes it reliable: a DPI
            // message the OS dispatches directly can reach us before tao's own
            // SetWindowPos runs, so a correction issued from that event can
            // still be overtaken. `Resized` cannot arrive until the size has
            // settled. The flag is one-shot, so this cannot chase itself.
            if window.label() == "region-select" {
                crate::app::commands::screenshot_cmd::confirm_overlay_size(window);
                return;
            }
            if window.label() != "main" {
                return;
            }
            if window.is_minimized().unwrap_or(false) || window.is_maximized().unwrap_or(false) {
                return;
            }
            if !crate::app::commands::qr_cmd::zoom::temporary_size(*size) {
                persist_window_size(window, size.width, size.height);
            }
        }
        tauri::WindowEvent::ScaleFactorChanged { .. } => {
            // The overlay is the one window here that gets moved between
            // displays at runtime, and the OS rescales it when it lands.
            crate::app::commands::screenshot_cmd::reassert_overlay_geometry(window);
        }
        tauri::WindowEvent::CloseRequested { api, .. } => {
            if window.label() == "region-select" {
                crate::app::commands::screenshot_cmd::clear_region_capture();
            }
            if window.label() != "main" {
                return;
            }
            api.prevent_close();
            crate::app::commands::qr_cmd::zoom::restore(window);
            let _ = window.hide();
            if let Some(webview_window) = window.app_handle().get_webview_window("main") {
                crate::app::webview_memory::lower_window_memory(
                    &webview_window,
                    "close-request-hide",
                );
            }
            crate::app::idle_destroyer::mark_hidden();
            NAVIGATION_ENABLED.store(false, Ordering::SeqCst);
            NAVIGATION_MODE_ACTIVE.store(false, Ordering::SeqCst);
        }
        _ => {}
    }
}

fn persist_window_size(window: &tauri::Window, width: u32, height: u32) {
    if width < 200 || height < 200 {
        return;
    }

    let store = LAST_WINDOW_SIZE.get_or_init(|| Mutex::new((0, 0)));
    {
        let mut guard = store.lock().unwrap();
        *guard = (width, height);
    }

    let now = std::time::SystemTime::now()
        .duration_since(std::time::UNIX_EPOCH)
        .unwrap()
        .as_millis() as u64;
    LAST_WINDOW_SIZE_EVENT_MS.store(now, Ordering::Relaxed);

    if WINDOW_SIZE_SAVE_PENDING.swap(true, Ordering::SeqCst) {
        return;
    }

    let app_handle = window.app_handle().clone();
    std::thread::spawn(move || loop {
        std::thread::sleep(std::time::Duration::from_millis(250));
        let last_event = LAST_WINDOW_SIZE_EVENT_MS.load(Ordering::Relaxed);
        let now = std::time::SystemTime::now()
            .duration_since(std::time::UNIX_EPOCH)
            .unwrap()
            .as_millis() as u64;
        if now.saturating_sub(last_event) < 200 {
            continue;
        }

        let (w, h) = {
            let guard = LAST_WINDOW_SIZE.get().unwrap().lock().unwrap();
            *guard
        };

        if let Some(db_state) = app_handle.try_state::<HistoryService>() {
            let history = db_state;
            if let Ok(state) = history.runtime_snapshot(chrono::Utc::now().timestamp_millis()) {
                let _ = history.set_window_size(w, h, state.privacy_epoch);
            }
        }

        // A resize may arrive while the previous pair is being written.
        let latest = LAST_WINDOW_SIZE.get().unwrap().lock().unwrap();
        if *latest != (w, h) {
            continue;
        }
        WINDOW_SIZE_SAVE_PENDING.store(false, Ordering::SeqCst);
        break;
    });
}

fn blurred_main_is_visible(visible: Option<bool>, focused: Option<bool>) -> bool {
    matches!((visible, focused), (Some(true), Some(false)))
}

fn main_blur_can_hide(window: &tauri::Window) -> bool {
    if !blurred_main_is_visible(window.is_visible().ok(), window.is_focused().ok()) {
        return false;
    }
    if IGNORE_BLUR.load(Ordering::Relaxed) || WINDOW_PINNED.load(Ordering::Relaxed) {
        return false;
    }

    // Wayland can move keyboard focus away while the source still owns a drag.
    // Hiding the source surface before the drop cancels the compositor transfer.
    if crate::infrastructure::file_drag::active() {
        return false;
    }

    if window.app_handle().webview_windows().iter().any(|(label, preview)|
        crate::infrastructure::preview_activation::is_preview_label(label) && preview.is_focused().unwrap_or(false)) {
        return false;
    }
    #[cfg(target_os = "windows")]
    {
        if let Ok(position) = window.cursor_position() {
            if crate::infrastructure::preview_activation::hit_test(window.app_handle(), POINT { x: position.x as i32, y: position.y as i32 }) {
                return false;
            }
        }
    }

    let settings = window.app_handle().state::<SettingsState>();
    if settings.edge_docking.load(Ordering::Relaxed) && !dzc_platform::runtime::is_native_wayland() {
        return false;
    }

    let now = std::time::SystemTime::now()
        .duration_since(std::time::UNIX_EPOCH)
        .unwrap()
        .as_millis() as u64;
    if now.saturating_sub(LAST_SHOW_TIMESTAMP.load(Ordering::Relaxed)) < 500 {
        return false;
    }
    if tray::suppresses_window_blur(now) {
        return false;
    }

    if IS_MOUSE_BUTTON_DOWN.load(Ordering::SeqCst) {
        return false;
    }
    #[cfg(target_os = "windows")]
    unsafe {
        if (windows::Win32::UI::Input::KeyboardAndMouse::GetAsyncKeyState(0x01) as u16 & 0x8000)
            != 0
            || (windows::Win32::UI::Input::KeyboardAndMouse::GetAsyncKeyState(0x02) as u16 & 0x8000)
                != 0
        {
            return false;
        }
    }
    true
}

fn handle_blur(window: &tauri::Window) {
    if !main_blur_can_hide(window) { return; }
    let w = window.clone();
    std::thread::spawn(move || {
        std::thread::sleep(std::time::Duration::from_millis(200));
        let app = w.app_handle().clone();
        let _ = app.run_on_main_thread(move || {
            // A Quick-Paste handoff may have hidden main while this blur waited.
            // Recheck the native window and every guard where hide actually acts.
            if !main_blur_can_hide(&w) { return; }
            let _ = w.hide();
            if let Some(webview_window) = w.app_handle().get_webview_window("main") {
                crate::app::webview_memory::lower_window_memory(&webview_window, "blur-hide");
            }
            crate::app::idle_destroyer::mark_hidden();
            crate::app::window_manager::disable_main_navigation();
        });
    });
}

#[cfg(test)]
mod tests {
    #[test]
    fn late_blur_never_hides_or_restores_from_an_already_hidden_main() {
        assert!(super::blurred_main_is_visible(Some(true), Some(false)));
        for (visible, focused) in [(Some(false), Some(false)), (Some(false), Some(true)),
            (Some(true), Some(true)), (None, Some(false)), (Some(true), None)] {
            assert!(!super::blurred_main_is_visible(visible, focused));
        }
    }
}
