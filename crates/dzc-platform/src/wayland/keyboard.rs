//! One shortcut on a compositor-advertised virtual keyboard. No global
//! keymap changes, XWayland fallback, or implicit remote-desktop consent.
use super::{Client, State};
use std::{
    io::{Seek, Write},
    os::{fd::AsFd, unix::net::UnixStream},
    sync::Arc,
};
use wayland_client::{
    protocol::{wl_registry::WlRegistry, wl_seat::WlSeat},
    Proxy,
};
use wayland_protocols_misc::zwp_virtual_keyboard_v1::client::{
    zwp_virtual_keyboard_manager_v1::ZwpVirtualKeyboardManagerV1 as Manager,
    zwp_virtual_keyboard_v1::ZwpVirtualKeyboardV1 as Keyboard,
};
wayland_client::delegate_noop!(State: ignore Manager);
wayland_client::delegate_noop!(State: ignore Keyboard);

fn discover() -> Option<(Client, WlRegistry, UnixStream, u32, u32)> {
    let (cancel, keep) = UnixStream::pair().ok()?;
    let (client, registry) = Client::registry(Arc::new(cancel)).ok()?;
    let one = |interface: &str| {
        let mut ids = client
            .state
            .globals
            .iter()
            .filter(|(_, (name, v))| name == interface && *v > 0);
        let id = *ids.next()?.0;
        ids.next().is_none().then_some(id)
    };
    let manager = one(Manager::interface().name)?;
    let seat = one(WlSeat::interface().name)?;
    Some((client, registry, keep, manager, seat))
}

pub(crate) fn available() -> bool {
    discover().is_some()
}

// XKB modifier bits and evdev codes for our own explicitly supplied US map.
fn chord(method: &str) -> Option<(u32, u32)> {
    match method {
        "ctrl_v" => Some((4, 47)),
        "ctrl_shift_v" => Some((5, 47)),
        "shift_insert" => Some((1, 110)),
        _ => {
            let chord = method.strip_prefix("custom:")?.to_ascii_lowercase();
            let (mods, key) = chord.rsplit_once('+')?;
            let mods = mods.split('+').try_fold(0, |bits, m| {
                Some(
                    bits | match m {
                        "ctrl" => 4,
                        "shift" => 1,
                        "alt" => 8,
                        _ => return None,
                    },
                )
            })?;
            if key == "insert" {
                return Some((mods, 110));
            }
            if key.len() != 1 {
                return None;
            }
            for (base, row) in [
                (2, "1234567890"),
                (16, "qwertyuiop"),
                (30, "asdfghjkl"),
                (44, "zxcvbnm"),
            ] {
                if let Some(index) = row.find(key) {
                    return Some((mods, base + index as u32));
                }
            }
            None
        }
    }
}

pub(crate) fn send(method: &str, current: impl Fn() -> bool) -> Option<()> {
    let (mods, key) = chord(method)?;
    let (mut client, registry, _keep, manager, seat) = discover()?;
    let qh = client.queue.handle();
    client.state.manager_global = Some(manager);
    client.state.seat_global = Some(seat);
    let manager: Manager = registry.bind(manager, 1, &qh, ());
    let seat: WlSeat = registry.bind(seat, 1, &qh, seat);
    let keyboard = manager.create_virtual_keyboard(&seat, &qh, ());
    const KEYMAP:&[u8]=b"xkb_keymap { xkb_keycodes { include \"evdev+aliases(qwerty)\" }; xkb_types { include \"complete\" }; xkb_compatibility { include \"complete\" }; xkb_symbols { include \"pc+us\" }; };\0";
    let mut file = tempfile::tempfile().ok()?;
    file.write_all(KEYMAP).ok()?;
    file.rewind().ok()?;
    keyboard.keymap(1, file.as_fd(), KEYMAP.len() as u32);
    client.sync().ok()?;
    if !current() {
        return None;
    }
    keyboard.modifiers(mods, 0, 0, 0);
    keyboard.key(0, key, 1);
    keyboard.key(1, key, 0);
    keyboard.modifiers(0, 0, 0, 0);
    keyboard.destroy();
    client.sync().ok()
}

#[cfg(test)]
mod tests {
    #[test]
    fn single_chords_only() {
        use super::chord;
        assert_eq!(chord("custom:Ctrl+Shift+V"), chord("ctrl_shift_v"));
        assert_eq!(chord("custom:Shift+Insert"), Some((1, 110)));
        assert_eq!(chord("custom:Alt+0"), Some((8, 11)));
        assert_eq!(chord("custom:Cmd+V"), None);
        assert_eq!(chord("custom:Ctrl+V+V"), None);
    }
}
