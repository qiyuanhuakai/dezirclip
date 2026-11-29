use super::docking::start_edge_docking_monitor;
#[cfg(target_os = "linux")]
use super::linux_service_disabled;
#[cfg(target_os = "windows")]
use crate::app::{
    hooks::{keyboard_proc, mouse_proc},
    system::tray_subclass_proc,
};
#[cfg(target_os = "windows")]
use crate::global_state::{HOOK_HANDLE, HOOK_MOUSE_HANDLE, HOOK_THREAD_ID, TASKBAR_CREATED_MSG};
use dzc_core::api::DesktopStartupPreferences;
#[cfg(target_os = "windows")]
use dzc_core::api::HistoryService;
#[cfg(target_os = "windows")]
use std::{ptr::null_mut, sync::atomic::Ordering};
use tauri::{App, AppHandle};
#[cfg(target_os = "windows")]
use tauri::Manager;
#[cfg(target_os = "windows")]
use windows::Win32::{
    Foundation::{HINSTANCE, HWND},
    System::LibraryLoader::GetModuleHandleW,
    UI::{Shell::SetWindowSubclass, WindowsAndMessaging::RegisterWindowMessageW},
};

fn start_core_background_services(app_handle: &AppHandle) {
    #[cfg(target_os = "windows")]
    {
        crate::infrastructure::windows_api::window_tracker::start_window_tracking(
            app_handle.clone(),
        );
    }
    #[cfg(target_os = "linux")]
    {
        if !linux_service_disabled("window_tracker") {
            crate::infrastructure::linux_api::window_tracker::start_window_tracking(
                app_handle.clone(),
            );
        }
    }
    crate::services::clipboard::start_clipboard_monitor(app_handle.clone());
    #[cfg(target_os = "linux")]
    {
        if !dzc_platform::runtime::is_native_wayland() && !linux_service_disabled("edge_docking") {
            start_edge_docking_monitor(app_handle.clone());
        }
    }
    #[cfg(not(target_os = "linux"))]
    start_edge_docking_monitor(app_handle.clone());
}

pub(super) fn start_services(app: &App, _s: &DesktopStartupPreferences, app_handle: AppHandle) {
    start_core_background_services(&app_handle);

    #[cfg(not(target_os = "windows"))]
    let _ = app;
    #[cfg(target_os = "windows")]
    let db_state = app.state::<HistoryService>();

    #[cfg(target_os = "linux")]
    {
        if dzc_platform::runtime::is_native_wayland() {
            crate::info!(">>> [STARTUP] Native Wayland experimental clipboard selected. Desktop interaction adapters remain unavailable; X11 fallback is disabled.");
        } else if std::env::var_os("DISPLAY").is_some() {
            crate::info!(">>> [STARTUP] X11 session selected; capabilities depend on runtime probes.");
        } else {
            crate::warn!(
                ">>> [STARTUP] No display server detected. Global shortcuts will not work."
            );
        }
    }

    let _ = crate::app::commands::hotkey_cmd::sync_hotkeys_from_settings(&app_handle);

    #[cfg(target_os = "windows")]
    {
        if db_state
.desktop_setting("app.use_win_v_shortcut")
            .unwrap_or(Some("false".to_string()))
            == Some("true".to_string())
        {
            if !crate::app::commands::system_cmd::get_registry_win_v_optimized_status() {
                let _ = crate::app::commands::trigger_registry_win_v_optimization(true);
            }
        }
    }
}

#[cfg(target_os = "windows")]
pub(super) fn init_win32_hooks(_app: &App) {
    std::thread::spawn(move || {
        use windows::Win32::UI::WindowsAndMessaging::{
            DispatchMessageW, GetMessageW, SetWindowsHookExW, TranslateMessage,
            UnhookWindowsHookEx, MSG, WH_KEYBOARD_LL, WH_MOUSE_LL,
        };
        unsafe {
            HOOK_THREAD_ID.store(
                windows::Win32::System::Threading::GetCurrentThreadId(),
                Ordering::Relaxed,
            );
            let h_instance = GetModuleHandleW(None).expect("Failed to get module handle");
            let h_hook = SetWindowsHookExW(
                WH_KEYBOARD_LL,
                Some(keyboard_proc),
                Some(HINSTANCE(h_instance.0)),
                0,
            )
            .expect("Failed to set hook");
            HOOK_HANDLE.store(h_hook.0 as _, Ordering::SeqCst);
            let h_mouse_hook = SetWindowsHookExW(
                WH_MOUSE_LL,
                Some(mouse_proc),
                Some(HINSTANCE(h_instance.0)),
                0,
            )
            .expect("Failed to set mouse hook");
            HOOK_MOUSE_HANDLE.store(h_mouse_hook.0 as _, Ordering::SeqCst);

            let mut msg = MSG::default();
            while GetMessageW(&mut msg, None, 0, 0).as_bool() {
                let _ = TranslateMessage(&msg);
                DispatchMessageW(&msg);
            }
            let _ = UnhookWindowsHookEx(h_hook);
            let h_mouse = HOOK_MOUSE_HANDLE.swap(null_mut(), Ordering::SeqCst);
            if !h_mouse.is_null() {
                let _ = UnhookWindowsHookEx(windows::Win32::UI::WindowsAndMessaging::HHOOK(
                    h_mouse as _,
                ));
            }
        }
    });
}

#[cfg(target_os = "windows")]
pub(super) fn setup_taskbar_listener(app: &App) {
    unsafe {
        let msg = RegisterWindowMessageW(windows::core::w!("TaskbarCreated"));
        if msg != 0 {
            TASKBAR_CREATED_MSG.store(msg, Ordering::Relaxed);
            if let Some(window) = app.get_webview_window("main") {
                if let Ok(hwnd) = window.hwnd() {
                    let _ = SetWindowSubclass(HWND(hwnd.0), Some(tray_subclass_proc), 1337, 0);
                }
            }
        }
    }
}
