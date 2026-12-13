//! Plan exactly one delivery before a caller takes clipboard ownership.
use dzc_core::paste::{for_app, strategy, PasteStrategy};

pub fn capabilities() -> Vec<&'static str> {
    #[cfg(target_os = "macos")]
    {
        let mut caps = vec!["cmd"];
        if crate::darwin_paste::keyboard_permitted() {
            caps.extend(["shortcut", "keyboard"]);
        }
        if crate::darwin_paste::accessibility() {
            caps.extend(["direct", "special"]);
        }
        caps
    }
    #[cfg(target_os = "windows")]
    {
        vec!["shortcut", "keyboard", "direct", "special"]
    }
    #[cfg(target_os = "linux")]
    {
        let mut caps = vec![];
        if !crate::runtime::is_native_wayland() {
            caps.extend(["shortcut", "keyboard"]);
        }
        #[cfg(feature = "ipc")]
        if crate::runtime::WaylandPasteTarget::available() {
            if crate::runtime::is_native_wayland() && crate::wayland::keyboard::available() {
                caps.push("shortcut");
            }
            caps.extend(["direct", "special"]);
        }
        caps
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum PastePlan {
    Shortcut(String),
    Keyboard(u8),
    Direct,
    Special,
    Manual,
}

impl PastePlan {
    pub fn writes_clipboard(&self) -> bool {
        !matches!(self, Self::Keyboard(_) | Self::Direct)
    }
    pub fn method(&self) -> String {
        match self {
            Self::Shortcut(value) => value.clone(),
            Self::Keyboard(ms) => format!("keyboard:{ms}"),
            Self::Direct => "direct".into(),
            Self::Special => "special".into(),
            Self::Manual => "manual".into(),
        }
    }
}

/// Actual delivery channels for this destination, distinct from the options
/// advertised by the desktop before the user has chosen a target.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Desktop {
    Windows,
    Mac,
    X11,
    Wayland,
}

#[derive(Clone, Copy, Debug, Default)]
pub struct Channels {
    pub shortcut: bool,
    pub keyboard: bool,
    pub direct: bool,
    pub special: bool,
    pub game_input: bool,
}

#[cfg(any(target_os = "windows", all(target_os = "linux", feature = "ipc"), test))]
fn terminal_chord_reserved(enabled: bool, hotkeys: &str) -> bool {
    enabled
        && hotkeys.lines().any(|s| {
            crate::shortcut::normalize_shortcut(s.trim())
                .is_ok_and(|key| key.eq_ignore_ascii_case("Ctrl+Shift+V"))
        })
}

impl Desktop {
    // Global Quick Paste commonly owns Ctrl+Shift+V. Consult its settings
    // lazily, only for destinations where we would generate that chord.
    #[cfg(any(target_os = "windows", all(target_os = "linux", feature = "ipc"), test))]
    pub(crate) fn eligible_shortcut(
        self,
        setting: &str,
        app: &str,
        preferences: impl FnOnce() -> dzc_core::api::DesktopStartupPreferences,
    ) -> Option<&'static str> {
        if !matches!(
            strategy(for_app(setting, app)),
            Some(PasteStrategy::Auto | PasteStrategy::TextInsert)
        ) {
            return Some(self.default_shortcut());
        }
        let key = self.automatic_shortcut(app)?;
        if key == "ctrl_shift_v" {
            let prefs = preferences();
            if terminal_chord_reserved(prefs.quick_paste_enabled, &prefs.quick_paste_hotkey) {
                return None;
            }
        }
        Some(key)
    }

    fn default_shortcut(self) -> &'static str {
        if self == Self::Mac {
            "cmd_v"
        } else {
            "ctrl_v"
        }
    }

    fn automatic_shortcut(self, app: &str) -> Option<&'static str> {
        if self == Self::Windows
            && matches!(
                app.to_ascii_lowercase().as_str(),
                "alacritty.exe" | "wezterm-gui.exe"
            )
        {
            return Some("ctrl_shift_v");
        }
        if matches!(self, Self::X11 | Self::Wayland) {
            match app.to_ascii_lowercase().as_str() {
                // xterm's Shift+Insert reads SELECT (normally PRIMARY).
                // There is no portable default binding for CLIPBOARD.
                "xterm" | "uxterm" | "urxvt" | "urxvtd" | "rxvt" => return None,
                "wezterm-gui"
                | "alacritty"
                | "gnome-terminal-server"
                | "gnome-terminal"
                | "kitty"
                | "konsole"
                | "xfce4-terminal"
                | "tilix"
                | "foot"
                | "footclient"
                | "kgx"
                | "org.gnome.console"
                | "ptyxis"
                | "ghostty"
                | "terminator"
                | "mate-terminal"
                | "qterminal"
                | "lxterminal" => return Some("ctrl_shift_v"),
                _ => {}
            }
        }
        // Windows Terminal supports Ctrl+V. Ctrl+Shift+V is also the default
        // global Quick Paste shortcut, so prefer the unshifted binding.
        Some(self.default_shortcut())
    }
}

// Simulated input maps line feeds to a physical Enter. Never turn a
// multi-line clipboard item into a series of submissions automatically.
#[cfg(any(target_os = "windows", test))]
pub(crate) fn safe_auto_typing(text: &str) -> bool {
    !text.is_empty() && !text.contains(char::is_control)
}

pub struct PasteResolver;
impl PasteResolver {
    pub fn resolve(
        desktop: Desktop,
        setting: &str,
        app: &str,
        kind: &str,
        caps: Channels,
    ) -> PastePlan {
        let raw = for_app(setting, app);
        let text = matches!(kind, "text" | "code" | "url");
        let shortcut = |method: &str| PastePlan::Shortcut(method.to_owned());
        let automatic = || {
            if text && desktop == Desktop::Windows && caps.keyboard && caps.game_input {
                return PastePlan::Keyboard(10);
            }
            if caps.shortcut {
                if let Some(chord) = desktop.automatic_shortcut(app) {
                    return shortcut(chord);
                }
            }
            // A native Paste menu follows the target's own editing, selection
            // and format rules. EditableText only accepts plain text.
            if desktop == Desktop::Mac && caps.special {
                return PastePlan::Special;
            }
            if text && caps.direct {
                return PastePlan::Direct;
            }
            if caps.special && text && desktop != Desktop::Windows {
                return PastePlan::Special;
            }
            PastePlan::Manual
        };
        match strategy(raw) {
            Some(PasteStrategy::Auto) => automatic(),
            Some(PasteStrategy::Shortcut) if caps.shortcut => {
                if raw == "shortcut" {
                    shortcut(desktop.default_shortcut())
                } else if raw.starts_with("custom:")
                    && desktop != Desktop::Mac
                    && raw.to_ascii_lowercase().contains("cmd+")
                {
                    PastePlan::Manual
                } else {
                    shortcut(raw)
                }
            }
            Some(PasteStrategy::TextInsert) if !text => automatic(),
            Some(PasteStrategy::TextInsert) => {
                if matches!(raw, "direct" | "text_insert") && caps.direct {
                    return PastePlan::Direct;
                }
                if raw != "direct" && caps.keyboard {
                    return PastePlan::Keyboard(
                        raw.strip_prefix("keyboard:")
                            .and_then(|s| s.parse().ok())
                            .unwrap_or(10),
                    );
                }
                PastePlan::Manual
            }
            Some(PasteStrategy::Special) if caps.special => PastePlan::Special,
            _ => PastePlan::Manual,
        }
    }
}

#[cfg(test)]
mod tests {
    use super::{Channels, Desktop::*, PastePlan::*, PasteResolver as R};
    const ALL: Channels = Channels {
        shortcut: true,
        keyboard: true,
        direct: true,
        special: true,
        game_input: false,
    };
    #[test]
    fn avoid_the_active_global_quick_paste_binding() {
        assert!(super::terminal_chord_reserved(true, "Ctrl+Shift+V"));
        assert!(super::terminal_chord_reserved(true, "Alt+Q\nShift+Ctrl+V"));
        assert!(!super::terminal_chord_reserved(false, "Ctrl+Shift+V"));
        assert!(!super::terminal_chord_reserved(true, "Alt+Q"));
        assert_eq!(
            X11.eligible_shortcut("auto;kitty=ctrl_v", "kitty", || panic!()),
            Some("ctrl_v")
        );
    }

    #[test]
    fn automatic_typing_does_not_submit_lines_or_change_focus() {
        assert!(super::safe_auto_typing("Hello 你好 🎮"));
        for text in ["", "one\ntwo", "abc\r", "x\ty", "\u{1b}"] {
            assert!(!super::safe_auto_typing(text));
        }
    }
    #[test]
    fn terminal_bindings_are_platform_specific_and_respect_overrides() {
        for (platform, app, key) in [
            (Windows, "WindowsTerminal.exe", "ctrl_v"),
            (Windows, "alacritty.exe", "ctrl_shift_v"),
            (Windows, "wezterm-gui.exe", "ctrl_shift_v"),
            (Mac, "com.apple.Terminal", "cmd_v"),
            (Mac, "com.googlecode.iterm2", "cmd_v"),
            (X11, "gnome-terminal-server", "ctrl_shift_v"),
            (Wayland, "foot", "ctrl_shift_v"),
            (X11, "kgx", "ctrl_shift_v"),
            (Wayland, "org.gnome.TextEditor", "ctrl_v"),
        ] {
            assert_eq!(
                R::resolve(platform, "auto", app, "text", ALL),
                Shortcut(key.into())
            );
        }
        let x11 = Channels {
            direct: false,
            special: false,
            ..ALL
        };
        assert_eq!(R::resolve(X11, "auto", "xterm", "text", x11), Manual);
        assert_eq!(
            R::resolve(X11, "auto;xterm=shift_insert", "xterm", "text", x11),
            Shortcut("shift_insert".into())
        );
        assert_eq!(
            R::resolve(
                Windows,
                "auto;WindowsTerminal.exe=keyboard:4",
                "windowsterminal.exe",
                "text",
                ALL
            ),
            Keyboard(4)
        );
        assert_eq!(
            R::resolve(X11, "shortcut", "kitty", "text", ALL),
            Shortcut("ctrl_v".into())
        );
        assert_eq!(
            R::resolve(Mac, "ctrl_v", "com.apple.Terminal", "text", ALL),
            Shortcut("ctrl_v".into())
        );
    }

    #[test]
    fn auto_treats_text_only_channels_as_text_only() {
        let accessible = Channels {
            shortcut: false,
            keyboard: false,
            ..ALL
        };
        for kind in ["text", "code", "url"] {
            assert_eq!(R::resolve(Wayland, "auto", "", kind, accessible), Direct);
            assert_eq!(R::resolve(X11, "auto", "", kind, accessible), Direct);
            assert_eq!(R::resolve(Mac, "auto", "", kind, accessible), Special);
            assert_eq!(
                R::resolve(
                    Mac,
                    "auto",
                    "",
                    kind,
                    Channels {
                        special: false,
                        ..accessible
                    }
                ),
                Direct
            );
        }
        for kind in ["rich_text", "files", "image", "binary"] {
            assert_eq!(R::resolve(Wayland, "auto", "", kind, accessible), Manual);
            assert_eq!(R::resolve(X11, "auto", "", kind, accessible), Manual);
            assert_eq!(R::resolve(Mac, "auto", "", kind, accessible), Special);
            assert_eq!(
                R::resolve(Mac, "auto", "", kind, ALL),
                Shortcut("cmd_v".into())
            );
            assert!(R::resolve(Windows, "direct", "", kind, ALL).writes_clipboard());
            assert_eq!(
                R::resolve(Wayland, "direct", "editor", kind, ALL),
                Shortcut("ctrl_v".into())
            );
            assert_eq!(
                R::resolve(Wayland, "direct", "editor", kind, accessible),
                Manual
            );
        }
        assert_eq!(
            R::resolve(
                Windows,
                "auto",
                "",
                "text",
                Channels {
                    game_input: true,
                    ..ALL
                }
            ),
            Keyboard(10)
        );
        assert_eq!(
            R::resolve(Windows, "game_mode", "", "text", ALL),
            Keyboard(10)
        );
        assert_eq!(
            R::resolve(Mac, "auto", "", "text", Channels::default()),
            Manual
        );
        assert_eq!(
            R::resolve(Wayland, "special", "", "text", accessible),
            Special
        );
        assert!(!R::resolve(Windows, "text_insert", "", "text", ALL).writes_clipboard());
    }
}
