use super::{CoreResult, HistoryService};

pub const DEFAULT_MAIN_HOTKEY: &str = if cfg!(target_os = "macos") {
    "Shift+Super+V"
} else {
    "Ctrl+Alt+V"
};
pub const DEFAULT_QUICK_PASTE_HOTKEY: &str = "Alt+C";

pub struct DesktopStartupPreferences {
    pub theme: String,
    pub persistent: bool,
    pub capture_files: bool,
    pub capture_rich_text: bool,
    pub deduplicate: bool,
    pub silent_start: bool,
    pub delete_after_paste: bool,
    pub privacy_protection: bool,
    pub privacy_kinds: String,
    pub privacy_custom: String,
    pub privacy_session_hotkey: String,
    pub excluded_source_apps: String,
    pub sequential_mode: bool,
    pub sequential_hotkey: String,
    pub rich_paste_hotkey: String,
    pub search_hotkey: String,
    pub screenshot_enabled: bool,
    pub screenshot_hotkey: String,
    pub screenshot_full_hotkey: String,
    pub quick_paste_enabled: bool,
    pub quick_paste_hotkey: String,
    pub ocr_enabled: bool,
    pub sound_enabled: bool,
    pub hide_tray_icon: bool,
    pub edge_docking: bool,
    pub follow_mouse: bool,
    pub window_pinned: bool,
    pub window_size: Option<(u32, u32)>,
    pub main_hotkey: String,
    pub arrow_key_selection: bool,
    pub idle_destroy_enabled: bool,
    pub idle_destroy_seconds: Option<u64>,
}

impl HistoryService {
    pub fn desktop_startup_preferences(&self) -> DesktopStartupPreferences {
        self.repository.desktop_startup_preferences()
    }

    pub fn saved_window_size(&self) -> CoreResult<Option<(u32, u32)>> {
        self.repository.saved_window_size()
    }

    pub fn window_pinned(&self) -> CoreResult<bool> {
        self.repository.window_pinned()
    }

}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn service_first_launch_exposes_the_main_shortcut_without_overwriting_user_choices() {
        let history = HistoryService::open(std::path::Path::new(":memory:")).unwrap();
        let check = |expected: &str| {
            assert_eq!(history.desktop_preferences().unwrap()["app.hotkey"], expected);
            assert_eq!(history.desktop_startup_preferences().main_hotkey, expected);
            let reserved = history.reserved_shortcuts().unwrap();
            assert_eq!(
                reserved.iter().any(|key| key == DEFAULT_MAIN_HOTKEY),
                expected == DEFAULT_MAIN_HOTKEY
            );
        };
        check(DEFAULT_MAIN_HOTKEY);
        assert_eq!(history.desktop_setting("app.hotkey").unwrap(), None);
        let epoch = history.runtime_snapshot(0).unwrap().privacy_epoch;
        history.set_main_hotkeys(&["Ctrl+Shift+F8".into()], epoch).unwrap();
        check("Ctrl+Shift+F8");
        history.set_main_hotkeys(&[], epoch).unwrap();
        check("");
    }

    #[test]
    fn silent_start_is_opt_in_for_service_and_desktop_profiles() {
        let history = HistoryService::open(std::path::Path::new(":memory:")).unwrap();
        assert_eq!(history.desktop_setting("app.silent_start").unwrap(), None);
        assert!(!history.desktop_startup_preferences().silent_start);
        let epoch = history.runtime_snapshot(0).unwrap().privacy_epoch;
        history.update_view_setting("app.silent_start", "true", epoch).unwrap();
        assert!(history.desktop_startup_preferences().silent_start);
        assert_eq!(history.desktop_preferences().unwrap()["app.silent_start"], "true");
        history.reset_application_preferences(epoch).unwrap();
        assert!(!history.desktop_startup_preferences().silent_start);
        assert_eq!(history.desktop_setting("app.silent_start").unwrap().as_deref(), Some("false"));
    }

    #[test]
    fn desktop_startup_keeps_gui_initialization_and_saved_preferences() {
        let path =
            std::env::temp_dir().join(format!("dezirclip-startup-{}.db", uuid::Uuid::new_v4()));
        {
            let history = HistoryService::open_desktop(&path).unwrap();
            let initial = history.desktop_startup_preferences();
            assert_eq!(initial.theme, crate::domain::theme::DEFAULT_BUILTIN_THEME);
            assert!(!initial.persistent);
            assert!(!initial.capture_files);
            assert!(!initial.arrow_key_selection);
            assert!(!initial.silent_start);
            assert_eq!(initial.privacy_session_hotkey, "");
            assert_eq!(initial.window_size, None);
            assert_eq!(initial.main_hotkey, DEFAULT_MAIN_HOTKEY);
            assert_eq!(initial.quick_paste_hotkey, "Alt+C");
            assert_eq!(initial.sequential_hotkey, "Alt+V");
            let shared = history.clone();
            let seeded = shared.desktop_preferences().unwrap();
            for (key, value) in [
                ("app.paste_method", "auto"),
                ("app.capture_files", "false"),
                ("app.arrow_key_selection", "false"),
                ("app.silent_start", "false"),
                ("app.glass_refraction", "false"),
                ("app.persistent_limit_enabled", "true"),
                ("app.persistent_limit", "500"),
                ("app.font_main", ""),
                ("app.font_mono", ""),
            ] {
                assert_eq!(seeded[key], value);
            }
            assert!(!seeded.contains_key("app.update_channel"));
            assert!(!seeded.contains_key("app.update_auto_check"));
            assert!(!seeded.contains_key("app.quick_paste_layout"));
            history.set_desktop_setting("app.font_main", "Example Font").unwrap();
            history.set_desktop_setting("app.silent_start", "true").unwrap();
            assert_eq!(shared.desktop_preferences().unwrap()["app.font_main"], "Example Font");
            assert_eq!(shared.desktop_setting("missing").unwrap(), None);
            let table = crate::database::init_db(path.to_str().unwrap()).unwrap();
            assert!(history.desktop_startup_preferences().silent_start);
            assert_eq!(shared.desktop_preferences().unwrap()["app.silent_start"], "true");
            assert_eq!(
                table
                    .pragma_query_value(None, "journal_mode", |row| row.get::<_, String>(0))
                    .unwrap(),
                "wal"
            );
            assert_eq!(
                table
                    .pragma_query_value(None, "synchronous", |row| row.get::<_, u8>(0))
                    .unwrap(),
                1
            );
            table.execute_batch("DELETE FROM settings
                WHERE key IN ('app.theme', 'app.capture_files', 'app.arrow_key_selection');").unwrap();
            let missing = history.desktop_startup_preferences();
            assert!(missing.capture_files);
            assert!(!missing.arrow_key_selection);
            assert!(!history.capture_settings_snapshot().unwrap().capture_files);
            table.execute_batch("
                INSERT OR REPLACE INTO settings VALUES ('app.capture_files', 'invalid'), ('app.search_hotkey', ''),
                ('app.paste_method', 'game_mode'), ('app.window_pinned', 'true'),
                ('app.window_width', '800'), ('app.window_height', '480'), ('app.idle_destroy_seconds', '-2'),
                ('app.arrow_key_selection', 'true'), ('app.privacy_session_hotkey', 'Ctrl+Alt+P');").unwrap();
            drop(table);
            let saved = history.desktop_startup_preferences();
            assert_eq!(saved.theme, "retro");
            assert!(!saved.capture_files);
            assert!(saved.arrow_key_selection);
            assert!(history.capture_settings_snapshot().is_err());
            history.set_desktop_setting("app.capture_files", "true").unwrap();
            assert!(history.capture_settings_snapshot().unwrap().capture_files);
            assert_eq!(saved.search_hotkey, "");
            assert_eq!(saved.privacy_session_hotkey, "Ctrl+Alt+P");
            assert_eq!(saved.window_size, Some((800, 480)));
            assert_eq!(saved.idle_destroy_seconds, None);
            assert_eq!(history.saved_window_size().unwrap(), saved.window_size);
            assert!(history.window_pinned().unwrap());
            let reopened = crate::database::init_db(path.to_str().unwrap()).unwrap();
            assert_eq!(history.queue_preferences().unwrap().2, "keyboard:10");
            // Changing the defaults must never rebind an existing profile.
            reopened.execute("UPDATE settings SET value='true' WHERE key='app.use_win_v_shortcut'", []).unwrap();
            for (main, quick) in [
                ("Alt+C", "Ctrl+Shift+V"),
                ("Ctrl+Shift+F8", "Alt+F9"),
                ("Ctrl+Alt+V\nSuper+V", "Alt+C"),
                ("", ""),
            ] {
                reopened.execute("UPDATE settings SET value=?1 WHERE key='app.hotkey'", [main]).unwrap();
                reopened.execute("UPDATE settings SET value=?1 WHERE key='app.quick_paste_hotkey'", [quick]).unwrap();
                drop(crate::database::init_db(path.to_str().unwrap()).unwrap());
                let saved = history.desktop_startup_preferences();
                assert_eq!(saved.main_hotkey, main);
                assert_eq!(saved.quick_paste_hotkey, quick);
                assert_eq!(history.desktop_preferences().unwrap()["app.use_win_v_shortcut"], "true");
            }
            for value in ["ctrl_v", "shift_insert", "auto;terminal.exe=ctrl_shift_v"] {
                reopened.execute("UPDATE settings SET value=?1 WHERE key='app.paste_method'", [value]).unwrap();
                drop(crate::database::init_db(path.to_str().unwrap()).unwrap());
                assert_eq!(history.queue_preferences().unwrap().2, value);
            }
        }
        std::fs::remove_file(path).unwrap();
    }
}
