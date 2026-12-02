use super::{CoreError, CoreResult, HistoryQuery, HistoryService};
use crate::services::backup;
use std::io::{BufRead, BufReader, Read};
use std::path::Path;

pub use backup::{ExportEntry, ImportMode};

fn requires_passphrase(bytes: &[u8]) -> bool {
    bytes.len() >= backup::MIN_ENCRYPTED_BACKUP_LEN
        && !std::str::from_utf8(bytes).is_ok_and(|text| text.trim_start().starts_with('{'))
}

#[derive(Clone)]
pub struct BackupService {
    history: HistoryService,
}
impl BackupService {
    pub fn new(history: HistoryService) -> Self {
        Self { history }
    }
    pub fn export_bytes(&self, passphrase: Option<&str>) -> CoreResult<(Vec<u8>, usize)> {
        let ticket = self.history.privacy().capture_ticket(chrono::Utc::now().timestamp_millis())
            .map_err(|error| CoreError::from(error.to_string()))?;
        self.export_bytes_authorized(passphrase, &ticket)
    }

    fn export_bytes_authorized(&self, passphrase: Option<&str>, ticket: &super::CaptureTicket) -> CoreResult<(Vec<u8>, usize)> {
        self.check_ticket(ticket)?;
        if passphrase.is_some_and(|value| value.chars().count() < 12) {
            return Err(CoreError::validation(
                "export passphrase must contain at least 12 characters",
            ));
        }
        if passphrase.is_none() {
            let protected = self
                .history
                .repository
                .has_protected_records()
                .map_err(CoreError::from)?;
            if protected {
                return Err(CoreError::from(
                    "SensitiveBackupPassphraseRequired".to_owned(),
                ));
            }
        }
        let entries = self.history.query_for_export(&HistoryQuery {
            limit: i32::MAX,
            ..Default::default()
        })?;
        if passphrase.is_none()
            && entries.iter().any(|entry| {
                crate::database::has_sensitive_tag(&entry.tags)
                    || entry
                        .content
                        .starts_with(crate::infrastructure::protected_resources::FILES_PREFIX)
            })
        {
            return Err(CoreError::from(
                "SensitiveBackupPassphraseRequired".to_owned(),
            ));
        }
        let entries = entries
            .iter()
            .map(backup::prepare_export_entry)
            .collect::<Result<Vec<_>, _>>()
            .map_err(|error| CoreError::from(error.to_string()))?;
        let count = entries.len();
        let bytes = match passphrase {
            Some(passphrase) => backup::export_to_encrypted(entries, passphrase),
            None => backup::export_to_json(entries).map(String::into_bytes),
        }
        .map_err(|error| CoreError::from(error.to_string()))?;
        self.history
            .privacy()
            .check_capture(&ticket, chrono::Utc::now().timestamp_millis())
            .map_err(|error| CoreError::from(error.to_string()))?;
        Ok((bytes, count))
    }
    pub fn export_file(&self, destination: &Path, passphrase: Option<&str>) -> CoreResult<usize> {
        let ticket = self.history.privacy().capture_ticket(chrono::Utc::now().timestamp_millis())
            .map_err(|error| CoreError::from(error.to_string()))?;
        self.export_file_authorized(destination, passphrase, &ticket)
    }

    fn check_ticket(&self, ticket: &super::CaptureTicket) -> CoreResult<()> {
        self.history.privacy().check_capture(ticket, chrono::Utc::now().timestamp_millis())
            .map_err(|error| CoreError::from(error.to_string()))
    }

    pub fn preview_file(&self, path: &Path, ticket: &super::CaptureTicket) -> CoreResult<Vec<String>> {
        let (encrypted, rows) = self.inspect_file(path, ticket)?;
        if encrypted {
            return Err(CoreError::validation("expected a JSON backup"));
        }
        Ok(rows)
    }

    pub fn inspect_file(&self, path: &Path, ticket: &super::CaptureTicket) -> CoreResult<(bool, Vec<String>)> {
        let (encrypted, rows, _) = self.inspect_file_impl(path, ticket, false)?;
        Ok((encrypted, rows))
    }

    pub fn inspect_file_source(
        &self,
        path: &Path,
        ticket: &super::CaptureTicket,
    ) -> CoreResult<(bool, Vec<String>, Option<String>)> {
        self.inspect_file_impl(path, ticket, true)
    }

    fn inspect_file_impl(
        &self,
        path: &Path,
        ticket: &super::CaptureTicket,
        fingerprint: bool,
    ) -> CoreResult<(bool, Vec<String>, Option<String>)> {
        use sha2::{Digest, Sha256};

        self.check_ticket(ticket)?;
        let io_error = |error: std::io::Error| CoreError::from(error.to_string());
        let file = crate::filesystem::open_regular_nofollow(path).map_err(io_error)?;
        let size = file.metadata().map_err(io_error)?.len();
        let mut reader = BufReader::new(file);
        let first_content = reader.fill_buf().map_err(io_error)?.iter()
            .copied().find(|byte| !byte.is_ascii_whitespace());
        if size >= backup::MIN_ENCRYPTED_BACKUP_LEN as u64 && first_content.is_some_and(|byte| byte != b'{') {
            let source_sha256 = if fingerprint {
                let mut hash = Sha256::new();
                let mut buffer = [0; 32 * 1024];
                loop {
                    let count = reader.read(&mut buffer).map_err(io_error)?;
                    if count == 0 {
                        break;
                    }
                    hash.update(&buffer[..count]);
                }
                Some(format!("{:x}", hash.finalize()))
            } else {
                None
            };
            self.check_ticket(ticket)?;
            return Ok((true, Vec::new(), source_sha256));
        }
        let mut bytes = Vec::new();
        reader.read_to_end(&mut bytes).map_err(io_error)?;
        let source_sha256 = fingerprint.then(|| format!("{:x}", Sha256::digest(&bytes)));
        let encrypted = requires_passphrase(&bytes);
        let rows = if encrypted {
            Vec::new()
        } else {
            let data = std::str::from_utf8(&bytes).map_err(|_| CoreError::validation("expected a JSON backup"))?;
            let entries = backup::entries_from_json(data).map_err(|error| CoreError::validation(error.to_string()))?;
            entries.into_iter().filter(|entry| !crate::database::has_sensitive_tag(&entry.tags))
                .take(10).map(|entry| entry.content.chars().take(500).collect()).collect()
        };
        self.check_ticket(ticket)?;
        Ok((encrypted, rows, source_sha256))
    }

    pub fn import_file_authorized(&self, path: &Path, passphrase: Option<&str>, mode: ImportMode, ticket: &super::CaptureTicket) -> CoreResult<usize> {
        self.import_file_summary_authorized(path, passphrase, mode, ticket)
            .map(|summary| summary.imported)
    }

    pub fn import_file_summary_authorized(
        &self,
        path: &Path,
        passphrase: Option<&str>,
        mode: ImportMode,
        ticket: &super::CaptureTicket,
    ) -> CoreResult<backup::ImportSummary> {
        self.import_file_summary_matching_source(path, passphrase, mode, ticket, None)
    }

    pub fn import_file_summary_matching_source(
        &self,
        path: &Path,
        passphrase: Option<&str>,
        mode: ImportMode,
        ticket: &super::CaptureTicket,
        expected_source_sha256: Option<&str>,
    ) -> CoreResult<backup::ImportSummary> {
        use sha2::{Digest, Sha256};

        self.check_ticket(ticket)?;
        let bytes = crate::filesystem::read_regular_nofollow(path).map_err(|error| CoreError::from(error.to_string()))?;
        if let Some(expected) = expected_source_sha256 {
            if format!("{:x}", Sha256::digest(&bytes)) != expected {
                return Err(CoreError::validation("BackupSourceChanged"));
            }
        }
        let password = if requires_passphrase(&bytes) {
            Some(passphrase.filter(|value| !value.is_empty()).ok_or_else(|| CoreError::validation("encrypted import requires a passphrase"))?)
        } else {
            None
        };
        self.import_bytes_summary_authorized(&bytes, password, mode, ticket)
    }

    pub fn export_file_authorized(&self, destination: &Path, passphrase: Option<&str>, ticket: &super::CaptureTicket) -> CoreResult<usize> {
        self.history.ensure_export_destination(destination)?;
        let (bytes, count) = self.export_bytes_authorized(passphrase, ticket)?;
        crate::infrastructure::attachments::write_backup_checked(destination, &bytes, || self.check_ticket(ticket).map_err(String::from))
            .map_err(|error| CoreError::from(error.to_string()))?;
        Ok(count)
    }
    pub fn import_bytes(
        &self,
        bytes: &[u8],
        passphrase: Option<&str>,
        mode: ImportMode,
    ) -> CoreResult<usize> {
        let ticket = self
            .history
            .privacy()
            .capture_ticket(chrono::Utc::now().timestamp_millis())
            .map_err(|error| CoreError::from(error.to_string()))?;
        self.import_bytes_authorized(bytes, passphrase, mode, &ticket)
    }
    pub fn import_bytes_authorized(
        &self,
        bytes: &[u8],
        passphrase: Option<&str>,
        mode: ImportMode,
        ticket: &super::CaptureTicket,
    ) -> CoreResult<usize> {
        self.import_bytes_summary_authorized(bytes, passphrase, mode, ticket)
            .map(|summary| summary.imported)
    }

    fn import_bytes_summary_authorized(
        &self,
        bytes: &[u8],
        passphrase: Option<&str>,
        mode: ImportMode,
        ticket: &super::CaptureTicket,
    ) -> CoreResult<backup::ImportSummary> {
        self.history
            .privacy()
            .check_capture(ticket, chrono::Utc::now().timestamp_millis())
            .map_err(|error| CoreError::from(error.to_string()))?;
        let json = match passphrase {
            Some(passphrase) => backup::decrypt_to_json(bytes, passphrase)
                .map_err(|error| CoreError::from(error.to_string()))?,
            None => String::from_utf8(bytes.to_vec())
                .map_err(|_| CoreError::validation("backup is not valid UTF-8"))?,
        };
        let entries =
            backup::entries_from_json(&json).map_err(|error| CoreError::from(error.to_string()))?;
        let imported = backup::apply_entries_authorized(&self.history.repository, &entries, mode, ticket)
            .map_err(CoreError::from)?;
        Ok(backup::ImportSummary {
            imported,
            skipped: entries.len() - imported,
            mode: mode.as_str().to_string(),
        })
    }
    pub fn apply_authorized(
        &self,
        entries: &[ExportEntry],
        mode: ImportMode,
        ticket: &super::CaptureTicket,
    ) -> CoreResult<()> {
        backup::apply_entries_authorized(&self.history.repository, entries, mode, ticket)
            .map(|_| ())
            .map_err(CoreError::from)
    }
    pub fn apply(&self, entries: &[ExportEntry], mode: ImportMode) -> CoreResult<()> {
        backup::apply_entries(&self.history.repository, entries, mode).map_err(CoreError::from)
    }
}
