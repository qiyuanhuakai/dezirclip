use crate::app::window_manager::toggle_window;
use crate::global_state::LAST_SHOW_TIMESTAMP;
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use tauri::{App, AppHandle, Emitter, Listener, Manager};

static OPEN_SETTINGS_PANEL_PENDING: AtomicBool = AtomicBool::new(false);
static LAST_TRAY_TOGGLE_TIMESTAMP: AtomicU64 = AtomicU64::new(0);
static TRAY_LEFT_BUTTON_ACTIVE: AtomicBool = AtomicBool::new(false);
static LAST_TRAY_LEFT_INTERACTION_TIMESTAMP: AtomicU64 = AtomicU64::new(0);
const TRAY_TOGGLE_DEBOUNCE_MS: u64 = 300;
const TRAY_BLUR_SUPPRESSION_MS: u64 = 500;

#[cfg(not(target_os = "linux"))]
fn tray_image(privacy_active: bool) -> tauri::image::Image<'static> {
    let bytes = if privacy_active {
        crate::infrastructure::TRAY_PRIVACY_PNG
    } else {
        crate::infrastructure::TRAY_PNG
    };
    tauri::image::Image::from_bytes(bytes).expect("valid tray icon")
}

fn now_millis() -> u64 {
    std::time::SystemTime::now()
        .duration_since(std::time::UNIX_EPOCH)
        .unwrap()
        .as_millis() as u64
}

pub(super) fn register_open_settings_panel_events(app: &AppHandle) {
    let app_for_ready = app.clone();
    let _ = app.listen("settings-panel-listener-ready", move |_| {
        if OPEN_SETTINGS_PANEL_PENDING.swap(false, Ordering::SeqCst) {
            let _ = app_for_ready.emit("open-settings-panel", ());
        }
    });
    let _ = app.listen("open-settings-panel-consumed", |_| {
        OPEN_SETTINGS_PANEL_PENDING.store(false, Ordering::SeqCst);
    });
}

pub(super) fn show_settings(app: &AppHandle) {
    OPEN_SETTINGS_PANEL_PENDING.store(true, Ordering::SeqCst);
    if !crate::app::idle_destroyer::ensure_main_window(app) {
        OPEN_SETTINGS_PANEL_PENDING.store(false, Ordering::SeqCst);
        return;
    }
    if let Some(window) = app.get_webview_window("main") {
        crate::app::webview_memory::restore_window_memory(&window, "open-settings");
        let _ = window.set_focusable(true);
        // The tray can be what reopens a window the idle destroyer tore down, so
        // this is the same "rebuilt, nothing drawn yet" case as the hotkey. The
        // emit belongs inside the gate too: the rebuilt frontend is not
        // listening yet, and a pending panel is replayed when it does arrive.
        let show_window = window.clone();
        let handle = app.clone();
        crate::app::idle_destroyer::show_main_window_when_ready(app, move || {
            let _ = show_window.show();
            crate::app::idle_destroyer::notify_main_window_shown(&handle);
            LAST_SHOW_TIMESTAMP.store(now_millis(), Ordering::Relaxed);
            #[cfg(windows)]
            if let Ok(hwnd) = show_window.hwnd() {
                let _ = crate::infrastructure::windows_ext::WindowExt::allow_activation(windows::Win32::Foundation::HWND(hwnd.0));
            }
            let _ = show_window.set_focus();
            let _ = handle.emit("open-settings-panel", ());
        });
    } else {
        OPEN_SETTINGS_PANEL_PENDING.store(false, Ordering::SeqCst);
    }
}

#[cfg(any(test, not(target_os = "linux")))]
fn should_toggle_window_for_tray_click(
    button: tauri::tray::MouseButton,
    button_state: tauri::tray::MouseButtonState,
) -> bool {
    matches!(
        (button, button_state),
        (
            tauri::tray::MouseButton::Left,
            tauri::tray::MouseButtonState::Up
        )
    )
}

#[cfg(any(test, not(target_os = "linux")))]
fn should_mark_tray_left_button_down(
    button: tauri::tray::MouseButton,
    button_state: tauri::tray::MouseButtonState,
) -> bool {
    matches!(
        (button, button_state),
        (
            tauri::tray::MouseButton::Left,
            tauri::tray::MouseButtonState::Down
        )
    )
}

fn mark_tray_left_button_down(
    tray_press_active: &AtomicBool,
    last_left_interaction_ms: &AtomicU64,
    now_ms: u64,
) {
    tray_press_active.store(true, Ordering::SeqCst);
    last_left_interaction_ms.store(now_ms, Ordering::SeqCst);
}

fn mark_tray_left_button_up(
    tray_press_active: &AtomicBool,
    last_left_interaction_ms: &AtomicU64,
    now_ms: u64,
) {
    tray_press_active.store(false, Ordering::SeqCst);
    last_left_interaction_ms.store(now_ms, Ordering::SeqCst);
}

fn should_suppress_blur_for_tray_click(
    tray_press_active: &AtomicBool,
    last_left_interaction_ms: &AtomicU64,
    now_ms: u64,
) -> bool {
    if tray_press_active.load(Ordering::SeqCst) {
        return true;
    }
    let previous = last_left_interaction_ms.load(Ordering::SeqCst);
    previous != 0 && now_ms.saturating_sub(previous) < TRAY_BLUR_SUPPRESSION_MS
}

fn should_accept_tray_toggle(last_toggle_timestamp: &AtomicU64, now_ms: u64) -> bool {
    loop {
        let previous = last_toggle_timestamp.load(Ordering::SeqCst);
        if previous != 0 && now_ms.saturating_sub(previous) < TRAY_TOGGLE_DEBOUNCE_MS {
            return false;
        }

        if last_toggle_timestamp
            .compare_exchange(previous, now_ms, Ordering::SeqCst, Ordering::SeqCst)
            .is_ok()
        {
            return true;
        }
    }
}

fn tray_labels(app: &App) -> [&'static str; 3] {
    let saved = app.state::<dzc_core::api::HistoryService>().desktop_setting("app.language").ok().flatten();
    let language = match saved.as_deref() {
        Some(value @ ("zh" | "tw" | "en")) => value,
        _ => dzc_platform::message_language::system_language(),
    };
    match language {
        "zh" => ["显示/隐藏", "设置", "退出 DezirClip"],
        "tw" => ["顯示/隱藏", "設定", "結束 DezirClip"],
        _ => ["Show/Hide", "Settings", "Quit DezirClip"],
    }
}

pub(super) fn setup_tray(app: &App, hide_tray: bool, privacy_active: bool) {
    #[cfg(target_os = "linux")]
    setup_linux_tray(app, hide_tray, privacy_active);
    #[cfg(not(target_os = "linux"))]
    setup_native_tray(app, hide_tray, privacy_active);

    let app_handle = app.handle().clone();
    let _ = app.listen("privacy-state-changed", move |event| {
        let Ok(snapshot) = serde_json::from_str::<dzc_core::api::RuntimeSnapshot>(event.payload()) else {
            return;
        };
        #[cfg(target_os = "linux")]
        {
            let active = snapshot.session.active;
            let _ = app_handle.run_on_main_thread(move ||
                crate::infrastructure::linux_api::tray::set_tray_privacy(active));
        }
        #[cfg(not(target_os = "linux"))]
        if let Some(tray) = app_handle.tray_by_id("main_tray") {
            let _ = tray.set_icon(Some(tray_image(snapshot.session.active)));
        }
    });
}

#[cfg(not(target_os = "linux"))]
fn setup_native_tray(app: &App, hide_tray: bool, privacy_active: bool) {
    use tauri::menu::{Menu, MenuItem};
    use tauri::tray::TrayIconBuilder;

    let [show, settings, quit] = tray_labels(app);
    let show_i = MenuItem::with_id(app, "show_hide", show, true, None::<&str>).unwrap();
    let settings_i = MenuItem::with_id(app, "settings", settings, true, None::<&str>).unwrap();
    let quit_i = MenuItem::with_id(app, "quit", quit, true, None::<&str>).unwrap();
    let menu = Menu::with_items(app, &[&show_i, &settings_i, &quit_i]).unwrap();
    let tray = TrayIconBuilder::with_id("main_tray")
        .icon(tray_image(privacy_active))
        .tooltip("DezirClip")
        .show_menu_on_left_click(false)
        .menu(&menu)
        .on_menu_event(|app, event| {
            match event.id.as_ref() {
                "show_hide" => toggle_window(app),
                "settings" => show_settings(app),
                "quit" => {
                    crate::app::app_exit::request_app_exit();
                    app.exit(0);
                }
                _ => {}
            }
        })
        .on_tray_icon_event(|tray, event| {
            if let tauri::tray::TrayIconEvent::Click {
                button,
                button_state,
                ..
            } = event
            {
                if should_mark_tray_left_button_down(button, button_state) {
                    mark_tray_left_button_down(
                        &TRAY_LEFT_BUTTON_ACTIVE,
                        &LAST_TRAY_LEFT_INTERACTION_TIMESTAMP,
                        now_millis(),
                    );
                }
                if should_toggle_window_for_tray_click(button, button_state) {
                    mark_tray_left_button_up(
                        &TRAY_LEFT_BUTTON_ACTIVE,
                        &LAST_TRAY_LEFT_INTERACTION_TIMESTAMP,
                        now_millis(),
                    );
                }
                if should_toggle_window_for_tray_click(button, button_state)
                    && should_accept_tray_toggle(&LAST_TRAY_TOGGLE_TIMESTAMP, now_millis())
                {
                    let app = tray.app_handle();
                    toggle_window(app);
                }
            }
        })
        .build(app)
        .expect("Failed to build tray");

    let _ = tray.set_visible(!hide_tray);
    app.manage(tray);
}

#[cfg(target_os = "linux")]
fn setup_linux_tray(app: &App, hide_tray: bool, privacy_active: bool) {
    use crate::infrastructure::linux_api::tray::{setup_status_icon, TrayCallbacks};

    let app_for_left = app.handle().clone();
    let app_for_show = app.handle().clone();
    let app_for_settings = app.handle().clone();
    let app_for_quit = app.handle().clone();

    setup_status_icon(
        hide_tray,
        privacy_active,
        TrayCallbacks {
            labels: tray_labels(app),
            on_left_click: Box::new(move || {
                mark_tray_left_button_down(
                    &TRAY_LEFT_BUTTON_ACTIVE,
                    &LAST_TRAY_LEFT_INTERACTION_TIMESTAMP,
                    now_millis(),
                );
                mark_tray_left_button_up(
                    &TRAY_LEFT_BUTTON_ACTIVE,
                    &LAST_TRAY_LEFT_INTERACTION_TIMESTAMP,
                    now_millis(),
                );
                if should_accept_tray_toggle(&LAST_TRAY_TOGGLE_TIMESTAMP, now_millis()) {
                    toggle_window(&app_for_left);
                }
            }),
            on_show_hide: Box::new(move || toggle_window(&app_for_show)),
            on_settings: Box::new(move || show_settings(&app_for_settings)),
            on_quit: Box::new(move || {
                crate::app::app_exit::request_app_exit();
                app_for_quit.exit(0);
            }),
        },
    );
}

#[cfg(test)]
mod tray_tests {
    use super::{
        mark_tray_left_button_up, should_accept_tray_toggle, should_mark_tray_left_button_down,
        should_suppress_blur_for_tray_click, should_toggle_window_for_tray_click,
    };
    use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
    use tauri::tray::{MouseButton, MouseButtonState};

    #[test]
    fn tray_left_click_toggles_only_on_release() {
        assert!(!should_toggle_window_for_tray_click(
            MouseButton::Left,
            MouseButtonState::Down
        ));
        assert!(should_toggle_window_for_tray_click(
            MouseButton::Left,
            MouseButtonState::Up
        ));
    }

    #[test]
    fn tray_non_left_click_never_toggles_window() {
        assert!(!should_toggle_window_for_tray_click(
            MouseButton::Right,
            MouseButtonState::Up
        ));
        assert!(!should_toggle_window_for_tray_click(
            MouseButton::Middle,
            MouseButtonState::Up
        ));
    }

    #[test]
    fn tray_toggle_debounce_rejects_repeated_platform_events() {
        let last_toggle = AtomicU64::new(0);

        assert!(should_accept_tray_toggle(&last_toggle, 1_000));
        assert!(!should_accept_tray_toggle(&last_toggle, 1_050));
        assert!(!should_accept_tray_toggle(&last_toggle, 1_299));
        assert!(should_accept_tray_toggle(&last_toggle, 1_300));
    }

    #[test]
    fn tray_left_button_down_marks_blur_suppression_window() {
        assert!(should_mark_tray_left_button_down(
            MouseButton::Left,
            MouseButtonState::Down
        ));
        assert!(!should_mark_tray_left_button_down(
            MouseButton::Left,
            MouseButtonState::Up
        ));
        assert!(!should_mark_tray_left_button_down(
            MouseButton::Right,
            MouseButtonState::Down
        ));
    }

    #[test]
    fn tray_blur_suppression_expires_after_click_window() {
        let tray_press_active = AtomicBool::new(false);
        let last_left_interaction = AtomicU64::new(2_000);

        assert!(should_suppress_blur_for_tray_click(
            &tray_press_active,
            &last_left_interaction,
            2_100
        ));
        assert!(should_suppress_blur_for_tray_click(
            &tray_press_active,
            &last_left_interaction,
            2_499
        ));
        assert!(!should_suppress_blur_for_tray_click(
            &tray_press_active,
            &last_left_interaction,
            2_500
        ));
    }

    #[test]
    fn tray_blur_suppression_covers_entire_long_press() {
        let tray_press_active = AtomicBool::new(true);
        let last_left_interaction = AtomicU64::new(2_000);

        assert!(should_suppress_blur_for_tray_click(
            &tray_press_active,
            &last_left_interaction,
            3_200
        ));
    }

    #[test]
    fn tray_left_button_up_extends_blur_suppression_window() {
        let tray_press_active = AtomicBool::new(true);
        let last_left_interaction = AtomicU64::new(2_000);

        mark_tray_left_button_up(&tray_press_active, &last_left_interaction, 3_200);

        assert!(!tray_press_active.load(Ordering::SeqCst));
        assert!(should_suppress_blur_for_tray_click(
            &tray_press_active,
            &last_left_interaction,
            3_450
        ));
    }
}

pub(super) fn suppresses_window_blur(now_ms: u64) -> bool {
    should_suppress_blur_for_tray_click(
        &TRAY_LEFT_BUTTON_ACTIVE,
        &LAST_TRAY_LEFT_INTERACTION_TIMESTAMP,
        now_ms,
    )
}
