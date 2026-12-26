use crate::{Host, Session};
use dzc_core::api::{CoreError, CoreErrorCode, HistoryService};
use dzc_protocol::wire::*;
use serde_json::{json, Value};
use std::path::Path;

/// Offline preview compiler. Parse bytes supplied by the authoring process
/// without opening any profile, clipboard, session or user-selected path.
pub fn read_preview_theme(source: impl std::io::Read) -> Result<Value, String> {
    use dzc_core::domain::theme::{archive::MAX_ARCHIVE, ThemePackage};
    use std::io::Read;
    let mut bytes = Vec::new();
    source
        .take(MAX_ARCHIVE as u64 + 1)
        .read_to_end(&mut bytes)
        .map_err(|e| e.to_string())?;
    if bytes.len() > MAX_ARCHIVE {
        return Err("theme source exceeds 8 MiB".into());
    }
    serde_json::to_value(ThemePackage::parse(&bytes)?).map_err(|e| e.to_string())
}

fn theme_error(error: CoreError) -> WireErrorCode {
    match error.to_string().as_str() {
        _ if error.code == CoreErrorCode::PrivacyEpochChanged => WireErrorCode::PrivacyEpochChanged,
        "custom theme not found" => WireErrorCode::NotFound,
        _ if error.code == CoreErrorCode::Validation => WireErrorCode::InvalidRequest,
        _ => WireErrorCode::Unavailable,
    }
}

impl Host {
    pub(crate) fn theme_request(
        &self,
        session: &Session,
        method: Method,
        params: Value,
    ) -> Result<Value, WireErrorCode> {
        let string = |key: &str| params[key].as_str().ok_or(WireErrorCode::InvalidRequest);
        let instance = string("service_instance_id")?;
        let epoch = params["expected_epoch"]
            .as_u64()
            .ok_or(WireErrorCode::InvalidRequest)?;
        let check = || {
            if !self.grants.still_valid(session) {
                return Err(WireErrorCode::PermissionDenied);
            }
            if session.theme_control()
                && matches!(
                    method,
                    Method::DesktopThemesList
                        | Method::DesktopThemesResetLayout
                        | Method::DesktopThemesGet
                        | Method::DesktopThemesInspect
                        | Method::DesktopThemesImport
                        | Method::DesktopThemesExport
                )
            {
                let state = self.snapshot()?;
                if instance != state.service_instance_id {
                    return Err(WireErrorCode::PrivacyBlocked);
                }
                if epoch != state.privacy_epoch {
                    return Err(WireErrorCode::PrivacyEpochChanged);
                }
                Ok(())
            } else {
                self.check_library_state(session, instance, epoch)
            }
        };
        check()?;
        let path = || {
            let path = Path::new(string("path")?);
            path.is_absolute()
                .then_some(path)
                .ok_or(WireErrorCode::InvalidRequest)
        };
        let value = match method {
            Method::DesktopThemesResetLayout => {
                self.history
                    .update_view_setting("app.theme_layout", "standard", epoch)
                    .map_err(theme_error)?;
                json!(OperationResult { performed: true })
            }
            Method::DesktopThemesList => json!(ThemeIndex {
                ids: self.history.custom_theme_ids().map_err(theme_error)?
            }),
            Method::DesktopThemesGet => {
                let (theme, sha) = self
                    .history
                    .theme_metadata(string("id")?)
                    .map_err(theme_error)?;
                let mut value = json!(theme);
                if let Some(sha) = sha {
                    value["original_sha256"] = json!(sha);
                }
                check()?;
                value
            }
            Method::DesktopThemesChunk => {
                use base64::Engine;
                let offset = params["offset"]
                    .as_u64()
                    .and_then(|v| u32::try_from(v).ok())
                    .ok_or(WireErrorCode::InvalidRequest)?;
                let bytes = self
                    .history
                    .theme_chunk(string("id")?, string("sha256")?, offset as usize)
                    .map_err(theme_error)?;
                check()?;
                json!(ThemeChunk {
                    offset,
                    data: base64::engine::general_purpose::STANDARD.encode(bytes)
                })
            }
            Method::DesktopThemesInspect | Method::DesktopThemesImport => {
                let inspection =
                    HistoryService::inspect_theme_file(path()?).map_err(theme_error)?;
                check()?;
                if method == Method::DesktopThemesInspect {
                    json!(inspection)
                } else {
                    json!(
                        self.history
                            .import_theme_at_epoch(
                                inspection,
                                params["expected_sha256"].as_str(),
                                Some(epoch)
                            )
                            .map_err(theme_error)?
                            .theme
                    )
                }
            }
            Method::DesktopThemesRemove => json!(ThemeRemoved {
                active_reset: self
                    .history
                    .remove_theme_at_epoch(string("id")?, Some(epoch))
                    .map_err(theme_error)?
                    .active_reset,
            }),
            Method::DesktopThemesExport => {
                self.history
                    .export_theme_checked(string("id")?, path()?, || {
                        check().map_err(|_| CoreError::from("PrivacyEpochChanged".to_owned()))
                    })
                    .map_err(theme_error)?;
                json!(OperationResult { performed: true })
            }
            _ => return Err(WireErrorCode::InvalidRequest),
        };
        if matches!(
            method,
            Method::DesktopThemesImport
                | Method::DesktopThemesRemove
                | Method::DesktopThemesResetLayout
        ) {
            self.publish(
                EventKind::ServiceStateChanged,
                EventData {
                    entry_id: None,
                    status: Some("custom_themes_changed".into()),
                },
            )?;
        }
        Ok(value)
    }
}
