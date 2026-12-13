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

pub struct PasteResolver;
impl PasteResolver {
    pub fn resolve(setting: &str, app: &str, kind: &str, caps: &[&str]) -> PastePlan {
        let raw = for_app(setting, app);
        let text = matches!(kind, "text" | "code" | "url");
        let available = |s: &str| caps.contains(&s);
        let app = app.to_ascii_lowercase();
        let terminal = matches!(
            app.trim_end_matches(".exe"),
            "windowsterminal"
                | "wezterm-gui"
                | "alacritty"
                | "gnome-terminal-server"
                | "gnome-terminal"
                | "kitty"
                | "konsole"
                | "xterm"
                | "xfce4-terminal"
                | "tilix"
                | "foot"
                | "org.gnome.console"
        );
        let default = if available("cmd") {
            "cmd_v"
        } else if terminal && app == "xterm" {
            "shift_insert"
        } else if terminal {
            "ctrl_shift_v"
        } else {
            "ctrl_v"
        };
        let shortcut = |method: &str| PastePlan::Shortcut(method.to_owned());
        let fallback = || {
            if available("shortcut") {
                shortcut(default)
            } else if available("special") {
                PastePlan::Special
            } else {
                PastePlan::Manual
            }
        };
        match strategy(raw) {
            Some(PasteStrategy::Auto) => {
                if text
                    && available("keyboard")
                    && (available("keyboard_preferred")
                        || matches!(
                            app.as_str(),
                            "minecraft.windows.exe" | "robloxplayerbeta.exe"
                        ))
                {
                    return PastePlan::Keyboard(10);
                }
                if text && !available("shortcut") && available("direct") {
                    return PastePlan::Direct;
                }
                fallback()
            }
            Some(PasteStrategy::Shortcut) if available("shortcut") => {
                if raw == "shortcut" {
                    shortcut(if available("cmd") { "cmd_v" } else { "ctrl_v" })
                } else if raw.starts_with("custom:")
                    && !available("cmd")
                    && raw.to_ascii_lowercase().contains("cmd+")
                {
                    PastePlan::Manual
                } else {
                    shortcut(raw)
                }
            }
            Some(PasteStrategy::TextInsert) if !text => fallback(),
            Some(PasteStrategy::TextInsert) => {
                if matches!(raw, "direct" | "text_insert") && available("direct") {
                    return PastePlan::Direct;
                }
                if raw != "direct" && available("keyboard") {
                    return PastePlan::Keyboard(
                        raw.strip_prefix("keyboard:")
                            .and_then(|s| s.parse().ok())
                            .unwrap_or(10),
                    );
                }
                PastePlan::Manual
            }
            Some(PasteStrategy::Special) if available("special") => PastePlan::Special,
            _ => PastePlan::Manual,
        }
    }
}

#[cfg(test)]
mod tests {
    use super::{PastePlan::*, PasteResolver as R};
    #[test]
    fn resolves_before_copy_and_never_types_nontext() {
        let caps = ["shortcut", "direct", "keyboard", "special"];
        assert_eq!(
            R::resolve("auto", "WindowsTerminal.exe", "text", &caps),
            Shortcut("ctrl_shift_v".into())
        );
        assert_eq!(
            R::resolve(
                "auto;WindowsTerminal.exe=keyboard:4",
                "windowsterminal.exe",
                "text",
                &caps
            ),
            Keyboard(4)
        );
        assert_eq!(
            R::resolve("shortcut", "WindowsTerminal.exe", "text", &caps),
            Shortcut("ctrl_v".into())
        );
        assert_eq!(
            R::resolve("auto", "com.apple.Terminal", "text", &["cmd", "shortcut"]),
            Shortcut("cmd_v".into())
        );
        assert_eq!(R::resolve("special", "", "text", &["shortcut"]), Manual);
        assert_eq!(
            R::resolve("text_insert", "", "text", &["keyboard"]),
            Keyboard(10)
        );
        assert_eq!(R::resolve("game_mode", "", "text", &caps), Keyboard(10));
        assert_eq!(
            R::resolve("auto", "", "text", &["direct", "special"]),
            Direct
        );
        assert_eq!(
            R::resolve("auto", "", "image", &["direct", "special"]),
            Special
        );
        assert_eq!(R::resolve("auto", "", "text", &[]), Manual);
        for kind in ["rich_text", "files", "image"] {
            assert!(R::resolve("direct", "", kind, &caps).writes_clipboard())
        }
        assert!(!R::resolve("keyboard:2", "", "text", &caps).writes_clipboard());
        assert!(!R::resolve("text_insert", "", "text", &caps).writes_clipboard());
    }
}
