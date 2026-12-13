//! Desktop display language. The saved preference stays independent of the OS.
#[cfg(target_os = "windows")]
pub fn system_language() -> &'static str {
    // SAFETY: This read-only Win32 query has no preconditions or pointer arguments.
    match unsafe { windows::Win32::Globalization::GetUserDefaultUILanguage() } {
        0x0404 | 0x0c04 | 0x1404 | 0x7c04 => "tw",
        lang if lang & 0x03ff == 4 => "zh",
        _ => "en",
    }
}

#[cfg(not(target_os = "windows"))]
pub fn system_language() -> &'static str {
    resolve(|key| std::env::var(key).ok())
}

#[cfg(any(not(target_os = "windows"), test))]
fn resolve(read: impl Fn(&str) -> Option<String>) -> &'static str {
    let locale = ["LC_ALL", "LC_MESSAGES", "LANG"]
        .into_iter()
        .filter_map(read)
        .find(|value| !value.trim().is_empty())
        .unwrap_or_default();
    let tag = locale.trim().to_ascii_lowercase();
    let mut parts = tag
        .split(['.', '@'])
        .next()
        .unwrap_or_default()
        .split(['_', '-']);
    if parts.next() != Some("zh") {
        return "en";
    }
    let mut language = "zh";
    for part in parts {
        match part {
            "hans" => return "zh",
            "tw" | "hk" | "mo" | "hant" => language = "tw",
            _ => {}
        }
    }
    language
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn selects_messages_without_changing_the_process_environment() {
        let language = |all: &str, messages: &str, lang: &str| {
            resolve(|key| {
                Some(
                    match key {
                        "LC_ALL" => all,
                        "LC_MESSAGES" => messages,
                        _ => lang,
                    }
                    .to_owned(),
                )
            })
        };
        assert_eq!(language("", "", "zh_CN.UTF-8"), "zh");
        assert_eq!(language("", "zh_HK", "zh_CN"), "tw");
        assert_eq!(language("zh-Hans-TW", "zh-Hant", "en"), "zh");
        assert_eq!(language("C", "zh_TW", "zh_CN"), "en");
        assert_eq!(language("", "", "fr_FR"), "en");
        assert_eq!(language("", "", ""), "en");
    }
}
