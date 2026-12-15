use crate::app::window_manager::toggle_window;
use crate::app_state::SettingsState;
use std::sync::atomic::Ordering;
use tauri::{AppHandle, Manager};

pub fn handle_global_shortcut(app: &AppHandle, shortcut: &tauri_plugin_global_shortcut::Shortcut) {
    use crate::app::commands::hotkey_cmd::desktop_shortcut;
    dispatch_global_shortcut(app, |raw| desktop_shortcut(raw).as_ref() == Some(shortcut));
}

pub(crate) fn dispatch_global_shortcut(app: &AppHandle, matches: impl Fn(&str) -> bool) {
    let settings = app.state::<SettingsState>();
    let setting_matches = |setting: &std::sync::Mutex<String>| matches(&setting.lock().unwrap());

    let main_items = {
        let val = settings.main_hotkey.lock().unwrap().clone();
        crate::app::commands::hotkey_cmd::parse_hotkey_list(&val)
    };
    for item in main_items {
        if matches(&item) {
            toggle_window(app);
            return;
        }
    }

    if setting_matches(&settings.sequential_paste_hotkey) {
        crate::services::paste_queue::start_step(app.clone(), false);
    }

    if setting_matches(&settings.rich_paste_hotkey) {
        crate::services::clipboard_ops::paste_latest_rich(app.clone());
    }

    if setting_matches(&settings.search_hotkey) {
        toggle_window(app);
        crate::app::main_search::request(app);
    }

    if settings.screenshot_enabled.load(Ordering::Relaxed) {
        if setting_matches(&settings.screenshot_hotkey) {
            // The show path may have to rebuild the selector after the idle
            // destroyer took it, and `build()` cannot run on this thread.
            // The await is load-bearing: `show_region_selector` is an async
            // command, and `let _ = future` compiles happily while dropping
            // the future on the floor, so the body never runs and the hotkey
            // does nothing at all.
            let app = app.clone();
            tauri::async_runtime::spawn(async move {
                if let Err(err) =
                    crate::app::commands::screenshot_cmd::show_region_selector(app, None, None).await
                {
                    crate::warn!("[hotkey] Failed to show the region selector: {}", err);
                }
            });
            return;
        }

        // Whole-display capture. Shares the `screenshot_enabled` gate rather
        // than growing a second toggle: turning off "region capture" means the
        // user does not want screenshots stealing a global hotkey, and leaving
        // this one armed would be the surprising half of that.
        if setting_matches(&settings.screenshot_full_hotkey) {
            let app = app.clone();
            tauri::async_runtime::spawn(async move {
                if let Err(err) =
                    crate::app::commands::screenshot_cmd::capture_full_screen(app, None, None).await
                {
                    crate::warn!("[hotkey] Failed to capture the full screen: {}", err);
                }
            });
            return;
        }
    }

    if settings.quick_paste_enabled.load(Ordering::Relaxed)
        && setting_matches(&settings.quick_paste_hotkey)
    {
        queue_quick_paste_toggle(app.clone());
    }
}

pub(crate) fn queue_quick_paste_toggle(app: AppHandle) {
    tauri::async_runtime::spawn(async move {
        if dzc_platform::runtime::is_native_wayland() {
            let host = app.state::<crate::app::ipc_host::DesktopHost>();
            if let Err(err) = host.wait_for_startup().await {
                crate::warn!("Could not initialize the clipboard host for quick paste: {err}");
                #[cfg(target_os = "linux")]
                super::wayland_shortcuts::report_failure(&app, "quick_paste_open_failed");
                return;
            }
        }
        if let Err(err) = crate::app::commands::quick_paste_cmd::toggle_quick_paste(app.clone()).await {
            crate::warn!("Could not toggle quick paste: {err}");
            #[cfg(target_os = "linux")]
            if dzc_platform::runtime::is_native_wayland() && err != "QuickPasteRequestCancelled" {
                super::wayland_shortcuts::report_failure(&app, if err == "QuickPasteDisabled" {
                    "quick_paste_disabled_hint"
                } else {
                    "quick_paste_open_failed"
                });
            }
        }
    });
}
