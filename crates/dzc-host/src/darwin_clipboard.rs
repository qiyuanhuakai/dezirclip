//! Bridges Host copy requests to the Darwin helper's main thread.
use crate::{wire::WireErrorCode, HostActions};
use dzc_core::{
    api::RuntimeSnapshot,
    ports::{ClipboardAuthorization, ClipboardPayload},
};
use dzc_platform::{
    darwin_clipboard::MainThreadClipboard,
    file_exports::{self, PrivateFileExport},
};
use serde_json::{json, Value};
use std::{
    io,
    sync::{
        atomic::{AtomicU64, Ordering},
        mpsc as reply, Arc, Mutex,
    },
    thread::{self, ThreadId},
};
use tokio::sync::mpsc;

enum Operation {
    Copy(ClipboardPayload, Option<PrivateFileExport>, u64),
    Paste(dzc_platform::darwin_paste::PasteTarget),
}

struct ClipboardRequest {
    operation: Operation,
    completed: reply::SyncSender<Result<(), WireErrorCode>>,
}

// Only the pasteboard change count crosses threads. A privacy transition
// retires the previous count even if it happens between two capture ticks.
#[derive(Clone, Copy, Default)]
struct CaptureBoundary {
    epoch: u64,
    selection: Option<isize>,
}

impl CaptureBoundary {
    fn advance(&mut self, epoch: u64) {
        if epoch > self.epoch {
            self.epoch = epoch;
            self.selection = None;
        }
    }

    fn record(&mut self, epoch: u64, selection: isize) {
        if self.epoch == epoch && self.selection.is_none() {
            self.selection = Some(selection);
        }
    }
}

struct ClipboardActions {
    writes: mpsc::Sender<ClipboardRequest>,
    main_thread: ThreadId,
    boundary: Arc<Mutex<CaptureBoundary>>,
    revocation: Arc<AtomicU64>,
}

/// Owns the pasteboard on the process main thread while Host workers send it
/// clipboard operations. Keep polling during Host shutdown until admitted work drains.
pub struct DarwinClipboardPump {
    clipboard: MainThreadClipboard,
    writes: mpsc::Receiver<ClipboardRequest>,
    owned_selection: Option<isize>,
    private: Option<PrivateSelection>,
    boundary: Arc<Mutex<CaptureBoundary>>,
    revocation: Arc<AtomicU64>,
}

struct PrivateSelection {
    generation: u64,
    authorization: ClipboardAuthorization,
    files: Option<PrivateFileExport>,
}

impl Drop for DarwinClipboardPump {
    fn drop(&mut self) {
        self.clear_private();
    }
}

impl DarwinClipboardPump {
    pub fn open() -> io::Result<(Self, Arc<dyn HostActions>)> {
        let clipboard = MainThreadClipboard::open()?;
        let (sender, writes) = mpsc::channel(1);
        let boundary = Arc::new(Mutex::new(CaptureBoundary::default()));
        let revocation = Arc::new(AtomicU64::new(0));
        Ok((
            Self {
                clipboard,
                writes,
                owned_selection: None,
                private: None,
                revocation: revocation.clone(),
                boundary: boundary.clone(),
            },
            Arc::new(ClipboardActions {
                writes: sender,
                main_thread: thread::current().id(),
                boundary,
                revocation,
            }),
        ))
    }

    pub(crate) fn native_clipboard(&self) -> &MainThreadClipboard {
        &self.clipboard
    }

    pub(crate) fn owns_selection(&self, selection: isize) -> bool {
        self.owned_selection == Some(selection)
    }

    pub(crate) fn capture_boundary(&self) -> Option<(u64, Option<isize>)> {
        let boundary = self.boundary.lock().ok()?;
        Some((boundary.epoch, boundary.selection))
    }

    pub(crate) fn observe_privacy_epoch(&self, epoch: u64) {
        if let Ok(mut boundary) = self.boundary.lock() {
            boundary.advance(epoch);
        }
    }

    fn clear_private(&mut self) {
        if self.private.take().is_some() {
            if let Some(count) = self.owned_selection.take() {
                self.clipboard.clear_if_owned(count)
            }
        }
    }

    pub(crate) fn expire_private(&mut self) {
        if let Some(private) = &self.private {
            if !self.owns_selection(self.clipboard.change_count())
                || private.generation != self.revocation.load(Ordering::Acquire)
                || private
                    .files
                    .as_ref()
                    .is_some_and(|files| !files.is_current())
                || !private.authorization.is_current()
            {
                self.clear_private();
            }
        }
    }

    fn deliver(
        &mut self,
        payload: ClipboardPayload,
        files: Option<PrivateFileExport>,
        generation: u64,
    ) -> Result<(), WireErrorCode> {
        if generation != self.revocation.load(Ordering::Acquire) {
            return Err(WireErrorCode::PrivacyBlocked);
        }
        let count = self
            .clipboard
            .write_payload(&payload)
            .map_err(|err| match err.kind() {
                io::ErrorKind::Unsupported => WireErrorCode::UnsupportedCapability,
                io::ErrorKind::PermissionDenied => WireErrorCode::PrivacyBlocked,
                _ => WireErrorCode::Unavailable,
            })?;
        self.owned_selection = Some(count);
        self.private = match payload {
            ClipboardPayload::Private { authorization, .. } => Some(PrivateSelection {
                generation,
                authorization,
                files,
            }),
            _ => None,
        };
        self.expire_private();
        if !self.owns_selection(count) {
            return Err(WireErrorCode::PrivacyBlocked);
        }
        Ok(())
    }

    /// Processes one request. Returns false when the Host has closed the queue.
    pub async fn process_next_write(&mut self) -> bool {
        let Some(write) = self.writes.recv().await else {
            return false;
        };
        let result = match write.operation {
            Operation::Copy(payload, files, generation) => self.deliver(payload, files, generation),
            Operation::Paste(target) => {
                self.expire_private();
                if self.owns_selection(self.clipboard.change_count()) && target.send() {
                    Ok(())
                } else {
                    Err(WireErrorCode::Unavailable)
                }
            }
        };
        let _ = write.completed.send(result);
        true
    }
}

impl HostActions for ClipboardActions {
    fn platform_capabilities(&self) -> Value {
        json!({"native_text_clipboard": true, "native_html_clipboard": true,
            "native_png_clipboard": true, "native_file_urls": true,
            "window_bound_paste": self.can_paste()})
    }

    fn can_copy(&self) -> bool {
        true
    }

    fn copy(&self, payload: ClipboardPayload) -> Result<(), WireErrorCode> {
        let generation = self.revocation.load(Ordering::Acquire);
        let (payload, lease) = match payload {
            ClipboardPayload::ProtectedFiles {
                files,
                authorization,
            } => {
                let lease = file_exports::prepare_private_files(files, authorization.clone())
                    .map_err(|_| WireErrorCode::PrivacyBlocked)?;
                let paths = lease.paths().map_err(|_| WireErrorCode::PrivacyBlocked)?;
                (
                    ClipboardPayload::Private {
                        payload: Box::new(ClipboardPayload::Files(paths)),
                        authorization,
                    },
                    Some(lease),
                )
            }
            other => (other, None),
        };
        self.dispatch(Operation::Copy(payload, lease, generation))
    }

    fn can_paste(&self) -> bool {
        dzc_platform::darwin_paste::permitted()
    }

    fn paste(&self) -> Result<(), WireErrorCode> {
        // Darwin never sends unbound input to an arbitrary foreground process.
        Err(WireErrorCode::PermissionDenied)
    }

    fn paste_to(
        &self,
        target: dzc_platform::darwin_paste::PasteTarget,
    ) -> Result<(), WireErrorCode> {
        self.dispatch(Operation::Paste(target))
    }

    fn privacy_changed(&self, snapshot: &RuntimeSnapshot) {
        if let Ok(mut boundary) = self.boundary.lock() {
            boundary.advance(snapshot.privacy_epoch);
        }
    }

    fn prepare_capture_before_reply(&self) {
        // A user can copy immediately after a successful resume. Sampling
        // only on the next 150 ms tick would discard this first new copy.
        // The server runs the hook on the main thread after worker dispatch.
        let epoch = match self.boundary.lock() {
            Ok(boundary) if boundary.selection.is_none() => boundary.epoch,
            _ => return,
        };
        let Ok(clipboard) = MainThreadClipboard::open() else {
            return;
        };
        let selection = clipboard.change_count();
        if let Ok(mut boundary) = self.boundary.lock() {
            boundary.record(epoch, selection);
        }
    }

    fn stop_helpers(&self) -> Result<(), WireErrorCode> {
        Ok(())
    }

    fn revoke_private_exports(&self) -> Result<(), WireErrorCode> {
        self.revocation.fetch_add(1, Ordering::AcqRel);
        file_exports::revoke().map_err(|_| WireErrorCode::Unavailable)
    }
}

impl ClipboardActions {
    fn dispatch(&self, operation: Operation) -> Result<(), WireErrorCode> {
        if thread::current().id() == self.main_thread {
            return Err(WireErrorCode::Unavailable);
        }
        let (completed, result) = reply::sync_channel(1);
        self.writes
            .try_send(ClipboardRequest {
                operation,
                completed,
            })
            .map_err(|_| WireErrorCode::Unavailable)?;
        result.recv().map_err(|_| WireErrorCode::Unavailable)?
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn a_reply_marks_the_selection_once_for_its_own_epoch() {
        let mut boundary = CaptureBoundary::default();
        boundary.advance(3);
        boundary.record(3, 15);
        boundary.advance(3);
        boundary.record(3, 16);
        assert_eq!(boundary.selection, Some(15));
        boundary.advance(4);
        boundary.record(3, 17);
        assert_eq!(boundary.selection, None);
        boundary.record(4, 18);
        boundary.advance(3);
        assert_eq!(boundary.selection, Some(18));
    }
}
