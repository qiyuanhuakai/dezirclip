//! Bridges Host copy requests to the Darwin helper's main thread.
use crate::{HostActions, wire::WireErrorCode};
use dzc_core::{api::RuntimeSnapshot, ports::ClipboardPayload};
use dzc_platform::darwin_clipboard::MainThreadClipboard;
use serde_json::{Value, json};
use std::{
    io,
    sync::{
        Arc,
        atomic::{AtomicU64, Ordering},
        mpsc as reply,
    },
    thread::{self, ThreadId},
};
use tokio::sync::mpsc;

enum Operation {
    Copy(ClipboardPayload),
    Paste(dzc_platform::darwin_paste::PasteTarget),
}

struct ClipboardRequest {
    operation: Operation,
    completed: reply::SyncSender<Result<(), WireErrorCode>>,
}

struct ClipboardActions {
    writes: mpsc::Sender<ClipboardRequest>,
    main_thread: ThreadId,
    privacy_epoch: Arc<AtomicU64>,
}

/// Owns the pasteboard on the process main thread while Host workers send it
/// clipboard operations. Keep polling during Host shutdown until admitted work drains.
pub struct DarwinClipboardPump {
    clipboard: MainThreadClipboard,
    writes: mpsc::Receiver<ClipboardRequest>,
    owned_selection: Option<isize>,
    privacy_epoch: Arc<AtomicU64>,
}

impl DarwinClipboardPump {
    pub fn open() -> io::Result<(Self, Arc<dyn HostActions>)> {
        let clipboard = MainThreadClipboard::open()?;
        let (sender, writes) = mpsc::channel(1);
        let privacy_epoch = Arc::new(AtomicU64::new(0));
        Ok((
            Self {
                clipboard,
                writes,
                owned_selection: None,
                privacy_epoch: privacy_epoch.clone(),
            },
            Arc::new(ClipboardActions {
                writes: sender,
                main_thread: thread::current().id(),
                privacy_epoch,
            }),
        ))
    }

    pub(crate) fn native_clipboard(&self) -> &MainThreadClipboard {
        &self.clipboard
    }

    pub(crate) fn owns_selection(&self, selection: isize) -> bool {
        self.owned_selection == Some(selection)
    }

    pub(crate) fn privacy_epoch(&self) -> u64 {
        self.privacy_epoch.load(Ordering::Acquire)
    }

    pub(crate) fn observe_privacy_epoch(&self, epoch: u64) {
        self.privacy_epoch.fetch_max(epoch, Ordering::AcqRel);
    }

    /// Processes one request. Returns false when the Host has closed the queue.
    pub async fn process_next_write(&mut self) -> bool {
        let Some(write) = self.writes.recv().await else {
            return false;
        };
        let result = match write.operation {
            Operation::Copy(payload) => self
                .clipboard
                .write_payload(&payload)
                .map(|selection| self.owned_selection = Some(selection))
                .map_err(|err| {
                    if err.kind() == io::ErrorKind::Unsupported {
                        WireErrorCode::UnsupportedCapability
                    } else {
                        WireErrorCode::Unavailable
                    }
                }),
            Operation::Paste(target) => {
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
        self.dispatch(Operation::Copy(payload))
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
        self.privacy_epoch
            .fetch_max(snapshot.privacy_epoch, Ordering::AcqRel);
    }

    fn stop_helpers(&self) -> Result<(), WireErrorCode> {
        Ok(())
    }

    fn revoke_private_exports(&self) -> Result<(), WireErrorCode> {
        Ok(())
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
