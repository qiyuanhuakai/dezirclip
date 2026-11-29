use crate::app_state::{AppDataDir, SettingsState};
use dzc_core::api::{DesktopStartupPreferences, HistoryService};
use tauri::{App, Manager};

pub(super) fn resolve_data_dir(app: &App) -> Result<std::path::PathBuf, Box<dyn std::error::Error>> {
    let default_app_dir = app.path().app_data_dir()?;
    let executable = std::env::current_exe().ok();
    let executable_dir = executable.as_deref().and_then(std::path::Path::parent);
    if dzc_core::api::portable_desktop_data_dir(executable_dir).is_none() {
        migrate_legacy_identifier_data_dir(&default_app_dir);
        crate::migration::perform_migration_v028(&default_app_dir);
    }

    // Cleanup temp files
    std::thread::spawn(|| {
        let temp_dir = std::env::temp_dir();
        if let Ok(entries) = std::fs::read_dir(&temp_dir) {
            for entry in entries.flatten() {
                if let Ok(name) = entry.file_name().into_string() {
                    if name.starts_with("DezirClip_Clip_") {
                        let _ = std::fs::remove_file(entry.path());
                    }
                }
            }
        }
    });

    let app_dir =
        dzc_core::api::resolve_desktop_data_dir(&default_app_dir, executable_dir);

    match std::fs::create_dir_all(&app_dir) {
        Ok(_) => Ok(app_dir),
        Err(err) => {
            if cfg!(debug_assertions) {
                if let Ok(cwd) = std::env::current_dir() {
                    let fallback = cwd.join(".dezirclip-dev-data");
                    if std::fs::create_dir_all(&fallback).is_ok() {
                        return Ok(fallback);
                    }
                }
            }
            Err(Box::new(err))
        }
    }
}

fn migrate_legacy_identifier_data_dir(default_app_dir: &std::path::Path) {
    if default_app_dir.join("clipboard.db").exists() || default_app_dir.join("datapath.txt").exists() {
        return;
    }
    let Some(legacy_dir) = legacy_identifier_app_data_dir() else {
        return;
    };
    if !legacy_dir.exists() {
        return;
    }
    if !default_app_dir.exists() {
        if let Some(parent) = default_app_dir.parent() {
            let _ = std::fs::create_dir_all(parent);
        }
        if std::fs::rename(&legacy_dir, default_app_dir).is_ok() {
            return;
        }
    }
    let _ = std::fs::create_dir_all(default_app_dir);
    for file_name in ["clipboard.db", "datapath.txt", "dezirclip.log"] {
        let source = legacy_dir.join(file_name);
        let target = default_app_dir.join(file_name);
        if source.exists() && !target.exists() {
            let _ = std::fs::copy(source, target);
        }
    }
    let old_log = legacy_dir.join("tiez.log");
    let new_log = default_app_dir.join("dezirclip.log");
    if old_log.exists() && !new_log.exists() {
        let _ = std::fs::copy(old_log, new_log);
    }
}

fn legacy_identifier_app_data_dir() -> Option<std::path::PathBuf> {
    const LEGACY_APP_IDENTIFIER: &str = "com.tiez.clipboard";
    #[cfg(target_os = "windows")]
    {
        std::env::var_os("APPDATA")
            .map(std::path::PathBuf::from)
            .map(|path| path.join(LEGACY_APP_IDENTIFIER))
    }
    #[cfg(not(target_os = "windows"))]
    {
        if let Some(xdg) = std::env::var_os("XDG_DATA_HOME") {
            Some(std::path::PathBuf::from(xdg).join(LEGACY_APP_IDENTIFIER))
        } else {
            std::env::var_os("HOME")
                .map(std::path::PathBuf::from)
                .map(|path| path.join(".local").join("share").join(LEGACY_APP_IDENTIFIER))
        }
    }
}

pub(super) fn setup_state(
    app: &App,
    database: HistoryService,
    s: &DesktopStartupPreferences,
    app_dir: std::path::PathBuf,
) {
    app.manage(database);

    let settings = SettingsState::default();
    settings.apply_preferences(s);
    app.manage(settings);

    app.manage(AppDataDir(std::sync::Mutex::new(app_dir)));
    app.manage(crate::app::commands::theme_cmd::ThemePublicationState::default());
}
