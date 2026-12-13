//! Stable setting grammar. Keep the two original shortcuts lossless.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum PasteStrategy {
    Auto,
    Shortcut,
    TextInsert,
    Special,
}

pub fn strategy(value: &str) -> Option<PasteStrategy> {
    use PasteStrategy::*;
    match value {
        "auto" => Some(Auto),
        "shortcut" | "ctrl_v" | "shift_insert" | "ctrl_shift_v" => Some(Shortcut),
        "text_insert" | "direct" | "game_mode" => Some(TextInsert),
        "special" => Some(Special),
        _ if value
            .strip_prefix("keyboard:")
            .and_then(|v| v.parse::<u8>().ok())
            .is_some_and(|ms| (1..=100).contains(&ms)) =>
        {
            Some(TextInsert)
        }
        _ if value.strip_prefix("custom:").is_some_and(valid_chord) => Some(Shortcut),
        _ => None,
    }
}

// Restrict custom paste chords to a single modified key, never a sequence.
fn valid_chord(chord: &str) -> bool {
    let Some((mods, key)) = chord.rsplit_once('+') else {
        return false;
    };
    let mods = mods.to_ascii_lowercase();
    matches!(
        mods.as_str(),
        "ctrl" | "shift" | "ctrl+shift" | "alt" | "ctrl+alt" | "cmd" | "cmd+shift"
    ) && (key.len() == 1 && key.as_bytes()[0].is_ascii_alphanumeric()
        || key.eq_ignore_ascii_case("insert"))
}

pub fn valid(setting: &str) -> bool {
    let mut parts = setting.split(';');
    let mut names = std::collections::HashSet::new();
    setting.chars().count() <= 4096
        && strategy(parts.next().unwrap_or_default()).is_some()
        && parts.all(|rule| {
            rule.split_once('=').is_some_and(|(name, method)| {
                !name.trim().is_empty()
                    && name.len() <= 255
                    && !name.chars().any(char::is_control)
                    && names.insert(name.trim().to_lowercase())
                    && strategy(method).is_some()
            })
        })
}

pub fn for_app<'a>(setting: &'a str, app: &str) -> &'a str {
    let mut parts = setting.split(';');
    let default = parts.next().unwrap_or("auto");
    parts
        .filter_map(|rule| rule.split_once('='))
        .find(|(name, _)| name.trim().eq_ignore_ascii_case(app))
        .map_or(default, |(_, method)| method)
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn validates_atomic_preferences_and_scoped_rules() {
        let setting = "auto;editor.exe=ctrl_v;example.game=keyboard:12";
        assert!(valid(setting));
        assert_eq!(for_app(setting, "EDITOR.EXE"), "ctrl_v");
        assert_eq!(for_app(setting, "unrelated"), "auto");
        for method in [
            "shift_insert",
            "ctrl_v",
            "game_mode",
            "custom:Ctrl+Shift+V",
            "text_insert",
            "special",
        ] {
            assert!(valid(method))
        }
        for method in [
            "keyboard:0",
            "keyboard:101",
            "custom:A",
            "custom:Ctrl+V+V",
            "unknown",
            "auto;=direct",
            "auto;x=auto;X=special",
        ] {
            assert!(!valid(method))
        }
    }
}
