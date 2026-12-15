//! Sample only changed pasteboard selections and commit through Core's capture policy.
use crate::{darwin_clipboard::DarwinClipboardPump, router::now_ms, wire::*, Host, HostLifecycle};
use dzc_core::capture::{
    CaptureContext, CaptureEngine, CaptureEvent, CaptureFrame, CaptureOutcome, CaptureSkip,
    CaptureSource, EventSink,
};
use dzc_platform::ipc::CaptureLease;
use std::sync::{
    atomic::{AtomicBool, Ordering},
    Arc, Mutex,
};
use tokio::task::JoinHandle;

struct CaptureOwner {
    host: std::sync::Weak<Host>,
    active: AtomicBool,
    lease: Mutex<Option<Arc<CaptureLease>>>,
    work: Arc<crate::work::WorkTracker>,
}

impl CaptureOwner {
    fn follow_up(
        &self,
        host: &Host,
        capture: &dzc_core::capture::StoredCapture,
        ocr_enabled: bool,
    ) {
        host.play_feedback(dzc_platform::sound::Cue::Copy);
        if let Some(ticket) = &capture.privacy_ticket {
            match host.queue.capture(&host.history, capture.entry.id, ticket) {
                Ok(true) => {
                    let _ = host.queue_changed();
                }
                Err(WireErrorCode::Busy) => {
                    let _ = host.publish(
                        EventKind::ServiceStateChanged,
                        EventData {
                            entry_id: None,
                            status: Some("PasteQueueFull".into()),
                        },
                    );
                }
                _ => {}
            }
        }
        if !capture.persistent && ocr_enabled && capture.entry.content_type == "image" {
            let (Some(ticket), Ok(work)) = (capture.privacy_ticket, self.begin_work()) else {
                return;
            };
            let observer = self.host.clone();
            let id = capture.entry.id;
            let timestamp = capture.entry.timestamp;
            // Queue only an identity. Re-read under the original ticket once a
            // worker is ready, so removed images are never retained by jobs.
            tokio::task::spawn_blocking(move || {
                let _work = work;
                if let Some(host) = observer.upgrade() {
                    let _ = host.recognize_session_capture(id, timestamp, ticket);
                }
            });
            return;
        }
        if capture.ocr_target.is_none() || capture.privacy_ticket.is_none() {
            return;
        }
        let observer = self.host.clone();
        let changed = Arc::new(move |id: i64, status: &'static str| {
            if let Some(host) = observer.upgrade() {
                let _ = host.publish(
                    EventKind::EntryUpdated,
                    EventData {
                        entry_id: Some(id),
                        status: Some(status.into()),
                    },
                );
            }
        });
        if !self.begin_work().is_ok_and(|work| {
            crate::schedule_capture_ocr(host.history.clone(), capture, work, changed).is_ok()
        }) {
            let _ = host.publish(
                EventKind::ServiceStateChanged,
                EventData {
                    entry_id: None,
                    status: Some("CaptureFollowUpUnavailable".into()),
                },
            );
        }
    }
}

impl HostLifecycle for CaptureOwner {
    fn begin_work(&self) -> Result<crate::CaptureWork, WireErrorCode> {
        self.work
            .begin(self.capture_lease().ok_or(WireErrorCode::Busy)?, ())
    }

    fn capture_active(&self) -> bool {
        self.active.load(Ordering::Acquire)
    }

    fn capture_lease(&self) -> Option<Arc<CaptureLease>> {
        self.lease
            .lock()
            .ok()?
            .clone()
            .filter(|_| self.capture_active())
    }

    fn capture_generated(
        &self,
        frame: CaptureFrame,
        source: CaptureSource,
        timestamp: i64,
    ) -> Result<bool, WireErrorCode> {
        // The caller holds the Host request guard. This selection originated
        // inside the app, with an explicit source and its original privacy ticket.
        let host = self.host.upgrade().ok_or(WireErrorCode::Unavailable)?;
        let _lease = self.capture_lease().ok_or(WireErrorCode::Busy)?;
        let settings = host
            .history
            .capture_settings_snapshot()
            .map_err(|_| WireErrorCode::Unavailable)?;
        let context = CaptureContext {
            source,
            timestamp,
            sequential_echo: if settings.sequential_mode {
                host.queue.echo()
            } else {
                None
            },
            settings,
            session: &host.session,
            paused: false,
        };
        let store = host.history.capture_store(&host.directory);
        match CaptureEngine::capture_frame(&context, frame, &store, &mut DarwinEvents(&host)) {
            CaptureOutcome::Stored(stored) => {
                self.follow_up(&host, &stored, context.settings.ocr_enabled);
                Ok(true)
            }
            CaptureOutcome::Skipped(CaptureSkip::PrivacyEpochChanged)
            | CaptureOutcome::Rejected(_) => Err(WireErrorCode::PrivacyBlocked),
            CaptureOutcome::Skipped(_) => Ok(false),
            CaptureOutcome::Failed(_) => Err(WireErrorCode::Unavailable),
        }
    }

    fn stop_capture(&self) -> Result<(), WireErrorCode> {
        self.active.store(false, Ordering::Release);
        self.work.drain(std::time::Duration::from_secs(3))
    }

    fn release_ownership(&self) -> Result<(), WireErrorCode> {
        self.lease
            .lock()
            .map_err(|_| WireErrorCode::Unavailable)?
            .take();
        Ok(())
    }
}

pub struct DarwinCapture {
    owner: Arc<CaptureOwner>,
    epoch: u64,
    selection: isize,
    retry_empty: bool,
    pending: Option<JoinHandle<()>>,
}

// Legacy menu rules and the manual exclusion list both require a known
// writer. A missing rules snapshot must never grant capture permission.
fn source_rules_allow_capture(host: &Host) -> bool {
    use dzc_core::api::PrivacyRuleKind;
    host.history.privacy_policy().rules().is_ok_and(|rules| {
        rules
            .iter()
            .all(|rule| rule.kind == PrivacyRuleKind::ExactException)
    })
}

impl DarwinCapture {
    pub fn start(host: &Arc<Host>, clipboard: &DarwinClipboardPump) -> Result<Self, WireErrorCode> {
        let epoch = host.snapshot()?.privacy_epoch;
        let lease = CaptureLease::acquire().map_err(|_| WireErrorCode::Busy)?;
        let owner = Arc::new(CaptureOwner {
            host: Arc::downgrade(host),
            active: AtomicBool::new(true),
            lease: Mutex::new(Some(lease)),
            work: Arc::default(),
        });
        host.attach_lifecycle(owner.clone())?;
        host.capture_owner.store(true, Ordering::Release);
        clipboard.observe_privacy_epoch(epoch);
        Ok(Self {
            owner,
            epoch,
            selection: clipboard.native_clipboard().change_count(),
            retry_empty: false,
            pending: None,
        })
    }

    pub(crate) fn sample(&mut self, host: &Arc<Host>, pump: &DarwinClipboardPump) {
        if !self.owner.capture_active() {
            return;
        }
        let Some((epoch, baseline)) = pump.capture_boundary() else {
            return;
        };
        let clipboard = pump.native_clipboard();
        let selection = clipboard.change_count();
        if !self.selection_is_ready(selection, epoch, baseline, pump.owns_selection(selection)) {
            return;
        }
        // A copy request may hold this guard while it awaits the main thread.
        // Retry the still-current selection on a later tick in that case.
        let Ok(authorization) = host.requests.try_lock() else {
            return;
        };
        let retrying = self.retry_empty && self.selection == selection;
        self.selection = selection;
        self.retry_empty = false;

        let Ok(timestamp) = now_ms() else { return };
        let Ok(state) = host.history.runtime_snapshot(timestamp) else {
            return;
        };
        if state.privacy_epoch != epoch {
            pump.observe_privacy_epoch(state.privacy_epoch);
            // The reply's pasteboard boundary, not this earlier sample,
            // determines which selection belongs to the new epoch.
            return;
        }
        if state.session.active {
            return;
        }
        let Ok(settings) = host.history.capture_settings_snapshot() else {
            return;
        };
        // The general pasteboard provides no verified source application.
        // An exclusion cannot be safely evaluated against a foreground guess.
        if !settings.excluded_source_apps.is_empty() || !source_rules_allow_capture(host) {
            return;
        }
        // The active application is a possible paste destination, not proof of
        // who wrote NSPasteboard. Keep both privacy checks and history unlabelled.
        let source = CaptureSource::default();
        let context = CaptureContext {
            source: source.clone(),
            timestamp,
            sequential_echo: if settings.sequential_mode {
                host.queue.echo()
            } else {
                None
            },
            settings,
            session: &host.session,
            paused: false,
        };
        let store = host.history.capture_store(&host.directory);
        let mut frame = match CaptureEngine::read_authorized(
            &context,
            &mut clipboard.capture_reader(selection),
            &store,
            &mut DarwinEvents(host),
        ) {
            Ok(frame) => frame,
            // A writer may claim the pasteboard before publishing its data.
            // Re-check this empty selection once on the next sampling tick,
            // starting again with the full privacy and ownership checks.
            Err(CaptureOutcome::Skipped(CaptureSkip::Empty)) if !retrying => {
                self.retry_empty = true;
                return;
            }
            Err(_) => return,
        };
        if frame
            .metadata
            .privacy_ticket
            .is_none_or(|ticket| ticket.epoch() != epoch)
        {
            return;
        }
        let Some(lease) = self.owner.lease.lock().ok().and_then(|lease| lease.clone()) else {
            return;
        };
        drop(authorization);
        let host = host.clone();
        let owner = self.owner.clone();
        self.pending = Some(tokio::task::spawn_blocking(move || {
            let _lease = lease;
            if dzc_platform::darwin_clipboard::normalize_image(&mut frame.data).is_err() {
                return;
            }
            let Ok(_authorization) = host.requests.lock() else {
                return;
            };
            let Ok(settings) = host.history.capture_settings_snapshot() else {
                return;
            };
            if !owner.capture_active()
                || !settings.excluded_source_apps.is_empty()
                || !source_rules_allow_capture(&host)
            {
                return;
            }
            let context = CaptureContext {
                source,
                timestamp,
                sequential_echo: if settings.sequential_mode {
                    host.queue.echo()
                } else {
                    None
                },
                settings,
                session: &host.session,
                paused: false,
            };
            let store = host.history.capture_store(&host.directory);
            if let CaptureOutcome::Stored(stored) =
                CaptureEngine::capture_frame(&context, frame, &store, &mut DarwinEvents(&host))
            {
                owner.follow_up(&host, &stored, context.settings.ocr_enabled);
            }
        }));
    }

    fn selection_is_ready(
        &mut self,
        selection: isize,
        epoch: u64,
        baseline: Option<isize>,
        owned: bool,
    ) -> bool {
        if self.epoch != epoch {
            self.epoch = epoch;
            self.retry_empty = false;
            // A selection present when privacy changed is never eligible.
            // Without a confirmed count, skip this first sample as before.
            self.selection = baseline.unwrap_or(selection);
        }
        if owned {
            self.selection = selection;
            self.retry_empty = false;
            return false;
        }
        // Leave changed selections pending until the current write is complete.
        // The next tick reads the actual pasteboard again before authorizing it.
        (self.selection != selection || self.retry_empty)
            && self.pending.as_ref().is_none_or(JoinHandle::is_finished)
    }

    pub(crate) async fn finish(&mut self) -> std::io::Result<()> {
        let _ = self.owner.stop_capture();
        if let Some(worker) = self.pending.take() {
            worker.await.map_err(std::io::Error::other)?;
        }
        self.owner
            .release_ownership()
            .map_err(crate::darwin_desktop::wire_error)
    }
}

struct DarwinEvents<'a>(&'a Host);
impl EventSink for DarwinEvents<'_> {
    fn emit(&mut self, event: CaptureEvent) {
        let (kind, id, status) = match event {
            CaptureEvent::Stored { id, .. } => (EventKind::EntryAdded, Some(id), None),
            CaptureEvent::Removed { id } => (EventKind::EntryDeleted, Some(id), None),
            CaptureEvent::Failed(_) | CaptureEvent::Rejected(_) => (
                EventKind::ServiceStateChanged,
                None,
                Some("CaptureRejected".into()),
            ),
            _ => return,
        };
        let _ = self.0.publish(
            kind,
            EventData {
                entry_id: id,
                status,
            },
        );
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[tokio::test]
    async fn changed_selection_remains_pending_until_previous_write_finishes() {
        let (complete, writing) = tokio::sync::oneshot::channel();
        let mut capture = DarwinCapture {
            owner: Arc::new(CaptureOwner {
                host: std::sync::Weak::new(),
                active: AtomicBool::new(true),
                lease: Mutex::new(None),
                work: Arc::default(),
            }),
            epoch: 4,
            selection: 10,
            retry_empty: false,
            pending: Some(tokio::spawn(async move {
                writing.await.unwrap();
            })),
        };

        assert!(!capture.selection_is_ready(11, 4, None, false));
        assert!(!capture.selection_is_ready(12, 4, None, false));
        assert_eq!(capture.selection, 10);
        complete.send(()).unwrap();
        capture.pending.as_mut().unwrap().await.unwrap();
        assert!(capture.selection_is_ready(12, 4, None, false));

        assert!(!capture.selection_is_ready(13, 4, None, true));
        assert!(!capture.selection_is_ready(13, 4, None, false));
        capture.retry_empty = true;
        assert!(capture.selection_is_ready(13, 4, None, false));
        assert!(!capture.selection_is_ready(13, 4, None, true));
        assert!(!capture.selection_is_ready(13, 4, None, false));
        capture.retry_empty = true;
        assert!(!capture.selection_is_ready(14, 5, None, false));
        assert!(!capture.retry_empty);
        assert!(!capture.selection_is_ready(14, 5, None, false));
        assert!(capture.selection_is_ready(15, 5, None, false));

        // No sampling tick occurred between privacy changing and the copy.
        assert!(!capture.selection_is_ready(16, 6, Some(16), false));
        assert!(capture.selection_is_ready(18, 7, Some(17), false));
        assert_eq!(capture.selection, 17);
        assert!(!capture.selection_is_ready(19, 8, Some(18), true));
    }
}
