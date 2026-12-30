//! On-demand suggestions for the per-application paste selector.
//! Only the identifier used by the resolver and an optional human label cross
//! the helper boundary. No titles, paths, text, window handles or PIDs.
use serde::{Deserialize, Serialize};
use std::io;

#[derive(Serialize, Deserialize, Debug)]
pub struct PasteApp {
    pub id: String,
    pub name: String,
}

#[cfg(any(target_os = "linux", target_os = "windows"))]
fn executable(id: String) -> PasteApp {
    PasteApp {
        name: id.clone(),
        id,
    }
}

fn normalize(mut rows: Vec<PasteApp>) -> Vec<PasteApp> {
    let mut seen = std::collections::HashSet::new();
    rows.retain_mut(|app| {
        let id = app.id.as_str();
        if id.trim().is_empty()
            || id.trim() != id
            || id.len() > 255
            || id.contains([';', '=', '/', '\\'])
            || id.chars().any(char::is_control)
            || matches!(
                id.to_ascii_lowercase().as_str(),
                "dzc-desktop"
                    | "dzc-desktop.exe"
                    | "dzc-service"
                    | "dzc-service.exe"
                    | "io.github.qiyuanhuakai.dezirclip.mygo"
            )
            || !seen.insert(id.to_lowercase())
        {
            return false;
        }
        if app.name.trim().is_empty()
            || app.name.len() > 255
            || app.name.chars().any(char::is_control)
        {
            app.name = id.to_owned();
        }
        true
    });
    rows.sort_by_cached_key(|a| (a.name.to_lowercase(), a.id.to_lowercase()));
    rows.truncate(256);
    rows
}

pub fn running_paste_apps() -> io::Result<Vec<PasteApp>> {
    #[cfg(target_os = "macos")]
    let rows = super::darwin::running()?;
    #[cfg(target_os = "windows")]
    let rows = windows_apps()?;
    #[cfg(target_os = "linux")]
    let rows = crate::runtime::paste_applications()
        .into_iter()
        .map(executable)
        .collect();
    Ok(normalize(rows))
}

#[cfg(target_os = "windows")]
fn windows_apps() -> io::Result<Vec<PasteApp>> {
    use windows::core::BOOL;
    use windows::Win32::{
        Foundation::{HWND, LPARAM},
        Graphics::Dwm::{DwmGetWindowAttribute, DWMWA_CLOAKED},
        UI::WindowsAndMessaging::{
            EnumWindows, GetWindowLongW, IsWindowVisible, GWL_EXSTYLE, WS_EX_TOOLWINDOW,
        },
    };
    unsafe extern "system" fn visit(hwnd: HWND, param: LPARAM) -> BOOL {
        // EnumWindows calls synchronously on the caller's thread.
        let rows = unsafe { &mut *(param.0 as *mut Vec<PasteApp>) };
        let mut cloaked = 0u32;
        unsafe {
            if !IsWindowVisible(hwnd).as_bool()
                || GetWindowLongW(hwnd, GWL_EXSTYLE) as u32 & WS_EX_TOOLWINDOW.0 != 0
                || crate::windows_input::is_system_focus_window(hwnd)
            {
                return BOOL(1);
            }
            let _ = DwmGetWindowAttribute(
                hwnd,
                DWMWA_CLOAKED,
                std::ptr::from_mut(&mut cloaked).cast(),
                std::mem::size_of::<u32>() as u32,
            );
        }
        if cloaked == 0 {
            if let Some(id) = crate::windows_input::paste_application(hwnd) {
                rows.push(executable(id));
            }
        }
        BOOL(1)
    }

    let mut rows = Vec::new();
    unsafe { EnumWindows(Some(visit), LPARAM(std::ptr::from_mut(&mut rows) as isize)) }
        .map_err(io::Error::other)?;
    Ok(rows)
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn offers_only_unique_unambiguous_paste_ids() {
        let ids = [
            "Editor.exe",
            "editor.EXE",
            "dzc-desktop",
            "dzc-desktop.exe",
            "bad;name",
            "bad=name",
            "  ",
            "x\ny",
            "/bin/hidden",
            "aa",
        ];
        let rows = normalize(
            ids.into_iter()
                .map(|id| PasteApp {
                    id: id.into(),
                    name: id.into(),
                })
                .collect(),
        );
        assert_eq!(
            rows.iter().map(|app| app.id.as_str()).collect::<Vec<_>>(),
            ["aa", "Editor.exe"]
        );
    }
}
