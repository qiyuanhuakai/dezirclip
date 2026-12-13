use dzc_core::capture::CaptureSource;
use serde::{Deserialize, Serialize};
use std::{
    ffi::{CStr, CString, c_char},
    io,
    process::Command,
};

unsafe extern "C" {
    fn dzc_front_application() -> *mut c_char;
    fn dzc_source_icon(identifier: *const c_char) -> *mut c_char;
    fn dzc_application_catalog(defaults: bool) -> *mut c_char;
}

// All of the above functions transfer one strdup/strndup result or null.
fn take_string(ptr: *mut c_char) -> Option<String> {
    if ptr.is_null() {
        return None;
    }
    let value = unsafe { CStr::from_ptr(ptr) }
        .to_str()
        .ok()
        .map(str::to_owned);
    unsafe { libc::free(ptr.cast()) };
    value
}

fn bundle_identifier(id: &str) -> bool {
    id.len() <= 255
        && id.contains('.')
        && id
            .bytes()
            .all(|b| b.is_ascii_alphanumeric() || matches!(b, b'.' | b'-' | b'_'))
}

/// Presentation metadata only. Never used to permit capture of a potentially
/// excluded owner, select a paste destination, or authorize an external action.
pub fn foreground_label() -> Option<CaptureSource> {
    let json = take_string(unsafe { dzc_front_application() })?;
    let (name, id): (String, String) = serde_json::from_str(&json).ok()?;
    if !bundle_identifier(&id)
        || name.is_empty()
        || name.len() > 256
        || name.chars().any(char::is_control)
    {
        return None;
    }
    Some(CaptureSource {
        app_name: name,
        process_path: Some(id),
    })
}

pub fn source_app_icon(id: Option<&str>) -> Option<String> {
    let id = CString::new(id.filter(|id| bundle_identifier(id))?).ok()?;
    let png = take_string(unsafe { dzc_source_icon(id.as_ptr()) })?;
    Some(format!("data:image/png;base64,{png}"))
}

#[derive(Serialize, Deserialize, Clone, Debug)]
pub struct AppInfo {
    pub name: String,
    pub path: String,
}

fn catalog<T: serde::de::DeserializeOwned>(defaults: bool) -> io::Result<T> {
    let json = take_string(unsafe { dzc_application_catalog(defaults) })
        .ok_or_else(|| io::Error::other("ApplicationCatalogUnavailable"))?;
    serde_json::from_str(&json).map_err(io::Error::other)
}

pub fn scan_installed_apps() -> io::Result<Vec<AppInfo>> {
    let mut apps: Vec<AppInfo> = catalog(false)?;
    apps.retain(|a| bundle_identifier(&a.path));
    apps.sort_by(|a, b| a.name.cmp(&b.name).then(a.path.cmp(&b.path)));
    Ok(apps)
}

pub fn system_default_apps() -> io::Result<std::collections::BTreeMap<String, String>> {
    catalog(true)
}
pub struct Handler(Option<String>);
pub fn resolve_handler(selected: Option<&str>) -> Handler {
    Handler(selected.filter(|id| bundle_identifier(id)).and_then(|id| {
        scan_installed_apps()
            .ok()?
            .into_iter()
            .find(|app| app.path == id)
            .map(|app| app.path)
    }))
}

pub(super) fn launch(handler: &Handler, target: &str, url: bool) -> io::Result<()> {
    let mut open = Command::new("/usr/bin/open");
    if let Some(bundle) = &handler.0 {
        open.args(["-b", bundle]);
    }
    if !url {
        let path = std::path::Path::new(target);
        let ext = path
            .extension()
            .and_then(|e| e.to_str())
            .unwrap_or_default()
            .to_ascii_lowercase();
        if !matches!(
            ext.as_str(),
            "txt"
                | "md"
                | "rtf"
                | "html"
                | "png"
                | "jpg"
                | "jpeg"
                | "gif"
                | "webp"
                | "bmp"
                | "json"
                | "pdf"
                | "mp4"
                | "mov"
                | "webm"
                | "m4v"
                | "avi"
                | "mkv"
        ) {
            return Err(io::Error::other("UnsupportedDocument"));
        }
    }
    if open.arg(target).status()?.success() {
        Ok(())
    } else {
        Err(io::Error::other("ApplicationOpenFailed"))
    }
}

#[cfg(test)]
mod tests {
    #[test]
    fn never_load_icons_from_paths_or_urls() {
        for value in [
            "/tmp/foreign.app",
            "https://example.com",
            "name\n.app",
            "file://x.app",
            "",
        ] {
            assert!(super::source_app_icon(Some(value)).is_none())
        }
    }
}
