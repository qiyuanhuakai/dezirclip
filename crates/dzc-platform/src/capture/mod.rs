//! Native clipboard readers and notification workers; no desktop runtime is required.
mod html;
mod echo;
mod listener;
mod reader;
mod subscription;
#[cfg(any(target_os = "windows", test))]
mod acquisition;
#[cfg(any(target_os = "windows", test))]
mod dropfiles;
#[cfg(target_os = "windows")]
pub mod windows_clipboard;
#[cfg(target_os = "windows")]
mod windows_access;
#[cfg(target_os = "windows")]
pub(crate) mod windows_echo;
#[cfg(target_os = "windows")]
pub mod windows_privacy;
#[cfg(target_os = "linux")]
pub mod x11_clipboard;
#[cfg(target_os = "linux")]
pub mod x11_privacy;
#[cfg(target_os = "linux")]
mod x11_listener;

pub use html::parse_cf_html;
pub use echo::{clipboard_echo, ClipboardEcho};
pub use listener::{listen_clipboard, probe_clipboard_monitor, run_clipboard_monitor};
#[cfg(target_os = "linux")]
pub(crate) use listener::probe_wayland_monitor;
pub use reader::NativeCaptureReader;
#[cfg(target_os = "linux")]
pub use reader::decode_foreground_clipboard;
pub use subscription::{subscribe_clipboard, subscribe_clipboard_with_status, ClipboardSubscription};

#[derive(Clone)]
pub struct ClipboardChange {
    pub sequence: u32,
    // Only the notification consumer may read an extension offer. Do not
    // expose it to unrelated on-demand clipboard readers or writers.
    #[cfg(target_os = "linux")]
    selection: Option<crate::wayland::SelectionSnapshot>,
}

impl ClipboardChange {
    pub fn into_reader(self) -> NativeCaptureReader {
        #[cfg(target_os = "linux")]
        if let Some(selection) = self.selection {
            return NativeCaptureReader::for_offer(selection);
        }
        NativeCaptureReader::for_notification(self.sequence)
    }
}

/// Only suppress an explicit local copy echo; this never reads clipboard data.
pub fn owns_notification(sequence: u32) -> bool {
    #[cfg(target_os = "windows")]
    { windows_echo::owns_notification(sequence) }
    #[cfg(target_os = "linux")]
    { let _ = sequence; false }
}

pub fn sequence_number() -> u32 {
    #[cfg(target_os = "windows")]
    {
        windows_clipboard::get_clipboard_sequence_number()
    }
    #[cfg(target_os = "linux")]
    {
        use std::sync::atomic::{AtomicU32, Ordering};
        static SEQUENCE: AtomicU32 = AtomicU32::new(1);
        SEQUENCE.fetch_add(1, Ordering::Relaxed)
    }
}
