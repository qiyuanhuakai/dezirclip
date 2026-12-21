#![cfg_attr(not(debug_assertions), windows_subsystem = "windows")]

pub mod app;
pub mod app_state;
pub mod domain;
pub mod error;
pub mod global_state;
pub mod infrastructure;
pub mod logger;
pub mod migration;
pub mod services;

use crate::app::setup;
use crate::global_state::*;
#[cfg(target_os = "windows")]
use std::sync::atomic::Ordering;

const APP_IDENTIFIER: &str = "io.github.qiyuanhuakai.dezirclip";
const LEGACY_APP_IDENTIFIER: &str = "com.tiez.clipboard";

fn resolve_default_app_data_dir_for(identifier: &str) -> Option<std::path::PathBuf> {
    #[cfg(target_os = "windows")]
    {
        std::env::var_os("APPDATA")
            .map(std::path::PathBuf::from)
            .map(|path| path.join(identifier))
    }
    #[cfg(not(target_os = "windows"))]
    {
        if let Some(xdg) = std::env::var_os("XDG_DATA_HOME") {
            Some(std::path::PathBuf::from(xdg).join(identifier))
        } else {
            std::env::var_os("HOME")
                .map(std::path::PathBuf::from)
                .map(|path| path.join(".local").join("share").join(identifier))
        }
    }
}

fn resolve_startup_db_path() -> Option<std::path::PathBuf> {
    let executable = std::env::current_exe().ok();
    dzc_core::api::resolve_startup_database_path(
        resolve_default_app_data_dir_for(APP_IDENTIFIER).as_deref(),
        resolve_default_app_data_dir_for(LEGACY_APP_IDENTIFIER).as_deref(),
        executable.as_deref().and_then(std::path::Path::parent),
    )
}

fn should_disable_webview_gpu() -> bool {
    #[cfg(any(target_os = "windows", target_os = "linux"))]
    return resolve_startup_db_path().as_deref().is_some_and(dzc_platform::startup::probe_disable_webview_gpu);
    #[cfg(not(any(target_os = "windows", target_os = "linux")))]
    false
}

fn apply_webview2_gpu_switch() {
    // Default keeps the GPU enabled so theme animations and scrolling stay
    // smooth. Users who want the full memory win can opt in via the
    // Settings panel; the change then re-applies the env var through the
    // `save_setting` command and forces a webview recreate so it takes
    // effect without an app restart.
    let enabled = should_disable_webview_gpu();
    app::gpu_switcher::apply_gpu_disable_env(enabled);
}

#[cfg(all(test, any(target_os = "windows", target_os = "linux")))]
mod startup_probe_tests {
    use dzc_platform::startup::probe_disable_webview_gpu;
    use rusqlite::Connection;
    use std::{ffi::OsString, fs, path::{Path, PathBuf}};

    struct Profile(PathBuf);

    impl Profile {
        fn new() -> Self {
            let path = std::env::temp_dir().join(format!("dzc-startup-probe-{}", uuid::Uuid::new_v4()));
            fs::create_dir(&path).unwrap();
            Self(path)
        }

        fn database(&self) -> PathBuf {
            self.0.join("剪贴板 profile #1.sqlite")
        }

        fn snapshot(&self) -> Vec<(OsString, Vec<u8>)> {
            let mut files: Vec<_> = fs::read_dir(&self.0).unwrap().map(|entry| {
                let entry = entry.unwrap();
                (entry.file_name(), fs::read(entry.path()).unwrap())
            }).collect();
            files.sort_by(|left, right| left.0.cmp(&right.0));
            files
        }
    }

    impl Drop for Profile {
        fn drop(&mut self) { let _ = fs::remove_dir_all(&self.0); }
    }

    fn settings_database(path: &Path) -> Connection {
        let connection = Connection::open(path).unwrap();
        connection.execute_batch(
            "CREATE TABLE settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
             INSERT INTO settings VALUES ('app.disable_webview_gpu', 'TRUE');"
        ).unwrap();
        connection
    }

    #[test]
    fn startup_probe_does_not_initialize_missing_or_invalid_storage() {
        let profile = Profile::new();
        let path = profile.database();
        assert!(!probe_disable_webview_gpu(&path));
        assert!(profile.snapshot().is_empty());
        fs::write(&path, b"unreadable as a SQLite database").unwrap();
        let before = profile.snapshot();
        assert!(!probe_disable_webview_gpu(&path));
        assert_eq!(profile.snapshot(), before);
    }

    #[test]
    fn startup_probe_reads_legacy_and_checkpointed_wal_profiles_without_mutating_files() {
        let profile = Profile::new();
        let path = profile.database();
        let connection = settings_database(&path);
        drop(connection);
        assert!(probe_disable_webview_gpu(&path));
        let mut connection = Connection::open(&path).unwrap();
        assert_eq!(connection.query_row("PRAGMA journal_mode = WAL", [], |row| row.get::<_, String>(0)).unwrap(), "wal");
        for (value, expected) in [("true", true), ("1", true), ("True", true), ("TRUE", true), ("false", false), ("yes", false)] {
            connection.execute("UPDATE settings SET value = ?1", [value]).unwrap();
            drop(connection);
            let before = profile.snapshot();
            assert_eq!(before.len(), 1, "SQLite has checkpointed the profile");
            assert_eq!(probe_disable_webview_gpu(&path), expected, "{value}");
            assert_eq!(profile.snapshot(), before);
            connection = Connection::open(&path).unwrap();
        }
    }

    #[test]
    fn startup_probe_never_attempts_recovery_or_waits_on_an_active_writer() {
        let profile = Profile::new();
        let path = profile.database();
        let connection = settings_database(&path);
        let before = profile.snapshot();
        assert_eq!(before.len(), 1);
        connection.execute_batch("BEGIN").unwrap();
        let value: String = connection.query_row(
            "SELECT value FROM settings WHERE key = 'app.disable_webview_gpu'",
            [],
            |row| row.get(0),
        ).unwrap();
        assert_eq!(value, "TRUE");
        // On Linux, closing a second descriptor in the SQLite process can
        // drop its POSIX locks. Probe from a separate process, as at startup.
        let test = "startup_probe_tests::startup_probe_rejects_reader_lock_child";
        let child = std::process::Command::new(std::env::current_exe().unwrap())
            .args(["--ignored", "--exact", test])
            .env("DZC_TEST_STARTUP_PROBE_DATABASE", &path)
            .output()
            .unwrap();
        let output = String::from_utf8_lossy(&child.stdout);
        assert!(child.status.success() && output.contains(&format!("test {test} ... ok")),
                "{output}\n{}", String::from_utf8_lossy(&child.stderr));
        connection.execute_batch("ROLLBACK").unwrap();
        assert_eq!(profile.snapshot(), before);
        assert!(probe_disable_webview_gpu(&path));

        connection.execute_batch("BEGIN IMMEDIATE; UPDATE settings SET value = 'false';").unwrap();
        let before = profile.snapshot();
        assert!(!probe_disable_webview_gpu(&path));
        assert_eq!(profile.snapshot(), before);
        connection.execute_batch("ROLLBACK; PRAGMA journal_mode = WAL; UPDATE settings SET value = 'True';").unwrap();
        let before = profile.snapshot();
        assert_eq!(before.len(), 3, "SQLite writer owns its WAL and SHM");
        assert!(!probe_disable_webview_gpu(&path));
        assert_eq!(profile.snapshot(), before);
        drop(connection);
        assert!(probe_disable_webview_gpu(&path));
    }

    #[test]
    #[ignore = "launched by the parent test holding a private SQLite reader lock"]
    fn startup_probe_rejects_reader_lock_child() {
        let path = PathBuf::from(std::env::var_os("DZC_TEST_STARTUP_PROBE_DATABASE").unwrap());
        assert!(!probe_disable_webview_gpu(&path));
    }
}

fn main() {
    let mut arguments = std::env::args_os().skip(1);
    if let Some(command) = arguments.next().filter(|argument| argument == "--paste-next" || argument == "--toggle-privacy") {
        if arguments.next().is_some() || !dzc_platform::runtime::is_native_wayland() {
            eprintln!("{} takes no arguments and requires a native Wayland session", command.to_string_lossy());
            std::process::exit(2);
        }
    }
    if !app::app_exit::accept_relaunch() {
        return;
    }
    dzc_platform::video_preview::dispatch();
    dzc_platform::dispatch_export_guardian();
    #[cfg(target_os = "windows")]
    if let Some(exit_code) = infrastructure::windows_api::system_settings::run_maintenance_command() {
        std::process::exit(exit_code);
    }

    dzc_platform::set_diagnostic_sink(crate::logger::log_diagnostic);
    dzc_platform::install_default_key_provider();
    dzc_platform::video_preview::install();
    let _ = dotenvy::dotenv();
    apply_webview2_gpu_switch();

    let mut builder = tauri::Builder::default()
        .plugin(tauri_plugin_opener::init())
        .plugin(tauri_plugin_dialog::init())
        .plugin(tauri_plugin_updater::Builder::new().build())
        .manage(app::commands::ProfileMoveState::default())
        .manage(app::updater::UpdaterState::with_host(std::sync::Arc::new(app::ipc_host::DesktopUpdateHost)))
        .plugin(
            tauri_plugin_window_state::Builder::default()
                .with_state_flags(
                    tauri_plugin_window_state::StateFlags::all()
                        & !tauri_plugin_window_state::StateFlags::VISIBLE,
                )
                .with_filter(|label| label == "main")
                .build(),
        );

    #[cfg(any(target_os = "linux", target_os = "windows"))]
    {
        // Only a fixed language code enters the webview, never raw locale variables.
        let language = dzc_platform::message_language::system_language();
        let tag = if language == "tw" { "zh-Hant" } else { language };
        builder = builder.plugin(
            tauri::plugin::Builder::<tauri::Wry>::new("message-language")
                .js_init_script(format!("window.__DZC_SYSTEM_LANGUAGE__ = '{tag}';"))
                .build(),
        );
    }

    #[cfg(target_os = "linux")]
    {
        builder = builder.on_page_load(|webview, payload| {
            use tauri::{webview::PageLoadEvent, Manager};
            if payload.event() == PageLoadEvent::Started {
                if let Some(window) = webview.get_webview_window(webview.label()) {
                    app::commands::native_dialog_cmd::reset_native_dialogs(window);
                }
            }
        });
    }

    if !dzc_platform::runtime::is_native_wayland() {
        builder = builder.plugin(
            tauri_plugin_global_shortcut::Builder::new()
                .with_handler(|app, shortcut, event| {
                    if event.state() == tauri_plugin_global_shortcut::ShortcutState::Pressed {
                        crate::info!("[global-shortcut] Handler invoked: {:?}", shortcut);
                        setup::handle_global_shortcut(app, shortcut);
                    }
                })
                .build(),
        );
    }

    if !cfg!(debug_assertions) || dzc_platform::runtime::is_native_wayland() {
        builder = builder.plugin(tauri_plugin_single_instance::init(|app, args, _cwd| {
            #[cfg(target_os = "linux")]
            if let Some(launcher) = setup::WaylandLaunch::from_launcher(&args) {
                launcher.launch(app.clone());
                return;
            }
            if dzc_platform::runtime::is_native_wayland() && !setup::is_background_launch(&args) {
                let activation_app = app.clone();
                let _ = app.run_on_main_thread(move || {
                    if let Err(error) = app::window_manager::focus_clipboard_window(activation_app) {
                        crate::warn!("Could not show DezirClip for the new launch: {}", error);
                    }
                });
            }
        }));
    }

    let app = app::preview_video::register(builder)
        .setup(|app| {
            setup::init(app)?;
            Ok(())
        })
        .invoke_handler(tauri::generate_handler![
            app::commands::privacy_cmd::get_clipboard_host_status,
            app::window_manager::toggle_window_cmd,
            app::window_manager::hide_window_cmd,
            app::window_manager::activate_window_focus,
            app::commands::ui_cmd::main_uses_layer_shell,
            app::commands::ui_cmd::move_wayland_main,
            app::commands::ui_cmd::start_wayland_main_drag,
            app::commands::ui_cmd::finish_wayland_main_drag,
            app::window_manager::focus_clipboard_window,
            app::window_manager::set_navigation_enabled,
            app::window_manager::set_navigation_mode,
            app::window_manager::notify_main_window_painted,
            app::main_search::take_main_search_request,
            app::commands::main_resume_cmd::get_main_window_resume_request,
            app::commands::main_resume_cmd::complete_main_window_resume,
            app::commands::preview_cmd::show_compact_preview_without_activation,
            app::commands::preview_cmd::is_wayland_preview_hovered,
            app::commands::preview_cmd::prepare_compact_preview_document,
            app::commands::notify_auxiliary_window_ready,
            app::hooks::set_recording_mode,
            services::content_handler::open_content,
            services::clipboard_ops::copy_to_clipboard,
            services::clipboard_ops::copy_foreground_clipboard_entry,
            services::clipboard_ops::try_insert_wayland_history,
            services::clipboard_ops::paste_wayland_history_clipboard,
            services::clipboard_ops::import_foreground_clipboard,
            services::clipboard_ops::copy_foreground_emoji,
            services::clipboard_ops::paste_latest_rich,
            app::commands::privacy_feedback,
            app::commands::get_privacy_rules,
            app::commands::remove_privacy_rule,
            app::commands::get_privacy_decision,
            app::commands::get_privacy_status,
            app::commands::set_privacy_session,
            app::commands::set_privacy_session_owned,
            app::commands::toggle_privacy_session,
            app::commands::set_privacy_session_hotkey,
            app::commands::get_privacy_entry,
            app::preview_video::open_pinned_video,
            app::preview_video::close_pinned_video,
            app::commands::get_history_resource_preview,
            app::commands::get_clipboard_history,
            app::commands::get_captured_entry_summary,
            app::commands::get_source_app_icon,
            app::commands::search_clipboard_history,
            app::commands::delete_clipboard_entry,
            app::commands::clear_clipboard_history,
            app::commands::get_tag_items_page,
            app::commands::remove_tag_from_all,
            app::commands::get_custom_themes,
            app::commands::inspect_custom_theme,
            app::commands::import_custom_theme,
            app::commands::delete_custom_theme,
            app::commands::export_custom_theme,
            app::commands::get_all_tags_info,
            app::commands::rename_tag_globally,
            app::commands::delete_sensitive_tag_with_contents,
            app::commands::delete_tag_entries,
            app::commands::create_new_tag,
            app::commands::move_pinned_entry,
            app::commands::get_db_count,
            app::commands::get_image_preview,
            app::commands::get_custom_background_resource,
            app::commands::get_emoji_favorite_resource,
            app::commands::set_sequential_mode,
            app::commands::set_sequential_mode_owned,
            app::commands::set_sequential_hotkey,
            app::commands::set_rich_paste_hotkey,
            app::commands::set_search_hotkey,
            app::commands::set_deduplication,
            app::commands::save_setting,
            app::commands::set_ignore_blur,
            app::commands::set_window_pinned,
            app::commands::get_settings,
            app::commands::set_persistence,
            app::commands::set_capture_files,
            app::commands::set_capture_rich_text,
            app::commands::set_silent_start,
            app::commands::set_delete_after_paste,
            app::commands::set_privacy_protection,
            app::commands::set_privacy_protection_kinds,
            app::commands::set_privacy_protection_custom_rules,
            app::commands::save_privacy_text,
            app::commands::reset_settings,
            app::commands::set_sound_enabled,
            app::commands::set_arrow_key_selection,
            app::commands::set_tray_visible,
            app::commands::set_edge_docking,
            app::commands::set_follow_mouse,
            app::commands::set_idle_destroy_enabled,
            app::commands::set_idle_destroy_seconds,
            app::commands::get_data_path,
            app::commands::open_data_folder,
            app::commands::set_data_path,
            app::commands::get_pending_data_move,
            app::commands::native_dialog_cmd::begin_native_dialog,
            app::commands::native_dialog_cmd::end_native_dialog,
            app::commands::toggle_autostart,
            app::commands::is_autostart_enabled,
            app::commands::set_windows_clipboard_history,
            app::commands::trigger_registry_win_v_optimization,
            app::commands::begin_registry_win_v_change,
            app::commands::finish_registry_win_v_change,
            app::commands::is_registry_win_v_optimized,
            app::commands::restart_explorer,
            app::commands::restart_as_admin,
            app::commands::check_is_admin,
            app::commands::quit_wayland_desktop,
            app::commands::relaunch,
            app::commands::set_theme,
            app::commands::get_platform_info,
            app::commands::get_system_theme_mode,
            app::commands::is_window_topmost,
            app::commands::register_hotkey,
            app::commands::test_hotkey_available,
            app::commands::toggle_clipboard_pin,
            app::commands::update_tags,
            app::commands::add_manual_item,
            app::commands::update_item_content,
            app::commands::export_to_file,
            app::commands::save_emoji_favorite,
            app::commands::remove_emoji_favorite,
            app::commands::list_emoji_favorites,
            app::commands::list_system_fonts,
            app::commands::save_emoji_favorite_data_url,
            app::commands::get_file_size,
            app::commands::file_transfer_cmd::copy_dropped_files,
            app::commands::file_transfer_cmd::start_file_drag,
            app::commands::file_transfer_cmd::share_history_entry,
            app::commands::show_quick_paste,
            app::commands::hide_quick_paste,
            app::commands::dock_quick_paste_ring,
            app::commands::tuck_quick_paste_ring,
            app::commands::is_quick_paste_visible,
            app::commands::focus_quick_paste_search,
            app::commands::get_quick_paste_surface_status,
            app::commands::is_quick_paste_surface_helper_installed,
            app::commands::paste_quick_paste_selection,
            services::paste_queue::get_paste_queue,
            services::paste_queue::set_paste_queue,
            services::paste_queue::clear_paste_queue,
            services::paste_queue::get_paste_queue_status_owned,
            services::paste_queue::clear_paste_queue_owned,
            services::paste_queue::paste_next_step,
            app::commands::get_tag_colors,
            app::commands::set_tag_color,
            app::commands::qr_cmd::generate_qr_png,
            app::commands::qr_cmd::generate_qr_svg,
            app::commands::qr_cmd::get_history_qr,
            app::commands::qr_cmd::set_history_qr_zoom,
            app::commands::qr_cmd::copy_history_qr,
            app::commands::ocr_cmd::recognize_clipboard_image,
            app::commands::ocr_cmd::get_ocr_status,
            app::commands::ocr_cmd::copy_clipboard_ocr,
            app::commands::ocr_cmd::check_ocr_engine_available,
            app::commands::transform_text,
            app::commands::list_transform_kinds,
            app::commands::classify_text,
            app::commands::get_supported_kinds,
            app::commands::get_cli_info,
            app::updater::get_update_support,
            app::updater::get_completed_update_check,
            app::build_info::get_build_info,
            app::commands::capability_cmd::get_platform_capabilities,
            app::commands::capability_cmd::wayland_shortcut_bindings,
            app::commands::capability_cmd::gnome_clipboard_extension,
            app::updater::check_for_update,
            app::updater::install_update,
            app::commands::add_cli_to_path,
            app::commands::open_install_folder,
            app::commands::open_agent_skill_folder,
            app::commands::import_cmd::import_from_file,
            app::commands::import_cmd::preview_backup_file,
            app::commands::import_cmd::inspect_backup_file,
            app::commands::screenshot_cmd::capture_full_screen,
            app::commands::screenshot_cmd::capture_region,
            app::commands::screenshot_cmd::get_region_capture_session,
            app::commands::screenshot_cmd::get_region_capture_frame,
            app::commands::screenshot_cmd::present_region_capture,
            app::commands::screenshot_cmd::hide_region_select,
            app::commands::screenshot_cmd::show_region_selector,
            #[cfg(any(target_os = "windows", target_os = "linux"))]
            app::commands::get_application_catalog,
            #[cfg(target_os = "windows")]
            infrastructure::windows_api::apps::get_executable_icon,
            #[cfg(target_os = "windows")]
            infrastructure::windows_api::apps::get_associated_apps,
            #[cfg(target_os = "linux")]
            infrastructure::linux_api::apps::get_executable_icon,
            #[cfg(target_os = "linux")]
            infrastructure::linux_api::apps::get_associated_apps
        ])
        .on_window_event(|window, event| {
            use tauri::Manager;
            #[cfg(target_os = "windows")]
            app::backdrop::window_event(window.label(), event);
            if matches!(event, tauri::WindowEvent::Destroyed) && window.label().starts_with("pinned-preview-") {
                app::preview_video::close_window(window.app_handle(), window.label());
            }
            setup::handle_window_event(window, event);
        })
        .build(tauri::generate_context!());

    match app {
        Ok(app) => {
            info!(">>> [STARTUP] Tauri app built successfully.");
            app.run(|app_handle, event| {
                if let tauri::RunEvent::ExitRequested { api, .. } = event {
                    if crate::app::app_exit::should_prevent_current_exit_requested() {
                        crate::info!(
                            "[app-exit] Prevented runtime exit after managed webview teardown"
                        );
                        api.prevent_exit();
                    } else if !crate::app::app_exit::relaunch_prepared() {
                        use tauri::Manager;
                        if let Some(host)=app_handle.try_state::<crate::app::ipc_host::DesktopHost>() {
                            if host.shutdown().is_err() {api.prevent_exit();crate::warn!("[host] ClipboardStopUnconfirmed");}
                        }
                    }
                }
            });
        }
        Err(e) => {
            error!(">>> [STARTUP] Failed to build tauri app: {}", e);
        }
    }

    // Cleanup Hooks on exit
    #[cfg(target_os = "windows")]
    unsafe {
        let h_hook = HOOK_HANDLE.swap(std::ptr::null_mut(), Ordering::SeqCst);
        if !h_hook.is_null() {
            let _ = windows::Win32::UI::WindowsAndMessaging::UnhookWindowsHookEx(
                windows::Win32::UI::WindowsAndMessaging::HHOOK(h_hook as _),
            );
        }
        let h_mouse = HOOK_MOUSE_HANDLE.swap(std::ptr::null_mut(), Ordering::SeqCst);
        if !h_mouse.is_null() {
            let _ = windows::Win32::UI::WindowsAndMessaging::UnhookWindowsHookEx(
                windows::Win32::UI::WindowsAndMessaging::HHOOK(h_mouse as _),
            );
        }
    }
}
