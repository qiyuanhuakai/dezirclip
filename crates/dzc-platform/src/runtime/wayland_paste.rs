//! Focus-bound clipboard paste for Wayland applications exposing AT-SPI text editing.
use super::{Capability, PlatformError, PlatformResult};
use dbus::blocking::{stdintf::org_freedesktop_dbus::Properties, Proxy, SyncConnection};
use std::collections::{HashMap, HashSet, VecDeque};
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

/// Query application roots only. A registered accessibility client without
/// a window (e.g. a portal backend) isn't an application the user can select.
pub(super) fn application_pids() -> Vec<u32> {
    let Some(bus) = WaylandPasteTarget::bus() else { return vec![] };
    let root = bus.with_proxy("org.a11y.atspi.Registry", "/org/a11y/atspi/accessible/root", RPC_LIMIT);
    let Ok((apps,)) = root.method_call::<(Vec<Accessible>,), _, _, _>(ACCESSIBLE, "GetChildren", ()) else {
        return vec![];
    };
    let deadline = Instant::now() + DISCOVERY_LIMIT;
    let daemon = bus.with_proxy(DBUS, "/org/freedesktop/DBus", RPC_LIMIT);
    apps.into_iter().take(256).take_while(|_| Instant::now() < deadline)
        .filter(|(owner, _)| owner.starts_with(':'))
        .filter_map(|app| {
            let windows: i32 = proxy(&bus, &app).get(ACCESSIBLE, "ChildCount").ok()?;
            if windows <= 0 { return None; }
            let owner = app.0;
            let (pid,): (u32,) = daemon.method_call(DBUS, "GetConnectionUnixProcessID", (owner,)).ok()?;
            (pid != 0).then_some(pid)
        }).collect()
}

pub struct WaylandPasteTarget {
    bus: SyncConnection,
    frame: Accessible,
    control: Accessible,
    clipboard_plan: std::sync::Mutex<Option<crate::paste::PastePlan>>,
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
        Self::capture_editor(exclude_pid)
    }

    pub fn available() -> bool {
        Self::bus().is_some()
    }

    fn bus() -> Option<SyncConnection> {
        let session = SyncConnection::new_session().ok()?;
        let (address,): (String,) = session
            .with_proxy("org.a11y.Bus", "/org/a11y/bus", RPC_LIMIT)
            .method_call("org.a11y.Bus", "GetAddress", ())
            .ok()?;
        let mut channel = dbus::channel::Channel::open_private(&address).ok()?;
        channel.register().ok()?;
        Some(SyncConnection::from(channel))
    }

    pub(super) fn capture_editor(exclude_pid: u32) -> Option<Self> {
        let bus = Self::bus()?;
        let root = (
            "org.a11y.atspi.Registry".to_owned(),
            dbus::Path::from("/org/a11y/atspi/accessible/root"),
        );
        let (frame, control) = discover_target(
            &mut BusFocusTree {
                bus: &bus,
                deadline: Instant::now() + DISCOVERY_LIMIT,
                exclude_pid,
                owners: HashMap::new(),
            },
            &root,
        )?;
        Some(Self {
            bus,
            frame,
            control,
            clipboard_plan: Default::default(),
        })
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

    pub fn deliver_clipboard(
        &self,
        plan: &crate::paste::PastePlan,
        current: impl Fn() -> bool,
    ) -> PlatformResult<()> {
        match plan {
            crate::paste::PastePlan::Special => self.paste(current),
            crate::paste::PastePlan::Shortcut(method) => {
                let deadline = Instant::now() + FOCUS_LIMIT;
                while Instant::now() < deadline && current() {
                    if self.focused() {
                        return crate::wayland::keyboard::send(method, || {
                            current() && self.focused()
                        })
                        .ok_or_else(|| PlatformError::failed(Capability::AutoPaste));
                    }
                    std::thread::sleep(Duration::from_millis(15));
                }
                Err(PlatformError::failed(Capability::AutoPaste))
            }
            _ => Err(PlatformError::failed(Capability::AutoPaste)),
        }
    }

    pub fn insert_after_focus(&self, text: &str, current: impl Fn() -> bool) -> TextDelivery {
        let deadline = Instant::now() + FOCUS_LIMIT;
        while Instant::now() < deadline && current() {
            if self.focused() {
                return self.insert_text(text, current);
            }
            std::thread::sleep(Duration::from_millis(15));
        }
        TextDelivery::Rejected
    }

    /// Insert into the captured editor without changing the system clipboard.
    pub fn insert_text(&self, text: &str, current: impl Fn() -> bool) -> TextDelivery {
        let Ok(length) = i32::try_from(text.len()) else {
            return TextDelivery::Rejected;
        };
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
        match input.method_call::<(bool,), _, _, _>(
            EDITABLE_TEXT,
            "InsertText",
            (position, text, length),
        ) {
            Ok((false,)) => TextDelivery::Rejected,
            Err(_) => TextDelivery::Unconfirmed,
            Ok((true,)) => {
                if let Some(end) = i32::try_from(text.chars().count())
                    .ok()
                    .and_then(|count| position.checked_add(count))
                {
                    if input
                        .get::<i32>(TEXT, "CaretOffset")
                        .is_ok_and(|caret| caret == position)
                        && self.focused()
                        && current()
                    {
                        let _: Result<(bool,), _> =
                            input.method_call(TEXT, "SetCaretOffset", (end,));
                    }
                }
                TextDelivery::Inserted
            }
        }
    }

    pub fn pid(&self) -> Option<u32> {
        let daemon = self
            .bus
            .with_proxy(DBUS, "/org/freedesktop/DBus", RPC_LIMIT);
        let (pid,): (u32,) = daemon
            .method_call(
                DBUS,
                "GetConnectionUnixProcessID",
                (self.control.0.as_str(),),
            )
            .ok()?;
        Some(pid)
    }

    pub fn resolve(
        &self,
        setting: &str,
        kind: &str,
        clipboard_available: bool,
        preferences: impl FnOnce() -> dzc_core::api::DesktopStartupPreferences,
    ) -> crate::paste::PastePlan {
        let (name, caps) = self.destination(setting, clipboard_available, preferences);
        crate::paste::PasteResolver::resolve(
            crate::paste::Desktop::Wayland,
            setting,
            &name,
            kind,
            caps,
        )
    }

    fn destination(
        &self,
        setting: &str,
        clipboard_available: bool,
        preferences: impl FnOnce() -> dzc_core::api::DesktopStartupPreferences,
    ) -> (String, crate::paste::Channels) {
        use crate::paste::{Channels, Desktop};
        let app = self
            .pid()
            .and_then(|pid| std::fs::read_link(format!("/proc/{pid}/exe")).ok());
        let name = app
            .as_deref()
            .and_then(|p| p.file_name())
            .and_then(|s| s.to_str())
            .unwrap_or_default();
        let shortcut = clipboard_available
            && Desktop::Wayland
                .eligible_shortcut(setting, name, preferences)
                .is_some()
            && crate::wayland::keyboard::available();
        (
            name.to_owned(),
            Channels {
                shortcut,
                direct: true,
                special: clipboard_available,
                ..Channels::default()
            },
        )
    }

    /// The window hands off clipboard ownership and focus in separate steps.
    /// Bind the plan now. Never turn a direct-text preflight into a request
    /// for PasteText on an image, file or formatted entry after the write.
    pub fn prepare_transfer(
        &self,
        setting: &str,
        preferences: impl FnOnce() -> dzc_core::api::DesktopStartupPreferences,
    ) -> bool {
        use crate::paste::{Desktop, PastePlan, PasteResolver};
        let (name, caps) = self.destination(setting, true, preferences);
        let plan = PasteResolver::resolve(Desktop::Wayland, setting, &name, "text", caps);
        let direct = plan == PastePlan::Direct;
        if let Ok(mut slot) = self.clipboard_plan.lock() {
            // If the caller later finds a non-text payload, an explicit
            // text-insertion preference can still use a keyboard shortcut.
            *slot = Some(if direct {
                PasteResolver::resolve(Desktop::Wayland, setting, &name, "binary", caps)
            } else {
                plan
            });
        }
        direct
    }

    pub fn take_clipboard_plan(&self) -> crate::paste::PastePlan {
        self.clipboard_plan
            .lock()
            .ok()
            .and_then(|mut slot| slot.take())
            .unwrap_or(crate::paste::PastePlan::Manual)
    }

    fn focused(&self) -> bool {
        state(&self.bus, &self.frame).is_some_and(|state| state & ACTIVE != 0)
            && ready(&self.bus, &self.control)
    }
}

trait FocusTree {
    fn expired(&self) -> bool;
    fn children(&self, node: &Accessible) -> Vec<Accessible>;
    fn state(&self, node: &Accessible) -> Option<u32>;
    fn editable_text(&self, node: &Accessible) -> bool;
    fn external_owner(&mut self, node: &Accessible) -> bool;
}

fn discover_target(
    tree: &mut impl FocusTree,
    root: &Accessible,
) -> Option<(Accessible, Accessible)> {
    let mut visited = 0;
    for app in tree.children(root).into_iter().take(128) {
        if tree.expired() {
            return None;
        }
        if !app.0.starts_with(':') {
            continue;
        }
        for frame in tree.children(&app).into_iter().take(64) {
            if tree.expired() || visited >= MAX_NODES {
                return None;
            }
            visited += 1;
            let Some(frame_state) = tree.state(&frame).filter(|flags| flags & ACTIVE != 0) else {
                continue;
            };
            if !tree.external_owner(&app) || !tree.external_owner(&frame) {
                continue;
            }
            // Inspect an active window as soon as it is found. Unrelated
            // applications can fail or time out without consuming this search.
            let mut pending = VecDeque::from([(frame.clone(), Some(frame_state))]);
            let mut seen = HashSet::new();
            while let Some((node, known_state)) = pending.pop_front() {
                if tree.expired() {
                    return None;
                }
                if !seen.insert(node.clone()) {
                    continue;
                }
                let state = if known_state.is_some() {
                    known_state
                } else {
                    if visited >= MAX_NODES {
                        return None;
                    }
                    visited += 1;
                    tree.state(&node)
                };
                if state.is_some_and(is_editable_and_focused)
                    && tree.editable_text(&node)
                    && tree.external_owner(&node)
                {
                    return Some((frame, node));
                }
                let room = MAX_NODES.saturating_sub(visited + pending.len());
                if room != 0 {
                    pending.extend(
                        tree.children(&node)
                            .into_iter()
                            .take(room)
                            .map(|child| (child, None)),
                    );
                }
            }
        }
    }
    None
}

struct BusFocusTree<'a> {
    bus: &'a SyncConnection,
    deadline: Instant,
    exclude_pid: u32,
    owners: HashMap<String, bool>,
}

impl BusFocusTree<'_> {
    fn proxy(&self, node: &Accessible) -> Option<Proxy<'_, &SyncConnection>> {
        let timeout = probe_timeout(self.deadline)?;
        Some(self.bus.with_proxy(node.0.clone(), node.1.clone(), timeout))
    }
}

impl FocusTree for BusFocusTree<'_> {
    fn expired(&self) -> bool {
        probe_timeout(self.deadline).is_none()
    }

    fn children(&self, node: &Accessible) -> Vec<Accessible> {
        self.proxy(node)
            .and_then(|proxy| proxy.method_call(ACCESSIBLE, "GetChildren", ()).ok())
            .map(|(children,)| children)
            .unwrap_or_default()
    }

    fn state(&self, node: &Accessible) -> Option<u32> {
        read_state(self.proxy(node)?)
    }

    fn editable_text(&self, node: &Accessible) -> bool {
        self.proxy(node).is_some_and(|proxy| {
            proxy
                .method_call::<(Vec<String>,), _, _, _>(ACCESSIBLE, "GetInterfaces", ())
                .is_ok_and(|(interfaces,)| interfaces.iter().any(|item| item == EDITABLE_TEXT))
        })
    }

    fn external_owner(&mut self, node: &Accessible) -> bool {
        if !node.0.starts_with(':') {
            return false;
        }
        let Some(timeout) = probe_timeout(self.deadline) else {
            return false;
        };
        *self
            .owners
            .entry(node.0.clone())
            .or_insert_with(|| !is_presenter(self.bus, &node.0, self.exclude_pid, timeout))
    }
}

fn probe_timeout(deadline: Instant) -> Option<Duration> {
    deadline
        .checked_duration_since(Instant::now())
        .filter(|duration| !duration.is_zero())
        .map(|duration| duration.min(RPC_LIMIT))
}

fn proxy<'a>(bus: &'a SyncConnection, node: &'a Accessible) -> Proxy<'a, &'a SyncConnection> {
    bus.with_proxy(node.0.as_str(), node.1.clone(), RPC_LIMIT)
}

fn state(bus: &SyncConnection, node: &Accessible) -> Option<u32> {
    read_state(proxy(bus, node))
}

fn read_state(proxy: Proxy<'_, &SyncConnection>) -> Option<u32> {
    let (words,): (Vec<u32>,) = proxy.method_call(ACCESSIBLE, "GetState", ()).ok()?;
    words.first().copied()
}

fn ready(bus: &SyncConnection, node: &Accessible) -> bool {
    state(bus, node).is_some_and(is_editable_and_focused)
}

fn is_editable_and_focused(flags: u32) -> bool {
    flags & (EDITABLE | FOCUSED) == EDITABLE | FOCUSED
}

fn is_presenter(bus: &SyncConnection, name: &str, presenter: u32, timeout: Duration) -> bool {
    let daemon = bus.with_proxy(DBUS, "/org/freedesktop/DBus", timeout);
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

#[cfg(test)]
mod tests {
    use super::*;
    use std::cell::{Cell, RefCell};

    fn accessible(bus: &str, path: &'static str) -> Accessible {
        (bus.to_owned(), dbus::Path::from(path))
    }

    #[derive(Default)]
    struct Fixture {
        consumed: Cell<bool>,
        children_read: RefCell<Vec<String>>,
        include_editor: bool,
    }

    impl FocusTree for Fixture {
        fn expired(&self) -> bool {
            self.consumed.get()
        }

        fn children(&self, node: &Accessible) -> Vec<Accessible> {
            self.children_read.borrow_mut().push(node.1.to_string());
            match &*node.1 {
                "/root" => vec![
                    accessible(":1.1", "/presenter"),
                    accessible(":1.2", "/app"),
                    accessible(":1.4", "/slow"),
                ],
                "/presenter" => vec![accessible(":1.1", "/presenter_frame")],
                "/app" => vec![
                    accessible(":1.2", "/frame"),
                    accessible(":1.2", "/background_frame"),
                ],
                "/frame" if self.include_editor => vec![
                    accessible(":1.1", "/presenter_editable"),
                    accessible(":1.3", "/external_editable"),
                ],
                "/slow" => {
                    self.consumed.set(true);
                    vec![accessible(":1.4", "/late_frame")]
                }
                _ => vec![],
            }
        }

        fn state(&self, node: &Accessible) -> Option<u32> {
            match &*node.1 {
                "/presenter_frame" | "/frame" => Some(ACTIVE),
                "/late_frame" => panic!("queried a window after the deadline"),
                "/presenter_editable" | "/external_editable" => Some(EDITABLE | FOCUSED),
                _ => None,
            }
        }

        fn editable_text(&self, node: &Accessible) -> bool {
            node.1.ends_with("_editable")
        }

        fn external_owner(&mut self, node: &Accessible) -> bool {
            node.0 != ":1.1"
        }
    }

    #[test]
    fn active_editor_does_not_wait_for_unrelated_applications() {
        let mut tree = Fixture {
            include_editor: true,
            ..Fixture::default()
        };
        assert_eq!(
            discover_target(&mut tree, &accessible("registry", "/root")),
            Some((
                accessible(":1.2", "/frame"),
                accessible(":1.3", "/external_editable")
            )),
        );
        assert!(!tree.consumed.get());
        assert!(!tree
            .children_read
            .borrow()
            .iter()
            .any(|path| path == "/presenter_frame" || path == "/slow"));
    }

    #[test]
    fn expired_discovery_does_not_inspect_the_returned_windows() {
        let mut tree = Fixture::default();
        assert!(discover_target(&mut tree, &accessible("registry", "/root")).is_none());
        assert!(tree.consumed.get());
        assert!(!tree
            .children_read
            .borrow()
            .iter()
            .any(|path| path == "/late_frame"));
        assert!(probe_timeout(Instant::now() - Duration::from_secs(1)).is_none());
        assert!(probe_timeout(Instant::now() + Duration::from_secs(1))
            .is_some_and(|timeout| timeout <= RPC_LIMIT));
    }
}
