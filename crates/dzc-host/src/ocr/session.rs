//! macOS OCR for RAM history. Only the current session can address negative
//! IDs. Recognition runs without the session lock. Its result must still match
//! both the original capture ticket and the exact source when it completes.
use super::*;
use dzc_core::api::{CaptureStore, ClipboardEntry};

impl Host {
    fn session_image(&self, id: i64) -> Result<ClipboardEntry, WireErrorCode> {
        self.session
            .lock()
            .map_err(|_| WireErrorCode::Unavailable)?
            .iter()
            .find(|entry| entry.id == id && entry.id < 0 && entry.content_type == "image")
            .cloned()
            .ok_or(WireErrorCode::NotFound)
    }

    fn commit_session_ocr(
        &self,
        source: &ClipboardEntry,
        ticket: &CaptureTicket,
        status: &str,
        text: Option<String>,
    ) -> Result<(), WireErrorCode> {
        if self.is_stopping() {
            return Err(WireErrorCode::Busy);
        }
        let mut session = self
            .session
            .lock()
            .map_err(|_| WireErrorCode::Unavailable)?;
        let row = session
            .iter_mut()
            .find(|entry| entry.id == source.id)
            .ok_or(WireErrorCode::NotFound)?;
        if row.id >= 0
            || row.content_type != "image"
            || row.timestamp != source.timestamp
            || row.content != source.content
            || row.tags != source.tags
            || row.ocr_status != source.ocr_status
            || row.ocr_text != source.ocr_text
        {
            return Err(WireErrorCode::HistoryRevisionChanged);
        }
        let store = self.history.capture_store(&self.directory);
        let mut next_status = Some(status.to_owned());
        let mut next_text = text;
        // Swap back on failure, including a failed transaction commit. No
        // session body or recognition text is written to the database.
        let mut swap = || {
            std::mem::swap(&mut row.ocr_text, &mut next_text);
            std::mem::swap(&mut row.ocr_status, &mut next_status);
        };
        let mut applied = false;
        if let Err(error) = store.with_capture_guard(Some(ticket), now_ms()?, &mut || {
            swap();
            applied = true;
        }) {
            if applied {
                swap();
            }
            return Err(privacy_error(error.code));
        }
        drop(session);
        self.publish(
            EventKind::EntryUpdated,
            EventData {
                entry_id: Some(source.id),
                status: Some(status.into()),
            },
        )
    }

    pub(super) fn session_ocr(
        &self,
        method: Method,
        p: ManualOcrParams,
    ) -> Result<(PrivacyReadPermit, ManualOcrText), WireErrorCode> {
        let privacy = self.history.privacy();
        let recognize = method == Method::DesktopOcrRecognize;
        let _operation = if recognize {
            Some(
                self.manual_ocr_operation
                    .try_lock()
                    .map_err(|_| WireErrorCode::Busy)?,
            )
        } else if method == Method::DesktopOcrStatus {
            None
        } else {
            return Err(WireErrorCode::InvalidRequest);
        };
        let now = now_ms()?;
        let permit = if p.reveal && (recognize || p.max_text_bytes.is_some()) {
            privacy.authorize_selected_copy(
                p.id,
                Some(self.instance_id()),
                SensitiveAccess::ExplicitUserAction,
                Some(p.expected_epoch),
                now,
            )
        } else {
            privacy.authorize_read(
                PrivacyAccessIntent::AutomationRead,
                SensitiveAccess::Denied,
                Some(p.expected_epoch),
                now,
            )
        }
        .map_err(privacy_error)?;
        let image = self.session_image(p.id)?;
        let (status, text) = if recognize {
            if self.is_stopping() {
                return Err(WireErrorCode::Busy);
            }
            let ticket = privacy.capture_ticket(now_ms()?).map_err(privacy_error)?;
            if ticket.epoch() != p.expected_epoch {
                return Err(WireErrorCode::PrivacyEpochChanged);
            }
            let bytes = self
                .history
                .session_image_bytes_authorized(&image, self.instance_id(), &permit, now_ms()?)
                .map_err(privacy_error)?;
            let text = dzc_platform::ocr::OcrService::new()
                .map_err(|_| WireErrorCode::UnsupportedCapability)?
                .recognize(&bytes)
                .map_err(|_| WireErrorCode::Unavailable)?;
            drop(bytes);
            privacy
                .check_read(&permit, now_ms()?)
                .map_err(privacy_error)?;
            self.commit_session_ocr(&image, &ticket, "done", Some(text.clone()))?;
            ("done".into(), Some(text))
        } else {
            let row = self
                .history
                .authorize_session_entry_for_host(&image, self.instance_id(), &permit, now_ms()?)
                .map_err(privacy_error)?;
            (
                row.ocr_status.unwrap_or_else(|| "pending".into()),
                row.ocr_text,
            )
        };
        privacy
            .check_read(&permit, now_ms()?)
            .map_err(privacy_error)?;
        Ok((
            permit,
            ManualOcrText {
                status,
                text: ocr_text_projection(text, p.max_text_bytes),
            },
        ))
    }

    pub(crate) fn recognize_session_capture(
        &self,
        id: i64,
        timestamp: i64,
        ticket: CaptureTicket,
    ) -> Result<(), WireErrorCode> {
        if self.is_stopping() {
            return Err(WireErrorCode::Busy);
        }
        let privacy = self.history.privacy();
        privacy
            .check_capture(&ticket, now_ms()?)
            .map_err(privacy_error)?;
        // Never infer an explicit reveal from an automatic background job.
        let permit = privacy
            .authorize_read(
                PrivacyAccessIntent::AutomationRead,
                SensitiveAccess::Denied,
                Some(ticket.epoch()),
                now_ms()?,
            )
            .map_err(privacy_error)?;
        let row = self.session_image(id)?;
        if row.timestamp != timestamp || row.ocr_status.is_some() {
            return Ok(());
        }
        let bytes = self
            .history
            .session_image_bytes_authorized(&row, self.instance_id(), &permit, now_ms()?)
            .map_err(privacy_error)?;
        let result =
            dzc_platform::ocr::OcrService::new().and_then(|service| service.recognize(&bytes));
        drop(bytes);
        let (status, text) = match result {
            Ok(text) => ("done", Some(text)),
            Err(
                dzc_platform::ocr::OcrError::NoOcrEngine | dzc_platform::ocr::OcrError::NoLanguages,
            ) => ("unsupported", None),
            Err(_) => ("failed", None),
        };
        privacy
            .check_read(&permit, now_ms()?)
            .map_err(privacy_error)?;
        self.commit_session_ocr(&row, &ticket, status, text)
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use dzc_core::api::PrivacySessionCommand;

    fn fixture() -> (Arc<Host>, ClipboardEntry, CaptureTicket) {
        let host = crate::fixtures::synthetic_host();
        let row: ClipboardEntry = serde_json::from_value(serde_json::json!({
            "id":-7, "timestamp":123, "content_type":"image", "content":"data:image/png;base64,iVBORw0KGgo=",
            "source_app":"sample", "is_pinned":false, "preview":"image"
        })).unwrap();
        host.session.lock().unwrap().push_back(row.clone());
        let ticket = host
            .history
            .privacy()
            .capture_ticket(now_ms().unwrap())
            .unwrap();
        (host, row, ticket)
    }

    #[test]
    fn session_ocr_is_bounded_and_cannot_replace_a_newer_result_or_write_a_database_row() {
        let (host, row, ticket) = fixture();
        host.commit_session_ocr(&row, &ticket, "done", Some("Hello world".into()))
            .unwrap();
        assert_eq!(
            host.commit_session_ocr(&row, &ticket, "failed", None),
            Err(WireErrorCode::HistoryRevisionChanged)
        );
        let params = ManualOcrParams {
            service_instance_id: host.instance_id().into(),
            expected_epoch: ticket.epoch(),
            id: row.id,
            reveal: false,
            max_text_bytes: Some(8),
        };
        let (_, result) = host.session_ocr(Method::DesktopOcrStatus, params).unwrap();
        assert_eq!(result.status, "done");
        assert_eq!(result.text.as_deref(), Some("Hello…"));
        assert!(host.history.get_history(10, 0, None).unwrap().is_empty());
    }

    #[test]
    fn protected_replaced_and_revoked_session_images_reject_late_recognition() {
        let (host, row, ticket) = fixture();
        host.session
            .lock()
            .unwrap()
            .front_mut()
            .unwrap()
            .tags
            .push("sensitive".into());
        assert_eq!(
            host.recognize_session_capture(row.id, row.timestamp, ticket),
            Err(WireErrorCode::SensitiveAccessDenied)
        );
        assert_eq!(
            host.commit_session_ocr(&row, &ticket, "done", Some("old".into())),
            Err(WireErrorCode::HistoryRevisionChanged)
        );
        *host.session.lock().unwrap().front_mut().unwrap() = row.clone();
        host.history
            .privacy()
            .set_session(
                PrivacySessionCommand::On { duration_ms: None },
                now_ms().unwrap(),
            )
            .unwrap();
        assert!(
            host.commit_session_ocr(&row, &ticket, "done", Some("old".into()))
                .is_err()
        );
        assert!(host.session_image(row.id).unwrap().ocr_text.is_none());
        host.session.lock().unwrap().clear();
        assert_eq!(
            host.commit_session_ocr(&row, &ticket, "done", None),
            Err(WireErrorCode::NotFound)
        );
    }
}
