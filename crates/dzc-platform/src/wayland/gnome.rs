//! Optional GNOME Shell monitor. The bus carries directed offer metadata and
//! anonymous descriptors, never a clipboard body or a public "get clipboard".
use super::{
    io, SelectionSnapshot, Transfer, WaylandError, CURRENT_SEQUENCE, MAX_TRANSFER_BYTES,
    MONITOR_READY, NEXT_SEQUENCE, TRANSFER_TIMEOUT,
};
use dbus::{
    blocking::SyncConnection,
    channel::{BusType, Channel},
    MessageType,
};
use std::{
    fs::File,
    io::{Read, Seek},
    os::{
        fd::{AsFd, AsRawFd, FromRawFd, OwnedFd},
        unix::net::UnixStream,
    },
    sync::{
        atomic::{AtomicBool, Ordering},
        Arc,
    },
    time::{Duration, Instant},
};

const BUS: &str = "org.freedesktop.DBus";
const NAME: &str = "io.github.qiyuanhuakai.DezirClip.Clipboard1";
const PATH: &str = "/io/github/qiyuanhuakai/DezirClip/Clipboard1";
const SETUP: Duration = Duration::from_millis(1200);
static ACTIVE: AtomicBool = AtomicBool::new(false);

pub(super) fn active() -> bool {
    ACTIVE.load(Ordering::Acquire)
}

#[derive(Clone)]
pub(super) struct Offer {
    connection: Arc<SyncConnection>,
    owner: String,
    generation: u32,
}

impl Offer {
    pub(super) fn receive(&self, mime: &str, limit: usize) -> Result<Vec<u8>, WaylandError> {
        if !(1..=MAX_TRANSFER_BYTES).contains(&limit) {
            return Err(WaylandError::TransferBudgetExceeded);
        }
        // The fd is local, starts empty, has no filesystem name, and is never
        // reused between representations. A failed/mid-owner reply discards it.
        let mut file = transfer_file()?;
        let output = file
            .try_clone()
            .map(OwnedFd::from)
            .map_err(|_| WaylandError::TransferFailed)?;
        let proxy = self
            .connection
            .with_proxy(self.owner.as_str(), PATH, TRANSFER_TIMEOUT);
        let (ok,): (bool,) = proxy
            .method_call(
                NAME,
                "Receive",
                (self.generation, mime, limit as u32, output),
            )
            .map_err(|_| WaylandError::TransferFailed)?;
        if !ok {
            return Err(WaylandError::SelectionChanged);
        }
        finish_transfer(&mut file, limit)
    }
}

fn transfer_file() -> Result<File, WaylandError> {
    let flags = libc::MFD_CLOEXEC | libc::MFD_ALLOW_SEALING;
    // SAFETY: memfd_create receives a static NUL-terminated name and valid flags.
    let fd = unsafe { libc::memfd_create(c"dzc-clipboard".as_ptr(), flags) };
    if fd < 0 {
        return Err(WaylandError::TransferFailed);
    }
    // SAFETY: the nonnegative descriptor is new and has no other owner.
    Ok(unsafe { File::from_raw_fd(fd) })
}

fn finish_transfer(file: &mut File, limit: usize) -> Result<Vec<u8>, WaylandError> {
    let seals = libc::F_SEAL_WRITE | libc::F_SEAL_GROW | libc::F_SEAL_SHRINK;
    // SAFETY: the live memfd supports F_ADD_SEALS with a flags argument.
    if unsafe { libc::fcntl(file.as_raw_fd(), libc::F_ADD_SEALS, seals) } < 0 {
        return Err(WaylandError::TransferFailed);
    }
    let len = file
        .metadata()
        .map_err(|_| WaylandError::TransferFailed)?
        .len();
    if len > limit as u64 {
        return Err(WaylandError::TransferBudgetExceeded);
    }
    let mut bytes = vec![0; len as usize];
    file.rewind()
        .and_then(|_| file.read_exact(&mut bytes))
        .map_err(|_| WaylandError::TransferFailed)?;
    Ok(bytes)
}

// A session bus can be shared with another seat or a nested compositor.
// Require the actual Shell controlling THIS Wayland connection.
fn compositor_pid(display: &wayland_client::Connection) -> Option<u32> {
    let mut peer: libc::ucred = unsafe { std::mem::zeroed() };
    let mut len = std::mem::size_of_val(&peer) as libc::socklen_t;
    // SAFETY: the Wayland socket is borrowed for getsockopt and peer has exactly len bytes.
    let rc = unsafe {
        libc::getsockopt(
            display.as_fd().as_raw_fd(),
            libc::SOL_SOCKET,
            libc::SO_PEERCRED,
            (&mut peer as *mut libc::ucred).cast(),
            &mut len,
        )
    };
    (rc == 0 && peer.uid == unsafe { libc::geteuid() } && peer.pid > 1).then_some(peer.pid as u32)
}

fn name_owner(bus: &SyncConnection, name: &str) -> Option<String> {
    let daemon = bus.with_proxy(BUS, "/org/freedesktop/DBus", SETUP);
    let (owner,): (String,) = daemon.method_call(BUS, "GetNameOwner", (name,)).ok()?;
    Some(owner)
}

pub(super) fn bridge_owned(bus: &SyncConnection, shell: &str) -> bool {
    name_owner(bus, NAME).as_deref() == Some(shell)
}

fn subscribe(bus: &SyncConnection, shell: &str) -> bool {
    if !bridge_owned(bus, shell) {
        return false;
    }
    // Opted-in portable builds verify the running executable asynchronously.
    let extension = bus.with_proxy(shell, PATH, Duration::from_secs(3));
    matches!(
        extension.method_call::<(bool,), _, _, _>(NAME, "Subscribe", ()),
        Ok((true,))
    )
}

fn valid_offer(generation: u32, formats: &[String]) -> bool {
    generation != 0
        && (1..=128).contains(&formats.len())
        && formats.iter().all(|mime| {
            !mime.is_empty()
                && mime.len() <= 256
                && !mime.contains(['\0', '\r', '\n'])
                && !mime.eq_ignore_ascii_case(super::PASSWORD_HINT_MIME)
        })
}

fn set_active(active: bool, availability: &impl Fn(bool)) {
    CURRENT_SEQUENCE.store(0, Ordering::Release);
    ACTIVE.store(active, Ordering::Release);
    MONITOR_READY.store(active, Ordering::Release);
    availability(active);
}

pub(super) fn shell_session(
    display: &wayland_client::Connection,
) -> Result<(Arc<SyncConnection>, String), WaylandError> {
    // Never start a bus or a Shell. An explicit seat must be negotiated by Data Control.
    let missing = WaylandError::DataControlUnavailable;
    if std::env::var_os("DBUS_SESSION_BUS_ADDRESS").is_none_or(|s| s.is_empty())
        || std::env::var_os("DEZIRCLIP_WAYLAND_SEAT").is_some_and(|s| !s.is_empty())
        || super::service_disabled("gnome_clipboard")
    {
        return Err(missing);
    }
    let pid = compositor_pid(display).ok_or(missing)?;
    let mut channel = Channel::get_private(BusType::Session).map_err(|_| missing)?;
    channel.set_watch_enabled(true);
    let bus = Arc::new(SyncConnection::from(channel));
    let shell = name_owner(&bus, "org.gnome.Shell").ok_or(missing)?;
    let daemon = bus.with_proxy(BUS, "/org/freedesktop/DBus", SETUP);
    let (owner_pid,): (u32,) = daemon
        .method_call(BUS, "GetConnectionUnixProcessID", (shell.as_str(),))
        .map_err(|_| missing)?;
    if owner_pid != pid {
        return Err(missing);
    }
    Ok((bus, shell))
}

pub(super) fn monitor(
    display: &wayland_client::Connection,
    cancel: &UnixStream,
    ready: impl FnOnce(),
    availability: impl Fn(bool),
    mut changed: impl FnMut(u64, Option<SelectionSnapshot>),
) -> Result<(), WaylandError> {
    let (bus, shell) = shell_session(display)?;
    let missing = WaylandError::DataControlUnavailable;
    // Subscribe before querying ownership, including when the extension is
    // currently disabled. Lock/unlock and extension changes need no polling.
    bus.add_match_no_cb(&format!(
        "type='signal',sender='{BUS}',interface='{BUS}',member='NameOwnerChanged',arg0='{NAME}'"
    ))
    .map_err(|_| missing)?;
    set_active(subscribe(&bus, &shell), &availability);
    ready();

    let result = (|| loop {
        io::check_cancel(Some(cancel))?;
        let channel = bus.channel();
        let Some(message) = channel.pop_message() else {
            if !channel.is_connected() {
                return Err(WaylandError::Disconnected);
            }
            let wake = Instant::now() + Duration::from_secs(24 * 3600);
            match io::wait(channel.watch().fd, libc::POLLIN, Some(cancel), wake) {
                Err(WaylandError::TimedOut) => continue,
                other => other?,
            }
            channel
                .read_write(Some(Duration::ZERO))
                .map_err(|_| WaylandError::Disconnected)?;
            continue;
        };
        if message.msg_type() != MessageType::Signal {
            continue;
        }
        let sender = message.sender();
        if sender.as_deref() == Some(BUS)
            && message.interface().as_deref() == Some(BUS)
            && message.member().as_deref() == Some("NameOwnerChanged")
        {
            if let Ok((NAME, _, owner)) = message.read3::<&str, &str, &str>() {
                set_active(owner == shell && subscribe(&bus, &shell), &availability);
            }
            continue;
        }
        if !active()
            || sender.as_deref() != Some(shell.as_str())
            || message.path().as_deref() != Some(PATH)
            || message.interface().as_deref() != Some(NAME)
            || message.member().as_deref() != Some("Changed")
        {
            continue;
        }
        let Ok((generation, formats)) = message.read2::<u32, Vec<String>>() else {
            continue;
        };
        if !valid_offer(generation, &formats) {
            continue;
        }
        let sequence = NEXT_SEQUENCE.fetch_add(1, Ordering::AcqRel);
        let offer = Offer {
            connection: bus.clone(),
            owner: shell.clone(),
            generation,
        };
        CURRENT_SEQUENCE.store(sequence, Ordering::Release);
        changed(
            sequence,
            Some(SelectionSnapshot {
                sequence,
                mime_types: Arc::new(formats),
                transfer: Transfer::Gnome(offer),
            }),
        );
        CURRENT_SEQUENCE.store(0, Ordering::Release);
    })();
    set_active(false, &availability);
    match result {
        Err(WaylandError::Cancelled) => Ok(()),
        other => other,
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::io::Write;

    #[test]
    fn only_accepts_bounded_non_private_offers() {
        let text = "text/plain;charset=utf-8".to_owned();
        assert!(valid_offer(42, std::slice::from_ref(&text)));
        assert!(!valid_offer(0, std::slice::from_ref(&text)));
        assert!(!valid_offer(42, &[]));
        assert!(!valid_offer(42, &vec![text.clone(); 129]));
        for mime in [
            String::new(),
            "x".repeat(257),
            "text/plain\nextra".into(),
            super::super::PASSWORD_HINT_MIME.to_ascii_uppercase(),
        ] {
            assert!(!valid_offer(42, &[text.clone(), mime]));
        }
    }

    #[test]
    fn transfer_starts_at_zero_and_seals_every_copy_of_the_descriptor() {
        let mut file = transfer_file().unwrap();
        let mut remote = file.try_clone().unwrap();
        remote.write_all(b"abcdef").unwrap();
        assert_eq!(finish_transfer(&mut file, 6).unwrap(), b"abcdef");
        remote.rewind().unwrap();
        assert!(remote.write_all(b"change").is_err());
        assert!(remote.set_len(0).is_err());
        assert!(remote.set_len(7).is_err());
    }

    #[test]
    fn over_budget_reply_never_yields_a_truncated_body() {
        let mut file = transfer_file().unwrap();
        file.write_all(b"12345").unwrap();
        assert_eq!(
            finish_transfer(&mut file, 4),
            Err(WaylandError::TransferBudgetExceeded)
        );
    }
}
