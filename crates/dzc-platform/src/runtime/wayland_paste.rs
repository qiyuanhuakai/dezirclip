//! Focus-bound clipboard paste for Wayland applications exposing AT-SPI text editing.
use super::{Capability, PlatformError, PlatformResult};
use dbus::blocking::{Proxy, SyncConnection, stdintf::org_freedesktop_dbus::Properties};
use std::collections::{HashSet, VecDeque};
use std::time::{Duration, Instant};

const DBUS: &str = "org.freedesktop.DBus";
const ACCESSIBLE: &str = "org.a11y.atspi.Accessible";
const TEXT: &str = "org.a11y.atspi.Text";
const EDITABLE_TEXT: &str = "org.a11y.atspi.EditableText";
const ACTIVE: u32 = 1 << 1;
const EDITABLE: u32 = 1 << 7;
const FOCUSED: u32 = 1 << 12;
const RPC_LIMIT: Duration = Duration::from_millis(25);
const DISCOVERY_LIMIT: Duration = Duration::from_millis(160);
const FOCUS_LIMIT: Duration = Duration::from_millis(450);
const MAX_NODES: usize = 640;

type Accessible = (String, dbus::Path<'static>);

pub struct WaylandPasteTarget {
    bus: SyncConnection,
    frame: Accessible,
    control: Accessible,
}

#[derive(Debug, PartialEq, Eq)]
pub enum TextDelivery {
    Inserted,
    Rejected,
    Unconfirmed,
}

impl WaylandPasteTarget {
    /// Inspect focus metadata only, before the clipboard UI takes focus.
    /// The unique bus name and object path stay private to the native caller.
    pub fn capture(exclude_pid: u32) -> Option<Self> {
        if !super::is_native_wayland() {
            return None;
        }
        let session = SyncConnection::new_session().ok()?;
        let (address,): (String,) = session
            .with_proxy("org.a11y.Bus", "/org/a11y/bus", RPC_LIMIT)
            .method_call("org.a11y.Bus", "GetAddress", ())
            .ok()?;
        let mut channel = dbus::channel::Channel::open_private(&address).ok()?;
        channel.register().ok()?;
        let bus = SyncConnection::from(channel);
        let root = (
            "org.a11y.atspi.Registry".to_owned(),
            dbus::Path::from("/org/a11y/atspi/accessible/root"),
        );
        let deadline = Instant::now() + DISCOVERY_LIMIT;
        let mut pending = VecDeque::new();
        let mut seen = HashSet::new();
        for app in children(&bus, &root).into_iter().take(128) {
            if Instant::now() >= deadline {
                return None;
            }
            if !app.0.starts_with(':') || is_presenter(&bus, &app.0, exclude_pid) {
                continue;
            }
            pending.extend(
                children(&bus, &app)
                    .into_iter()
                    .take(64)
                    .filter(|frame| state(&bus, frame).is_some_and(|state| state & ACTIVE != 0))
                    .map(|frame| (frame.clone(), frame)),
            );
        }
        while let Some((frame, node)) = pending.pop_front() {
            if Instant::now() >= deadline || seen.len() >= MAX_NODES {
                break;
            }
            if !seen.insert(node.clone()) {
                continue;
            }
            if ready(&bus, &node)
                && proxy(&bus, &node)
                    .method_call::<(Vec<String>,), _, _, _>(ACCESSIBLE, "GetInterfaces", ())
                    .is_ok_and(|(interfaces,)| interfaces.iter().any(|item| item == EDITABLE_TEXT))
            {
                // Embedded accessibility trees can have a different owner than their root.
                if node.0.starts_with(':') && !is_presenter(&bus, &node.0, exclude_pid) {
                    return Some(Self {
                        bus,
                        frame,
                        control: node,
                    });
                }
            }
            pending.extend(
                children(&bus, &node)
                    .into_iter()
                    .take(MAX_NODES.saturating_sub(pending.len()))
                    .map(|child| (frame.clone(), child)),
            );
        }
        None
    }

    /// Wait for the compositor to return focus to this exact input after the
    /// overlay closes. The paste method is addressed to the input itself.
    pub fn paste(&self, current: impl Fn() -> bool) -> PlatformResult<()> {
        let unavailable = || PlatformError::failed(Capability::AutoPaste);
        let deadline = Instant::now() + FOCUS_LIMIT;
        while Instant::now() < deadline && current() {
            if !self.focused() {
                std::thread::sleep(Duration::from_millis(15));
                continue;
            }
            let input = proxy(&self.bus, &self.control);
            let position: i32 = input.get(TEXT, "CaretOffset").map_err(|_| unavailable())?;
            if position < 0 || !current() || !self.focused() {
                return Err(unavailable());
            }
            let (accepted,): (bool,) = input
                .method_call(EDITABLE_TEXT, "PasteText", (position,))
                .map_err(|_| unavailable())?;
            return accepted.then_some(()).ok_or_else(unavailable);
        }
        Err(unavailable())
    }

    /// Insert into the captured editor without changing the system clipboard.
    pub fn insert_text(&self, text: &str, current: impl Fn() -> bool) -> TextDelivery {
        let Ok(length) = i32::try_from(text.len()) else { return TextDelivery::Rejected };
        if text.is_empty() || text.contains('\0') || !current() || !self.focused() {
            return TextDelivery::Rejected;
        }
        let input = proxy(&self.bus, &self.control);
        let Ok(position): Result<i32, _> = input.get(TEXT, "CaretOffset") else {
            return TextDelivery::Rejected;
        };
        if position < 0 || !self.focused() || !current() {
            return TextDelivery::Rejected;
        }
        match input.method_call::<(bool,), _, _, _>(EDITABLE_TEXT, "InsertText", (position, text, length)) {
            Ok((false,)) => TextDelivery::Rejected,
            Err(_) => TextDelivery::Unconfirmed,
            Ok((true,)) => {
                if let Some(end) = i32::try_from(text.chars().count()).ok().and_then(|count| position.checked_add(count)) {
                    if input.get::<i32>(TEXT, "CaretOffset").is_ok_and(|caret| caret == position) && self.focused() && current() {
                        let _: Result<(bool,), _> = input.method_call(TEXT, "SetCaretOffset", (end,));
                    }
                }
                TextDelivery::Inserted
            }
        }
    }

    fn focused(&self) -> bool {
        state(&self.bus, &self.frame).is_some_and(|state| state & ACTIVE != 0)
            && ready(&self.bus, &self.control)
    }
}

fn proxy<'a>(bus: &'a SyncConnection, node: &'a Accessible) -> Proxy<'a, &'a SyncConnection> {
    bus.with_proxy(node.0.as_str(), node.1.clone(), RPC_LIMIT)
}

fn children(bus: &SyncConnection, node: &Accessible) -> Vec<Accessible> {
    proxy(bus, node)
        .method_call(ACCESSIBLE, "GetChildren", ())
        .map(|(children,)| children)
        .unwrap_or_default()
}

fn state(bus: &SyncConnection, node: &Accessible) -> Option<u32> {
    let (words,): (Vec<u32>,) = proxy(bus, node)
        .method_call(ACCESSIBLE, "GetState", ())
        .ok()?;
    words.first().copied()
}

fn ready(bus: &SyncConnection, node: &Accessible) -> bool {
    state(bus, node).is_some_and(|state| state & (EDITABLE | FOCUSED) == EDITABLE | FOCUSED)
}

fn is_presenter(bus: &SyncConnection, name: &str, presenter: u32) -> bool {
    let daemon = bus.with_proxy(DBUS, "/org/freedesktop/DBus", RPC_LIMIT);
    let Ok((mut pid,)) =
        daemon.method_call::<(u32,), _, _, _>(DBUS, "GetConnectionUnixProcessID", (name,))
    else {
        return true;
    };
    for _ in 0..16 {
        if pid == presenter || pid == std::process::id() {
            return true;
        }
        if pid <= 1 {
            return false;
        }
        let Ok(stat) = std::fs::read_to_string(format!("/proc/{pid}/stat")) else {
            return true;
        };
        let Some(parent) = stat
            .rsplit_once(") ")
            .and_then(|(_, fields)| fields.split_whitespace().nth(1))
            .and_then(|pid| pid.parse::<u32>().ok())
        else {
            return true;
        };
        pid = parent;
    }
    true
}
