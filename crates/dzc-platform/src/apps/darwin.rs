use serde::{Deserialize, Serialize};
use std::{
    ffi::{c_char, CStr},
    io,
    process::Command,
};

unsafe extern "C" {
    fn dzc_application_catalog(defaults: bool) -> *mut c_char;
    fn dzc_running_paste_apps() -> *mut c_char;
}

// The application catalog transfers a strndup result or null.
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

pub(super) fn running() -> io::Result<Vec<super::PasteApp>> {
    let json = take_string(unsafe { dzc_running_paste_apps() })
        .ok_or_else(|| io::Error::other("ApplicationCatalogUnavailable"))?;
    let mut rows: Vec<super::PasteApp> = serde_json::from_str(&json).map_err(io::Error::other)?;
    rows.retain(|row| bundle_identifier(&row.id));
    Ok(rows)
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
    fn never_use_paths_or_urls_as_bundle_identifiers() {
        for value in [
            "/tmp/foreign.app",
            "https://example.com",
            "name\n.app",
            "file://x.app",
            "",
        ] {
            assert!(!super::bundle_identifier(value))
        }
    }
}
