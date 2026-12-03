mod docking;
#[cfg(target_os = "linux")]
pub(crate) mod wayland_main;
#[cfg(target_os = "linux")]
pub(crate) use docking::{park_x11_docked_window, x11_docked_position};
mod services;
mod shortcuts;
mod storage;
mod tray;
mod window;
#[cfg(target_os = "linux")]
pub(crate) mod wayland_shortcuts;

use crate::global_state::GLOBAL_APP_HANDLE;
use crate::info;
#[cfg(target_os = "windows")]
use crate::infrastructure::windows_ext::WindowExt;
use crate::services::sensitive_align::spawn_sensitive_alignment;
use dzc_core::api::HistoryService;
use tauri::App;

#[cfg(target_os = "windows")]
use services::{init_win32_hooks, setup_taskbar_listener};
use services::start_services;
use storage::{resolve_data_dir, setup_state};
use tray::{register_open_settings_panel_events, setup_tray};
use window::{apply_initial_theme, setup_main_window};

pub(crate) use shortcuts::dispatch_global_shortcut;
pub(crate) use shortcuts::queue_quick_paste_toggle;
pub use shortcuts::handle_global_shortcut;
pub(super) use window::restore_recreated_appearance;
pub use window::handle_window_event;
pub(crate) use window::is_background_launch;

pub(crate) fn is_wayland_shortcut_launch(args: &[String], shortcut: &str) -> bool {
    matches!(args, [_, command] if command == shortcut)
        && dzc_platform::runtime::is_native_wayland()
}

#[cfg(target_os = "linux")]
fn linux_service_disabled(service: &str) -> bool {
    std::env::var("DEZIRCLIP_DISABLE_LINUX_SERVICES")
        .or_else(|_| std::env::var("TIEZ_DISABLE_LINUX_SERVICES"))
        .ok()
        .map(|value| {
            value
                .split([',', ';', ' '])
                .map(str::trim)
                .filter(|item| !item.is_empty())
                .any(|item| item.eq_ignore_ascii_case(service) || item.eq_ignore_ascii_case("all"))
        })
        .unwrap_or(false)
}

pub fn init(app: &mut App) -> Result<(), Box<dyn std::error::Error>> {
    // Runs on the thread Tauri dispatches window teardown and creation on, which
    // the idle destroyer needs in order to never block on a label release.
    crate::app::idle_destroyer::note_main_thread();

    let app_handle = app.handle().clone();

    // Initialize GLOBAL_APP_HANDLE for Win32 hooks
    let _ = GLOBAL_APP_HANDLE.set(app_handle.clone());
    register_open_settings_panel_events(&app_handle);

    // 1. Data Directory & Migration
    let app_dir = resolve_data_dir(app)?;

    // 2. Logger Initialization
    crate::logger::init(app_dir.join("dezirclip.log"));
    info!(">>> [STARTUP] DezirClip starting up...");

    // 3. Database Initialization
    let db_path = app_dir.join("clipboard.db");
    let database = HistoryService::open_desktop(&db_path).map_err(|e| {
        let err_msg = format!("数据库初始化失败: {}", e);
        #[cfg(target_os = "windows")]
        {
            WindowExt::show_error_box("DezirClip 启动错误", &err_msg);
        }
        #[cfg(not(target_os = "windows"))]
        {
            // On non-Windows platforms, log the error instead of showing a message box
            eprintln!("{}", err_msg);
        }
        e
    })?;
    if database.reset_unelevated_game_mode(crate::app::commands::system_cmd::check_is_admin) {
        info!(">>> [STARTUP] Game Mode active without Admin privileges. Resetting to default.");
    }
    let settings = database.desktop_startup_preferences();
    let privacy_active = database
        .runtime_snapshot(chrono::Utc::now().timestamp_millis())
        .is_ok_and(|snapshot| snapshot.session.active);

    // 5. App State Management
    setup_state(app, database, &settings, app_dir);
    spawn_sensitive_alignment(app_handle.clone());

    // 6. Window Initialization (Pinned/Focus)
    let args: Vec<String> = std::env::args().collect();
    let quick_paste_launch = is_wayland_shortcut_launch(&args, "--quick-paste");
    let sequential_paste_launch = is_wayland_shortcut_launch(&args, "--paste-next");
    setup_main_window(
        app, &settings, is_background_launch(&args) || quick_paste_launch || sequential_paste_launch,
    );

    // 6.1 External Drag-Drop (Web Images)
    #[cfg(windows)]
    crate::infrastructure::windows_api::drag_drop::register_emoji_drag_drop(app_handle.clone());

    // 7. Background Services & Monitors
    start_services(app, &settings, app_handle.clone());
    crate::app::updater::start_automatic_checks(app_handle.clone());

    // 8. Tray Setup
    setup_tray(app, settings.hide_tray_icon, privacy_active);

    // 9. Theme Initial Application
    apply_initial_theme(app.handle());

    // 9a. Idle Webview Destroyer (low-memory optimization)
    crate::app::idle_destroyer::spawn_idle_destroyer(app_handle.clone());

    // 10. Win32 Hook Initialization
    #[cfg(target_os = "windows")]
    init_win32_hooks(app);

    // 10a. Linux Mouse Hotkey Listener (for MouseMiddle global shortcut)
    #[cfg(target_os = "linux")]
    if !dzc_platform::runtime::is_native_wayland() && !linux_service_disabled("mouse_hotkey") {
        crate::infrastructure::linux_api::mouse_hotkey::start_mouse_hotkey_listener();
    }

    // 11. TaskbarCreated & Subclass
    #[cfg(target_os = "windows")]
    setup_taskbar_listener(app);

    if quick_paste_launch {
        queue_quick_paste_toggle(app_handle);
    } else if sequential_paste_launch {
        crate::services::paste_queue::start_step(app_handle, false);
    } else if is_wayland_shortcut_launch(&args, "--search") {
        crate::app::main_search::present(app_handle, None);
    }

    Ok(())
}
