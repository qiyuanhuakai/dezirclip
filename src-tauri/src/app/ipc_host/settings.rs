use super::{check_queue_state, failed, DesktopHost, Mode};
use crate::error::{AppError, AppResult};
use dzc_core::api::HistoryService;
use dzc_host::wire::{
    CaptureSettingParams, LibraryStateParams, Method, OperationResult, QueueSettingParams,
    RuntimeState, ViewSettingParams,
};

impl DesktopHost {
    async fn settings_access(&self) -> AppResult<LibraryStateParams> {
        let state: RuntimeState = self
            .call(Method::Health, serde_json::json!({}), "RuntimeState")
            .await
            .map_err(AppError::Validation)?;
        Ok(LibraryStateParams {
            service_instance_id: state.service_instance_id,
            expected_epoch: state.privacy_epoch,
        })
    }

    pub(crate) async fn save_view_or_capture_preference(
        &self,
        key: &str,
        value: String,
    ) -> AppResult<()> {
        self.save_view_or_capture_preference_for(key, value, None).await
    }

    pub(crate) async fn save_view_or_capture_preference_for(
        &self,
        key: &str,
        value: String,
        expected_host_instance_id: Option<&str>,
    ) -> AppResult<()> {
        let access = self.settings_access().await?;
        if expected_host_instance_id.is_some_and(|expected| expected != access.service_instance_id.as_str()) {
            return Err(AppError::Validation("HostInstanceChanged".into()));
        }
        self.save_owned_view_or_capture_preference(key, value, access).await?;
        if expected_host_instance_id.is_some_and(|expected| self.instance().as_deref() != Ok(expected)) {
            return Err(AppError::Validation("HostInstanceChanged".into()));
        }
        Ok(())
    }

    async fn save_owned_view_or_capture_preference(
        &self, key: &str, value: String, access: LibraryStateParams,
    ) -> AppResult<()> {
        let result: OperationResult = if HistoryService::is_view_setting(key) {
            self.call(
                Method::DesktopSettingsViewSet,
                ViewSettingParams {
                    service_instance_id: access.service_instance_id,
                    expected_epoch: access.expected_epoch,
                    key: key.into(),
                    value,
                },
                "OperationResult",
            )
            .await
        } else {
            self.call(
                Method::DesktopSettingsCaptureSet,
                CaptureSettingParams {
                    service_instance_id: access.service_instance_id,
                    expected_epoch: access.expected_epoch,
                    key: key.into(),
                    value,
                    expected_value: None,
                },
                "OperationResult",
            )
            .await
        }
        .map_err(AppError::Validation)?;
        confirm_setting(result, "SettingsWriteUnconfirmed")
    }

    pub(crate) async fn save_desktop_preference_owned(
        &self, key: &str, value: String, access: LibraryStateParams,
    ) -> AppResult<()> {
        let instance = access.service_instance_id.clone();
        if matches!(key, "app.sequential_mode" | "app.delete_after_paste" | "app.move_to_top_after_paste" | "app.paste_method") {
            self.save_queue_preference_owned(QueueSettingParams {
                service_instance_id: access.service_instance_id,
                expected_epoch: access.expected_epoch,
                key: key.into(), value,
            }).await?;
        } else if HistoryService::is_capture_setting(key) || HistoryService::is_view_setting(key) {
            self.save_owned_view_or_capture_preference(key, value, access).await?;
        } else {
            let current = self.settings_access().await?;
            check_queue_state(&instance, access.expected_epoch, &current.service_instance_id, current.expected_epoch)
                .map_err(AppError::Validation)?;
            // Keep local compatibility writes on the selected profile while Core
            // checks the epoch again in the write transaction.
            let mode = self.0.mode.lock().map_err(|_| AppError::Validation(failed()))?;
            let original = match &*mode {
                Mode::Embedded(host) => !host.is_stopping() && host.instance_id() == instance,
                Mode::Remote(current) => current == &instance,
                _ => false,
            };
            if !original {
                return Err(AppError::Validation("ClipboardHostInstanceChanged".into()));
            }
            self.0.history.set_desktop_setting_at_epoch(key, &value, access.expected_epoch)?;
        }
        if self.instance().as_deref() != Ok(instance.as_str()) {
            return Err(AppError::Validation("ClipboardHostInstanceChanged".into()));
        }
        Ok(())
    }

    pub(crate) async fn save_privacy_text(&self, change: CaptureSettingParams) -> AppResult<()> {
        let result: OperationResult = self.call(Method::DesktopSettingsCaptureSet, change, "OperationResult")
            .await.map_err(AppError::Validation)?;
        confirm_setting(result, "SettingsWriteUnconfirmed")
    }

    pub(crate) async fn save_queue_preference(&self, key: &str, value: String) -> AppResult<()> {
        let access = self.settings_access().await?;
        self.save_queue_preference_owned(QueueSettingParams {
            service_instance_id: access.service_instance_id, expected_epoch: access.expected_epoch,
            key: key.into(), value,
        }).await
    }

    pub(crate) async fn save_queue_preference_owned(&self, change: QueueSettingParams) -> AppResult<()> {
        let result: OperationResult = self.call(Method::DesktopQueueConfigure, change, "OperationResult")
            .await.map_err(AppError::Validation)?;
        confirm_setting(result, "SettingsWriteUnconfirmed")
    }

    pub(crate) async fn reset_preferences(&self, access: LibraryStateParams) -> AppResult<()> {
        let result: OperationResult = self
            .blocking_call(Method::DesktopSettingsReset, access, "OperationResult")
            .await
            .map_err(AppError::Validation)?;
        confirm_setting(result, "SettingsResetUnconfirmed")
    }
}

fn confirm_setting(result: OperationResult, error: &str) -> AppResult<()> {
    if result.performed {
        Ok(())
    } else {
        Err(AppError::Validation(error.into()))
    }
}
