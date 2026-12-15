use crate::app_state::AppDataDir;
use dzc_core::api::HistoryService;
use crate::error::{AppError, AppResult};
use tauri::{AppHandle, Manager, State};

#[cfg(any(target_os = "windows", target_os = "linux"))]
#[derive(serde::Serialize)]
pub struct ApplicationCatalog {
    installed: Option<Vec<dzc_platform::apps::AppInfo>>,
    defaults: std::collections::BTreeMap<String, String>,
}

#[cfg(any(target_os = "windows", target_os = "linux"))]
#[tauri::command]
pub async fn get_application_catalog() -> AppResult<ApplicationCatalog> {
    use dzc_platform::apps;
    tauri::async_runtime::spawn_blocking(|| ApplicationCatalog {
        installed: apps::scan_installed_apps()
            .inspect_err(|error| crate::warn!("Could not discover installed applications: {error}"))
            .ok(),
        defaults: apps::system_default_apps(),
    })
    .await
    .map_err(|error| AppError::Internal(error.to_string()))
}

#[tauri::command]
pub fn get_data_path(state: State<'_, AppDataDir>) -> AppResult<String> {
    let path = state.0.lock().unwrap();
    Ok(path.to_string_lossy().to_string())
}

#[tauri::command]
pub fn open_data_folder(state: State<'_, AppDataDir>) -> AppResult<()> {
    let path = state.0.lock().unwrap();
    let path_str = path.to_string_lossy().to_string();

    use std::process::Command;

    #[cfg(target_os = "windows")]
    {
        Command::new("explorer")
            .arg(path_str)
            .spawn()
            .map_err(|e| AppError::Internal(format!("Failed to open data folder: {}", e)))?;
    }

    #[cfg(target_os = "linux")]
    {
        Command::new("xdg-open")
            .arg(path_str)
            .spawn()
            .map_err(|e| AppError::Internal(format!("Failed to open data folder: {}", e)))?;
    }

    #[cfg(not(any(target_os = "windows", target_os = "linux")))]
    {
        let _ = path_str;
    }

    Ok(())
}

#[tauri::command]
pub fn toggle_autostart(enabled: bool) -> AppResult<()> {
    Ok(dzc_platform::login_start::set(&std::env::current_exe()?, enabled)?)
}

#[tauri::command]
pub fn is_autostart_enabled() -> AppResult<bool> {
    Ok(dzc_platform::login_start::enabled(&std::env::current_exe()?)?)
}

#[tauri::command]
pub fn set_windows_clipboard_history(enabled: bool) -> AppResult<()> {
    #[cfg(target_os = "windows")]
    crate::infrastructure::windows_api::system_settings::set_clipboard_history(enabled)
        .map_err(|error| {
            AppError::Internal(format!("Could not update Windows clipboard settings: {}", error))
        })?;

    let _ = enabled;
    Ok(())
}

#[tauri::command]
pub fn trigger_registry_win_v_optimization(enable: bool) -> AppResult<bool> {
    #[cfg(target_os = "windows")]
    {
        crate::infrastructure::windows_api::system_settings::set_win_v_optimization(enable)
            .map_err(|error| {
                AppError::Internal(format!("Could not update Windows shortcut settings: {}", error))
            })
    }

    #[cfg(not(target_os = "windows"))]
    {
        let _ = enable;
        Ok(false)
    }
}

#[tauri::command]
pub fn begin_registry_win_v_change(enable: bool) -> AppResult<(bool, String)> {
    #[cfg(target_os = "windows")]
    {
        crate::infrastructure::windows_api::system_settings::begin_win_v_change(enable)
            .map_err(|error| AppError::Internal(format!("Could not change Windows shortcut settings: {}", error)))
    }
    #[cfg(not(target_os = "windows"))]
    {
        let _ = enable;
        Ok((false, String::new()))
    }
}

#[tauri::command]
pub fn finish_registry_win_v_change(token: String, rollback: bool) -> AppResult<bool> {
    #[cfg(target_os = "windows")]
    {
        crate::infrastructure::windows_api::system_settings::finish_win_v_change(&token, rollback)
            .map_err(|error| AppError::Internal(format!("Could not finish Windows shortcut settings change: {}", error)))
    }
    #[cfg(not(target_os = "windows"))]
    {
        let _ = (token, rollback);
        Ok(false)
    }
}

#[tauri::command]
pub fn is_registry_win_v_optimized() -> AppResult<bool> {
    #[cfg(target_os = "windows")]
    {
        crate::infrastructure::windows_api::system_settings::win_v_optimized()
            .map_err(|error| {
                AppError::Internal(format!("Could not read Windows shortcut settings: {}", error))
            })
    }

    #[cfg(not(target_os = "windows"))]
    {
        Ok(false)
    }
}

#[cfg(target_os = "windows")]
pub fn get_registry_win_v_optimized_status() -> bool {
    crate::infrastructure::windows_api::system_settings::win_v_optimized().unwrap_or(false)
}

#[tauri::command]
pub async fn restart_explorer() -> AppResult<()> {
    tauri::async_runtime::spawn_blocking(dzc_platform::desktop_system::restart_explorer)
        .await.map_err(|error| AppError::Internal(error.to_string()))?
        .map_err(Into::into)
}

// GNOME need not provide a tray. Use the same orderly shutdown as the
// tray action, and never leave a profile move awaiting recovery.
#[tauri::command]
pub async fn quit_wayland_desktop(window: tauri::WebviewWindow, move_state: State<'_, ProfileMoveState>) -> AppResult<()> {
    if window.label() != "main" || !dzc_platform::runtime::is_native_wayland() {
        return Err(AppError::Validation("WaylandMainWindowRequired".into()));
    }
    let state = move_state.0.try_lock().map_err(|_| AppError::Validation("MoveInProgress".into()))?;
    if state.is_some() {
        return Err(AppError::Validation("MoveInProgress".into()));
    }
    crate::app::app_exit::request_app_exit();
    window.app_handle().exit(0);
    Ok(())
}

#[tauri::command]
pub async fn relaunch(app: AppHandle, move_state: State<'_, ProfileMoveState>) -> AppResult<()> {
    let mut state = move_state.0.lock().await;
    let pending = state.as_mut().ok_or_else(|| AppError::Validation("No completed profile move".into()))?;
    if let Some(recovery) = &pending.recovery {
        recovery.reconnect().await.map_err(AppError::from)?;
        pending.recovery = None;
    }
    tauri::async_runtime::spawn_blocking(move || {
        use crate::app::ipc_host::DesktopHost;
        crate::app::app_exit::relaunch_after_shutdown(&app, || {
            app.state::<DesktopHost>().shutdown().map_err(std::io::Error::other)
        })
    }).await.map_err(|error| AppError::Internal(error.to_string()))?.map_err(AppError::from)
}

#[tauri::command]
pub fn restart_as_admin(app_handle: AppHandle) -> AppResult<()> {
    #[cfg(target_os = "windows")]
    {
        use std::env;
        use std::ffi::OsStr;
        use std::os::windows::ffi::OsStrExt;
        use windows::core::PCWSTR;
        use windows::Win32::UI::Shell::ShellExecuteW;
        use windows::Win32::UI::WindowsAndMessaging::SW_SHOWNORMAL;

        let exe_path = env::current_exe().map_err(AppError::from)?;

        let exe_wide: Vec<u16> = OsStr::new(&exe_path)
            .encode_wide()
            .chain(std::iter::once(0))
            .collect();

        let runas: Vec<u16> = OsStr::new("runas")
            .encode_wide()
            .chain(std::iter::once(0))
            .collect();

        unsafe {
            let result = ShellExecuteW(
                None,
                PCWSTR::from_raw(runas.as_ptr()),
                PCWSTR::from_raw(exe_wide.as_ptr()),
                PCWSTR::null(),
                PCWSTR::null(),
                SW_SHOWNORMAL,
            );

            if result.0 as usize <= 32 {
                return Err(AppError::Internal(
                    "Failed to restart as administrator. User may have cancelled UAC prompt."
                        .to_string(),
                ));
            }
        }

        crate::app::app_exit::request_app_exit();
        app_handle.exit(0);
        Ok(())
    }

    #[cfg(target_os = "linux")]
    {
        use std::process::Command;

        let exe_path = std::env::current_exe().map_err(|e| AppError::Internal(e.to_string()))?;

        match Command::new("pkexec").arg(&exe_path).spawn() {
            Ok(_) => {
                crate::app::app_exit::request_app_exit();
                app_handle.exit(0);
                Ok(())
            }
            Err(_) => Err(AppError::Internal(
                "Elevation requires pkexec or manual launch from terminal".into(),
            )),
        }
    }

    #[cfg(not(any(target_os = "windows", target_os = "linux")))]
    {
        let _ = app_handle;
        Err(AppError::Internal(
            "Restart as admin not supported on this platform".to_string(),
        ))
    }
}

#[tauri::command]
pub fn check_is_admin() -> bool {
    dzc_platform::desktop_system::is_admin().unwrap_or(false)
}

#[derive(Default)]
pub struct ProfileMoveState(tokio::sync::Mutex<Option<PendingProfileMove>>);

struct PendingProfileMove {
    path: String,
    recovery: Option<dzc_host::controller::MoveRecovery>,
}

#[derive(serde::Serialize)]
pub struct ProfileMoveReceipt {
    path: String,
    reconnect: bool,
}

impl PendingProfileMove {
    fn receipt(&self) -> ProfileMoveReceipt {
        ProfileMoveReceipt { path: self.path.clone(), reconnect: self.recovery.is_some() }
    }
}

#[tauri::command]
pub async fn get_pending_data_move(state: State<'_, ProfileMoveState>) -> AppResult<Option<ProfileMoveReceipt>> {
    Ok(state.0.lock().await.as_ref().map(PendingProfileMove::receipt))
}

#[tauri::command]
pub async fn set_data_path(app_handle: AppHandle, move_state: State<'_, ProfileMoveState>,
    new_path: String, expected_epoch: u64, expected_host_instance_id: String) -> AppResult<Option<ProfileMoveReceipt>> {
    use crate::app::ipc_host::DesktopHost;
    let mut state = move_state.0.lock().await;
    if state.is_some() {
        return Err(AppError::Validation("Data migration is complete; restart the application".into()));
    }
    let new_data_path = std::path::Path::new(&new_path);
    if !new_data_path.is_dir() {
        return Err(AppError::Validation("Directory does not exist".to_string()));
    }

    let new_data_path = std::path::absolute(new_data_path).map_err(AppError::from)?;
    let old_path_buf = app_handle.state::<AppDataDir>().0.lock().unwrap().clone();
    if old_path_buf.canonicalize().map_err(AppError::from)? == new_data_path.canonicalize().map_err(AppError::from)? {
        return Ok(None);
    }
    let executable = std::env::current_exe().map_err(AppError::from)?;
    if cfg!(feature = "portable") || dzc_core::api::portable_desktop_data_dir(executable.parent()).is_some() {
        return Err(AppError::Validation("Portable storage uses the data folder beside the executable; move the complete portable directory instead".into()));
    }
    let host = app_handle.state::<DesktopHost>();
    if host.instance().map_err(AppError::Validation)? != expected_host_instance_id {
        return Err(AppError::Validation("ClipboardHostInstanceChanged".into()));
    }
    let recovery = if let Some(embedded) = host.embedded().map_err(AppError::Validation)? {
        if embedded.instance_id() != expected_host_instance_id {
            return Err(AppError::Validation("ClipboardHostInstanceChanged".into()));
        }
        let redirect = app_handle.path().app_data_dir().map_err(AppError::from)?.join("datapath.txt");
        let destination = new_data_path.clone();
        let history = app_handle.state::<HistoryService>().inner().clone();
        tauri::async_runtime::spawn_blocking(move || {
            history.migrate_profile_at_epoch(&old_path_buf, &destination, &redirect, expected_epoch)
        }).await.map_err(|error| AppError::Internal(error.to_string()))?.map_err(AppError::from)?;
        None
    } else {
        host.move_remote_profile(&new_data_path, &expected_host_instance_id, expected_epoch)
            .await.map_err(AppError::from)?
    };
    let pending = PendingProfileMove { path: new_data_path.to_string_lossy().into_owned(), recovery };
    let receipt = pending.receipt();
    *state = Some(pending);
    Ok(Some(receipt))
}

#[cfg(all(test, windows, not(feature = "portable")))]
mod tests {
    #[test]
    fn migration_preserves_native_encryption_for_content_and_html() {
        use dzc_core::crypto::{decode_for_mutation, encrypt_sensitive, has_ciphertext_envelope};
        use rusqlite::{Connection, params};
        dzc_platform::install_default_key_provider();
        let root = std::env::temp_dir().join(format!("dzc-encrypted-migration-{}", uuid::Uuid::new_v4()));
        let old = root.join("old");
        let new = root.join("new");
        std::fs::create_dir_all(old.join("attachments")).unwrap();
        std::fs::create_dir(&new).unwrap();
        let source = old.join("attachments").join("image.png");
        std::fs::write(&source, b"fixture image").unwrap();
        let path = source.to_string_lossy();
        let html = format!("<img src='{path}'>");
        // Older profiles stored encrypted paths directly on the history row.
        // Seed that format before the protected attachment migrations run.
        let database = old.join("clipboard.db");
        let fixture = Connection::open(&database).unwrap();
        fixture.execute_batch("
            CREATE TABLE clipboard_history (
                id INTEGER PRIMARY KEY, content_type TEXT NOT NULL, content TEXT NOT NULL,
                source_app TEXT NOT NULL, timestamp INTEGER NOT NULL, preview TEXT NOT NULL,
                is_external INTEGER NOT NULL DEFAULT 0, html_content TEXT
            );
        ").unwrap();
        fixture.execute(
            "INSERT INTO clipboard_history(content_type,content,html_content,source_app,timestamp,preview,is_external)
             VALUES('image',?1,?2,'fixture',1,'fixture',1)",
            params![encrypt_sensitive(&path).unwrap().into_string(), encrypt_sensitive(&html).unwrap().into_string()],
        ).unwrap();
        drop(fixture);
        let history = dzc_core::api::HistoryService::open_desktop(&database).unwrap();
        history.migrate_profile(&old, &new, &root.join("datapath.txt")).unwrap();
        let db = rusqlite::Connection::open(new.join("clipboard.db")).unwrap();
        let (content, html): (String,String) = db.query_row("SELECT content,html_content FROM clipboard_history", [], |r| Ok((r.get(0)?,r.get(1)?))).unwrap();
        assert!(has_ciphertext_envelope(&content) && has_ciphertext_envelope(&html));
        let expected = new.join("attachments").join("image.png");
        assert_eq!(decode_for_mutation(&content).unwrap(), expected.to_string_lossy());
        assert_eq!(decode_for_mutation(&html).unwrap(), format!("<img src='{}'>", expected.display()));
        drop(db);
        drop(history);
        std::fs::remove_dir_all(root).unwrap();
    }
}
