use super::*;
use x11rb::{
    connection::Connection,
    protocol::{
        res::{ClientIdMask, ClientIdSpec, ConnectionExt as _},
        xkb::{self, ConnectionExt as _},
        xproto::{AtomEnum, ConnectionExt},
        xtest::ConnectionExt as _,
    },
};

pub(super) fn local_client_pid(
    conn: &x11rb::rust_connection::RustConnection,
    window: u32,
) -> Option<u32> {
    conn.res_query_client_ids(&[ClientIdSpec {
        client: window,
        mask: ClientIdMask::LOCAL_CLIENT_PID,
    }])
    .ok()?
    .reply()
    .ok()?
    .ids
    .iter()
    .find_map(|entry| match entry.value.as_slice() {
        [pid] if entry.spec.mask == ClientIdMask::LOCAL_CLIENT_PID && *pid > 0 => Some(*pid),
        _ => None,
    })
}
pub(super) fn connection() -> Result<(x11rb::rust_connection::RustConnection, usize), UnsupportedReason> {
    crate::runtime_display::validate_x11_display().map_err(|error| match error {
        crate::runtime_display::DisplayUnavailable::NotSet
            if std::env::var_os("WAYLAND_DISPLAY").is_some_and(|value| !value.is_empty()) =>
        {
            UnsupportedReason::NativeWaylandUnavailable
        }
        crate::runtime_display::DisplayUnavailable::NotSet => UnsupportedReason::NoGraphicalSession,
        crate::runtime_display::DisplayUnavailable::InvalidDisplay => {
            UnsupportedReason::ConnectionUnavailable
        }
    })?;
    x11rb::connect(None).map_err(|_| UnsupportedReason::ConnectionUnavailable)
}
/// EWMH provides the top-level clients (including minimized windows). Only
/// trust local PIDs from the X server, never a client's _NET_WM_PID claim.
pub(super) fn application_pids() -> Option<Vec<u32>> {
    let (conn, screen) = connection().ok()?;
    let root = conn.setup().roots.get(screen)?.root;
    let atom = conn.intern_atom(true, b"_NET_CLIENT_LIST").ok()?.reply().ok()?.atom;
    let windows = if atom != 0 {
        let reply = conn.get_property(false, root, atom, AtomEnum::WINDOW, 0, 512)
            .ok()?.reply().ok()?;
        reply.value32().map(|values| values.collect::<Vec<_>>())
    } else {
        None
    };
    let windows = match windows {
        Some(clients) => clients,
        None => conn.query_tree(root).ok()?.reply().ok()?.children.into_iter().take(512)
            .filter(|window| conn.get_window_attributes(*window).ok()
                .and_then(|cookie| cookie.reply().ok()).is_some_and(|attr| {
                    !attr.override_redirect && attr.map_state == x11rb::protocol::xproto::MapState::VIEWABLE
                })).collect(),
    };
    let clients = windows.into_iter().map(|client| ClientIdSpec {
        client, mask: ClientIdMask::LOCAL_CLIENT_PID,
    }).collect::<Vec<_>>();
    // An empty XRes list queries all connected clients, including daemons.
    if clients.is_empty() { return Some(vec![]); }
    let reply = conn.res_query_client_ids(&clients).ok()?.reply().ok()?;
    Some(reply.ids.into_iter().filter_map(|id| match id.value.as_slice() {
        [pid] if id.spec.mask == ClientIdMask::LOCAL_CLIENT_PID && *pid > 0 => Some(*pid),
        _ => None,
    }).collect())
}

pub fn clipboard_probe() -> CapabilityState {
    let result = connection().and_then(|(conn, _)| {
        conn.get_input_focus()
            .map_err(|_| UnsupportedReason::ConnectionUnavailable)?
            .reply()
            .map(|_| ())
            .map_err(|_| UnsupportedReason::ConnectionUnavailable)
    });
    match result {
        Ok(()) => CapabilityState::available("x11", false),
        Err(reason) => CapabilityState::unsupported("x11", reason),
    }
    .with_probe("x11_roundtrip")
}
fn active(conn: &x11rb::rust_connection::RustConnection, screen: usize) -> Result<Option<u32>, ()> {
    let atom = conn
        .intern_atom(true, b"_NET_ACTIVE_WINDOW")
        .map_err(|_| ())?
        .reply()
        .map_err(|_| ())?
        .atom;
    if atom == 0 {
        return Ok(None);
    }
    Ok(conn
        .get_property(
            false,
            conn.setup().roots[screen].root,
            atom,
            AtomEnum::WINDOW,
            0,
            1,
        )
        .map_err(|_| ())?
        .reply()
        .map_err(|_| ())?
        .value32()
        .and_then(|mut values| values.next())
        .filter(|id| *id != 0))
}
pub fn source_probe() -> CapabilityState {
    let result = connection().and_then(|(conn, screen)| {
        capture_source(&conn, screen)
            .map_err(|_| UnsupportedReason::ConnectionUnavailable)?
            .ok_or(UnsupportedReason::ExtensionUnavailable)
    });
    match result {
        Ok(identity) if identity.resolution == SourceResolution::ClipboardOwner => {
            CapabilityState::available("x11-clipboard-owner", false)
        }
        Ok(_) => CapabilityState::available("x11-ewmh-active-window", false),
        Err(reason) => CapabilityState::unsupported("x11-clipboard-source", reason),
    }
    .with_probe("clipboard_owner_or_ewmh_active_window")
}
pub fn source() -> PlatformResult<SourceIdentity> {
    let (conn, screen) = connection()
        .map_err(|reason| PlatformError::unsupported(Capability::ResolveSource, reason))?;
    capture_source(&conn, screen)
        .map_err(|_| PlatformError::failed(Capability::ResolveSource))?
        .ok_or_else(|| {
            PlatformError::unsupported(
                Capability::ResolveSource,
                UnsupportedReason::ExtensionUnavailable,
            )
        })
}

fn capture_source(
    conn: &x11rb::rust_connection::RustConnection,
    screen: usize,
) -> Result<Option<SourceIdentity>, ()> {
    let root = conn.setup().roots[screen].root;
    let pid_atom = conn.intern_atom(true, b"_NET_WM_PID").map_err(|_| ())?.reply().map_err(|_| ())?.atom;
    let clipboard = conn.intern_atom(true, b"CLIPBOARD").map_err(|_| ())?.reply().map_err(|_| ())?.atom;
    let owner = || {
        if clipboard == 0 { return None; }
        conn.get_selection_owner(clipboard).ok()?.reply().ok()
            .map(|reply| reply.owner).filter(|owner| *owner != 0)
    };
    if let Some(window) = owner() {
        if let Some(identity) = source_window(conn, window, root, pid_atom, SourceResolution::ClipboardOwner) {
            if owner() == Some(window) {
                return Ok(Some(identity));
            }
        }
    }
    Ok(active(conn, screen)?.and_then(|window|
        source_window(conn, window, root, pid_atom, SourceResolution::ActiveWindow)))
}

fn source_window(
    conn: &x11rb::rust_connection::RustConnection,
    mut window: u32,
    root: u32,
    pid_atom: u32,
    resolution: SourceResolution,
) -> Option<SourceIdentity> {
    let selection_owner = resolution == SourceResolution::ClipboardOwner;
    // XRes can identify unmapped clipboard windows without a PID or WM_CLASS property.
    let owner_pid = selection_owner.then(|| local_client_pid(conn, window)).flatten();
    let mut identity = SourceIdentity { resolution, ..Default::default() };
    // Toolkit selection windows can be children of an application window.
    // Limit the walk and never consider the root window application metadata.
    let max_windows = if selection_owner { 8 } else { 1 };
    for _ in 0..max_windows {
        if window == 0 || window == root { break; }
        let pid = owner_pid.or_else(|| {
            if pid_atom == 0 { return None; }
            conn.get_property(false, window, pid_atom, AtomEnum::CARDINAL, 0, 1)
                .ok().and_then(|cookie| cookie.reply().ok())
                .and_then(|reply| reply.value32()?.next()).filter(|pid| *pid != 0)
        });
        if selection_owner && pid == Some(std::process::id()) { return None; }
        if identity.app_name.is_none() {
            identity.app_name = conn.get_property(false, window, AtomEnum::WM_CLASS, AtomEnum::STRING, 0, 64)
                .ok().and_then(|cookie| cookie.reply().ok()).and_then(|reply| {
                    if reply.format != 8 || reply.bytes_after != 0 { return None; }
                    let mut parts = reply.value.split(|byte| *byte == 0);
                    let name = parts.next()?.trim_ascii();
                    let class = parts.next().map(|bytes| bytes.trim_ascii()).filter(|bytes| !bytes.is_empty());
                    let name = class.unwrap_or(name);
                    (!name.is_empty()).then(|| String::from_utf8_lossy(name).into_owned())
                });
        }
        if let Some(pid) = pid {
            identity.process_path = std::fs::read_link(format!("/proc/{pid}/exe")).ok()
                .map(|path| path.to_string_lossy().into_owned());
            if let Ok(name) = std::fs::read_to_string(format!("/proc/{pid}/comm")) {
                let name = name.trim_end();
                if !name.is_empty() { identity.app_name = Some(name.to_owned()); }
            }
            break;
        }
        if identity.app_name.is_some() || !selection_owner { break; }
        let Some(parent) = conn.query_tree(window).ok()
            .and_then(|cookie| cookie.reply().ok()).map(|reply| reply.parent) else { break; };
        window = parent;
    }
    (identity.app_name.is_some() || identity.process_path.is_some()).then_some(identity)
}
fn idle_keyboard(conn: &x11rb::rust_connection::RustConnection) -> Result<(), ()> {
    let state = conn
        .xkb_get_state(xkb::ID::USE_CORE_KBD.into())
        .map_err(|_| ())?
        .reply()
        .map_err(|_| ())?;
    if u16::from(state.mods) != 0
        || u16::from(state.base_mods) != 0
        || u16::from(state.latched_mods) != 0
        || u16::from(state.locked_mods) != 0
        || u16::from(state.lookup_mods) != 0
        || u16::from(state.compat_state) != 0
        || state.group != xkb::Group::M1
        || state.locked_group != xkb::Group::M1
        || state.base_group != 0
        || state.latched_group != 0
        || u16::from(state.ptr_btn_state) != 0
    {
        return Err(());
    }
    let keys = conn
        .query_keymap()
        .map_err(|_| ())?
        .reply()
        .map_err(|_| ())?;
    if keys.keys.iter().any(|byte| *byte != 0) {
        return Err(());
    }
    Ok(())
}

// This subset has an exact XKB translation: group one, no existing modifiers,
// and a key type that cannot consume Control or select another level at zero.
// Other groups, latches, held keys and stateful actions are unsupported.
fn group_one_level_zero(map: &xkb::GetMapReply, key: &xkb::KeySymMap, modifier_mask: u16) -> Option<u32> {
    if key.group_info & 0x0f == 0 || key.width == 0 {
        return None;
    }
    let index = key.kt_index[0].checked_sub(map.first_type)? as usize;
    let kind = map.map.types_rtrn.as_ref()?.get(index)?;
    if kind.num_levels == 0
        || kind.num_levels > key.width
        || u16::from(kind.mods_vmods) != 0
        || u16::from(kind.mods_mask) & modifier_mask != 0
        || kind
            .map
            .iter()
            .any(|entry| entry.active && u16::from(entry.mods_mask) == 0 && entry.level != 0)
    {
        return None;
    }
    key.syms.first().copied()
}

fn key_actions(map: &xkb::GetMapReply, keycode: u8) -> Option<&[xkb::Action]> {
    let actions = map.map.key_actions.as_ref()?;
    let index = keycode.checked_sub(map.first_key_action)? as usize;
    let count = *actions.acts_rtrn_count.get(index)? as usize;
    let start: usize = actions.acts_rtrn_count[..index]
        .iter()
        .map(|count| *count as usize)
        .sum();
    actions.acts_rtrn_acts.get(start..start + count)
}

fn mapped_modifiers(map: &xkb::GetMapReply, keycode: u8) -> Option<u16> {
    Some(
        map.map
            .modmap_rtrn
            .as_ref()?
            .iter()
            .filter(|entry| entry.keycode == keycode)
            .fold(0, |mask, entry| mask | u16::from(entry.mods)),
    )
}

fn default_behavior(map: &xkb::GetMapReply, keycode: u8) -> bool {
    map.map.behaviors_rtrn.as_ref().is_some_and(|entries| {
        entries
            .iter()
            .all(|entry| entry.keycode != keycode || entry.behavior.as_common().type_ == 0)
    })
}

fn select_paste_keys(map: &xkb::GetMapReply, modifier:&str, key_symbol:u32) -> Option<(u8,u8)> {
    use x11rb::protocol::xproto::ModMask;
    let (mask,modifier_symbols) = match modifier {
        "shift" => (ModMask::SHIFT,[0xffe1,0xffe2]),
        "ctrl" => (ModMask::CONTROL,[0xffe3,0xffe4]),
        "alt" => (ModMask::M1,[0xffe9,0xffea]),
        _ => return None,
    };
    let modifier_mask = u16::from(mask);
    let mut control = None;
    let mut v = None;
    for (index, key) in map.map.syms_rtrn.as_ref()?.iter().enumerate() {
        let keycode = map.first_key_sym.checked_add(u8::try_from(index).ok()?)?;
        if !default_behavior(map, keycode) {
            continue;
        }
        let Some(symbol) = group_one_level_zero(map, key, if modifier=="shift" {0} else {modifier_mask}) else {
            continue;
        };
        let Some(actions) = key_actions(map, keycode) else {
            continue;
        };
        if symbol == key_symbol
            && mapped_modifiers(map, keycode) == Some(0)
            && actions
                .iter()
                .all(|action| action.as_noaction().type_ == xkb::SAType::NO_ACTION)
        {
            v.get_or_insert(keycode);
        }
        if modifier_symbols.contains(&symbol)
            && mapped_modifiers(map, keycode) == Some(modifier_mask)
            && !actions.is_empty()
            && actions.iter().all(|action| {
                if action.as_noaction().type_ != xkb::SAType::SET_MODS {
                    return false;
                }
                let action = action.as_setmods();
                let flags = u8::from(action.flags);
                u16::from(action.mask) == modifier_mask
                    && u8::from(action.vmods_high) == 0
                    && u8::from(action.vmods_low) == 0
                    && flags & !u8::from(xkb::SA::CLEAR_LOCKS | xkb::SA::USE_MOD_MAP_MODS) == 0
                    && (u16::from(action.real_mods) == modifier_mask
                        || flags & u8::from(xkb::SA::USE_MOD_MAP_MODS) != 0)
            })
        {
            control.get_or_insert(keycode);
        }
    }
    Some((control?, v?))
}

fn paste_keys(
    conn: &x11rb::rust_connection::RustConnection, chord:&str,
) -> Result<Vec<u8>, UnsupportedReason> {
    let missing = UnsupportedReason::ExtensionUnavailable;
    let unsafe_state = UnsupportedReason::BackendUnavailable;
    conn.xtest_get_version(2, 2)
        .map_err(|_| missing)?
        .reply()
        .map_err(|_| missing)?;
    if !conn
        .xkb_use_extension(1, 0)
        .map_err(|_| missing)?
        .reply()
        .map_err(|_| missing)?
        .supported
    {
        return Err(missing);
    }
    idle_keyboard(conn).map_err(|_| unsafe_state)?;
    let controls = conn
        .xkb_get_controls(xkb::ID::USE_CORE_KBD.into())
        .map_err(|_| missing)?
        .reply()
        .map_err(|_| missing)?;
    // Acceleration has no effect while MouseKeys is off; the timeout may only
    // keep or disable this supported subset, never enable input transformations.
    let allowed = xkb::BoolCtrl::REPEAT_KEYS
        | xkb::BoolCtrl::AUDIBLE_BELL_MASK
        | xkb::BoolCtrl::ACCESS_X_FEEDBACK_MASK
        | xkb::BoolCtrl::IGNORE_GROUP_LOCK_MASK
        | xkb::BoolCtrl::MOUSE_KEYS_ACCEL
        | xkb::BoolCtrl::ACCESS_X_TIMEOUT_MASK;
    if u32::from(controls.enabled_controls) & !u32::from(allowed) != 0
        || u16::from(controls.internal_mods_mask) != 0
        || (controls.access_x_timeout != 0
            && u32::from(controls.access_x_timeout_mask)
                & u32::from(controls.access_x_timeout_values)
                & !u32::from(allowed)
                != 0)
    {
        return Err(unsafe_state);
    }
    let parts = xkb::MapPart::KEY_TYPES
        | xkb::MapPart::KEY_SYMS
        | xkb::MapPart::KEY_ACTIONS
        | xkb::MapPart::KEY_BEHAVIORS
        | xkb::MapPart::MODIFIER_MAP;
    let map = conn
        .xkb_get_map(
            xkb::ID::USE_CORE_KBD.into(),
            parts,
            xkb::MapPart::default(),
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            0,
            xkb::VMod::default(),
            0,
            0,
            0,
            0,
            0,
            0,
        )
        .map_err(|_| missing)?
        .reply()
        .map_err(|_| missing)?;
    let (mods,name)=chord.rsplit_once('+').unwrap_or(("",chord));
    let sym=match name {
        "insert"=>0xff63,"return"=>0xff0d,"tab"=>0xff09,"space"=>32,
        _ if name.len()==1=>u32::from(name.as_bytes()[0]),
        _=>return Err(unsafe_state),
    };
    // A printable key uses its level-zero mapping, even for a shifted chord.
    let mut keys=Vec::new();
    let mut selected=None;
    for modifier in mods.split('+').filter(|value|!value.is_empty()) {
        let (code,key)=select_paste_keys(&map,modifier,sym).ok_or(unsafe_state)?;
        keys.push(code);
        selected=Some(key);
    }
    let key=match selected {
        Some(key)=>key,
        None=>select_paste_keys(&map,"ctrl",sym).ok_or(unsafe_state)?.1,
    };
    keys.push(key);
    idle_keyboard(conn).map_err(|_| unsafe_state)?;
    Ok(keys)
}
pub fn paste_probe() -> CapabilityState {
    let result = connection().and_then(|(conn, _)| paste_keys(&conn, "ctrl+v"));
    match result {
        Ok(_) => CapabilityState::available("x11-xtest", false),
        Err(reason) => CapabilityState::unsupported("x11-xtest", reason),
    }
    .with_probe("xtest_xkb_idle_group_one_and_key_types")
}
pub fn focused_window() -> PlatformResult<u32> {
    if super::is_native_wayland() { return Err(PlatformError::failed(Capability::AutoPaste)); }
    let (conn, _) = connection().map_err(|reason| PlatformError::unsupported(Capability::AutoPaste, reason))?;
    checked_focus(&conn)
}

pub(super) fn checked_focus(conn: &x11rb::rust_connection::RustConnection) -> PlatformResult<u32> {
    let failed = |_| PlatformError::failed(Capability::AutoPaste);
    let focus = conn.get_input_focus().map_err(failed)?.reply().map_err(|_| PlatformError::failed(Capability::AutoPaste))?.focus;
    if focus <= 1 || conn.setup().roots.iter().any(|screen| screen.root == focus) {
        return Err(PlatformError::failed(Capability::AutoPaste));
    }
    Ok(focus)
}

pub fn paste() -> PlatformResult<()> {
    paste_chord(None, "ctrl+v", || true)
}

pub fn paste_queue_bound(focus: u32, method: &str, kind: &str, current: impl Fn() -> bool) -> PlatformResult<()> {
    if super::is_native_wayland() { return Err(PlatformError::failed(Capability::AutoPaste)); }
    let chord=match method {
        "ctrl_v"=>"ctrl+v".into(),
        "ctrl_shift_v"=>"ctrl+shift+v".into(),
        "shift_insert" if matches!(kind,"text"|"code"|"url"|"rich_text")=>"shift+insert".into(),
        "shift_insert"=>"ctrl+v".into(),
        _=>method.strip_prefix("custom:").ok_or_else(||PlatformError::failed(Capability::AutoPaste))?.to_ascii_lowercase(),
    };
    paste_chord(Some(focus), &chord, current)
}

#[cfg(feature="ipc")]
fn focus_pid(focus:u32)->Option<u32>{
    let (conn,_)=connection().ok()?;
    if checked_focus(&conn).ok()?!=focus{return None}
    local_client_pid(&conn,focus)
}

#[cfg(feature="ipc")]
pub(super) fn resolve(
    focus: u32, setting: &str, kind: &str,
    preferences: impl FnOnce() -> dzc_core::api::DesktopStartupPreferences,
) -> crate::paste::PastePlan {
    use crate::paste::{Channels, Desktop, PasteResolver};
    let pid = focus_pid(focus);
    let exe = pid.and_then(|pid| std::fs::read_link(format!("/proc/{pid}/exe")).ok());
    let name = exe.as_deref().and_then(|p| p.file_name()).and_then(|s| s.to_str()).unwrap_or_default();
    let raw = dzc_core::paste::for_app(setting, name);
    // Check the actual XKB mapping and XTest before taking the clipboard.
    // The dispatch still rechecks focus and the keyboard under the server grab.
    let check_chord = raw == "auto" || (!matches!(kind, "text" | "url" | "code")
        && dzc_core::paste::strategy(raw) == Some(dzc_core::paste::PasteStrategy::TextInsert));
    let shortcut = !check_chord || Desktop::X11.eligible_shortcut(setting, name, preferences)
        .is_some_and(|key| {
            let chord = if key == "ctrl_shift_v" { "ctrl+shift+v" } else { "ctrl+v" };
            connection().and_then(|(conn,_)| paste_keys(&conn, chord)).is_ok()
        });
    let needs_editor = matches!(raw, "direct" | "text_insert" | "special")
        || (raw == "auto" && !shortcut && matches!(kind,"text"|"url"|"code"));
    let editor = needs_editor && pid.is_some_and(|pid| {
        super::WaylandPasteTarget::capture_editor(std::process::id())
            .is_some_and(|e| e.pid() == Some(pid))
    });
    PasteResolver::resolve(Desktop::X11, setting, name, kind, Channels {
        shortcut, keyboard: true, direct: editor, special: editor, game_input: false,
    })
}

#[cfg(feature="ipc")]
pub(super) fn send_plan(focus:u32,method:&str,text:Option<&str>,kind:&str,current:impl Fn()->bool)->PlatformResult<()>{
    let error=||PlatformError::failed(Capability::AutoPaste);
    if matches!(method,"direct"|"special"){
        let pid=focus_pid(focus).ok_or_else(error)?;
        let editor=super::WaylandPasteTarget::capture_editor(std::process::id()).filter(|e|e.pid()==Some(pid)).ok_or_else(error)?;
        let valid=||current() && focus_pid(focus)==Some(pid);
        if method=="special"{return editor.paste(valid)}
        return match editor.insert_text(text.ok_or_else(error)?,valid){
            super::TextDelivery::Inserted=>Ok(()),_=>Err(error()),
        };
    }
    if let Some(ms)=method.strip_prefix("keyboard:").and_then(|s|s.parse::<u64>().ok()){
        let text=text.ok_or_else(error)?;
        let chord=|c:char|match c{
            ' '=>"space".into(),'\n'=>"return".into(),'\t'=>"tab".into(),
            'A'..='Z'=>format!("shift+{}",c.to_ascii_lowercase()),
            _=>{
                // Use a physical key only if its XKB translation matches this character.
                if let Some(index)=r#"~!@#$%^&*()_+{}|:"<>?"#.find(c){
                    format!("shift+{}", r#"`1234567890-=[]\;',./"#.as_bytes()[index] as char)
                }else{c.to_string()}
            },
        };
        // Validate the entire layout before emitting even the first character.
        // Never remap the user's keyboard or alter PRIMARY.
        let (conn,_)=connection().map_err(|_|error())?;
        let mut seen=std::collections::HashSet::new();
        for c in text.chars().filter(|c|*c!='\r'){
            if !c.is_ascii_graphic() && !matches!(c,' '|'\n'|'\t'){return Err(error())}
            if seen.insert(c){
                let keys=paste_keys(&conn,&chord(c)).map_err(|_|error())?;
                if keys.len()==2 {
                    let key=*keys.last().ok_or_else(error)?;
                    let mapping=conn.get_keyboard_mapping(key,1).map_err(|_|error())?.reply().map_err(|_|error())?;
                    if mapping.keysyms.get(1).copied()!=Some(u32::from(c)){return Err(error())}
                }
            }
        }
        for c in text.chars().filter(|c|*c!='\r'){
            paste_chord(Some(focus),&chord(c),&current)?;
            std::thread::sleep(std::time::Duration::from_millis(ms));
        }
        return Ok(())
    }
    paste_queue_bound(focus,method,kind,current)
}

fn paste_chord(focus: Option<u32>, chord:&str, current: impl Fn() -> bool) -> PlatformResult<()> {
    let (conn, _) =
        connection().map_err(|reason| PlatformError::unsupported(Capability::AutoPaste, reason))?;
    // Validation may read SQLite. Complete it before locking the shared X server.
    if !current() { return Err(PlatformError::failed(Capability::AutoPaste)); }
    conn.grab_server()
        .map_err(|_| PlatformError::failed(Capability::AutoPaste))?
        .check()
        .map_err(|_| PlatformError::failed(Capability::AutoPaste))?;
    let result = (|| {
        if let Some(expected) = focus {
            if checked_focus(&conn)? != expected { return Err(PlatformError::failed(Capability::AutoPaste)); }
        }
        let keys = paste_keys(&conn, chord)
            .map_err(|reason| PlatformError::unsupported(Capability::AutoPaste, reason))?;
        let mut requests = Vec::new();
        let mut failed = false;
        for (kind,key) in keys.iter().map(|&key|(2,key)).chain(keys.iter().rev().map(|&key|(3,key))) {
            match conn.xtest_fake_input(kind, key, 0, 0, 0, 0, 0) {
                Ok(request) => requests.push((kind, key, request)),
                Err(_) => {
                    failed = true;
                    break;
                }
            }
        }
        // Queue both releases before the first roundtrip, including error replies.
        let mut owned = Vec::new();
        for (kind, key, request) in requests {
            match request.check() {
                Ok(()) if kind == 2 => owned.push(key),
                Ok(()) => owned.retain(|pressed| *pressed != key),
                Err(_) => failed = true,
            }
        }
        if failed {
            for key in owned.into_iter().rev() {
                if let Ok(request) = conn.xtest_fake_input(3, key, 0, 0, 0, 0, 0) {
                    let _ = request.check();
                }
            }
            let _ = conn.flush();
            return Err(PlatformError::failed(Capability::AutoPaste));
        }
        Ok(())
    })();
    let ungrab = conn
        .ungrab_server()
        .map_err(|_| PlatformError::failed(Capability::AutoPaste))?
        .check()
        .map_err(|_| PlatformError::failed(Capability::AutoPaste));
    result.and(ungrab)
}

#[cfg(test)]
mod tests {
    use super::*;
    use x11rb::protocol::{xproto::ModMask, Event};

    fn lookup_symbol(key: u8, state: u16) -> u64 {
        // An independent Xlib oracle is loaded only by this opt-in native test.
        // No test or production binary gains a mandatory libX11 dependency.
        unsafe {
            type Open = unsafe extern "C" fn(*const std::ffi::c_char) -> *mut std::ffi::c_void;
            type Close = unsafe extern "C" fn(*mut std::ffi::c_void) -> std::ffi::c_int;
            type Lookup = unsafe extern "C" fn(
                *mut std::ffi::c_void,
                u8,
                u32,
                *mut u32,
                *mut std::ffi::c_ulong,
            ) -> std::ffi::c_int;
            let library = libc::dlopen(c"libX11.so.6".as_ptr(), libc::RTLD_NOW | libc::RTLD_LOCAL);
            assert!(!library.is_null());
            let open = libc::dlsym(library, c"XOpenDisplay".as_ptr());
            let close = libc::dlsym(library, c"XCloseDisplay".as_ptr());
            let lookup = libc::dlsym(library, c"XkbLookupKeySym".as_ptr());
            if open.is_null() || close.is_null() || lookup.is_null() {
                libc::dlclose(library);
                panic!("Native test requires the Xlib XKB lookup functions");
            }
            let open: Open = std::mem::transmute(open);
            let close: Close = std::mem::transmute(close);
            let lookup: Lookup = std::mem::transmute(lookup);
            let display = open(std::ptr::null());
            if display.is_null() {
                libc::dlclose(library);
                panic!("Native test Xlib could not connect to its private display");
            }
            let (mut modifiers, mut symbol) = (0, 0);
            let found = lookup(display, key, state.into(), &mut modifiers, &mut symbol);
            close(display);
            libc::dlclose(library);
            assert_ne!(found, 0);
            symbol as u64
        }
    }

    fn receive_keys(
        conn: &x11rb::rust_connection::RustConnection,
        count: usize,
    ) -> Vec<(u8, u8, u16)> {
        let mut received = Vec::new();
        let deadline = std::time::Instant::now()
            + std::time::Duration::from_millis(if count == 0 { 50 } else { 2000 });
        while std::time::Instant::now() < deadline && (count == 0 || received.len() < count) {
            match conn.poll_for_event().unwrap() {
                Some(Event::KeyPress(event)) => {
                    received.push((2, event.detail, event.state.into()))
                }
                Some(Event::KeyRelease(event)) => {
                    received.push((3, event.detail, event.state.into()))
                }
                _ => std::thread::sleep(std::time::Duration::from_millis(2)),
            }
        }
        received
    }

    fn assert_actual_control_v(conn: &x11rb::rust_connection::RustConnection) {
        assert!(receive_keys(conn, 0).is_empty());
        assert!(paste_probe().is_available());
        paste().unwrap();
        let received = receive_keys(conn, 4);
        assert_eq!(received.len(), 4);
        assert_eq!(
            received.iter().map(|event| event.0).collect::<Vec<_>>(),
            [2, 2, 3, 3]
        );
        for event in [received[0], received[3]] {
            assert!(matches!(lookup_symbol(event.1, event.2), 0xffe3 | 0xffe4));
        }
        for event in [received[1], received[2]] {
            assert_eq!(
                lookup_symbol(event.1, event.2),
                0x76,
                "actual shortcut must be Ctrl+v, never Ctrl+x"
            );
            assert_eq!(event.2 & 0xff, u16::from(ModMask::CONTROL));
        }
        idle_keyboard(conn).unwrap();
    }

    fn assert_unsupported_without_input(conn: &x11rb::rust_connection::RustConnection) {
        assert!(receive_keys(conn, 0).is_empty());
        let before = conn
            .xkb_get_state(xkb::ID::USE_CORE_KBD.into())
            .unwrap()
            .reply()
            .unwrap();
        let keys = conn.query_keymap().unwrap().reply().unwrap().keys;
        assert!(!paste_probe().is_available());
        assert!(paste().is_err());
        let after = conn
            .xkb_get_state(xkb::ID::USE_CORE_KBD.into())
            .unwrap()
            .reply()
            .unwrap();
        assert_eq!(
            (
                before.group,
                before.mods,
                before.base_mods,
                before.latched_mods,
                before.locked_mods
            ),
            (
                after.group,
                after.mods,
                after.base_mods,
                after.latched_mods,
                after.locked_mods
            )
        );
        assert_eq!(conn.query_keymap().unwrap().reply().unwrap().keys, keys);
        assert!(receive_keys(conn, 0).is_empty());
    }

    fn fixture_keymap(
        conn: &x11rb::rust_connection::RustConnection,
        v_in_group_one: bool,
        control_modifier: bool,
        control_selects_x: bool,
    ) {
        conn.change_keyboard_mapping(1, 24, 4, &[0x78, 0x58, 0x76, 0x56])
            .unwrap()
            .check()
            .unwrap();
        let symbols = if control_selects_x {
            [0x76, 0x78, 0x78, 0x58]
        } else if v_in_group_one {
            [0x76, 0x56, 0x78, 0x58]
        } else {
            [0x78, 0x58, 0x78, 0x58]
        };
        conn.change_keyboard_mapping(1, 55, 4, &symbols)
            .unwrap()
            .check()
            .unwrap();
        let mapping = conn.get_modifier_mapping().unwrap().reply().unwrap();
        let width = mapping.keycodes.len() / 8;
        let mut modifiers = mapping.keycodes;
        for key in &mut modifiers {
            if matches!(*key, 37 | 105) {
                *key = 0;
            }
        }
        modifiers[2 * width..3 * width].fill(0);
        let row = if control_modifier { 2 } else { 3 };
        let start = row * width;
        let slot = modifiers[start..start + width]
            .iter()
            .position(|key| *key == 0)
            .unwrap_or(0);
        modifiers[start + slot] = 37;
        assert_eq!(
            conn.set_modifier_mapping(&modifiers)
                .unwrap()
                .reply()
                .unwrap()
                .status,
            x11rb::protocol::xproto::MappingStatus::SUCCESS
        );
        if control_selects_x {
            let map = conn
                .xkb_get_map(
                    xkb::ID::USE_CORE_KBD.into(),
                    xkb::MapPart::KEY_TYPES,
                    xkb::MapPart::KEY_SYMS,
                    0,
                    0,
                    55,
                    1,
                    0,
                    0,
                    0,
                    0,
                    xkb::VMod::default(),
                    0,
                    0,
                    0,
                    0,
                    0,
                    0,
                )
                .unwrap()
                .reply()
                .unwrap();
            let kind = map.map.syms_rtrn.as_ref().unwrap()[0].kt_index[0];
            let values = xkb::SetMapAux {
                types: Some(vec![xkb::SetKeyType {
                    mask: ModMask::CONTROL,
                    real_mods: ModMask::CONTROL,
                    virtual_mods: xkb::VMod::default(),
                    num_levels: 2,
                    preserve: false,
                    entries: vec![xkb::KTSetMapEntry {
                        level: 1,
                        real_mods: ModMask::CONTROL,
                        virtual_mods: xkb::VMod::default(),
                    }],
                    preserve_entries: vec![],
                }]),
                ..Default::default()
            };
            conn.xkb_set_map(
                xkb::ID::USE_CORE_KBD.into(),
                xkb::SetMapFlags::default(),
                map.min_key_code,
                map.max_key_code,
                kind,
                1,
                0,
                0,
                0,
                0,
                0,
                0,
                0,
                0,
                0,
                0,
                0,
                0,
                0,
                0,
                0,
                0,
                0,
                0,
                xkb::VMod::default(),
                &values,
            )
            .unwrap()
            .check()
            .unwrap();
        }
    }

    #[test]
    #[ignore = "requires isolated Xvfb and a private runtime"]
    fn isolated_x11_ports_probe_source_and_explicit_paste() {
        use base64::Engine;
        use std::io::{BufRead, BufReader};
        use std::process::{Command, Stdio};
        use x11rb::{
            protocol::xproto::{CreateWindowAux, EventMask, InputFocus, PropMode, WindowClass},
            wrapper::ConnectionExt as _,
        };
        let runtime = crate::native_test::private_x11("DEZIRCLIP_RUN_LINUX_CLIPBOARD_SMOKE_TESTS");
        let (conn, screen) = connection().unwrap();
        if std::env::var_os("DZC_X11_HIDDEN_OWNER_CHILD").is_some() {
            use std::io::{Read, Write};
            let owner = conn.generate_id().unwrap();
            conn.create_window(0, owner, conn.setup().roots[screen].root, 0, 0, 1, 1,
                0, WindowClass::INPUT_OUTPUT, 0, &CreateWindowAux::new()).unwrap().check().unwrap();
            let atom = conn.intern_atom(false, b"CLIPBOARD").unwrap().reply().unwrap().atom;
            conn.set_selection_owner(owner, atom, x11rb::CURRENT_TIME).unwrap().check().unwrap();
            assert_eq!(conn.get_selection_owner(atom).unwrap().reply().unwrap().owner, owner);
            println!("fixture-ready");
            std::io::stdout().flush().unwrap();
            assert_eq!(std::io::stdin().read(&mut [0]).unwrap(), 0);
            return;
        }
        assert!(
            conn.xkb_use_extension(1, 0)
                .unwrap()
                .reply()
                .unwrap()
                .supported
        );
        let root = conn.setup().roots[screen].root;
        let window = conn.generate_id().unwrap();
        conn.create_window(
            0,
            window,
            root,
            0,
            0,
            80,
            80,
            0,
            WindowClass::INPUT_OUTPUT,
            0,
            &CreateWindowAux::new().event_mask(EventMask::KEY_PRESS | EventMask::KEY_RELEASE),
        )
        .unwrap()
        .check()
        .unwrap();
        let active = conn
            .intern_atom(false, b"_NET_ACTIVE_WINDOW")
            .unwrap()
            .reply()
            .unwrap()
            .atom;
        let pid = conn
            .intern_atom(false, b"_NET_WM_PID")
            .unwrap()
            .reply()
            .unwrap()
            .atom;
        conn.change_property32(PropMode::REPLACE, root, active, AtomEnum::WINDOW, &[window])
            .unwrap()
            .check()
            .unwrap();
        conn.change_property32(
            PropMode::REPLACE,
            window,
            pid,
            AtomEnum::CARDINAL,
            &[std::process::id()],
        )
        .unwrap()
        .check()
        .unwrap();
        conn.map_window(window).unwrap().check().unwrap();
        conn.set_input_focus(InputFocus::PARENT, window, 0u32)
            .unwrap()
            .check()
            .unwrap();
        assert!(clipboard_probe().is_available());
        assert!(source_probe().is_available());
        let controls = conn
            .xkb_get_controls(xkb::ID::USE_CORE_KBD.into())
            .unwrap()
            .reply()
            .unwrap();
        eprintln!(
            "native XKB controls={:#x}, internal={:#x}, timeout={}",
            u32::from(controls.enabled_controls),
            u16::from(controls.internal_mods_mask),
            controls.access_x_timeout
        );
        assert!(paste_probe().is_available());
        let identity = source().unwrap();
        assert_eq!(identity.resolution, SourceResolution::ActiveWindow);
        assert!(identity.process_path.is_some());
        // The other client owns a hidden window with no _NET_WM_PID or WM_CLASS.
        let mut clipboard_client = Command::new(std::env::current_exe().unwrap())
            .args(["--ignored", "--exact", "runtime::x11::tests::isolated_x11_ports_probe_source_and_explicit_paste", "--nocapture"])
            .env("DZC_X11_HIDDEN_OWNER_CHILD", "1")
            .stdin(Stdio::piped())
            .stdout(Stdio::piped())
            .spawn()
            .unwrap();
        let mut output = BufReader::new(clipboard_client.stdout.take().unwrap());
        let mut ready = String::new();
        loop {
            ready.clear();
            assert_ne!(output.read_line(&mut ready).unwrap(), 0, "owner child exited");
            if ready.trim_end().ends_with("fixture-ready") { break; }
        }
        let identity = source().unwrap();
        assert_eq!(identity.resolution, SourceResolution::ClipboardOwner);
        let executable = std::fs::read_link(format!("/proc/{}/exe", clipboard_client.id())).unwrap();
        assert_eq!(identity.process_path.as_deref(), executable.to_str());
        let data = dirs::data_dir().unwrap();
        assert!(data.starts_with(runtime));
        let applications = data.join("applications");
        let icons = data.join("icons/hicolor/48x48@2/apps");
        std::fs::create_dir_all(&applications).unwrap();
        std::fs::create_dir_all(&icons).unwrap();
        let icon = "dezirclip-x11-clipboard-owner-fixture";
        let svg = r#"<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><rect width="16" height="16"/></svg>"#;
        std::fs::write(icons.join(format!("{icon}.svg")), svg).unwrap();
        std::fs::write(applications.join(format!("{icon}.desktop")),
            format!("[Desktop Entry]\nType=Application\nName=Clipboard Fixture\nExec=\"{}\"\nIcon={icon}\n", executable.display())).unwrap();
        assert_eq!(
            crate::apps::history_source_app_icon(identity.process_path.as_deref(), identity.app_name.as_deref()).unwrap(),
            Some(format!("data:image/svg+xml;base64,{}", base64::engine::general_purpose::STANDARD.encode(svg))),
        );
        conn.delete_property(root, active).unwrap().check().unwrap();
        assert!(source_probe().is_available(), "a known selection owner requires no active window");
        drop(clipboard_client.stdin.take());
        assert!(clipboard_client.wait().unwrap().success());
        conn.change_property32(PropMode::REPLACE, root, active, AtomEnum::WINDOW, &[window])
            .unwrap().check().unwrap();
        assert_eq!(source().unwrap().resolution, SourceResolution::ActiveWindow);
        assert_actual_control_v(&conn);
        eprintln!("verified default keymap: actual Control+v and no held keys after delivery");

        // Lower keycode 24 has [x,X,v,V]. Only 55 is v in the active group.
        fixture_keymap(&conn, true, true, false);
        assert_eq!(lookup_symbol(24, u16::from(ModMask::CONTROL)), 0x78);
        assert_eq!(
            lookup_symbol(24, u16::from(ModMask::CONTROL) | (1 << 13)),
            0x76
        );
        assert_eq!(lookup_symbol(55, u16::from(ModMask::CONTROL)), 0x76);
        assert_actual_control_v(&conn);
        eprintln!("verified remapped [x,X,v,V]: independent Xlib oracle observed Control+v, not Control+x");

        conn.xkb_latch_lock_state(
            xkb::ID::USE_CORE_KBD.into(),
            ModMask::default(),
            ModMask::default(),
            true,
            xkb::Group::M2,
            ModMask::default(),
            false,
            0,
        )
        .unwrap()
        .check()
        .unwrap();
        assert_eq!(
            conn.xkb_get_state(xkb::ID::USE_CORE_KBD.into())
                .unwrap()
                .reply()
                .unwrap()
                .group,
            xkb::Group::M2
        );
        assert_unsupported_without_input(&conn);
        eprintln!(
            "verified active group two: Unsupported without changing group or injecting keys"
        );
        conn.xkb_latch_lock_state(
            xkb::ID::USE_CORE_KBD.into(),
            ModMask::default(),
            ModMask::default(),
            true,
            xkb::Group::M1,
            ModMask::default(),
            false,
            0,
        )
        .unwrap()
        .check()
        .unwrap();

        for held in [50, 55] {
            conn.xtest_fake_input(2, held, 0, 0, 0, 0, 0)
                .unwrap()
                .check()
                .unwrap();
            assert_eq!(receive_keys(&conn, 1)[0].1, held);
            assert_unsupported_without_input(&conn);
            eprintln!(
                "verified held fixture key {held}: Unsupported without releasing the held key"
            );
            conn.xtest_fake_input(3, held, 0, 0, 0, 0, 0)
                .unwrap()
                .check()
                .unwrap();
            assert_eq!(receive_keys(&conn, 1)[0].1, held);
        }

        fixture_keymap(&conn, false, true, false);
        assert_unsupported_without_input(&conn);
        eprintln!("verified no v in current group: Unsupported without input");
        fixture_keymap(&conn, true, false, false);
        assert_unsupported_without_input(&conn);
        eprintln!("verified Control key remapped to Mod1: Unsupported without input");
        fixture_keymap(&conn, true, true, true);
        assert_eq!(lookup_symbol(55, u16::from(ModMask::CONTROL)), 0x78);
        assert_unsupported_without_input(&conn);
        eprintln!("verified Control-dependent key type actually translates to x: Unsupported without input");

        conn.delete_property(root, active).unwrap().check().unwrap();
        conn.destroy_window(window).unwrap().check().unwrap();
    }
}
