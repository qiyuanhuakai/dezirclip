use dzc_core::capture::CaptureSource;
use serde::{Deserialize, Serialize};
use std::{
    ffi::{c_char, CStr, CString},
    io,
    process::Command,
    sync::{mpsc, LazyLock},
    time::{Duration, Instant},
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

struct IconRequest {
    bundle: CString,
    deadline: Instant,
    reply: mpsc::SyncSender<Option<String>>,
}

// A synchronous IconServices call cannot be cancelled. Bound both queued work
// and the time a Host connection can wait, including during helper shutdown.
// Only the bundle ID crosses to this worker, never a row or a privacy permit.
static ICONS: LazyLock<Option<mpsc::SyncSender<IconRequest>>> = LazyLock::new(|| {
    let (send, requests) = mpsc::sync_channel::<IconRequest>(8);
    std::thread::Builder::new()
        .name("dzc-source-icon".into())
        .spawn(move || {
            for request in requests {
                if Instant::now() >= request.deadline {
                    continue;
                }
                let png = take_string(unsafe { dzc_source_icon(request.bundle.as_ptr()) });
                let _ = request.reply.send(png);
            }
        })
        .ok()?;
    Some(send)
});

pub fn source_app_icon(id: Option<&str>) -> Option<String> {
    let bundle = CString::new(id.filter(|id| bundle_identifier(id))?).ok()?;
    let (reply, result) = mpsc::sync_channel(1);
    let wait = Duration::from_millis(1500);
    ICONS
        .as_ref()?
        .try_send(IconRequest {
            bundle,
            deadline: Instant::now() + wait,
            reply,
        })
        .ok()?;
    let png = result.recv_timeout(wait).ok()??;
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
