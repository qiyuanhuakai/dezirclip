use super::{CoreResult, HistoryService};
use crate::capture::CaptureSettings;
use dzc_protocol::settings::{
    APPLICATION_SETTING_KEYS, CAPTURE_SETTING_KEYS, FONT_MAIN_KEY, FONT_MONO_KEY,
    PERSISTENT_LIMIT_KEY, PERSISTENT_LIMIT_RANGE, QUICK_PASTE_LAYOUT, UPDATE_AUTO_CHECK,
    UPDATE_CHANNEL, VIEW_SETTING_KEYS,
};

pub struct QuickSettings {
    pub enabled: bool,
    pub hotkey: String,
    pub presentation: QuickPastePresentation,
    pub window: Option<crate::domain::theme::layout::Shape>,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct QuickPastePresentation {
    single: bool,
    pub ring: bool,
    pub locale: &'static str,
    full_sectors: u8,
    half_sectors: u8,
}

impl QuickPastePresentation {
    pub(crate) fn from_settings(layout: Option<&str>, full: Option<&str>, half: Option<&str>, locale: Option<&str>) -> Self {
        Self {
            ring: matches!(layout, Some("ring" | "single-ring")),
            single: layout == Some("single-ring"),
            locale: match locale {
                Some("en") => "en",
                Some("tw") => "tw",
                Some("zh") => "zh",
                _ => "system",
            },
            full_sectors: HistoryService::quick_paste_sectors(full, false),
            half_sectors: HistoryService::quick_paste_sectors(half, true),
        }
    }

    pub fn layout(self) -> &'static str {
        if self.single { "single-ring" } else if self.ring { "ring" } else { "list" }
    }

    pub fn entry_slots(self, docked: bool) -> Option<u8> {
        self.ring.then_some(if docked { self.half_sectors } else { self.full_sectors })
    }
}

impl Default for QuickPastePresentation {
    fn default() -> Self { Self::from_settings(None, None, None, None) }
}

pub struct SurfaceAppearancePreferences {
    pub locale: String,
    /// None follows the system color mode.
    pub dark_mode: Option<bool>,
    pub opacity: f64,
    pub base_theme: String,
}

impl Default for SurfaceAppearancePreferences {
    fn default() -> Self {
        Self {
            locale: "system".into(),
            dark_mode: None,
            opacity: 0.65,
            base_theme: crate::domain::theme::DEFAULT_BUILTIN_THEME.into(),
        }
    }
}

pub struct AutomaticUpdatePreference {
    pub saved_channel: Option<String>,
}

#[derive(Clone, Copy)]
pub enum UpdateAttemptChannel {
    Stable,
    Preview,
}

impl UpdateAttemptChannel {
    pub(crate) fn storage_key(self) -> &'static str {
        match self {
            Self::Stable => "update.last_attempt.stable",
            Self::Preview => "update.last_attempt.preview",
        }
    }
}

impl HistoryService {
    /// Read an existing preference for the local Tauri settings adapter.
    pub fn desktop_setting(&self, key: &str) -> CoreResult<Option<String>> {
        use crate::infrastructure::repository::settings_repo::SettingsRepository;

        self.repository.desktop_settings_repository().get(key)
            .map_err(|error| super::CoreError::from(error.to_string()))
    }

    /// Persist a local desktop preference after the adapter has dispatched
    /// Host-owned settings through their respective authorized operations.
    pub fn set_desktop_setting(&self, key: &str, value: &str) -> CoreResult<()> {
        use crate::infrastructure::repository::settings_repo::SettingsRepository;

        self.repository.desktop_settings_repository().set(key, value)
            .map_err(|error| super::CoreError::from(error.to_string()))
    }

    /// Persist a local desktop preference from a previously authorized settings view.
    pub fn set_desktop_setting_at_epoch(&self, key: &str, value: &str, epoch: u64) -> CoreResult<()> {
        self.repository.set_setting_at_epoch(key, value, epoch)
    }

    /// Apply the desktop's existing reset semantics as one transaction.
    pub fn reset_application_preferences(&self, epoch: u64) -> CoreResult<()> {
        self.repository.reset_application_preferences(epoch)
    }

    pub fn set_action_hotkey(&self, key: &str, hotkey: &str, epoch: u64) -> CoreResult<()> {
        if !matches!(key, "app.sequential_hotkey" | "app.rich_paste_hotkey" | "app.search_hotkey")
            || hotkey.len() > 128 || hotkey.chars().any(char::is_control) {
            return Err(super::CoreError::validation("ActionHotkeyInvalid"));
        }
        self.repository.set_setting_at_epoch(key, hotkey, epoch)
    }
    pub fn set_panel_hotkey(&self, key: &str, hotkey: &str, epoch: u64) -> CoreResult<()> {
        if !matches!(key, "app.quick_paste_hotkey" | "app.screenshot_hotkey" | "app.screenshot_full_hotkey")
            || hotkey.len() > 128 || hotkey.chars().any(char::is_control) {
            return Err(super::CoreError::validation("PanelHotkeyInvalid"));
        }
        self.repository.set_setting_at_epoch(key, hotkey, epoch)
    }
    pub fn set_main_hotkeys(&self, hotkeys: &[String], epoch: u64) -> CoreResult<()> {
        if hotkeys.len() > 16 || hotkeys.iter().any(|key| key.is_empty() || key.len() > 128 || key.chars().any(char::is_control)) {
            return Err(super::CoreError::validation("MainHotkeysInvalid"));
        }
        self.repository.set_setting_at_epoch("app.hotkey", &hotkeys.join("\n"), epoch)
    }
    pub fn default_application(&self, kind: &str) -> CoreResult<Option<String>> {
        self.repository.default_application(kind)
    }
    pub fn feedback_volume(&self, paste: bool) -> CoreResult<u8> {
        self.repository.feedback_volume(paste)
    }
    pub fn desktop_preferences(&self) -> CoreResult<std::collections::HashMap<String, String>> {
        let mut values = self.repository.desktop_preferences()?;
        // A Service-created profile has no seeded GUI rows. A missing shortcut
        // uses the desktop default, while an explicitly empty one stays unbound.
        values.entry("app.hotkey".into()).or_insert_with(|| super::DEFAULT_MAIN_HOTKEY.into());
        Ok(values)
    }
    pub fn selected_background(&self) -> CoreResult<String> { self.repository.selected_background() }
    pub fn screen_preferences(&self) -> CoreResult<(bool, String, String)> {
        self.repository.screen_preferences()
    }
    pub fn quick_preferences(&self) -> CoreResult<QuickSettings> {
        self.repository.quick_preferences()
    }
    pub fn surface_appearance_preferences(&self) -> CoreResult<SurfaceAppearancePreferences> {
        self.repository.surface_appearance_preferences()
    }
    pub fn quick_paste_presentation(&self) -> CoreResult<QuickPastePresentation> {
        self.repository.quick_paste_presentation()
    }
    pub fn automatic_update_preference(&self) -> CoreResult<Option<AutomaticUpdatePreference>> {
        self.repository.automatic_update_preference()
    }
    pub fn last_update_attempt(&self, channel: UpdateAttemptChannel) -> CoreResult<Option<String>> {
        self.repository.last_update_attempt(channel)
    }
    pub fn record_update_attempt(&self, channel: UpdateAttemptChannel, when_ms: i64) -> CoreResult<()> {
        self.repository.record_update_attempt(channel, when_ms)
    }
    pub fn queue_preferences(&self) -> CoreResult<(bool, bool, String)> { self.repository.queue_preferences() }

    pub fn update_queue_setting(&self, key: &str, value: &str, epoch: u64) -> CoreResult<()> {
        let valid = match key {
            "app.sequential_mode" | "app.delete_after_paste" | "app.move_to_top_after_paste" => matches!(value, "true" | "false"),
            "app.paste_method" => crate::paste::valid(value),
            _ => false,
        };
        if !valid { return Err(super::CoreError::validation("QueueSettingsInvalid")); }
        self.repository.set_setting_at_epoch(key, value, epoch)
    }

    pub fn set_window_size(&self, width: u32, height: u32, epoch: u64) -> CoreResult<()> {
        if !(200..=32768).contains(&width) || !(200..=32768).contains(&height) {
            return Err(super::CoreError::validation("WindowSizeInvalid"));
        }
        self.repository.set_settings_at_epoch(&[
            ("app.window_width", &width.to_string()), ("app.window_height", &height.to_string()),
        ], epoch)
    }

    pub fn set_window_pinned(&self, pinned: bool, epoch: u64) -> CoreResult<()> {
        self.repository.set_setting_at_epoch("app.window_pinned", if pinned { "true" } else { "false" }, epoch)
    }

    pub fn quick_paste_sector_limit(half: bool) -> u8 {
        if half { 8 } else { 12 }
    }

    pub fn quick_paste_sectors(value: Option<&str>, half: bool) -> u8 {
        value.and_then(|value| value.parse::<u8>().ok())
            .filter(|count| (3..=Self::quick_paste_sector_limit(half)).contains(count))
            .unwrap_or(if half { 5 } else { 8 })
    }

    pub fn is_view_setting(key: &str) -> bool {
        VIEW_SETTING_KEYS.contains(&key)
    }

    pub fn is_update_preference(key: &str) -> bool {
        key == UPDATE_AUTO_CHECK.key || key == UPDATE_CHANNEL.key
    }

    pub fn update_view_setting(&self, key: &str, value: &str, epoch: u64) -> CoreResult<()> {
        use crate::domain::theme::{BUILTIN_THEMES, valid_theme_id};
        let valid = match key {
            "app.theme_layout" => value == "standard" || value.strip_prefix("custom:").is_some_and(valid_theme_id),
            "app.theme" => BUILTIN_THEMES.contains(&value) || value.strip_prefix("custom:").is_some_and(valid_theme_id),
            FONT_MAIN_KEY | FONT_MONO_KEY => value.chars().count() <= 256 && !value.chars().any(char::is_control),
            "app.color_mode" => matches!(value, "light" | "dark" | "system"),
            key if key == QUICK_PASTE_LAYOUT.key => QUICK_PASTE_LAYOUT.values.contains(&value),
            "app.quick_paste_full_sectors" | "app.quick_paste_half_sectors" => {
                let half = key == "app.quick_paste_half_sectors";
                value.parse::<u8>().is_ok_and(|count| (3..=Self::quick_paste_sector_limit(half)).contains(&count))
            }
            "app.emoji_favorites" => value.len() <= 128 * 1024 && serde_json::from_str::<Vec<String>>(value)
                .is_ok_and(|paths| paths.len() <= 4096 && paths.iter().all(|path| !path.is_empty() && !path.contains('\0'))),
            "app.idle_destroy_seconds" => value.bytes().all(|b| b.is_ascii_digit())
                && value.parse::<u16>().is_ok_and(|seconds| (5..=3600).contains(&seconds)),
            key if key == UPDATE_CHANNEL.key => UPDATE_CHANNEL.values.contains(&value),
            "app.emoji_panel_tab" => matches!(value, "emoji" | "symbols" | "favorites"),
            "app.language" => matches!(value, "zh" | "tw" | "en" | "system"),
            "app.clipboard_item_font_size" => value.parse::<u8>().is_ok_and(|v| (11..=18).contains(&v)),
            "app.rich_text_snapshot_cache_limit" => value.bytes().all(|b| b.is_ascii_digit())
                && value.parse::<u16>().is_ok_and(|v| v <= 500),
            "app.clipboard_tag_font_size" => value.parse::<u8>().is_ok_and(|v| (8..=14).contains(&v)),
            "app.custom_background" => value.is_empty() || (value.len() <= 32_768 && !value.contains('\0') && std::path::Path::new(value).is_absolute()),
            "app.sound_volume" | "app.custom_background_opacity" | "app.surface_opacity" | "app.preview_opacity" | "app.context_menu_opacity" => value.parse::<u8>().is_ok_and(|v| v <= 100),
            _ => Self::is_view_setting(key) && matches!(value, "true" | "false"),
        };
        if !valid { return Err(super::CoreError::validation("ViewSettingInvalid")); }
        self.repository.set_setting_at_epoch(key, value, epoch)
    }

    pub fn set_default_application(&self, key: &str, application: &str, epoch: u64) -> CoreResult<()> {
        if !APPLICATION_SETTING_KEYS.contains(&key)
            || application.len() > 32768 || application.contains('\0') {
            return Err(super::CoreError::validation("InvalidDefaultApplication"));
        }
        self.repository.set_setting_at_epoch(key, application, epoch)
    }

    pub fn is_capture_setting(key: &str) -> bool {
        CAPTURE_SETTING_KEYS.contains(&key)
    }

    pub fn update_capture_setting(&self, key: &str, value: &str, epoch: u64) -> CoreResult<()> {
        self.update_capture_setting_checked(key, value, epoch, None)
    }

    pub fn update_capture_setting_checked(&self, key: &str, value: &str, epoch: u64, expected: Option<&str>) -> CoreResult<()> {
        use super::CoreError;
        if !Self::is_capture_setting(key) || value.len() > 64 * 1024 {
            return Err(CoreError::validation("CaptureSettingsInvalid"));
        }
        let valid = match key {
            PERSISTENT_LIMIT_KEY => value.bytes().all(|c| c.is_ascii_digit())
                && value.parse::<i32>().is_ok_and(|n| PERSISTENT_LIMIT_RANGE.contains(&n)),
            "app.privacy_protection_kinds" | "app.privacy_protection_custom_rules" | "app.excluded_source_apps" => true,
            _ => matches!(value, "true" | "false"),
        };
        if !valid {
            return Err(CoreError::validation("CaptureSettingsInvalid"));
        }
        if let Some(expected) = expected {
            if !matches!(key, "app.excluded_source_apps" | "app.privacy_protection_custom_rules") {
                return Err(CoreError::validation("CaptureSettingsInvalid"));
            }
            self.repository.set_setting_if_unchanged(key, value, epoch, expected)
        } else {
            self.repository.set_setting_at_epoch(key, value, epoch)
        }
    }

    /// Existing desktop accelerators reserved by this profile. This fixed list
    /// is used by the trusted Host before registering the privacy shortcut.
    pub fn reserved_shortcuts(&self) -> CoreResult<Vec<String>> {
        self.repository.reserved_shortcuts()
    }
    /// A fixed read-only capture policy snapshot, never arbitrary settings IPC.
    pub fn capture_settings_snapshot(&self) -> CoreResult<CaptureSettings> {
        self.repository.capture_settings_snapshot()
    }
}

#[cfg(test)]
mod tests {
    use super::{HistoryService, QuickPastePresentation};

    #[test]
    fn menu_opacity_persists_independently_of_surface_and_preview() {
        let dir = std::env::temp_dir().join(format!("dzc-menu-setting-{}", uuid::Uuid::new_v4()));
        std::fs::create_dir(&dir).unwrap();
        let path = dir.join("history.db");
        let key = "app.context_menu_opacity";
        let history = HistoryService::open(&path).unwrap();
        let epoch = history.runtime_snapshot(0).unwrap().privacy_epoch;
        history.update_view_setting("app.surface_opacity", "11", epoch).unwrap();
        history.update_view_setting("app.preview_opacity", "32", epoch).unwrap();
        for value in ["96", "100", "0"] {
            history.update_view_setting(key, value, epoch).unwrap();
            assert_eq!(history.desktop_setting(key).unwrap().as_deref(), Some(value));
        }
        for invalid in ["", "foo", "101", "-1", "1.5"] {
            assert!(history.update_view_setting(key, invalid, epoch).is_err());
        }
        drop(history);
        let reopened = HistoryService::open(&path).unwrap();
        for (setting, expected) in [(key, "0"), ("app.surface_opacity", "11"), ("app.preview_opacity", "32")] {
            assert_eq!(reopened.desktop_setting(setting).unwrap().as_deref(), Some(expected));
        }
        drop(reopened);
        std::fs::remove_dir_all(dir).unwrap();
    }

    #[test]
    fn language_defaults_to_system_and_round_trips_explicit_choices() {
        let history = HistoryService::open(std::path::Path::new(":memory:")).unwrap();
        assert_eq!(QuickPastePresentation::default().locale, "system");
        for value in ["en", "zh", "tw", "system"] {
            let epoch = history.runtime_snapshot(0).unwrap().privacy_epoch;
            history.update_view_setting("app.language", value, epoch).unwrap();
            assert_eq!(history.desktop_setting("app.language").unwrap().as_deref(), Some(value));
            assert_eq!(QuickPastePresentation::from_settings(None, None, None, Some(value)).locale, value);
        }
        let epoch = history.runtime_snapshot(0).unwrap().privacy_epoch;
        assert!(history.update_view_setting("app.language", "unknown", epoch).is_err());
    }

    #[test]
    fn privacy_text_write_checks_original_value_and_epoch() {
        let history = HistoryService::open(std::path::Path::new(":memory:")).unwrap();
        for key in ["app.excluded_source_apps", "app.privacy_protection_custom_rules"] {
            let epoch = history.runtime_snapshot(0).unwrap().privacy_epoch;
            history.update_capture_setting_checked(key, "first", epoch, Some("")).unwrap();
            let current = history.runtime_snapshot(0).unwrap().privacy_epoch;

            let conflict = history.update_capture_setting_checked(key, "stale", current, Some("")).unwrap_err();
            assert_eq!(conflict.to_string(), "HistoryRevisionChanged");
            assert!(history.update_capture_setting_checked(key, "stale", current + 1, Some("first")).is_err());
            assert_eq!(history.desktop_preferences().unwrap().get(key).map(String::as_str), Some("first"));

            history.update_capture_setting_checked(key, "second", current, Some("first")).unwrap();
            assert_eq!(history.desktop_preferences().unwrap().get(key).map(String::as_str), Some("second"));
        }
    }

    #[test]
    fn glass_refraction_is_an_opt_in_view_setting() {
        let history = HistoryService::open(std::path::Path::new(":memory:")).unwrap();
        let epoch = history.runtime_snapshot(0).unwrap().privacy_epoch;
        let key = dzc_protocol::settings::GLASS_REFRACTION_KEY;
        assert!(!history.desktop_preferences().unwrap().contains_key(key));
        assert!(history.update_view_setting(key, "1", epoch).is_err());
        for value in ["true", "false", "true"] {
            history.update_view_setting(key, value, epoch).unwrap();
            assert_eq!(history.desktop_preferences().unwrap()[key], value);
        }
        history.reset_application_preferences(epoch).unwrap();
        assert_eq!(history.desktop_preferences().unwrap()[key], "false");
    }

    #[test]
    fn update_preferences_are_explicit_and_follow_view_mutation_rules() {
        use super::{UPDATE_AUTO_CHECK, UPDATE_CHANNEL};
        let history = HistoryService::open(std::path::Path::new(":memory:")).unwrap();
        let epoch = history.runtime_snapshot(0).unwrap().privacy_epoch;
        for (setting, valid, invalid) in [
            (UPDATE_AUTO_CHECK, "true", "1"),
            (UPDATE_CHANNEL, "preview", "custom"),
        ] {
            assert!(!history.desktop_preferences().unwrap().contains_key(setting.key));
            assert!(history.update_capture_setting(setting.key, valid, epoch).is_err());
            assert!(history.update_view_setting(setting.key, invalid, epoch).is_err());
            assert!(history.update_view_setting(setting.key, valid, epoch + 1).is_err());
            assert!(!history.desktop_preferences().unwrap().contains_key(setting.key));
            history.update_view_setting(setting.key, valid, epoch).unwrap();
            assert_eq!(
                history.desktop_preferences().unwrap().get(setting.key).map(String::as_str),
                Some(valid)
            );
        }
    }

    #[test]
    fn automatic_update_preferences_and_receipts_preserve_missing_and_separate_channels() {
        use super::{UpdateAttemptChannel, UPDATE_AUTO_CHECK, UPDATE_CHANNEL};
        let history = HistoryService::open(std::path::Path::new(":memory:")).unwrap();
        let epoch = history.runtime_snapshot(0).unwrap().privacy_epoch;
        assert!(history.automatic_update_preference().unwrap().is_none());
        history.update_view_setting(UPDATE_AUTO_CHECK.key, "true", epoch).unwrap();
        assert!(history.automatic_update_preference().unwrap().unwrap().saved_channel.is_none());
        history.update_view_setting(UPDATE_CHANNEL.key, "preview", epoch).unwrap();
        assert_eq!(history.automatic_update_preference().unwrap().unwrap().saved_channel.as_deref(), Some("preview"));
        history.record_update_attempt(UpdateAttemptChannel::Stable, 134).unwrap();
        assert_eq!(history.last_update_attempt(UpdateAttemptChannel::Stable).unwrap().as_deref(), Some("134"));
        assert!(history.last_update_attempt(UpdateAttemptChannel::Preview).unwrap().is_none());
        assert!(!history.desktop_preferences().unwrap().contains_key(UpdateAttemptChannel::Stable.storage_key()));
    }

    #[test]
    fn native_panel_switches_validate_values_and_epoch() {
        let history = HistoryService::open(std::path::Path::new(":memory:")).unwrap();
        let epoch = history.runtime_snapshot(0).unwrap().privacy_epoch;
        for key in ["app.quick_paste_enabled", "app.screenshot_enabled"] {
            assert!(HistoryService::is_view_setting(key));
            history.update_view_setting(key, "false", epoch).unwrap();
            assert_eq!(history.desktop_preferences().unwrap().get(key).map(String::as_str), Some("false"));
            assert!(history.update_view_setting(key, "1", epoch).is_err());
            assert!(history.update_view_setting(key, "true", epoch + 1).is_err());
            assert_eq!(history.desktop_preferences().unwrap().get(key).map(String::as_str), Some("false"));
            history.update_view_setting(key, "true", epoch).unwrap();
        }
    }
    #[test]
    fn paste_ordering_round_trips_and_rejects_invalid_or_stale_writes() {
        let history = HistoryService::open(std::path::Path::new(":memory:")).unwrap();
        let epoch = history.runtime_snapshot(0).unwrap().privacy_epoch;
        let key = "app.move_to_top_after_paste";
        for value in ["false", "true"] {
            history.update_queue_setting(key, value, epoch).unwrap();
            assert_eq!(history.desktop_preferences().unwrap().get(key).map(String::as_str), Some(value));
        }
        assert!(history.update_queue_setting(key, "false", epoch + 1).is_err());
        assert!(history.update_queue_setting(key, "0", epoch).is_err());
        assert_eq!(history.desktop_preferences().unwrap().get(key).map(String::as_str), Some("true"));
    }

    #[test]
    fn storage_limit_validates_bounds_and_epoch() {
        let history = HistoryService::open(std::path::Path::new(":memory:")).unwrap();
        let epoch = history.runtime_snapshot(0).unwrap().privacy_epoch;
        let save = |value| history.update_capture_setting("app.persistent_limit", value, epoch);
        for value in ["50", "99999"] {
            save(value).unwrap();
        }
        for value in ["49", "100000", "-50", "", "5e2"] {
            assert!(save(value).is_err());
        }
        assert!(history.update_capture_setting("app.persistent_limit_enabled", "1", epoch).is_err());
        assert!(history.update_capture_setting("app.persistent_limit", "75", epoch + 1).is_err());
    }

    #[test]
    fn snapshot_cache_matches_shared_view_bounds_and_rejects_stale_writes() {
        let history = HistoryService::open(std::path::Path::new(":memory:")).unwrap();
        let epoch = history.runtime_snapshot(0).unwrap().privacy_epoch;
        let key = "app.rich_text_snapshot_cache_limit";
        for valid in ["0", "120", "500"] {
            history.update_view_setting(key, valid, epoch).unwrap();
        }
        for invalid in ["", "-1", "501", "0.5", "true"] {
            assert!(history.update_view_setting(key, invalid, epoch).is_err());
        }
        assert!(history.update_view_setting(key, "0", epoch + 1).is_err());
        assert_eq!(history.desktop_preferences().unwrap().get(key).map(String::as_str), Some("500"));
    }

    #[test]
    fn feedback_respects_master_switch_paste_switch_and_volume() {
        let history = HistoryService::open(std::path::Path::new(":memory:")).unwrap();
        let epoch = history.runtime_snapshot(0).unwrap().privacy_epoch;
        let save = |key, value| history.update_view_setting(key, value, epoch);
        assert_eq!(history.feedback_volume(false).unwrap(), 0);
        save("app.sound_enabled", "true").unwrap();
        assert_eq!(history.feedback_volume(true).unwrap(), 70);
        save("app.sound_volume", "26").unwrap();
        save("app.sound_paste_enabled", "false").unwrap();
        assert_eq!(history.feedback_volume(false).unwrap(), 26);
        assert_eq!(history.feedback_volume(true).unwrap(), 0);
        assert!(save("app.sound_volume", "101").is_err());
        assert!(save("app.sound_paste_enabled", "1").is_err());
        save("app.sound_volume", "0").unwrap();
        assert_eq!(history.feedback_volume(false).unwrap(), 0);
    }
}
