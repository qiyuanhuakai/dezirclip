use crate::{router::{now_ms, privacy_error}, Host, Session};
use dzc_core::api::{BackupService, CaptureTicket, CoreError, CoreErrorCode, ImportMode};
use dzc_protocol::wire::*;
use serde_json::Value;
use std::path::Path;

fn failure(error: CoreError) -> WireErrorCode {
    match error.code {
        CoreErrorCode::PrivacyEpochChanged | CoreErrorCode::PrivacySessionActive |
        CoreErrorCode::PrivacyStateUnavailable => privacy_error(error),
        CoreErrorCode::Validation if error.to_string() == "BackupSourceChanged" => WireErrorCode::BackupSourceChanged,
        CoreErrorCode::Validation => WireErrorCode::InvalidRequest,
        _ if error.to_string() == "SensitiveBackupPassphraseRequired" => WireErrorCode::SensitiveAccessDenied,
        _ => WireErrorCode::Unavailable,
    }
}

impl Host {
    fn backup_ticket(&self, session: &Session, instance: &str, epoch: u64, path: &str) -> Result<CaptureTicket, WireErrorCode> {
        self.desktop_permission(session, instance)?;
        if !Path::new(path).is_absolute() { return Err(WireErrorCode::InvalidRequest); }
        let ticket = self.history.privacy().capture_ticket(now_ms()?).map_err(privacy_error)?;
        if ticket.epoch() != epoch { return Err(WireErrorCode::PrivacyEpochChanged); }
        Ok(ticket)
    }

    pub(crate) fn backup(&self, session: &Session, method: Method, params: Value) -> Result<Value, WireErrorCode> {
        let _operation = self.backup_operation.try_lock().map_err(|_| WireErrorCode::Busy)?;
        if self.is_stopping() { return Err(WireErrorCode::Busy); }
        let service = BackupService::new(self.history.clone());
        let invalid = |_| WireErrorCode::InvalidRequest;
        match method {
            Method::DesktopBackupPreview | Method::DesktopBackupInspect | Method::DesktopBackupInspectSource => {
                let p: BackupPreviewParams = serde_json::from_value(params).map_err(invalid)?;
                let ticket = self.backup_ticket(session, &p.service_instance_id, p.expected_epoch, &p.path)?;
                #[cfg(test)]
                if let Some((reached, resume)) = self.after_backup_ticket.lock().unwrap().take() {
                    let _ = reached.send(());
                    resume.recv_timeout(std::time::Duration::from_secs(5)).map_err(|_| WireErrorCode::Busy)?;
                }
                let path = Path::new(&p.path);
                let (encrypted, rows, source_sha256) = match method {
                    Method::DesktopBackupInspectSource => service.inspect_file_source(path, &ticket).map_err(failure)?,
                    Method::DesktopBackupInspect => {
                        let (encrypted, rows) = service.inspect_file(path, &ticket).map_err(failure)?;
                        (encrypted, rows, None)
                    }
                    _ => (false, service.preview_file(path, &ticket).map_err(failure)?, None),
                };
                let entries = rows.into_iter().map(|content| BackupPreviewRow { content }).collect();
                if method == Method::DesktopBackupPreview {
                    serde_json::to_value(BackupPreview { entries })
                } else {
                    serde_json::to_value(BackupInspection { encrypted, entries, source_sha256 })
                }
            }
            Method::DesktopBackupImport => {
                let p: BackupImportParams = serde_json::from_value(params).map_err(invalid)?;
                let mode = match p.mode.as_str() {
                    "merge" => ImportMode::Merge,
                    "replace" => ImportMode::Replace,
                    _ => return Err(WireErrorCode::InvalidRequest),
                };
                let ticket = self.backup_ticket(session, &p.service_instance_id, p.expected_epoch, &p.path)?;
                let summary = service.import_file_summary_matching_source(Path::new(&p.path), p.passphrase.as_deref(), mode,
                    &ticket, p.expected_source_sha256.as_deref()).map_err(failure)?;
                if mode == ImportMode::Replace || summary.imported != 0 {
                    self.publish(EventKind::HistoryReset, EventData { entry_id: None, status: None })?;
                }
                serde_json::to_value(BackupImportResult {
                    imported: summary.imported as u64, skipped: summary.skipped as u64, mode: summary.mode,
                })
            }
            Method::DesktopBackupExport => {
                let p: BackupExportParams = serde_json::from_value(params).map_err(invalid)?;
                let password = match p.format.as_str() {
                    "json" => None,
                    "encrypted" => Some(p.passphrase.as_deref().ok_or(WireErrorCode::InvalidRequest)?),
                    _ => return Err(WireErrorCode::InvalidRequest),
                };
                let ticket = self.backup_ticket(session, &p.service_instance_id, p.expected_epoch, &p.path)?;
                let count = service.export_file_authorized(Path::new(&p.path), password, &ticket).map_err(failure)?;
                serde_json::to_value(BackupExportResult { count: count as u64, encrypted: password.is_some(), format: p.format, path: p.path })
            }
            _ => return Err(WireErrorCode::InvalidRequest),
        }.map_err(|_| WireErrorCode::Internal)
    }
}
