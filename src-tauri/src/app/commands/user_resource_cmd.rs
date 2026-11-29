use crate::app::ipc_host::DesktopHost;
use tauri::State;

#[tauri::command]
pub async fn get_custom_background_resource(host: State<'_, DesktopHost>, expected_path: String) -> Result<String, String> {
    selected_background_resource(&host, expected_path).await
}

async fn selected_background_resource(host: &DesktopHost, expected_path: String) -> Result<String, String> {
    if expected_path.is_empty() || expected_path.len() > 32_768 {
        return Err("UserResourceUnavailable".into());
    }
    host.background(expected_path)
        .await?
        .ok_or_else(|| "CustomBackgroundPending".into())
}

#[cfg(test)]
mod tests {
    use super::*;
    use base64::Engine;
    use dzc_core::api::{HistoryService, SessionHistoryStore};
    use std::{path::Path, sync::Arc};

    #[tokio::test]
    async fn selected_background_png_roundtrips_real_settings_filesystem_and_decoder() {
        let owned = tempfile::tempdir().unwrap();
        let data_dir = owned.path().join("private app data");
        std::fs::create_dir(&data_dir).unwrap();
        let selected = owned.path().join("背景 测试.png");
        image::DynamicImage::new_rgba8(64, 48).save(&selected).unwrap();
        let expected = selected.to_str().unwrap();
        let history = HistoryService::open(Path::new(":memory:")).unwrap();
        let host = DesktopHost::synthetic_fixture_in(
            history.clone(),
            Arc::new(SessionHistoryStore::default()),
            data_dir,
        );
        let epoch = history.runtime_snapshot(0).unwrap().privacy_epoch;
        assert_eq!(selected_background_resource(&host, expected.into()).await.unwrap_err(), "CustomBackgroundPending");
        history.update_view_setting("app.custom_background", expected, epoch).unwrap();
        let url = selected_background_resource(&host, expected.into()).await.unwrap();
        let bytes = base64::engine::general_purpose::STANDARD.decode(url.strip_prefix("data:image/png;base64,").unwrap()).unwrap();
        assert_eq!(bytes, std::fs::read(&selected).unwrap());
        assert_eq!(image::load_from_memory(&bytes).unwrap().width(), 64);
        let new_selection = selected.with_file_name("new-selection.png");
        history.update_view_setting("app.custom_background", new_selection.to_str().unwrap(), epoch).unwrap();
        assert_eq!(selected_background_resource(&host, expected.into()).await.unwrap_err(), "CustomBackgroundPending");
    }
}
