use crate::app::ipc_host::DesktopHost;
use crate::error::{AppError, AppResult};
use base64::Engine;
#[cfg(target_os = "windows")]
use image::ImageFormat;
use serde::Serialize;
use dzc_host::wire::{EmojiFavoritesParams, EmojiFavoritesResult, Method, RuntimeState};
use std::{io::Write, path::Path};
use tauri::State;

#[derive(Serialize)]
pub struct FileSize {
    pub size: u64,
}

#[tauri::command]
pub fn get_file_size(path: String) -> AppResult<FileSize> {
    use std::fs;
    let metadata = fs::metadata(&path).map_err(AppError::from)?;
    Ok(FileSize {
        size: metadata.len(),
    })
}

fn normalize_image_ext(ext: &str) -> Option<&'static str> {
    match ext.to_lowercase().as_str() {
        "png" => Some("png"),
        "jpg" | "jpeg" => Some("jpg"),
        "webp" => Some("webp"),
        "gif" => Some("gif"),
        _ => None,
    }
}

fn image_ext_from_filename(name: &str) -> Option<&'static str> {
    let ext = Path::new(name)
        .extension()
        .and_then(|s| s.to_str())
        .unwrap_or("");
    normalize_image_ext(ext)
}

#[cfg(target_os = "windows")]
pub(crate) fn image_ext_from_bytes(bytes: &[u8]) -> Option<&'static str> {
    let format = image::guess_format(bytes).ok()?;
    match format {
        ImageFormat::Png => Some("png"),
        ImageFormat::Jpeg => Some("jpg"),
        ImageFormat::Gif => Some("gif"),
        ImageFormat::WebP => Some("webp"),
        _ => None,
    }
}

async fn favorite_state(
    host: &DesktopHost,
    expected_epoch: Option<u64>,
    expected_host_instance_id: Option<&str>,
) -> AppResult<RuntimeState> {
    let state: RuntimeState = host.call(Method::Health, serde_json::json!({}), "RuntimeState")
        .await
        .map_err(AppError::Internal)?;
    if expected_host_instance_id.is_some_and(|instance| instance != state.service_instance_id) {
        return Err(AppError::Validation("ClipboardHostInstanceChanged".into()));
    }
    if expected_epoch.is_some_and(|epoch| epoch != state.privacy_epoch) {
        return Err(AppError::Validation("PrivacyEpochChanged".into()));
    }
    Ok(state)
}

async fn favorite_request(
    host: &DesktopHost,
    state: RuntimeState,
    path: Option<String>,
    mutation: Option<&str>,
) -> AppResult<EmojiFavoritesResult> {
    let result = host
        .blocking_call(
            Method::DesktopEmojiFavorites,
            EmojiFavoritesParams {
                service_instance_id: state.service_instance_id.clone(),
                expected_epoch: state.privacy_epoch,
                path,
                mutation: mutation.map(str::to_owned),
            },
            "EmojiFavoritesResult",
        )
        .await
        .map_err(AppError::Internal)?;
    if host.instance().map_err(AppError::Internal)? != state.service_instance_id {
        return Err(AppError::Internal("ClipboardHostInstanceChanged".into()));
    }
    Ok(result)
}

async fn import_favorite(host: &DesktopHost, state: RuntimeState, path: &Path) -> AppResult<String> {
    let path = path
        .to_str()
        .ok_or_else(|| AppError::Validation("Favorite path is not valid Unicode".into()))?;
    let result = favorite_request(host, state, Some(path.to_owned()), Some("import")).await?;
    match <[String; 1]>::try_from(result.paths) {
        Ok([path]) => Ok(path),
        Err(_) => Err(AppError::Internal("Invalid favorite import receipt".into())),
    }
}

#[tauri::command]
pub async fn save_emoji_favorite(host: State<'_, DesktopHost>, source_path: String, expected_epoch: Option<u64>, expected_host_instance_id: Option<String>) -> AppResult<String> {
    let source_path = source_path.trim();
    if source_path.is_empty() {
        return Err(AppError::Validation("source_path is empty".into()));
    }
    if image_ext_from_filename(source_path).is_none() {
        return Err(AppError::Validation("unsupported file type".into()));
    }
    let state = favorite_state(&host, expected_epoch, expected_host_instance_id.as_deref()).await?;
    let path = std::path::absolute(source_path)?;
    import_favorite(&host, state, &path).await
}

#[tauri::command]
pub async fn remove_emoji_favorite(host: State<'_, DesktopHost>, path: String, expected_epoch: Option<u64>, expected_host_instance_id: Option<String>) -> AppResult<()> {
    if path.trim().is_empty() {
        return Ok(());
    }
    let state = favorite_state(&host, expected_epoch, expected_host_instance_id.as_deref()).await?;
    favorite_request(&host, state, Some(path), Some("remove")).await?;
    Ok(())
}

#[tauri::command]
pub async fn list_emoji_favorites(host: State<'_, DesktopHost>, expected_epoch: Option<u64>, expected_host_instance_id: Option<String>) -> AppResult<Vec<String>> {
    let state = favorite_state(&host, expected_epoch, expected_host_instance_id.as_deref()).await?;
    Ok(favorite_request(&host, state, None, None).await?.paths)
}

#[tauri::command]
pub async fn get_emoji_favorite_resource(host: State<'_, DesktopHost>, path: String, expected_epoch: Option<u64>, expected_host_instance_id: Option<String>) -> AppResult<String> {
    if path.is_empty() || path.len() > 32_768 {
        return Err(AppError::Validation("UserResourceUnavailable".into()));
    }
    let state = favorite_state(&host, expected_epoch, expected_host_instance_id.as_deref()).await?;
    favorite_request(&host, state, Some(path), None)
        .await?
        .preview
        .ok_or_else(|| AppError::Internal("UserResourceUnavailable".into()))
}

const MAX_FAVORITE_BYTES: usize = 16 * 1024 * 1024;

fn stage_favorite(data_url: &str) -> AppResult<tempfile::TempPath> {
    let payload = if data_url.starts_with("data:") {
        data_url.split_once(',').map(|(_, data)| data).unwrap_or("")
    } else {
        data_url
    };
    if payload.len() > MAX_FAVORITE_BYTES.div_ceil(3) * 4 {
        return Err(AppError::Validation("image exceeds 16 MiB".into()));
    }
    let bytes = base64::engine::general_purpose::STANDARD
        .decode(payload)
        .map_err(|error| AppError::Validation(error.to_string()))?;
    if bytes.len() > MAX_FAVORITE_BYTES {
        return Err(AppError::Validation("image exceeds 16 MiB".into()));
    }
    let mut staged = tempfile::Builder::new().prefix("dzc-emoji-").tempfile()?;
    staged.write_all(&bytes)?;
    // Close the write handle before the Host reopens the file on Windows.
    Ok(staged.into_temp_path())
}

#[tauri::command]
pub async fn save_emoji_favorite_data_url(
    host: State<'_, DesktopHost>,
    data_url: String,
    file_name: Option<String>,
    expected_epoch: Option<u64>, expected_host_instance_id: Option<String>,
) -> AppResult<String> {
    let _ = file_name;
    let state = favorite_state(&host, expected_epoch, expected_host_instance_id.as_deref()).await?;
    let staged = tauri::async_runtime::spawn_blocking(move || stage_favorite(&data_url))
        .await
        .map_err(|error| AppError::Internal(error.to_string()))??;
    import_favorite(&host, state, &staged).await
}

#[cfg(test)]
mod tests {
    use super::*;
    use dzc_core::api::{HistoryService, PrivacySessionCommand, SessionHistoryStore};
    use std::{io::Cursor, sync::Arc};

    #[tokio::test]
    async fn favorites_share_host_validation_and_reject_stale_writes() {
        let directory = tempfile::tempdir().unwrap();
        let history = HistoryService::open(Path::new(":memory:")).unwrap();
        let host = DesktopHost::synthetic_fixture_in(
            history.clone(),
            Arc::new(SessionHistoryStore::default()),
            directory.path().to_owned(),
        );
        let mut png = Cursor::new(Vec::new());
        image::DynamicImage::new_rgba8(2, 3)
            .write_to(&mut png, image::ImageFormat::Png)
            .unwrap();
        let encoded = base64::engine::general_purpose::STANDARD.encode(png.into_inner());
        let staged = stage_favorite(&format!("data:image/png;base64,{encoded}")).unwrap();
        let descriptor = favorite_state(&host, None, None).await.unwrap();
        assert!(matches!(
            favorite_state(&host, Some(descriptor.privacy_epoch), Some("previous-host")).await,
            Err(AppError::Validation(message)) if message == "ClipboardHostInstanceChanged"
        ));
        let path = import_favorite(&host, descriptor.clone(), &staged).await.unwrap();
        assert!(Path::new(&path).is_file());

        let selected = favorite_request(&host, descriptor.clone(), Some(path.clone()), None)
            .await
            .unwrap();
        assert_eq!(selected.preview.as_deref(), Some(format!("data:image/png;base64,{encoded}").as_str()));
        let list = favorite_request(&host, descriptor.clone(), None, None).await.unwrap();
        assert_eq!(list.paths, vec![path.clone()]);

        let change_time = chrono::Utc::now().timestamp_millis();
        history.privacy().set_session(PrivacySessionCommand::On { duration_ms: None }, change_time).unwrap();
        assert!(import_favorite(&host, descriptor.clone(), &staged).await.is_err());
        assert!(favorite_request(&host, descriptor, Some(path.clone()), Some("remove")).await.is_err());
        assert!(Path::new(&path).exists());

        history.privacy().set_session(PrivacySessionCommand::Off, change_time + 1).unwrap();
        let current = favorite_state(&host, None, None).await.unwrap();
        favorite_request(&host, current, Some(path.clone()), Some("remove")).await.unwrap();
        assert!(!Path::new(&path).exists());
    }
}
