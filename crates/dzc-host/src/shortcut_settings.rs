use crate::Host;
use dzc_protocol::wire::WireErrorCode;

impl Host {
    pub(crate) fn check_shortcut_conflicts(
        &self,
        setting: &str,
        keys: &[String],
    ) -> Result<(), WireErrorCode> {
        let settings = self
            .history
            .desktop_preferences()
            .map_err(|_| WireErrorCode::Unavailable)?;
        let privacy = self
            .history
            .privacy()
            .hotkey()
            .map_err(crate::router::privacy_error)?;
        let mut reserved = vec![privacy];
        for (key, fallback) in [
            ("app.hotkey", ""),
            ("app.quick_paste_hotkey", dzc_core::api::DEFAULT_QUICK_PASTE_HOTKEY),
            ("app.screenshot_hotkey", "Ctrl+Shift+A"),
            ("app.screenshot_full_hotkey", "Ctrl+Shift+F"),
            ("app.sequential_hotkey", ""),
            ("app.rich_paste_hotkey", ""),
            ("app.search_hotkey", ""),
        ] {
            if key != setting {
                reserved.extend(
                    settings
                        .get(key)
                        .map(String::as_str)
                        .unwrap_or(fallback)
                        .split(['\r', '\n'])
                        .map(str::trim)
                        .filter(|value| !value.is_empty())
                        .map(str::to_owned),
                );
            }
        }
        if reserved
            .iter()
            .filter_map(|key| dzc_platform::shortcut::normalize_main_shortcut(key).ok())
            .any(|key| keys.contains(&key))
        {
            return Err(WireErrorCode::Busy);
        }
        Ok(())
    }
}

#[cfg(target_os = "macos")]
impl Host {
    // The bundle's main thread registers the accelerator and rolls the
    // registration back if this reservation or the profile write fails.
    pub(crate) fn save_bundled_privacy_hotkey(&self, value: &str) -> Result<String, WireErrorCode> {
        use dzc_platform::shortcut::normalize_shortcut;
        let chord = if value.is_empty() {
            String::new()
        } else {
            normalize_shortcut(value).map_err(|_| WireErrorCode::InvalidRequest)?
        };
        let reserved = self
            .history
            .reserved_shortcuts()
            .map_err(|_| WireErrorCode::Unavailable)?;
        if !chord.is_empty()
            && reserved
                .iter()
                .any(|value| normalize_shortcut(value).is_ok_and(|key| key == chord))
        {
            return Err(WireErrorCode::Busy);
        }
        self.history
            .privacy()
            .set_registered_hotkey(&chord)
            .map_err(|_| WireErrorCode::Unavailable)?;
        self.publish(
            dzc_protocol::wire::EventKind::ServiceStateChanged,
            dzc_protocol::wire::EventData {
                entry_id: None,
                status: Some("PrivacyHotkeyChanged".into()),
            },
        )?;
        Ok(chord)
    }
}
