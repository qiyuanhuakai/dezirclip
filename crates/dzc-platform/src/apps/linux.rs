use serde::{Deserialize, Serialize};
use std::collections::HashSet;
use std::fs::read_dir;
use std::io;
use std::path::{Path, PathBuf};
use std::process::{Command, Stdio};

#[derive(Serialize, Deserialize, Clone, Debug)]
pub struct AppInfo {
    pub name: String,
    pub path: String,
    pub icon: Option<String>,
}

fn read_desktop_metadata(path: &Path) -> Option<String> {
    let bytes = dzc_core::filesystem::read_bounded_regular(path, 1024 * 1024).ok()?;
    String::from_utf8(bytes).ok()
}

fn data_dirs() -> Vec<PathBuf> {
    let system = std::env::var_os("XDG_DATA_DIRS")
        .filter(|s| !s.is_empty())
        .unwrap_or_else(|| "/usr/local/share:/usr/share".into());
    let user = dirs::data_dir();
    let flatpak = user.as_ref().map(|dir| dir.join("flatpak/exports/share"));
    user
        .into_iter()
        .chain(std::env::split_paths(&system))
        .chain(flatpak)
        .chain([PathBuf::from("/var/lib/flatpak/exports/share"), PathBuf::from("/var/lib/snapd/desktop")])
        .filter(|base| base.is_absolute())
        .collect()
}

fn application_dirs() -> impl Iterator<Item = PathBuf> {
    data_dirs().into_iter().map(|base| base.join("applications"))
}

pub enum Handler { System, Desktop(PathBuf), Executable(PathBuf) }

pub fn resolve_handler(handler: Option<&str>) -> Handler {
    // GIO expands the field codes in the installed desktop entry and preserves
    // its argument boundaries, quoting, working directory and activation rules.
    if let Some(handler) = handler {
        let desktop = application_dirs().into_iter()
            .filter_map(|directory| read_dir(directory).ok())
            .flatten().flatten().map(|entry| entry.path())
            .find(|path| path.extension().is_some_and(|ext| ext == "desktop")
                && parse_desktop_file(path).is_some_and(|app| app.path == handler));
        if let Some(desktop) = desktop {
            return Handler::Desktop(desktop);
        } else if Path::new(handler).is_absolute() && Path::new(handler).is_file() {
            return Handler::Executable(PathBuf::from(handler));
        }
    }
    Handler::System
}

pub(super) fn launch(handler: &Handler, target: &str, _url: bool) -> io::Result<()> {
    let mut command = Command::new("gio");
    match handler {
        Handler::Desktop(desktop) => { command.arg("launch").arg(desktop); }
        Handler::Executable(exe) => return Command::new(exe).arg(target).stdin(Stdio::null())
            .stdout(Stdio::null()).stderr(Stdio::null()).spawn().map(|_| ()),
        Handler::System => { command.arg("open"); }
    }
    let status = match command.arg(target).stdin(Stdio::null()).stdout(Stdio::null()).stderr(Stdio::null()).status() {
        Err(error) if error.kind() == io::ErrorKind::NotFound && matches!(handler, Handler::System) => {
            return Command::new("xdg-open").arg(target).stdin(Stdio::null()).stdout(Stdio::null())
                .stderr(Stdio::null()).spawn().map(|_| ());
        }
        result => result?,
    };
    if status.success() { Ok(()) } else { Err(io::Error::other("DesktopLaunchFailed")) }
}

pub fn scan_installed_apps() -> io::Result<Vec<AppInfo>> {
    let mut apps = Vec::new();
    let mut seen = HashSet::new();

    let dirs = application_dirs();

    for dir in dirs {
        if !dir.exists() {
            continue;
        }
        if let Ok(entries) = read_dir(&dir) {
            for entry in entries.flatten() {
                let path = entry.path();
                if path.extension().and_then(|s| s.to_str()) == Some("desktop") {
                    if let Some(app) = parse_desktop_file(&path) {
                        if seen.insert(app.path.clone()) {
                            apps.push(app);
                        }
                    }
                }
            }
        }
    }

    apps.sort_by(|a, b| a.name.to_lowercase().cmp(&b.name.to_lowercase()));
    Ok(apps)
}

pub fn get_system_default_app(content_type: String) -> io::Result<String> {
    let mime = map_to_mime(&content_type);
    let output = Command::new("xdg-mime")
        .args(["query", "default", &mime])
        .output()
        .map_err(|e| io::Error::other(format!("xdg-mime failed: {}", e)))?;

    if output.status.success() {
        Ok(String::from_utf8_lossy(&output.stdout).trim().to_string())
    } else {
        Ok(String::new())
    }
}

pub fn get_associated_apps(extension: String) -> io::Result<Vec<AppInfo>> {
    let mime = map_to_mime(&extension);
    let mut desktop_files = Vec::new();

    let mimeapps_paths = vec![
        dirs::home_dir()
            .map(|h| h.join(".config/mimeapps.list"))
            .unwrap_or_default(),
        PathBuf::from("/usr/share/applications/mimeapps.list"),
    ];

    for mimeapps_path in mimeapps_paths {
        if !mimeapps_path.exists() {
            continue;
        }
        if let Some(content) = read_desktop_metadata(&mimeapps_path) {
            let mut in_relevant_section = false;

            for line in content.lines() {
                let trimmed = line.trim();
                if trimmed == "[Default Applications]" || trimmed == "[Added Associations]" {
                    in_relevant_section = true;
                    continue;
                } else if trimmed.starts_with('[') && trimmed.ends_with(']') {
                    in_relevant_section = false;
                    continue;
                }

                if in_relevant_section && trimmed.contains('=') {
                    if let Some((key, value)) = trimmed.split_once('=') {
                        if key.trim() == mime {
                            for desktop in value.split(';') {
                                let d = desktop.trim();
                                if !d.is_empty() && !desktop_files.contains(&d.to_string()) {
                                    desktop_files.push(d.to_string());
                                }
                            }
                        }
                    }
                }
            }
        }
    }

    let mut apps = Vec::new();
    let mut seen = HashSet::new();

    for desktop_name in desktop_files {
        let paths = application_dirs()
            .into_iter()
            .map(|dir| dir.join(&desktop_name));

        for path in paths {
            if path.exists() {
                if let Some(app) = parse_desktop_file(&path) {
                    if seen.insert(app.path.clone()) {
                        apps.push(app);
                    }
                }
                break;
            }
        }
    }

    Ok(apps)
}

pub fn get_executable_icon(executable_path: String) -> io::Result<Option<String>> {
    history_source_app_icon(Some(&executable_path), None)
}

pub fn get_source_app_icon(executable_path: String) -> io::Result<Option<String>> {
    history_source_app_icon(Some(&executable_path), None)
}

pub fn history_source_app_icon(executable_path: Option<&str>, source: Option<&str>) -> io::Result<Option<String>> {
    use base64::Engine;
    let Some(path) = lookup_source_icon(executable_path, source) else { return Ok(None); };
    let path = Path::new(&path);
    let bytes = dzc_core::filesystem::read_bounded_regular(path, 256 * 1024)?;
    let mime = match path.extension().and_then(|extension| extension.to_str()) {
        Some("svg") => "image/svg+xml",
        _ => match image::guess_format(&bytes) {
            Ok(image::ImageFormat::Png) => "image/png",
            Ok(image::ImageFormat::Jpeg) => "image/jpeg",
            _ => return Ok(None),
        },
    };
    Ok(Some(format!("data:{mime};base64,{}", base64::engine::general_purpose::STANDARD.encode(bytes))))
}

fn app_key(name: &str) -> String {
    name.trim().trim_end_matches(".desktop").trim_end_matches("-bin").to_ascii_lowercase()
}

fn command_executable(exec: &str) -> Option<&str> {
    let command = exec.trim_start();
    let executable = if let Some(quoted) = command.strip_prefix('"') {
        quoted.split_once('"')?.0
    } else {
        let mut parts = command.split_whitespace();
        let initial = parts.next()?;
        if Path::new(initial).file_name()?.to_str()? == "env" {
            parts.find(|part| !part.contains('=') && !part.starts_with('-'))?
        } else {
            initial
        }
    };
    Some(executable)
}

fn lookup_source_icon(executable: Option<&str>, source: Option<&str>) -> Option<String> {
    let records = application_dirs().filter_map(|dir| read_dir(dir).ok()).flatten().flatten().map(|entry| entry.path());
    lookup_source_icon_in(executable, source, records)
}

fn lookup_source_icon_in(executable: Option<&str>, source: Option<&str>, records: impl Iterator<Item = PathBuf>) -> Option<String> {
    use std::cmp::Reverse;

    let exec_name = executable.and_then(|path| Path::new(path).file_name()?.to_str()).map(app_key);
    let source = source.map(app_key).filter(|key| !key.is_empty() && key != "unknown");
    if exec_name.is_none() && source.is_none() {
        return None;
    }
    let matches = |candidate: &str| {
        let candidate = app_key(candidate);
        exec_name.as_ref() == Some(&candidate) || source.as_ref() == Some(&candidate)
    };
    let exact_source = |candidate: &str| source.as_ref() == Some(&app_key(candidate));
    let mut candidates = Vec::new();
    for path in records {
        if path.extension().and_then(|extension| extension.to_str()) != Some("desktop") { continue; }
        let Some(content) = read_desktop_metadata(&path) else { continue; };
        let section = content.lines().skip_while(|line| line.trim() != "[Desktop Entry]").skip(1)
            .take_while(|line| !line.trim_start().starts_with('['));
        let (mut icon, mut exec, mut wm_class, mut name) = (None, None, None, None);
        for (key, value) in section.filter_map(|line| line.split_once('=')) {
            match key.trim() {
                "Icon" => icon = Some(value.trim()),
                "Exec" => exec = Some(value.trim()),
                "StartupWMClass" => wm_class = Some(value.trim()),
                "Name" => name = Some(value.trim()),
                _ => {}
            }
        }
        let Some(icon) = icon else { continue; };
        let command = exec.and_then(command_executable);
        let command_name = command.and_then(|value| Path::new(value).file_name()?.to_str());
        let desktop_id = path.file_stem().and_then(|value| value.to_str());
        let priority = if desktop_id.is_some_and(exact_source) {
            4
        } else if command.is_some_and(|value| Path::new(value).is_absolute() && Some(value) == executable) {
            3
        } else if wm_class.is_some_and(exact_source) {
            2
        } else if command_name.is_some_and(matches) || wm_class.is_some_and(matches) || name.is_some_and(matches)
            || desktop_id.is_some_and(|id| matches(id) || id.rsplit_once('.').is_some_and(|(_, tail)| matches(tail))) {
            1
        } else {
            continue;
        };
        candidates.push((priority, icon.to_owned()));
    }
    candidates.sort_by_key(|(priority, _)| Reverse(*priority));
    candidates.iter().find_map(|(_, icon)| resolve_icon_path(icon))
}

fn parse_desktop_file(path: &Path) -> Option<AppInfo> {
    let content = read_desktop_metadata(path)?;
    let mut name = None;
    let mut exec = None;
    let mut icon = None;
    let mut no_display = false;
    let mut terminal = false;
    let mut in_desktop_entry = false;

    for line in content.lines() {
        let trimmed = line.trim();
        if trimmed == "[Desktop Entry]" {
            in_desktop_entry = true;
            continue;
        } else if trimmed.starts_with('[') && trimmed.ends_with(']') {
            in_desktop_entry = false;
            continue;
        }

        if !in_desktop_entry {
            continue;
        }

        if let Some((key, value)) = trimmed.split_once('=') {
            match key.trim() {
                "Name" => name = Some(value.trim().to_string()),
                "Exec" => exec = Some(value.trim().to_string()),
                "Icon" => icon = Some(value.trim().to_string()),
                "NoDisplay" => no_display = value.trim().eq_ignore_ascii_case("true"),
                "Terminal" => terminal = value.trim().eq_ignore_ascii_case("true"),
                _ => {}
            }
        }
    }

    if no_display || terminal {
        return None;
    }

    let exec_str = exec?;
    let cleaned_exec = strip_field_codes(&exec_str);
    if cleaned_exec.is_empty() {
        return None;
    }

    let resolved_icon = icon.as_ref().and_then(|i| resolve_icon_path(i));

    Some(AppInfo {
        name: name.unwrap_or_else(|| {
            path.file_stem()
                .unwrap_or_default()
                .to_string_lossy()
                .to_string()
        }),
        path: cleaned_exec,
        icon: resolved_icon,
    })
}

fn strip_field_codes(exec: &str) -> String {
    let mut result = String::with_capacity(exec.len());
    let mut chars = exec.chars().peekable();
    while let Some(ch) = chars.next() {
        if ch == '%' {
            if let Some(next) = chars.next() {
                if next == '%' {
                    result.push('%');
                }
            } else {
                result.push('%');
            }
        } else {
            result.push(ch);
        }
    }
    result.trim().to_string()
}

fn resolve_icon_path(icon_name: &str) -> Option<String> {
    let path = Path::new(icon_name);
    if path.is_absolute() {
        return existing_icon(path);
    }
    if path.file_name().and_then(|name| name.to_str()) != Some(icon_name) {
        return None;
    }
    let names = if path.extension().and_then(|ext| ext.to_str())
        .is_some_and(|ext| matches!(ext, "png" | "svg" | "jpg" | "jpeg" | "xpm")) {
        vec![icon_name.to_owned()]
    } else {
        ["png", "svg", "xpm"].map(|ext| format!("{icon_name}.{ext}")).to_vec()
    };
    let data = data_dirs();
    let roots: Vec<_> = dirs::home_dir().into_iter().map(|home| home.join(".icons"))
        .chain(data.iter().map(|base| base.join("icons"))).collect();
    for theme in ["hicolor", "breeze", "breeze-dark", "Adwaita"] {
        if let Some(icon) = roots.iter().find_map(|root| icon_in_theme(&root.join(theme), &names)) {
            return Some(icon);
        }
    }
    data.iter().find_map(|base| icon_in_directory(&base.join("pixmaps"), &names))
        .or_else(|| roots.iter().find_map(|root| {
            icon_in_directory(root, &names).or_else(|| read_dir(root).ok()?.flatten()
                .find_map(|entry| icon_in_theme(&entry.path(), &names)))
        }))
}

fn icon_in_theme(theme: &Path, names: &[String]) -> Option<String> {
    if !theme.is_dir() { return None; }
    for size in ["48", "64", "32", "24", "22", "16", "128", "256", "512"] {
        if let Some(icon) = icon_in_directory(&theme.join(format!("{size}x{size}/apps")), names)
            .or_else(|| icon_in_directory(&theme.join(format!("{size}x{size}@2/apps")), names))
            .or_else(|| icon_in_directory(&theme.join("apps").join(size), names)) {
            return Some(icon);
        }
    }
    icon_in_directory(&theme.join("scalable/apps"), names)
        .or_else(|| icon_in_directory(&theme.join("apps/scalable"), names))
}

fn icon_in_directory(directory: &Path, names: &[String]) -> Option<String> {
    names.iter().find_map(|name| existing_icon(&directory.join(name)))
}

fn existing_icon(path: &Path) -> Option<String> {
    if !path.is_file() { return None; }
    std::fs::canonicalize(path).ok()?.into_os_string().into_string().ok()
}

fn map_to_mime(content_type: &str) -> String {
    let ct = content_type.trim_start_matches('.').to_lowercase();
    match ct.as_str() {
        "code" | "text" | "rich_text" | "txt" | "plain" => "text/plain".to_string(),
        "image" | "png" | "jpg" | "jpeg" | "gif" | "bmp" | "webp" => "image/png".to_string(),
        "url" | "link" => "x-scheme-handler/http".to_string(),
        "html" | "htm" => "text/html".to_string(),
        "video" | "mp4" | "mkv" | "avi" | "mov" | "webm" => "video/mp4".to_string(),
        _ => ct,
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn source_icons_match_quoted_commands_launch_arguments_and_window_class() {
        let root = std::env::temp_dir().join(format!("dzc-source-icons-{}", uuid::Uuid::new_v4()));
        std::fs::create_dir(&root).unwrap();
        let desktop = root.join("com.fixture.Editor.desktop");
        let icon = root.join("fixture.svg");
        std::fs::write(&icon, b"<svg/>").unwrap();
        std::fs::write(&desktop, format!(
            "[Desktop Entry]\nName=Fixture Editor\nExec=\"/opt/Fixture Editor/editor-bin\" --new-window %U\nStartupWMClass=fixture-window\nIcon={}\n",
            icon.display(),
        )).unwrap();
        let expected = existing_icon(&icon);
        assert!(expected.is_some());
        for (path, source) in [
            (Some("/opt/Fixture Editor/editor-bin"), None),
            (None, Some("fixture-window")),
            (None, Some("com.fixture.Editor")),
        ] {
            assert_eq!(lookup_source_icon_in(path, source, std::iter::once(desktop.clone())), expected);
        }
        assert_eq!(command_executable("env GTK_THEME=Adwaita /usr/bin/fixture %F"), Some("/usr/bin/fixture"));
        std::fs::remove_file(icon).unwrap();
        std::fs::remove_file(desktop).unwrap();
        std::fs::remove_dir(root).unwrap();
    }

    #[test]
    fn source_icon_prefers_the_desktop_id_over_a_shared_executable_name() {
        let root = std::env::temp_dir().join(format!("dzc-source-ranking-{}", uuid::Uuid::new_v4()));
        let themed = root.join("48x48@2/apps");
        std::fs::create_dir_all(&themed).unwrap();
        let icon = themed.join("editor.svg");
        let other = themed.join("other.svg");
        std::fs::write(&icon, b"<svg/>").unwrap();
        std::fs::write(&other, b"<svg/>").unwrap();
        let legacy_entry = root.join("other.desktop");
        let exact_entry = root.join("org.example.Editor.desktop");
        std::fs::write(&legacy_entry, format!(
            "[Desktop Entry]\nExec=/usr/bin/editor --alternate\nIcon={}\n", other.display()
        )).unwrap();
        std::fs::write(&exact_entry, format!(
            "[Desktop Entry]\nExec=/opt/editor --new-window\nIcon={}\n", icon.display()
        )).unwrap();
        let records = [legacy_entry.clone(), exact_entry.clone()];
        assert_eq!(lookup_source_icon_in(Some("/usr/bin/editor"), Some("org.example.Editor"), records.into_iter()), existing_icon(&icon));
        assert_eq!(lookup_source_icon_in(Some("/opt/editor"), None, [legacy_entry.clone(), exact_entry.clone()].into_iter()), existing_icon(&icon));
        assert_eq!(icon_in_theme(&root, &["editor.svg".into()]), existing_icon(&icon));
        for file in [&icon, &other, &legacy_entry, &exact_entry] {
            std::fs::remove_file(file).unwrap();
        }
        std::fs::remove_dir(themed).unwrap();
        std::fs::remove_dir(root.join("48x48@2")).unwrap();
        std::fs::remove_dir(root).unwrap();
    }
}
