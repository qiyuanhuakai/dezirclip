//! Trusted desktop requests use the same persistent state and opaque permissions as the Host.
use dzc_core::api::RuntimeSnapshot;
use crate::app::ipc_host::{DesktopHost, HostedEntry};
use dzc_host::wire::{DesktopPrivacySetParams, DesktopRuntimeValue, Method,PrivacyState,PrivacySetParams,PrivacyHotkey};
use tauri::{AppHandle, Manager, State};

#[tauri::command]
pub async fn get_clipboard_host_status(app:AppHandle)->Result<dzc_host::wire::ServiceStatus,String> {
    app.state::<DesktopHost>().call(Method::ServiceStatus,serde_json::json!({}),"ServiceStatus").await
}

#[tauri::command]
pub async fn get_privacy_status(app: AppHandle) -> Result<RuntimeSnapshot, String> {
    let bridge=app.state::<DesktopHost>();
    let privacy:PrivacyState=bridge.call(Method::PrivacyGet,serde_json::json!({}),"PrivacyState").await?;
    bridge.snapshot_after(privacy)
}

#[tauri::command]
pub async fn set_privacy_session(
    app: AppHandle,
    enabled: bool,
    duration_ms: Option<u64>,
) -> Result<RuntimeSnapshot, String> {
    if !enabled && duration_ms.is_some() {return Err("PrivacyDurationInvalid".into());}
    let bridge=app.state::<DesktopHost>();
    let privacy:PrivacyState=bridge.call(Method::PrivacySet,PrivacySetParams{active:enabled,duration_ms},"PrivacyState").await?;
    bridge.snapshot_after(privacy)
}

#[tauri::command]
pub async fn set_privacy_session_owned(
    host: State<'_, DesktopHost>,
    enabled: bool,
    duration_ms: Option<u64>,
    expected_host_instance_id: String,
    expected_epoch: u64,
) -> Result<DesktopRuntimeValue, String> {
    if !enabled && duration_ms.is_some() {
        return Err("PrivacyDurationInvalid".into());
    }
    if host.instance()? != expected_host_instance_id {
        return Err("ClipboardHostInstanceChanged".into());
    }
    host.call(Method::DesktopPrivacySet, DesktopPrivacySetParams {
        service_instance_id: expected_host_instance_id,
        expected_epoch,
        active: enabled,
        duration_ms,
    }, "DesktopRuntimeValue").await
}

#[tauri::command]
pub async fn toggle_privacy_session(app: AppHandle) -> Result<RuntimeSnapshot, String> {
    let bridge=app.state::<DesktopHost>();
    let privacy:PrivacyState=bridge.call(Method::PrivacyToggle,serde_json::json!({}),"PrivacyState").await?;
    bridge.snapshot_after(privacy)
}

#[tauri::command]
pub async fn set_privacy_session_hotkey(app: AppHandle, hotkey: String) -> Result<String, String> {
    #[cfg(target_os = "linux")]
    let settings = dzc_platform::runtime::is_native_wayland()
        .then(|| app.state::<crate::app_state::SettingsState>());
    #[cfg(target_os = "linux")]
    let _privacy_edit = match &settings {
        Some(settings) => Some(settings.privacy_shortcut_edit.lock().await),
        None => None,
    };
    let result: PrivacyHotkey = app.state::<DesktopHost>()
        .call(Method::PrivacyHotkeySet, PrivacyHotkey { hotkey }, "PrivacyHotkey").await?;
    #[cfg(target_os = "linux")]
    if let Some(settings) = &settings {
        settings.privacy_session_hotkey.lock().unwrap().clone_from(&result.hotkey);
        super::hotkey_cmd::sync_hotkeys_from_settings(&app).map_err(|error| error.to_string())?;
    }
    Ok(result.hotkey)
}

/// Local content actions request one record; only explicit reveal includes protected content.
#[tauri::command]
pub async fn get_privacy_entry(
    host: State<'_, DesktopHost>,
    id: i64,
    expected_epoch: u64,
    expected_host_instance_id: Option<String>,
    reveal: Option<bool>,
) -> Result<HostedEntry, String> {
    host.entry(id, expected_epoch, reveal.unwrap_or(true), None, expected_host_instance_id.as_deref(), None).await
}

#[tauri::command]
pub async fn get_history_resource_preview(
    host: State<'_, DesktopHost>,
    id: i64,
    expected_epoch: u64,
    max_dimension: Option<u32>,
    include_video_frame: Option<bool>,
    expected_host_instance_id: Option<String>,
) -> Result<HostedEntry, String> {
    let maximum = max_dimension.unwrap_or(384).clamp(64, 1024);
    host.entry(id, expected_epoch, false, Some(maximum), expected_host_instance_id.as_deref(), include_video_frame).await
}
