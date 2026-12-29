"""Desktop startup assertions run inside the private Wayland test session."""

import base64
import faulthandler
from itertools import islice
import json
import os
from pathlib import Path
import re
import select
import signal
import sqlite3
import struct
import subprocess
import sys
import threading
import time
import zlib

import gi

gi.require_version("Atspi", "2.0")
from gi.repository import Atspi, Gio, GLib

FIXTURE = Path("/fixture")
MARKER = "Private Wayland desktop history sample"
NATIVE_ACTION_ROLES = {
    Atspi.Role.CHECK_BOX, Atspi.Role.COMBO_BOX, Atspi.Role.LIST_ITEM,
    Atspi.Role.MENU_ITEM, Atspi.Role.PAGE_TAB, Atspi.Role.PUSH_BUTTON, Atspi.Role.RADIO_BUTTON,
    Atspi.Role.TOGGLE_BUTTON,
}
# The resident and its main child write WAYLAND_DEBUG to the same stream.
# A sibling line can interrupt the namespace after both IDs are complete.
LAYER_SURFACE = re.compile(
    r"zwlr_layer_shell_v1[@#]\d+\.get_layer_surface\(new id "
    r"(zwlr_layer_surface_v1[@#]\d+), (wl_surface[@#]\d+), [^\n]*?, \"([^\"\n\[]+)(?:\"\)|(?=\[\d+\.))"
)
SURFACE_EVENT = re.compile(r"(wl_surface[@#]\d+|zwlr_layer_surface_v1[@#]\d+)\.(attach|commit|destroy)\(([^)]*)\)")


def children(node):
    try:
        count = node.get_child_count()
    except GLib.Error:
        return
    for index in range(count):
        try:
            child = node.get_child_at_index(index)
        except GLib.Error:
            # A retired popup must not hide live siblings later in the tree.
            continue
        if child is not None:
            yield child


def descendants(node):
    for child in children(node):
        yield child
        yield from descendants(child)


def native_component(node):
    if "Component" not in node.get_interfaces():
        return False
    try:
        return os.readlink(f"/proc/{node.get_application().get_process_id()}/exe") == str(FIXTURE / "dzc-desktop")
    except OSError:
        return False


def actionable(node):
    return "Action" in node.get_interfaces() or (node.get_role() in NATIVE_ACTION_ROLES and native_component(node))


def visible_control(label, *, exact=False, include_offscreen=False, role=None, root=None, limit=None):
    nodes = descendants(root if root is not None else Atspi.get_desktop(0))
    for node in islice(nodes, limit):
        try:
            if not include_offscreen and not node.get_state_set().contains(Atspi.StateType.SHOWING):
                continue
            if role is not None and node.get_role() != role:
                continue
            name = node.get_name()
            if exact:
                if name == label and actionable(node):
                    return node
            else:
                if label in (name or ""):
                    return node
                if "Text" in node.get_interfaces() and label in (Atspi.Text.get_text(node, 0, 500) or ""):
                    return node
        except GLib.Error:
            continue
    return None


def main_window():
    return compositor_window("DezirClip")


def compositor_window(title):
    tree = json.loads(subprocess.check_output(
        ["/fixture/swaymsg", "-t", "get_tree", "-r"], timeout=4))
    pending = [tree]
    while pending:
        node = pending.pop()
        if node.get("name") == title and node.get("app_id") and node.get("pid"):
            return node
        pending.extend(node.get("nodes", []))
        pending.extend(node.get("floating_nodes", []))
    return None


def mapped_layer_roles(log):
    surfaces, pending, mapped = {}, {}, {}
    for line in log.read_text(errors="replace").splitlines():
        if layer := LAYER_SURFACE.search(line):
            role, surface, namespace = layer.groups()
            surfaces[surface] = (role, namespace)
        if event := SURFACE_EVENT.search(line):
            object_id, action, args = event.groups()
            if action == "destroy":
                for surface in (surface for surface, (role, _) in list(surfaces.items())
                                if object_id in (surface, role)):
                    surfaces.pop(surface)
                    pending.pop(surface, None)
                    mapped.pop(surface, None)
            elif object_id in surfaces and action == "attach":
                pending[object_id] = args.startswith("wl_buffer")
            elif object_id in pending and action == "commit":
                mapped[object_id] = pending.pop(object_id)
    return [surfaces[surface] for surface, visible in mapped.items() if visible]


def mapped_layers(log):
    return [namespace for _, namespace in mapped_layer_roles(log)]


def native_history_mapped(trace):
    # The full-output pointer probe uses the same namespace and may even
    # reuse the same object ID as the next history surface. Only inspect
    # requests from the current mapping, after a buffer has been committed.
    roles = mapped_layer_roles(trace)
    if not roles:
        return main_window() is not None
    if len(roles) != 1:
        return False
    role, namespace = roles[0]
    if namespace != "DezirClip MyGo":
        return False
    log = trace.read_text(errors="replace")
    mapping = next((m for m in reversed(list(LAYER_SURFACE.finditer(log))) if m[1] == role), None)
    if mapping is None:
        return False
    anchors = re.findall(re.escape(role) + r"\.set_anchor\((\d+)\)", log[mapping.end():])
    return bool(anchors) and anchors[-1] != "15"


def history_surface(log):
    row = visible_control(MARKER)
    if row is None:
        return None
    layers = mapped_layers(log)
    toplevel = main_window()
    if len(layers) == 1 and toplevel is None:
        renderer = row.get_application().get_process_id()
        if renderer > 0:
            return {"pid": renderer, "app_id": None, "surface_role": "layer-shell", "layer_namespace": layers[0]}
    if toplevel and not layers:
        return {"pid": toplevel["pid"], "app_id": toplevel["app_id"], "surface_role": "xdg-toplevel"}
    return None


def connect_accessibility(*, live_tree=False):
    Atspi.init()
    desktop = Atspi.get_desktop(0)
    if desktop is None:
        raise RuntimeError("The private accessibility registry is unavailable")
    if live_tree:
        # GTK removes the last visible layer on Hide and reuses its renderer.
        # libatspi can dispose the cached application on a child removal.
        # Disable caching *before* requesting children, including on the
        # registry root. Clearing an already disposed app cannot revive it.
        desktop.set_cache_mask(Atspi.Cache.NONE)
        desktop.clear_cache()
        for app in children(desktop):
            app.set_cache_mask(Atspi.Cache.NONE)
            app.clear_cache()


def wait(process, condition, description, *, accessibility=True):
    deadline = time.monotonic() + 15
    context = GLib.MainContext.default()
    while time.monotonic() < deadline:
        # A busy GTK accessibility bus must not starve the probe or its deadline.
        for _ in range(64):
            if not context.pending():
                break
            context.iteration(False)
        if process is not None and process.poll() is not None:
            raise RuntimeError(f"{description}: desktop exited with {process.returncode}")
        result = condition()
        if result:
            return result
        if not accessibility:
            time.sleep(.05)
            continue
        # A probe or retired surface can leave an empty cached children list
        # even for a newly presented window. Refresh only after a missed poll.
        for app in children(Atspi.get_desktop(0)):
            try:
                app.clear_cache()
            except GLib.Error as error:
                if not retired_accessible(error):
                    raise
        time.sleep(.1)
    if not accessibility:
        raise RuntimeError(description)
    controls = [(node.get_role_name(), node.get_name()) for node in descendants(Atspi.get_desktop(0))
                if node.get_state_set().contains(Atspi.StateType.SHOWING) and node.get_name()]
    raise RuntimeError(f"{description}; visible controls: {controls[:50]}")


def wait_for_tray(resident, tray_items, executable):
    # This session-bus registration precedes the native pointer probe. A
    # cache refresh in wait() would implicitly initialize libatspi here,
    # even in the parent that must first observe the reopened window.
    return wait(resident, lambda: tray_items, f"{executable} did not register with the test tray",
                accessibility=False)


def register_tray_host():
    bus = Gio.bus_get_sync(Gio.BusType.SESSION, None)
    interface = "org.kde.StatusNotifierWatcher"
    info = Gio.DBusNodeInfo.new_for_xml(f"""
        <node><interface name="{interface}">
          <method name="RegisterStatusNotifierItem"><arg type="s" direction="in"/></method>
          <property name="IsStatusNotifierHostRegistered" type="b" access="read"/>
        </interface></node>
    """)
    items = []

    def register(_conn, _source, _path, _interface, _method, params, request):
        items.append(params.unpack()[0])
        request.return_value(None)

    if not bus.register_object("/StatusNotifierWatcher", info.interfaces[0], register,
                               lambda *_: GLib.Variant("b", True), None):
        raise RuntimeError("Could not export the private tray watcher")
    reply = bus.call_sync("org.freedesktop.DBus", "/org/freedesktop/DBus", "org.freedesktop.DBus",
                          "RequestName", GLib.Variant("(su)", (interface, 4)),
                          None, Gio.DBusCallFlags.NONE, 2000, None)
    if reply.unpack() != (1,):
        raise RuntimeError("Could not become the private tray watcher")
    return bus, items


class ShortcutPortal:
    path = "/org/freedesktop/portal/desktop"
    interface = "org.freedesktop.portal.GlobalShortcuts"

    def __init__(self):
        self.bus = Gio.bus_get_sync(Gio.BusType.SESSION, None)
        self.sessions = {}
        self.session_objects = {}
        self.info = Gio.DBusNodeInfo.new_for_xml(f"""
          <node>
            <interface name="{self.interface}">
              <method name="CreateSession"><arg type="a{{sv}}" direction="in"/><arg type="o" direction="out"/></method>
              <method name="BindShortcuts"><arg type="o" direction="in"/><arg type="a(sa{{sv}})" direction="in"/>
                <arg type="s" direction="in"/><arg type="a{{sv}}" direction="in"/><arg type="o" direction="out"/></method>
              <property name="version" type="u" access="read"/>
              <signal name="Activated"><arg type="o"/><arg type="s"/><arg type="t"/><arg type="a{{sv}}"/></signal>
            </interface>
            <interface name="org.freedesktop.portal.Session"><method name="Close"/><signal name="Closed"/></interface>
          </node>
        """)
        assert self.bus.register_object(self.path, self.info.interfaces[0], self.request,
                                        lambda *_: GLib.Variant("u", 1), None)
        reply = self.bus.call_sync("org.freedesktop.DBus", "/org/freedesktop/DBus", "org.freedesktop.DBus",
                                   "RequestName", GLib.Variant("(su)", ("org.freedesktop.portal.Desktop", 4)),
                                   None, Gio.DBusCallFlags.NONE, 2000, None)
        assert reply.unpack() == (1,)

    def request(self, _bus, sender, _path, _interface, method, params, request):
        args = params.unpack()
        owner = sender[1:].replace(".", "_")
        path = f"{self.path}/request/{owner}/{args[-1]['handle_token']}"
        if method == "CreateSession":
            session = f"{self.path}/session/{owner}/{args[-1]['session_handle_token']}"

            def close(_conn, _sender, _path, _interface, _method, _params, pending):
                self.sessions.pop(session, None)
                self.bus.emit_signal(sender, session, "org.freedesktop.portal.Session", "Closed", None)
                pending.return_value(None)
                self.bus.unregister_object(self.session_objects.pop(session))

            registration = self.bus.register_object(session, self.info.interfaces[1], close, None, None)
            assert registration
            self.session_objects[session] = registration
            result = {"session_handle": GLib.Variant("s", session)}
        else:
            session, shortcuts = args[:2]
            self.sessions[session] = (sender, {options["preferred_trigger"].lower(): ident
                                               for ident, options in shortcuts})
            result = {"shortcuts": GLib.Variant("a(sa{sv})", [
                (ident, {"trigger_description": GLib.Variant("s", options["preferred_trigger"])})
                for ident, options in shortcuts
            ])}
        request.return_value(GLib.Variant("(o)", (path,)))

        def respond(*_):
            self.bus.emit_signal(sender, path, "org.freedesktop.portal.Request", "Response",
                                 GLib.Variant("(ua{sv})", (0, result)))
            return False

        delivery = GLib.timeout_source_new(20)
        delivery.set_callback(respond)
        delivery.attach(GLib.MainContext.get_thread_default())

    def binding(self, chord, pid):
        for path, (sender, keys) in reversed(list(self.sessions.items())):
            if chord not in keys:
                continue
            try:
                owner = self.bus.call_sync("org.freedesktop.DBus", "/org/freedesktop/DBus",
                                           "org.freedesktop.DBus", "GetConnectionUnixProcessID",
                                           GLib.Variant("(s)", (sender,)), None, Gio.DBusCallFlags.NONE, 1000, None)
            except GLib.Error:
                continue
            if owner.unpack() == (pid,):
                return path, sender, keys[chord]
        return None

    def activate(self, binding):
        session, sender, key = binding
        self.bus.emit_signal(sender, self.path, self.interface, "Activated",
                             GLib.Variant("(osta{sv})", (session, key, 1000, {})))

def start_portal(create):
    # GTK can synchronously query the portal while the test waits for an
    # accessibility action. Dispatch portal replies on a separate context.
    ready, ports = threading.Event(), []

    def serve():
        context = GLib.MainContext()
        context.push_thread_default()
        ports.append(create())
        ready.set()
        GLib.MainLoop.new(context, False).run()

    threading.Thread(target=serve, daemon=True).start()
    assert ready.wait(5), "Private desktop portal did not start"
    return ports[0]


def activate_row(label):
    for node in descendants(Atspi.get_desktop(0)):
        if not node.get_state_set().contains(Atspi.StateType.SHOWING):
            continue
        name, interfaces = node.get_name(), node.get_interfaces()
        if name != label and ("Text" not in interfaces or Atspi.Text.get_text(node, 0, 500) != label):
            continue
        while node is not None and node.get_role() not in (Atspi.Role.APPLICATION, Atspi.Role.FRAME, Atspi.Role.LANDMARK):
            if "Action" in node.get_interfaces():
                for index in range(Atspi.Action.get_n_actions(node)):
                    action = Atspi.Action.get_action_name(node, index)
                    if action in ("activate", "click", "press", "") and Atspi.Action.do_action(node, index):
                        return True
            node = node.get_parent()
    return False


def set_general_toggle(resident, executable, database, key, label, enabled, trace, pointer):
    def activate(label, *, include_offscreen=False):
        control = wait(resident, lambda: visible_control(label, exact=True, include_offscreen=include_offscreen),
                       f"{executable} did not show {label}")
        if not activate_control(control, trace, pointer):
            raise RuntimeError(f"{executable} did not activate {label}")

    def saved(expected):
        with sqlite3.connect(database) as db:
            return db.execute("SELECT value FROM settings WHERE key=?", (key,)).fetchone() == (expected,)

    activate("Settings")
    if not visible_control(label, exact=True, include_offscreen=True):
        activate("General Settings" if executable == "dezirclip" else "General")
    wait(resident, lambda: visible_control(label, exact=True, include_offscreen=True),
         f"{executable} did not expose the supported {label} setting")
    value = str(enabled).lower()
    if not saved(value):
        activate(label, include_offscreen=True)
        wait(resident, lambda: saved(value), f"{executable} did not save {label} as {value}")
    for label in ("Silent Start", "Restart as Admin"):
        if visible_control(label, exact=True, include_offscreen=True):
            raise RuntimeError(f"{executable} exposed {label} in native Wayland")
    activate("Close" if executable == "dezirclip" else "Back")
    wait(resident, lambda: visible_control(MARKER), f"{executable} did not return to the history from Settings")


def set_docking_setting(resident, executable, database, enabled, trace, pointer):
    set_general_toggle(resident, executable, database, "app.edge_docking", "Edge Docking", enabled, trace, pointer)


def check_tag_copy(resident, executable, trace, pointer, env, text):
    tauri = executable == "dezirclip"
    toolbar = wait(resident, lambda: visible_control("Tag Manager" if tauri else "Tags", exact=True,
                                                     role=Atspi.Role.PUSH_BUTTON),
                   f"{executable} has no tag library command")
    if not activate_control(toolbar, trace, pointer):
        raise RuntimeError(f"{executable} did not accept the tag library action")
    search_label = "Search this tag's contents" if tauri else "Search tagged entries"
    wait(resident, lambda: visible_control(search_label), f"{executable} did not open the tag library")
    row = wait(resident, lambda: not visible_control(MARKER) and history_row(text),
               f"{executable} did not select the first tag and show its history")
    if tauri:
        if not activate_row(text):
            raise RuntimeError(f"{executable} did not accept the tagged row action")
    elif not click_native_control(row, trace, pointer):
        raise RuntimeError("MyGo did not accept the tagged row click")

    def copied():
        result = subprocess.run(
            ["/fixture/dzc", "clipboard", "read", "--mime", "text/plain;charset=utf-8"],
            env=env, capture_output=True, timeout=4,
        )
        return result.returncode == 0 and result.stdout.decode() == text

    wait(resident, copied, f"{executable} did not copy the tag row into the native Wayland clipboard")
    notice = "Copied. Paste manually in the destination app."
    wait(resident, lambda: visible_control(text) and visible_control(notice),
         f"{executable} did not retain the tag and show the copy confirmation")


def privacy_session_state(database):
    with sqlite3.connect(database) as connection:
        return connection.execute(
            "SELECT session_enabled, privacy_epoch FROM privacy_runtime_state WHERE singleton=1"
        ).fetchone()


def check_privacy_session(resident, executable, database, trace, pointer, portal):
    def control(label, *, role=None, include_offscreen=False):
        return wait(resident, lambda: visible_control(label, exact=True, include_offscreen=include_offscreen, role=role),
                    f"{executable} did not expose {label}")

    def press(label, *, include_offscreen=False):
        if not activate_control(control(label, include_offscreen=include_offscreen), trace, pointer):
            raise RuntimeError(f"{executable} did not activate {label}")

    def transitioned(active, after):
        enabled, epoch = privacy_session_state(database)
        return epoch if enabled == active and epoch > after else None

    active, before = privacy_session_state(database)
    if active:
        raise RuntimeError(f"{executable} started the test with privacy enabled")
    press("Settings")
    press("Privacy", include_offscreen=True)
    if portal is None:
        command = "dezirclip" if executable == "dezirclip" else "dezirclip-mygo"
        wait(resident, lambda: visible_control(f"{command} --toggle-privacy", include_offscreen=True),
             f"{executable} did not expose the desktop shortcut command in Privacy")
    else:
        control("Toggle privacy session shortcut", include_offscreen=True)
    def privacy_switch():
        toggle = visible_control("Privacy session", exact=True, role=Atspi.Role.CHECK_BOX)
        if toggle is not None and toggle.get_state_set().contains(Atspi.StateType.SENSITIVE):
            return toggle
        return None

    toggle = wait(resident, privacy_switch, f"{executable} did not expose the enabled privacy switch")
    if not activate_control(toggle, trace, pointer):
        raise RuntimeError(f"{executable} did not accept the privacy switch action")

    def started_epoch():
        if visible_control("The operation could not be confirmed.", include_offscreen=True):
            raise RuntimeError(f"{executable} reported that the privacy switch failed")
        return transitioned(1, before)

    started = wait(resident, started_epoch, f"{executable} did not start a privacy session")
    if executable == "dzc-desktop":
        # The database commits the new privacy epoch before the renderer
        # retires its old controls. Wait for the new switch and toolbar.
        def private_view_ready():
            current = privacy_switch()
            return current is not None and current.get_state_set().contains(Atspi.StateType.CHECKED)

        wait(resident, private_view_ready, "Privacy did not show the committed session")
        activate_mapped_native(resident, "Back", trace, pointer)
        activate_mapped_native(resident, "End privacy session", trace, pointer)
    else:
        press("Close")
        press("End privacy session")
    ended = wait(resident, lambda: transitioned(0, started), f"{executable} did not end the session from the main window")
    wait(resident, lambda: visible_control(MARKER) and not visible_control("End privacy session", exact=True),
         f"{executable} did not return to ordinary history after ending privacy")
    return {"before": before, "started": started, "ended": ended}



def check_quick_copy(resident, executable, trace, pointer, env, text):
    def open_action(label):
        role = Atspi.Role.PUSH_BUTTON if executable == "dezirclip" else None
        def resolve():
            return visible_control(label, exact=True, include_offscreen=True, role=role)

        control = wait(resident, resolve, f"{executable} did not expose {label}")
        activated = activate_control(control, trace, pointer)
        if not activated and executable == "dzc-desktop" and label == "Open Quick Paste":
            activated = activate_native_keyboard(resolve, env)
        if not activated:
            raise RuntimeError(f"{executable} did not accept {label}")

    open_action("Settings")
    open_action("Clipboard")
    wait(resident, lambda: visible_control("Copy from DezirClip, then paste in the destination app.", include_offscreen=True),
         f"{executable} did not explain manual Wayland paste")
    wait(resident, lambda: visible_control("Sequential Paste Mode", include_offscreen=True),
         f"{executable} did not expose the supported Wayland sequential paste setting")
    for label in ("Use Win+V Shortcut", "Paste with Format Hotkey"):
        if visible_control(label, include_offscreen=True):
            raise RuntimeError(f"{executable} exposed unavailable Wayland setting {label}")
    if executable == "dzc-desktop" and visible_control(
            "Copy from DezirClip, then paste in the destination app.", include_offscreen=True):
        open_action("Clipboard")
    elif not visible_control("Tools", exact=True, include_offscreen=True):
        open_action("Back")
    open_action("Tools")
    open_action("Open Quick Paste")
    wait(resident, lambda: visible_control("Select an item to copy it, then paste in the target app."),
         f"{executable} did not show its copy-only Quick Paste in English")
    row = wait(resident, lambda: visible_control(text, exact=True, role=Atspi.Role.PUSH_BUTTON),
               f"{executable} did not render the actionable Quick Paste row")
    origin = None
    if native_component(row):
        # Settings can remain mapped behind the picker. Never use its origin
        # for a picker row, even while the picker is still being configured.
        origin = wait(resident, lambda: native_surface_origin(row, trace, match_size=True),
                      f"{executable} did not map a layer matching the Quick Paste frame")
    if not activate_control(row, trace, pointer, origin=origin):
        raise RuntimeError(f"{executable} did not accept the Quick Paste row")

    def copied():
        result = subprocess.run(
            ["/fixture/dzc", "clipboard", "read", "--mime", "text/plain;charset=utf-8"],
            env=env, capture_output=True, timeout=4,
        )
        return result.returncode == 0 and result.stdout.decode() == text

    wait(resident, copied, f"{executable} did not copy the Quick Paste row into native Wayland CLIPBOARD")
    wait(resident, lambda: visible_control("Select an item to copy it, then paste in the target app.") is None,
         f"{executable} did not dismiss Quick Paste after copying")


def pointer_reply(pointer, expected):
    deadline = time.monotonic() + 5
    output = bytearray()
    while time.monotonic() < deadline:
        if not select.select([pointer.stdout], [], [], max(0, deadline - time.monotonic()))[0]:
            break
        chunk = pointer.stdout.read(4096)
        if not chunk:
            break
        output.extend(chunk)
        if expected + b"\n" in output:
            return
    status = pointer.poll() if hasattr(pointer, "poll") else "owned by parent"
    raise RuntimeError(f"Virtual pointer did not report {expected}; exit status {status}")


def point_at(pointer, x, y):
    pointer.stdin.write(f"{x} {y} 1280 720\n".encode())
    pointer.stdin.flush()
    pointer_reply(pointer, b"fixture-pointer-moved")


def right_click(pointer):
    pointer.stdin.write(b"right-click\n")
    pointer.stdin.flush()
    pointer_reply(pointer, b"fixture-pointer-clicked")


def change_left_button(pointer, pressed):
    pointer.stdin.write(b"left-down\n" if pressed else b"left-up\n")
    pointer.stdin.flush()
    pointer_reply(pointer, b"fixture-pointer-button")


def move_relative(pointer, dx, dy):
    pointer.stdin.write(f"relative {dx} {dy}\n".encode())
    pointer.stdin.flush()
    pointer_reply(pointer, b"fixture-pointer-moved")


def native_surface_origin(node, trace, *, match_size=False):
    frame = node
    while frame is not None and frame.get_role() != Atspi.Role.FRAME:
        frame = frame.get_parent()
    if frame is None:
        return None
    if toplevel := compositor_window(frame.get_name()):
        return toplevel["rect"]["x"], toplevel["rect"]["y"]
    roles = mapped_layer_roles(trace)
    log = trace.read_text(errors="replace")
    layers = [box for role, _ in roles if (box := layer_geometry(log, role))]
    if len(layers) == 1 and not match_size:
        return layers[0][:2]
    rect = Atspi.Component.get_extents(frame, Atspi.CoordType.WINDOW)
    matching = [box for box in layers if box[2:] == (rect.width, rect.height)]
    return matching[0][:2] if len(matching) == 1 else None


def retired_accessible(error):
    message = str(error)
    # GTK can retire an OCR row between discovery and the application's PID
    # lookup. Reacquire the node through wait(), which also checks the resident.
    if error.domain == "atspi_error" and error.message == "Process is defunct":
        return True
    return (Gio.DBusError.get_remote_error(error) == "org.freedesktop.DBus.Error.UnknownObject"
            or "Object does not exist at path" in message
            or "The application no longer exists" in message
            or ("No such interface" in message and any(
                interface in message for interface in ("org.a11y.atspi.Component", "org.a11y.atspi.Accessible"))))


def find_native_control(pid, name, role):
    desktop = Atspi.get_desktop(0)
    for index in range(desktop.get_child_count()):
        try:
            app = desktop.get_child_at_index(index)
            if app is None or app.get_process_id() != pid:
                continue
            app.clear_cache()
            return visible_control(name, exact=True, include_offscreen=True, role=role, root=app)
        except GLib.Error as error:
            if not retired_accessible(error):
                raise
    return None


def click_native_control(node, trace, pointer, *, origin=None):
    """Use the private compositor for GTK4 virtual children without AT-SPI actions."""
    try:
        if not native_component(node):
            return False
        name, role, pid = node.get_name(), node.get_role(), node.get_application().get_process_id()
    except GLib.Error as error:
        if not retired_accessible(error):
            raise
        return False
    deadline = time.monotonic() + 8
    while time.monotonic() < deadline:
        if node is not None:
            try:
                return click_native_bounds(node, trace, pointer, origin=origin, deadline=deadline)
            except GLib.Error as error:
                if not retired_accessible(error):
                    raise
        # GTK can replace its virtual tree while the pointer settles.
        time.sleep(.1)
        node = find_native_control(pid, name, role)
    return False


def click_native_bounds(node, trace, pointer, *, origin, deadline):
    if not node.get_state_set().contains(Atspi.StateType.SENSITIVE):
        return False
    coordinates = Atspi.CoordType.WINDOW
    while time.monotonic() < deadline:
        position = origin if origin is not None else native_surface_origin(node, trace)
        if position is None:
            return False
        x, y = position
        left, top, right, bottom = max(0, -x), max(0, -y), 1280 - x, 720 - y
        bounds = Atspi.Component.get_extents(node, coordinates)
        if bounds.width <= 0 or bounds.height <= 0:
            return False
        parent = node.get_parent()
        while parent is not None and parent.get_role() != Atspi.Role.APPLICATION:
            if time.monotonic() >= deadline:
                return False
            if "Component" in parent.get_interfaces():
                clip = Atspi.Component.get_extents(parent, coordinates)
                clipped = (max(left, clip.x), max(top, clip.y),
                           min(right, clip.x + clip.width), min(bottom, clip.y + clip.height))
                if clipped[0] < clipped[2] and clipped[1] < clipped[3]:
                    left, top, right, bottom = clipped
            parent = parent.get_parent()
        x0, x1 = max(left, bounds.x), min(right, bounds.x + bounds.width)
        y0, y1 = max(top, bounds.y), min(bottom, bounds.y + bounds.height)
        if x0 >= x1:
            return False
        center_x = x + (x0 + x1) // 2
        if y1 - y0 >= min(bounds.height, 24) and top <= bounds.y + bounds.height // 2 < bottom:
            point_at(pointer, center_x, y + (y0 + y1) // 2)
            time.sleep(.08)
            fresh = Atspi.Component.get_extents(node, coordinates)
            if (fresh.x, fresh.y, fresh.width, fresh.height) != (bounds.x, bounds.y, bounds.width, bounds.height):
                continue
            change_left_button(pointer, True)
            change_left_button(pointer, False)
            return True
        # Scroll the actual enclosing viewport and acquire a fresh rectangle.
        point_at(pointer, center_x, y + (top + bottom) // 2)
        direction = -1 if bounds.y + bounds.height // 2 < (top + bottom) // 2 else 1
        pointer.stdin.write(f"scroll {direction * 3}\n".encode())
        pointer.stdin.flush()
        pointer_reply(pointer, b"fixture-pointer-scrolled")
        time.sleep(.2)
        node.clear_cache()
    return False


def activate_control(node, trace, pointer, *, origin=None):
    if "Action" in node.get_interfaces():
        return Atspi.Action.do_action(node, 0)
    return click_native_control(node, trace, pointer, origin=origin)


def activate_mapped_native(resident, label, trace, pointer, *, ring_rect=None):
    """Reacquire remapped GTK controls until one input is actually sent."""
    def try_activate():
        if ring_rect is not None and quick_ring_geometry(trace) != ring_rect:
            return False
        node = visible_control(label, exact=True)
        if node is None:
            return False
        try:
            if not node.get_state_set().contains(Atspi.StateType.SENSITIVE):
                return False
            action = "Action" in node.get_interfaces()
        except GLib.Error as error:
            if not retired_accessible(error):
                raise
            return False

        if action:
            # A dispatched action must never be replayed, even on rejection.
            if not Atspi.Action.do_action(node, 0):
                raise RuntimeError(f"Native action rejected: {label}")
            return True
        # The renderer can replace a control after we found its rectangle.
        # False means no button press was sent. Resolve the new node and
        # layer origin on the next pass, with the resident still alive.
        origin = None if ring_rect is None else ring_rect[:2]
        return click_native_control(node, trace, pointer, origin=origin)

    return wait(resident, try_activate, f"Missing mapped native action: {label}")


def activate_native_keyboard(resolve, env, *, tree=None):
    # Some controls inside scroll views can be reached by keyboard even when
    # their virtual geometry cannot identify an exposed pointer target.
    keyboard_env = {**env, "WAYLAND_DEBUG": ""}
    keyboard = subprocess.Popen(["/fixture/wtype", "-s", "45000"], env=keyboard_env)
    try:
        for _ in range(64):
            # A refresh or tab traversal can replace the original accessible.
            # Resolve the same control again before deciding to send Return.
            try:
                node = resolve()
                if node is not None:
                    if tree is None:
                        node.clear_cache()
                        focused = node.get_state_set().contains(Atspi.StateType.FOCUSED)
                    else:
                        focused = tree.state(node, Atspi.StateType.FOCUSED)
            except GLib.Error as error:
                if not retired_accessible(error):
                    raise
                node = None
            if node is None:
                time.sleep(.05)
                continue
            if focused:
                subprocess.run(["/fixture/wtype", "-s", "120", "-k", "Return", "-s", "220"],
                               env=keyboard_env, check=True, timeout=5)
                return True
            subprocess.run(["/fixture/wtype", "-s", "35", "-k", "Tab"],
                           env=keyboard_env, check=True, timeout=5)
    finally:
        keyboard.terminate()
        keyboard.wait(timeout=5)
    return False


def layer_geometry(log, role):
    mapping = next(match for match in reversed(list(LAYER_SURFACE.finditer(log))) if match[1] == role)
    events = log[mapping.end():]
    prefix = re.escape(role)
    sizes = re.findall(prefix + r"\.configure\(\d+, (\d+), (\d+)\)", events)
    if not sizes:
        return None
    width, height = map(int, sizes[-1])
    margins = re.findall(prefix + r"\.set_margin\((-?\d+), (-?\d+), (-?\d+), (-?\d+)\)", events)
    top, right, bottom, left = map(int, margins[-1]) if margins else (0, 0, 0, 0)
    anchors = re.findall(prefix + r"\.set_anchor\((\d+)\)", events)
    anchor = int(anchors[-1]) if anchors else 0
    x = left if anchor & 4 else 1280 - width - right if anchor & 8 else (1280 - width) // 2
    y = top if anchor & 1 else 720 - height - bottom if anchor & 2 else (720 - height) // 2
    return x, y, width, height


def quick_ring_geometry(trace):
    layers = mapped_layer_roles(trace)
    return layer_geometry(trace.read_text(errors="replace"), layers[0][0]) if len(layers) == 1 else None


def check_quick_ring(resident, executable, trace, pointer, env, text):
    center = (640, 360)
    full = (420, 140, 440, 440)
    # Keep the tab centered on the docked hub. Begin the return drag
    # outside the collapse button (6..36) but inside the hub (radius 52).
    length, thickness = 64, 18
    grip_offset = 44
    tab_x, tab_y = center[0] - length // 2, center[1] - length // 2
    edges = {
        "top": ((640, 12), (420, 0, 440, 224), (tab_x, 0, length, thickness), (640, grip_offset)),
        "left": ((12, 360), (0, 140, 224, 440), (0, tab_y, thickness, length), (grip_offset, 360)),
        "right": ((1268, 360), (1056, 140, 224, 440), (1280 - thickness, tab_y, thickness, length), (1280 - grip_offset, 360)),
    }

    def ring_entry():
        return visible_control(text, exact=True)

    def drag(start, end):
        point_at(pointer, *start)
        change_left_button(pointer, True)
        try:
            point_at(pointer, *end)
        finally:
            change_left_button(pointer, False)

    def expanded(rect, description):
        return wait(resident, lambda: quick_ring_geometry(trace) == rect and ring_entry(),
                    f"{executable} {description}")

    if executable == "dzc-desktop":
        # The first GTK layer is a transient pointer probe. Subscribing while
        # it is retired can leave libatspi with a disposed application cache.
        # Attach to the live ring, then require the actual actionable entry.
        wait(resident, lambda: quick_ring_geometry(trace) == full,
             "Native Quick Paste did not map the full ring", accessibility=False)
        connect_accessibility()
    # Establish the ring's accessibility tree before registering the GTK editor.
    expanded(full, "did not open a centered full ring")
    keyboard = subprocess.Popen(["/fixture/wtype", "-s", "60000"], env=env)
    editor = subprocess.Popen(["/usr/bin/python3", "-c", """
import gi
gi.require_version("Gtk", "3.0")
from gi.repository import Gtk
window = Gtk.Window(title="Quick Paste focus fixture")
entry = Gtk.Entry()
entry.get_accessible().set_name("Quick Paste focus editor")
window.add(entry)
window.show_all()
entry.grab_focus()
Gtk.main()
"""], env=env, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    try:
        wait(resident, lambda: visible_control("Quick Paste focus editor"),
             "The independent focus fixture did not open")
        results = {}
        editor_text = ""
        for edge, (drop, half, tab, grip) in edges.items():
            drag(center, drop)
            expanded(half, f"did not dock its half ring at {edge}")
            point_at(pointer, 1278, 718)

            def tucked():
                if keyboard.poll() is not None:
                    raise RuntimeError("The private virtual keyboard exited")
                entry = visible_control("Quick Paste focus editor")
                if (quick_ring_geometry(trace) == tab and ring_entry() is None and entry
                        and entry.get_state_set().contains(Atspi.StateType.FOCUSED)):
                    return entry

            entry = wait(resident, tucked, f"{executable} did not tuck at {edge} and release focus")
            typed = edge + " "
            subprocess.run(["/fixture/wtype", typed], env=env, check=True, timeout=5)
            editor_text += typed
            wait(resident, lambda: Atspi.Text.get_text(entry, 0, -1) == editor_text,
                 f"{executable} did not return keyboard input to the editor at {edge}")
            x, y, width, height = tab
            point_at(pointer, x + width // 2, y + height // 2)
            expanded(half, f"did not restore the same half ring at {edge}")
            drag(grip, center)
            expanded(full, f"did not return to a centered full ring from {edge}")
            results[edge] = {"half": half, "tab": tab, "focus_returned": True}

        if executable == "dzc-desktop":
            activate_mapped_native(resident, text, trace, pointer, ring_rect=full)
        else:
            entry = expanded(full, "lost the history item")
            assert activate_control(entry, trace, pointer, origin=full[:2]), f"{executable} rejected the ring entry action"

        def copied():
            result = subprocess.run(
                ["/fixture/dzc", "clipboard", "read", "--mime", "text/plain;charset=utf-8"],
                env=env, capture_output=True, timeout=4,
            )
            return result.returncode == 0 and result.stdout.decode() == text

        wait(resident, copied, f"{executable} did not copy the selected ring entry")
        wait(resident, lambda: not mapped_layer_roles(trace),
             f"{executable} did not dismiss the ring after copying")
        return results
    finally:
        editor.terminate()
        keyboard.terminate()
        editor.wait(timeout=5)
        keyboard.wait(timeout=5)


def history_origin(trace, *, committed=False):
    toplevel = main_window()
    if toplevel:
        return toplevel["rect"]["x"], toplevel["rect"]["y"]
    layers = mapped_layer_roles(trace)
    if len(layers) != 1:
        raise RuntimeError("Expected one top-left anchored history layer")
    role, _ = layers[0]
    log = trace.read_text(errors="replace")
    margins = re.escape(role) + r"\.set_margin\((\d+), 0, 0, (\d+)\)"
    if committed:
        mapping = next(match for match in reversed(list(LAYER_SURFACE.finditer(log))) if match[1] == role)
        transactions = re.finditer(margins + "|" + re.escape(mapping[2]) + r"\.commit\(\)", log[mapping.end():])
        geometry, pending = [], None
        for event in transactions:
            if event[1] is not None:
                pending = event.groups()
            elif pending is not None:
                geometry.append(pending)
                pending = None
    else:
        geometry = re.findall(margins, log)
    if not geometry:
        raise RuntimeError("Missing top-left margins of the mapped history layer")
    top, left = geometry[-1]
    return int(left), int(top)


def check_live_history_drag(resident, trace, pointer, *, docking_edge=None, reopen=None, check_batched_motion=False):
    destroys = re.compile(r"zwp_relative_pointer_v1[@#]\d+\.destroy\(\)")
    attaches = re.compile(r"\.get_relative_pointer\(new id (zwp_relative_pointer_v1[@#]\d+),")

    def stopped():
        return len(destroys.findall(trace.read_text(errors="replace")))

    def grab(x, y, *, initial_motion=False):
        point_at(pointer, x + 45, y + 24)
        offset = trace.stat().st_size
        if initial_motion:
            pointer.stdin.write(b"relative-press 24 0\n")
            pointer.stdin.flush()
            pointer_reply(pointer, b"fixture-pointer-pressed-with-motion")
        else:
            change_left_button(pointer, True)

        def relative_motion_ready():
            with trace.open("rb") as log:
                log.seek(offset)
                events = log.read().decode(errors="replace")
            attached = attaches.search(events)
            if attached is None:
                return False
            if attached[1] + ".relative_motion(" in events[attached.end():]:
                return True
            # The bind and virtual pointer use separate compositor connections.
            # Wait for an actual relative event without changing the drag origin.
            move_relative(pointer, 0, 0)
            return False

        wait(resident, relative_motion_ready, "The desktop did not receive relative input for the active drag")

    def parked_tab():
        layers = mapped_layer_roles(trace)
        if len(layers) != 1 or visible_control(MARKER):
            return None
        role, _ = layers[0]
        log = trace.read_text(errors="replace")
        sizes = re.findall(re.escape(role) + r"\.set_size\((\d+), (\d+)\)", log)
        return role if sizes and sizes[-1] == tab_size else None

    x, y = history_origin(trace)
    role, _ = mapped_layer_roles(trace)[0]
    log = trace.read_text(errors="replace")
    sizes = re.findall(re.escape(role) + r"\.configure\(\d+, (\d+), (\d+)\)", log)
    if not sizes:
        raise RuntimeError("The mapped history layer has no compositor dimensions")
    width, height = map(int, sizes[-1])
    held = (x + 46, 8)
    released = (x + 46, 0) if docking_edge else held
    if check_batched_motion:
        released = (held[0] + 18, held[1])
    tab_size, tab_point = ("76", "16"), (released[0] + width // 2, 8)
    if docking_edge in ("left", "right"):
        side = 0 if docking_edge == "left" else 1280 - width
        held = (8 if docking_edge == "left" else side - 8, 96)
        released = (side, 96)
        tab_size, tab_point = ("16", "76"), (8 if docking_edge == "left" else 1272, 96 + height // 2)
    before_release = stopped()
    try:
        grab(x, y, initial_motion=check_batched_motion)
        if check_batched_motion:
            wait(resident, lambda: history_origin(trace, committed=True) == (x + 24, y),
                 "The held Wayland window dropped motion sent with the initial button press")
        move_relative(pointer, 44 if check_batched_motion else 68, 0)
        wait(resident, lambda: history_origin(trace, committed=True) == (x + 68, y),
             "The held Wayland window did not follow the first pointer movement")
        move_relative(pointer, -22, 0)
        wait(resident, lambda: history_origin(trace, committed=True) == (x + 46, y),
             "The held Wayland window did not follow the reverse pointer movement")
        move_relative(pointer, held[0] - x - 46, held[1] - y)
        wait(resident, lambda: history_origin(trace, committed=True) == held,
             "The Wayland window snapped before the mouse button was released")
    finally:
        if check_batched_motion:
            # Put the last drag movement, release and unrelated motion on a single
            # compositor round trip. The final position must use only the drag.
            pointer.stdin.write(b"relative-release 18 0 29 0\n")
            pointer.stdin.flush()
            pointer_reply(pointer, b"fixture-pointer-released-with-motion")
        else:
            change_left_button(pointer, False)
    if not docking_edge:
        point_at(pointer, 1279, 719)
    wait(resident, lambda: stopped() > before_release
         and history_origin(trace, committed=True) == released,
         "The Wayland window did not settle at the expected location on release")
    tab = None
    if docking_edge:
        if not history_surface(trace):
            raise RuntimeError("The edge window hid under the pointer")
        point_at(pointer, 1279, 719)
        tab = wait(resident, parked_tab, f"The desktop did not park into the {docking_edge} edge tab")
        if reopen is None:
            point_at(pointer, *tab_point)
        else:
            reopen()
        wait(resident, lambda: history_surface(trace), f"The {docking_edge} edge tab did not restore the history")
        if reopen is not None:
            wait(resident, history_search_focused, "Search launcher did not focus the restored history")
        if history_origin(trace, committed=True) != released:
            raise RuntimeError("Restoring from the edge tab changed the window position")
    else:
        time.sleep(.45)  # Beyond the enabled Wayland parking delay.
        if not history_surface(trace) or parked_tab():
            raise RuntimeError("The desktop parked even though edge docking was disabled")
    before_release = stopped()
    try:
        grab(*released)
        move_relative(pointer, x - released[0], y - released[1])
        wait(resident, lambda: history_origin(trace, committed=True) == (x, y), "The Wayland window could not drag back")
    finally:
        change_left_button(pointer, False)
    point_at(pointer, 1279, 719)
    wait(resident, lambda: stopped() > before_release and history_origin(trace, committed=True) == (x, y),
         "The Wayland window moved again after the button was released")
    result = {"initial": [x, y], "held": list(held), "released": list(released)}
    if check_batched_motion:
        result["first_motion"] = [x + 24, y]
    if tab is not None:
        result["reopened_from_tab"] = True
    return result


def preview_content(label):
    control = visible_control("Pin this preview", exact=True)
    if control is None:
        return None
    frame = control
    while frame is not None and frame.get_role() not in (Atspi.Role.FRAME, Atspi.Role.WINDOW, Atspi.Role.APPLICATION):
        frame = frame.get_parent()
    if frame is None or frame.get_role() == Atspi.Role.APPLICATION:
        return None
    for item in descendants(frame):
        if label in (item.get_name() or ""):
            return control
        if "Text" in item.get_interfaces() and label in (Atspi.Text.get_text(item, 0, 500) or ""):
            return control
    return None


def history_row(label):
    for node in descendants(Atspi.get_desktop(0)):
        try:
            if not node.get_state_set().contains(Atspi.StateType.SHOWING):
                continue
            if node.get_name() == label or ("Text" in node.get_interfaces() and (Atspi.Text.get_text(node, 0, 500) or "").strip() == label):
                return node
        except GLib.Error:
            continue
    return None


def popup_configurations(trace):
    return re.findall(r"(xdg_popup[@#]\d+)\.configure\((-?\d+), (-?\d+), (\d+), (\d+)\)",
                      trace.read_text(errors="replace"))


def check_hover_preview(resident, trace, pointer, second, *, check_footprint=False):
    origin_x, origin_y = history_origin(trace)
    shown = []
    for label in (MARKER, second):
        row = wait(resident, lambda: history_row(label), f"Missing preview seed row {label}")
        rect = Atspi.Component.get_extents(row, Atspi.CoordType.WINDOW)
        if rect.width <= 0 or rect.height <= 0:
            raise RuntimeError(f"Seed row has no native bounds: {label}")
        x = origin_x + rect.x + rect.width // 2
        y = origin_y + rect.y + rect.height // 2
        print(f"Hover {label!r} at {x},{y}", flush=True)
        popup_count = len(popup_configurations(trace))

        def shown_popup():
            configurations = popup_configurations(trace)
            return configurations[-1] if len(configurations) > popup_count and preview_content(label) else None

        point_at(pointer, x, y)
        popup, left, top, width, height = wait(resident, shown_popup, f"Missing native preview for {label}")
        width, height = int(width), int(height)
        if not 0 < width < 560 or height <= 0:
            raise RuntimeError(f"Short preview did not fit its content: {width}x{height}")
        shown.append({"width": width, "height": height})
        if label == second:
            point_at(pointer, origin_x + int(left) + width // 2, origin_y + int(top) + height // 2)
            time.sleep(.65)
            if preview_content(label) is None:
                raise RuntimeError("The popup closed while the pointer was inside it")
            if check_footprint:
                # Step just outside the card, where an oversized transparent
                # backing surface would still intercept the pointer.
                popup_x, popup_y = origin_x + int(left), origin_y + int(top)
                outward = popup_x - 12 if int(left) < 0 else popup_x + width + 12
                points = [(outward, popup_y + height // 2),
                          (popup_x + width // 2, popup_y + height + 12),
                          (popup_x + width // 2, popup_y - 12)]
                outside = next((px, py) for px, py in points if 0 <= px < 1280 and 0 <= py < 720
                    and not (origin_x + rect.x <= px < origin_x + rect.x + rect.width
                             and origin_y + rect.y <= py < origin_y + rect.y + rect.height))
                point_at(pointer, *outside)
                shown[-1]["tested_exit_point"] = list(outside)
            else:
                point_at(pointer, 1279, 719)
    wait(resident, lambda: visible_control("Pin this preview", exact=True) is None
         and f"{popup}.destroy()" in trace.read_text(errors="replace"),
         "Native preview remained mapped after pointer left the history and popup")
    return shown


def check_edit_conflict(resident, executable, trace, pointer, database, env):
    with sqlite3.connect(database) as db:
        entry_id, = db.execute("SELECT id FROM clipboard_history WHERE content=?", (MARKER,)).fetchone()
    changed = "Private fixture concurrent edit"
    draft = "Private fixture draft kept after conflict"
    editor_label = "Edit" if executable == "dezirclip" else "Edit Item Content"

    def visible_edit_row():
        return history_row(MARKER) or history_row(changed)

    def editor_button():
        row = visible_edit_row()
        while row is not None and row.get_role() not in (Atspi.Role.APPLICATION, Atspi.Role.FRAME):
            for node in descendants(row):
                if node.get_name() == editor_label and actionable(node):
                    return node
            row = row.get_parent()
        return None

    def open_editor(body):
        row = wait(resident, visible_edit_row, "Missing seed row for the entry editor")
        rect = Atspi.Component.get_extents(row, Atspi.CoordType.WINDOW)
        x, y = history_origin(trace)
        point_at(pointer, x + rect.x + rect.width // 2, y + rect.y + rect.height // 2)
        button = wait(resident, editor_button, f"{executable} has no entry edit action")
        if not activate_control(button, trace, pointer):
            raise RuntimeError(f"{executable} did not open the entry editor")
        return wait(resident, lambda: editable_text(body), f"{executable} did not load the expected draft")

    def editable_text(body):
        for node in descendants(Atspi.get_desktop(0)):
            try:
                if (node.get_state_set().contains(Atspi.StateType.SHOWING)
                        and node.get_role() in (Atspi.Role.ENTRY, Atspi.Role.TEXT)
                        and "Text" in node.get_interfaces() and Atspi.Text.get_text(node, 0, 500) == body):
                    return node
            except GLib.Error:
                # The toolkit can remove the editor while the tree is being read.
                continue
        return None

    def press(label):
        button = wait(resident, lambda: visible_control(label, exact=True), f"Missing editor action {label}")
        if not activate_control(button, trace, pointer):
            raise RuntimeError(f"Could not trigger editor action {label}")

    field = open_editor(MARKER)
    # Current GTK WebKit exposes the textarea value through Text only.
    # MyGo's GTK4 virtual text uses real keyboard input for replacement.
    def replace_draft(target, content):
        if not click_native_control(target, trace, pointer):
            raise RuntimeError("Could not focus the clipboard draft")
        subprocess.run(["/fixture/wtype", "-s", "120", "-M", "ctrl", "-k", "a", "-m", "ctrl", content],
                       env={**env, "WAYLAND_DEBUG": ""}, check=True, timeout=5)
        wait(resident, lambda: editable_text(content), "The editor did not accept the new draft")

    if executable == "dzc-desktop":
        replace_draft(field, draft)
    else:
        draft = MARKER
    subprocess.run(["/fixture/dzc", "edit", str(entry_id), changed], env=env, check=True,
                   stdout=subprocess.DEVNULL, timeout=8)
    press("Save")
    wait(resident, lambda: visible_control("This entry changed while you were editing"),
         f"{executable} did not report an editor conflict")
    if not editable_text(draft):
        raise RuntimeError("The conflict discarded the draft")
    with sqlite3.connect(database) as db:
        if db.execute("SELECT content FROM clipboard_history WHERE id=?", (entry_id,)).fetchone() != (changed,):
            raise RuntimeError("The stale editor overwrote the independent change")
    press("Cancel")
    field = open_editor(changed)
    expected = changed
    if executable == "dzc-desktop":
        replace_draft(field, MARKER)
        expected = MARKER
    press("Save")

    def saved():
        with sqlite3.connect(database) as db:
            return (db.execute("SELECT content FROM clipboard_history WHERE id=?", (entry_id,)).fetchone() == (expected,)
                    and visible_control("Save", exact=True) is None)

    wait(resident, saved, f"{executable} did not save after reopening the current body")
    point_at(pointer, 1279, 719)


def check_qr_copy(resident, executable, trace, pointer, database, env, original):
    native = executable == "dzc-desktop"
    changed = "Private QR source changed after preview"
    with sqlite3.connect(database) as db:
        entry_id, = db.execute("SELECT id FROM clipboard_history WHERE content=?", (original,)).fetchone()
    origin_x, origin_y = history_origin(trace)

    def clipboard():
        result = subprocess.run(
            ["/fixture/dzc", "clipboard", "read", "--mime", "text/plain;charset=utf-8"],
            env=env, capture_output=True, timeout=4,
        )
        return result.stdout if result.returncode == 0 else None

    def press(label):
        control = wait(resident, lambda: ready_action(label), f"QR action {label} did not become enabled")
        if not activate_control(control, trace, pointer):
            raise RuntimeError(f"QR action {label} did not run")

    def qr_dialog():
        return visible_control("QR code", role=Atspi.Role.DIALOG)

    def qr_action(label):
        root = None
        if native and label != "QR code":
            root = qr_dialog()
            if root is None:
                return None
        options = {"exact": True, "root": root, "include_offscreen": root is not None}
        return visible_control(label, **options) or visible_control(label.upper(), **options)

    def ready_action(label):
        candidate = qr_action(label)
        if candidate is not None and candidate.get_state_set().contains(Atspi.StateType.SENSITIVE):
            return candidate
        return None

    def dismissed():
        return qr_dialog() is None if native else qr_action("Copy SVG") is None

    def open_qr(expected):
        row = wait(resident, lambda: history_row(original) or history_row(changed), "Missing QR source card")
        bounds = Atspi.Component.get_extents(row, Atspi.CoordType.WINDOW)
        point_at(pointer, origin_x + bounds.x + bounds.width // 2, origin_y + bounds.y + bounds.height // 2)
        right_click(pointer)
        press("QR code")
        wait(resident, lambda: visible_control(expected), "The QR source summary was not rendered")
        wait(resident, lambda: ready_action("Copy SVG"), "The QR preview did not become copyable")

    original_clipboard = clipboard()
    open_qr(original)
    subprocess.run(["/fixture/dzc", "edit", str(entry_id), changed], env=env, check=True,
                   stdout=subprocess.DEVNULL, timeout=8)
    try:
        press("Copy SVG")
        wait(resident, lambda: visible_control("Could not copy this QR code"), "An outdated QR was not rejected")
        if ready_action("Copy SVG") or clipboard() != original_clipboard:
            raise RuntimeError("The outdated QR remained copyable or changed CLIPBOARD")
        press("Close")
        wait(resident, dismissed, "The outdated QR dialog did not close")
        open_qr(changed)
        press("Copy SVG")
        wait(resident, lambda: b"<svg" in (clipboard() or b""), "The fresh QR did not reach Wayland CLIPBOARD")
        wait(resident, lambda: ready_action("Copy SVG"), "The QR controls remained busy after copying")
        press("Close")
        wait(resident, dismissed, "The copied QR dialog did not close")
    finally:
        subprocess.run(["/fixture/dzc", "edit", str(entry_id), original], env=env, check=True,
                       stdout=subprocess.DEVNULL, timeout=8)
    point_at(pointer, 1279, 719)


def activate_ocr_toggle(resident, toggle, ready_toggle, trace, pointer, env):
    # A refresh after returning from Settings can replace the first OCR row
    # before its bounds are usable. False means no pointer press was sent.
    for attempt in range(3):
        if attempt:
            toggle = wait(resident, ready_toggle, "Missing remapped OCR toggle")
        origin = history_origin(trace, committed=True)
        if click_native_control(toggle, trace, pointer, origin=origin):
            return True
        time.sleep(.1)
    # A clipped virtual control may only be reachable by keyboard. Tab can
    # scroll the viewport and replace the accessible again before Return.
    return activate_native_keyboard(ready_toggle, env)


def return_from_native_quick_settings(resident, trace, pointer):
    # The picker and Settings share a renderer. Its row can disappear
    # before the compositor has dropped the picker layer. Wait for the
    # original layer before targeting Back, never the disappearing picker.
    point_at(pointer, 1279, 719)
    wait_for_native_frame(resident, trace, "Settings did not remap after Quick Paste")

    def on_history():
        # The newly seeded image may push MARKER below the viewport.
        return history_surface(trace) or visible_control("Show/Hide OCR Text", exact=True)

    def history_or_back():
        back = visible_control("Back", exact=True, role=Atspi.Role.PUSH_BUTTON)
        if back is not None:
            return click_native_control(back, trace, pointer, origin=history_origin(trace, committed=True))
        return on_history()

    wait(resident, history_or_back, "Quick Paste did not return to Settings or history")
    wait(resident, lambda: visible_control("Back", exact=True) is None and on_history(),
         "Native did not leave Quick Paste settings before the OCR check")


def check_ocr_preview_and_copy(resident, binary, trace, pointer, env):
    text = "Synthetic OCR clipboard proof 0842"
    seeded = subprocess.run(
        ["/fixture/platform-tests", "--ignored", "--exact",
         "wayland::ocr_fixture::seed_private_ocr_result", "--nocapture"],
        env=env, check=True, capture_output=True, timeout=10,
    )
    if b"test result: ok. 1 passed; 0 failed; 0 ignored;" not in seeded.stdout:
        raise RuntimeError("The private OCR image was not seeded")
    subprocess.run([binary], env=env, check=True, stdout=subprocess.DEVNULL, timeout=8)
    native = Path(binary).name == "dzc-desktop"
    if native:
        return_from_native_quick_settings(resident, trace, pointer)
    else:
        control = wait(resident, lambda: visible_control("Show/Hide OCR Text", exact=True)
                       or visible_control("Close", exact=True), "Did not reopen the desktop")
        if control.get_name() == "Close" and not activate_control(control, trace, pointer):
            raise RuntimeError("Could not return from Quick Paste settings to the history")
    point_at(pointer, 1279, 719)
    wait(resident, lambda: visible_control("Pin this preview", exact=True) is None,
         "A hover preview is still open before the OCR row check")
    def ready_toggle():
        node = visible_control("Show/Hide OCR Text", exact=True)
        try:
            if node and node.get_state_set().contains(Atspi.StateType.SENSITIVE):
                if not native or native_component(node):
                    return node
        except GLib.Error as error:
            if not retired_accessible(error):
                raise
        return None

    def press_toggle(toggle):
        if not native:
            return activate_control(toggle, trace, pointer)
        return activate_ocr_toggle(resident, toggle, ready_toggle, trace, pointer, env)

    toggle = wait(resident, ready_toggle, "Missing OCR result toggle")
    if visible_control(text) is not None:
        raise RuntimeError("OCR starts expanded")
    if not press_toggle(toggle):
        raise RuntimeError("OCR cannot be expanded")
    wait(resident, lambda: visible_control(text), "Expanded OCR returned no stored text")
    toggle = wait(resident, ready_toggle, "Missing OCR collapse toggle")
    if not press_toggle(toggle):
        raise RuntimeError("OCR cannot be collapsed")
    wait(resident, lambda: visible_control(text) is None, "Collapsed OCR still exposes its text")

    image_label = "Clipboard image thumbnail" if native else "Clipboard Image"
    image = wait(resident, lambda: visible_control(image_label, role=Atspi.Role.IMAGE),
                 "Missing image for the collapsed OCR context menu")
    target = image
    if native:
        while target is not None and target.get_role() != Atspi.Role.LIST_ITEM:
            target = target.get_parent()
        if target is None:
            raise RuntimeError("The OCR thumbnail has no history card")
    bounds = Atspi.Component.get_extents(target, Atspi.CoordType.WINDOW)
    if bounds.width <= 0 or bounds.height <= 0:
        raise RuntimeError("The OCR image has no native bounds")
    x, y = history_origin(trace, committed=True)
    if target != image:
        listing = target.get_parent()
        while listing is not None and listing.get_role() != Atspi.Role.LIST_BOX:
            listing = listing.get_parent()
        if listing is None:
            raise RuntimeError("The OCR history card has no list viewport")
        viewport = Atspi.Component.get_extents(listing, Atspi.CoordType.WINDOW)
        top = max(bounds.y, viewport.y)
        bottom = min(bounds.y + bounds.height, viewport.y + viewport.height)
        if top >= bottom:
            raise RuntimeError("The collapsed OCR history card is outside the viewport")
        point_at(pointer, x + bounds.x + bounds.width // 2, y + (top + bottom) // 2)
        time.sleep(.08)
    else:
        point_at(pointer, x + bounds.x + bounds.width // 4, y + bounds.y + bounds.height // 2)
    right_click(pointer)
    copy = wait(resident, lambda: visible_control("Copy OCR text", exact=True), "Missing copy action on collapsed OCR")
    if not activate_control(copy, trace, pointer):
        raise RuntimeError("OCR copy action did not run")

    def copied():
        result = subprocess.run(
            ["/fixture/dzc", "clipboard", "read", "--mime", "text/plain;charset=utf-8"],
            env=env, capture_output=True, timeout=4,
        )
        return result.returncode == 0 and result.stdout.decode() == text

    wait(resident, copied, "OCR copy did not reach Wayland CLIPBOARD")


def check_sequential_paste(resident, executable, env, portal, database, trace, pointer):
    def press(label):
        condition = lambda: visible_control(label, exact=True, include_offscreen=True)
        control = wait(resident, condition, f"{executable} did not expose {label}")
        assert activate_control(control, trace, pointer), label

    press("Settings")
    press("Clipboard")
    if executable == "dezirclip":
        press("Sequential Paste Mode")

    def enabled():
        with sqlite3.connect(database) as db:
            return db.execute("SELECT value FROM settings WHERE key='app.sequential_mode'").fetchone() == ("true",)

    wait(resident, enabled, f"{executable} did not save sequential mode")
    binding = wait(resident, lambda: portal.binding("alt+v", resident.pid),
                   f"{executable} did not register the enabled sequential paste shortcut")
    if executable == "dzc-desktop":
        press("Back")
        wait(resident, lambda: visible_control("Hide", exact=True), "MyGo did not return to clipboard history")
    samples = [f"{executable} Queue A 中文😀", f"{executable} Queue B 日本語"]
    for count, sample in enumerate(samples, 1):
        subprocess.run(["/fixture/dzc", "clipboard", "write", "-", "--mime", "text/plain"],
                       input=sample.encode(), env=env, check=True, stdout=subprocess.DEVNULL, timeout=5)
        response = f"{count} waiting" if executable == "dezirclip" else sample
        wait(resident, lambda: visible_control(response, include_offscreen=True),
             f"{executable} did not enqueue clipboard item {count}")

    if executable == "dezirclip":
        press("Close")
    press("Hide")
    keyboard = subprocess.Popen(["/fixture/wtype", "-s", "60000"], env=env)
    editor = subprocess.Popen(["/usr/bin/python3", "-c", """
import gi
gi.require_version('Gtk', '3.0')
from gi.repository import Gtk
window = Gtk.Window(title='Sequential paste fixture')
entry = Gtk.Entry()
entry.get_accessible().set_name('Sequential paste editor')
window.add(entry)
window.show_all()
entry.grab_focus()
Gtk.main()
"""], env=env)
    try:
        def find_editor():
            desktop = Atspi.get_desktop(0)
            for index in range(desktop.get_child_count()):
                try:
                    application = desktop.get_child_at_index(index)
                    if application is not None and application.get_process_id() == editor.pid:
                        return visible_control("Sequential paste editor", root=application)
                except GLib.Error:
                    continue
            return None

        # Keep the original editor's accessible object across the history handoff.
        # Traversing every application's children can race an unrelated GTK4
        # toplevel unmap. See https://gitlab.gnome.org/GNOME/gtk/-/issues/8444.
        entry = wait(resident, find_editor, f"{executable} fixture editor did not expose its input")

        def focused_editor():
            if keyboard.poll() is not None:
                raise RuntimeError(f"Private keyboard fixture exited with {keyboard.returncode}")
            if editor.poll() is not None:
                raise RuntimeError(f"Private editor fixture exited with {editor.returncode}")
            window = compositor_window("Sequential paste fixture")
            return (window is not None and window["pid"] == editor.pid and window["focused"]
                    and entry.get_state_set().contains(Atspi.StateType.FOCUSED))

        wait(resident, focused_editor, f"{executable} fixture editor did not get keyboard focus")
        expected = ""
        for index, sample in enumerate(samples):
            expected += sample
            if index == 0:
                portal.activate(binding)
            else:
                subprocess.run([str(FIXTURE / executable), "--paste-next"], env=env,
                               check=True, capture_output=True, timeout=8)

            def delivered():
                actual = Atspi.Text.get_text(entry, 0, -1)
                if actual and not expected.startswith(actual):
                    raise RuntimeError(f"{executable} inserted text out of order: {actual!r}")
                return actual == expected and Atspi.Text.get_caret_offset(entry) == len(expected) and focused_editor()

            wait(resident, delivered, f"{executable} did not finish inserting {expected!r}")
            # The editor changes before the Host commits the queue receipt.
            # Space the two activations as distinct user key presses.
            time.sleep(.25)
        clipboard = subprocess.check_output(["/fixture/dzc", "clipboard", "read", "--mime", "text/plain;charset=utf-8"],
                                            env=env, timeout=5).decode()
        assert clipboard == samples[-1], f"{executable} changed the system clipboard during sequential paste"

        selected = samples[-1]
        subprocess.run([str(FIXTURE / executable), "--show"], env=env, check=True, capture_output=True, timeout=8)
        row = wait(resident, lambda: history_row(selected),
                   f"{executable} did not reveal the selected history item over the editor")
        if executable == "dzc-desktop":
            assert click_native_control(row, trace, pointer), "MyGo could not click the history item"
        else:
            rect = Atspi.Component.get_extents(row, Atspi.CoordType.WINDOW)
            assert rect.width > 0 and rect.height > 0, (executable, rect)
            if mapped_layer_roles(trace):
                x, y = wait(resident, lambda: history_origin(trace, committed=True), f"{executable} history has no origin")
            else:
                bounds = wait(resident, lambda: compositor_window("DezirClip"), "Sway did not place the history window")["rect"]
                x, y = bounds["x"], bounds["y"]
            point_at(pointer, x + rect.x + rect.width // 2, y + rect.y + rect.height // 2)
            change_left_button(pointer, True)
            change_left_button(pointer, False)
        wait(resident, lambda: focused_editor() and Atspi.Text.get_text(entry, 0, -1) == expected + selected,
             f"{executable} did not paste the selected history item into the editor that originally had focus")
        return {
            "sequential_paste_into_focused_editor": "passed",
            "history_paste_into_focused_editor": "passed",
        }
    finally:
        editor.terminate()
        keyboard.terminate()
        editor.wait(timeout=5)
        keyboard.wait(timeout=5)


def open_native_favorites(resident, trace, pointer):
    # Navigate before the external GTK drag source takes focus. Match
    # the original renderer and the tab role, not a similarly named row.
    renderer = wait(resident, lambda: visible_control("Emoji", exact=True, role=Atspi.Role.PUSH_BUTTON),
                    "No Emoji button on the native history window").get_application()
    pid = renderer.get_process_id()

    def activate(label, role):
        def press():
            # Tabs precede the grid. Re-poll the current toolbar instead of
            # walking every emoji if we observed a transitioning frame.
            button = visible_control(label, exact=True, role=role, root=renderer, limit=400)
            if not button or not native_component(button) or button.get_application().get_process_id() != pid:
                return False
            return click_native_control(button, trace, pointer, origin=history_origin(trace, committed=True))

        print(f"Opening {label} on renderer {pid}", flush=True)
        wait(resident, press, f"Native {label} was not ready")

    activate("Emoji", Atspi.Role.PUSH_BUTTON)
    activate("Favorites", Atspi.Role.PAGE_TAB)
    wait(resident, lambda: visible_control("Add emoji", exact=True, root=renderer, limit=400),
         "Native Favorites content did not appear")


def drag_source_environment(env):
    # Only the external synthetic GTK3 source is pointer-only. Its readiness
    # and delivery are observed via Sway and its event log. Do not register
    # an additional ATK bridge in the GTK4 renderer observer's session.
    return {**env, "WAYLAND_DEBUG": "", "GTK_MODULES": "", "NO_AT_BRIDGE": "1", "GTK_A11Y": "none"}


def check_file_drop_destinations(resident, executable, trace, pointer, database, env):
    point_at(pointer, 1279, 719)
    path = FIXTURE / f"{executable} 收藏 sample.png"
    path.write_bytes(base64.b64decode(
        "iVBORw0KGgoAAAANSUhEUgAAAAIAAAACCAYAAABytg0kAAAAFUlEQVR4nGPUqDjxn4GBgYEJRIAwACQIAmtWatY2AAAAAElFTkSuQmCC"))
    sentinel = "Clipboard before favorite file drop"
    subprocess.run(["/fixture/dzc", "clipboard", "write", sentinel, "--mime", "text/plain"],
                   env=env, check=True, stdout=subprocess.DEVNULL, timeout=5)
    if executable == "dzc-desktop":
        open_native_favorites(resident, trace, pointer)
    source_code = """
import sys
import gi
gi.require_version("Gdk", "3.0")
gi.require_version("Gtk", "3.0")
from gi.repository import Gdk, GLib, Gtk
window = Gtk.Window(title="Fixture File Drag Source")
window.set_decorated(False)
window.set_default_size(208, 96)
window.set_resizable(False)
button = Gtk.Button(label="Drag the synthetic PNG")
button.drag_source_set(Gdk.ModifierType.BUTTON1_MASK,
                       [Gtk.TargetEntry.new("text/uri-list", 0, 0)], Gdk.DragAction.COPY)
def offer(_widget, _drag, data, *_rest):
    if data.set_uris([sys.argv[1]]):
        def delivered():
            print("file URI delivered", flush=True)
            return False
        GLib.idle_add(delivered)
button.connect("drag-data-get", offer)
button.connect("drag-begin", lambda *_: print("drag started", flush=True))
def log_pointer(event):
    print(event, flush=True)
    return False
button.add_events(Gdk.EventMask.POINTER_MOTION_MASK)
button.connect("motion-notify-event", lambda *_: log_pointer("drag source pointer over"))
button.connect("button-press-event", lambda *_: log_pointer("drag source pressed"))
window.add(button)
window.show_all()
Gtk.main()
"""
    source_log = FIXTURE / f"{executable}-file-drag-source.log"
    with source_log.open("wb") as log:
        source = subprocess.Popen(["/usr/bin/python3", "-c", source_code, path.as_uri()],
                                  env=drag_source_environment(env), stdout=log, stderr=subprocess.STDOUT)
        try:
            node = wait(source, lambda: compositor_window("Fixture File Drag Source"),
                        "GTK drag source did not map", accessibility=False)
            # The compositor rule floats the window before its first size negotiation.
            command = f"[con_id={node['id']}] move position 1056 590"
            subprocess.run(["/fixture/swaymsg", command], check=True, stdout=subprocess.DEVNULL, timeout=5)
            observed_rect = None

            def placed_source():
                nonlocal observed_rect
                window = compositor_window("Fixture File Drag Source")
                if window is None or window["id"] != node["id"]:
                    return None
                rect = window["rect"]
                if rect != observed_rect:
                    print(f"{executable} drag source geometry: {rect}", flush=True)
                    observed_rect = rect
                if (rect["x"] >= 1024 and rect["y"] >= 540
                        and 48 <= rect["width"] <= 1280 - rect["x"]
                        and 1 <= rect["height"] <= 720 - rect["y"]):
                    return rect
                return None

            source_rect = wait(source, placed_source, "GTK drag source was not placed beside the history window", accessibility=False)

            def activate(label):
                control = wait(resident, lambda: visible_control(label, exact=True), f"{label} control unavailable")
                if not activate_control(control, trace, pointer):
                    raise RuntimeError(f"The desktop did not accept {label}")

            def clipboard(mime):
                return subprocess.run(["/fixture/dzc", "clipboard", "read", "--mime", mime],
                                      env=env, capture_output=True, timeout=5).stdout

            drag_enter = re.compile(r"wl_data_device[@#]\d+\.enter\([^\n]*?(wl_data_offer[@#]\d+)\)")
            drag_copy = re.compile(r"wl_data_offer[@#]\d+\.set_actions\(\d+, 1\)")
            drag_motion = re.compile(r"wl_data_device[@#]\d+\.motion\(")
            # WebKit's native adapter prefetches the URI. MyGo requests it on drop.
            prefetch_uri = executable == "dezirclip"

            def drag_into_main():
                sx = source_rect["x"] + source_rect["width"] // 2
                sy = source_rect["y"] + source_rect["height"] // 2
                x, y = history_origin(trace)
                print(f"{executable} file drag from {(sx, sy)} to {(x + 125, y + 175)}", flush=True)
                def source_count(event):
                    return source_log.read_text(errors="replace").count(event)
                over = source_count("drag source pointer over")
                pressed = source_count("drag source pressed")
                previous = source_count("drag started")
                delivered = source_count("file URI delivered")
                log_start = trace.stat().st_size
                offset = 0

                def pointer_over_source():
                    nonlocal offset
                    if source_count("drag source pointer over") > over:
                        return True
                    offset = 1 - offset
                    point_at(pointer, sx + offset, sy)
                    return False

                wait(source, pointer_over_source, "Pointer did not reach the GTK drag source", accessibility=False)
                change_left_button(pointer, True)
                try:
                    wait(source, lambda: source_count("drag source pressed") > pressed,
                         "GTK drag source did not receive the press", accessibility=False)
                    point_at(pointer, sx - 28, sy)
                    wait(source, lambda: source_count("drag started") > previous,
                         "GTK did not start the native file drag", accessibility=False)
                    point_at(pointer, x + 125, y + 175)
                    offset = 0
                    delivered_offset = None

                    def accepted():
                        nonlocal offset, delivered_offset
                        with trace.open("rb") as log:
                            log.seek(log_start if delivered_offset is None else delivered_offset)
                            events = log.read().decode(errors="replace")
                        if delivered_offset is not None and drag_motion.search(events):
                            return True
                        if delivered_offset is None:
                            entered = drag_enter.search(events)
                            if entered and drag_copy.search(events, entered.end()):
                                if not prefetch_uri:
                                    # set_actions is only our request. Wait for the compositor's
                                    # copy action on this very offer. Otherwise a fast synthetic
                                    # release cancels the drag (leave without drop).
                                    offer = re.escape(entered.group(1))
                                    tail = events[entered.end():]
                                    if (re.search(offer + r'\.accept\(\d+, "text/uri-list"\)', tail)
                                            and re.search(offer + r"\.action\(1\)", tail)):
                                        return True
                                elif source_count("file URI delivered") > delivered:
                                    # Wait for one more target motion after GTK supplies the URI.
                                    delivered_offset = trace.stat().st_size
                        offset = 1 - offset
                        point_at(pointer, x + 125 + offset, y + 175)
                        return False

                    wait(resident, accepted, "The desktop did not finish negotiating the file drop", accessibility=False)
                finally:
                    change_left_button(pointer, False)

            emoji_control = "Stickers" if executable == "dezirclip" else "Emoji"
            if executable == "dezirclip":
                activate(emoji_control)
                activate("Favorites")
            drag_into_main()

            def favorite_saved():
                with sqlite3.connect(database) as db:
                    row = db.execute("SELECT value FROM settings WHERE key='app.emoji_favorites'").fetchone()
                return row and len(json.loads(row[0])) == 1

            wait(resident, favorite_saved, "Dropped PNG did not become a favorite", accessibility=False)
            if clipboard("text/plain") != sentinel.encode():
                raise RuntimeError("Dropping into emoji favorites also changed the clipboard")
            activate("Close" if executable == "dezirclip" else "Back")
            wait(resident, lambda: visible_control(emoji_control, exact=True),
                 "Desktop did not return to history from the favorites panel")
            drag_into_main()
            wait(resident, lambda: path.as_uri().encode() in clipboard("text/uri-list"),
                 "Dropping into history did not copy the file URI into the native clipboard", accessibility=False)
            return "passed"
        finally:
            source.terminate()
            source.wait(timeout=5)


def history_search_focused():
    for node in descendants(Atspi.get_desktop(0)):
        try:
            if node.get_name() not in ("Search clipboard...", "Search clipboard…"):
                continue
            state = node.get_state_set()
            if state.contains(Atspi.StateType.FOCUSED) and state.contains(Atspi.StateType.SHOWING):
                return True
        except GLib.Error:
            continue
    return False


def stop_fixture_service(cli, env, log):
    deadline = time.monotonic() + 10
    while True:
        remaining = deadline - time.monotonic()
        if remaining <= 0:
            raise RuntimeError("The private Service was still busy during cleanup")
        result = subprocess.run([cli, "service", "stop"], env=env,
                                stdout=subprocess.PIPE, stderr=subprocess.STDOUT, timeout=remaining)
        log.write(result.stdout)
        log.flush()
        message = result.stdout.strip()
        if result.returncode == 0 or message == b"error: No such file or directory (os error 2)":
            return
        if message != b'error: "busy"':
            raise RuntimeError(f"The private Service could not stop: {message.decode(errors='replace')}")
        time.sleep(min(.1, max(0, deadline - time.monotonic())))


def observe_cold_history(trace, resident, executable):
    original = wait(resident, lambda: history_surface(trace),
                    f"{executable} did not render history on a native Wayland surface")
    width = height = 0
    if original["surface_role"] == "layer-shell":
        role, _ = mapped_layer_roles(trace)[0]
        dimensions = re.findall(re.escape(role) + r"\.configure\(\d+, (\d+), (\d+)\)", trace.read_text(errors="replace"))
        width, height = map(int, dimensions[-1])
        wait(resident, lambda: history_origin(trace, committed=True) == (325 - width // 2, 122),
             f"{executable} cold launch did not follow the pointer")
    return original, width, height


def observe_and_hide_native(pointer):
    trace = FIXTURE / "dzc-desktop-startup.log"
    connect_accessibility(live_tree=True)
    cold = observe_cold_history(trace, None, "dzc-desktop")
    activate_mapped_native(None, "Hide", trace, pointer)
    wait(None, lambda: main_window() is None and not mapped_layers(trace) and visible_control(MARKER) is None,
         "Native window stayed mapped after Hide")
    return cold


def wait_for_native_frame(resident, trace, description):
    # GTK publishes/removes the transient probe asynchronously. Allow its
    # registration events to drain before binding a new AT-SPI observer.
    # Require a continuously mapped history, not a single committed frame.
    since = None

    def settled():
        nonlocal since
        if not native_history_mapped(trace):
            since = None
            return False
        now = time.monotonic()
        if since is None:
            since = now
        return now - since >= .25

    wait(resident, settled, description, accessibility=False)


def isolated_cold_history(resident, trace, pointer):
    # Closing the first GTK window can invalidate libatspi's application
    # cache for the entire observer process. Keep the same app, compositor,
    # registry and pointer alive. Only the observer exits after Hide.
    wait_for_native_frame(resident, trace, "Native history did not map")
    streams = pointer.stdin.fileno(), pointer.stdout.fileno()
    observation = subprocess.run(
        [sys.executable, __file__, "--observe-native-cold", *map(str, streams)],
        pass_fds=streams, check=True, stdout=subprocess.PIPE, timeout=35)
    if resident.poll() is not None:
        raise RuntimeError("Native resident exited after Hide")
    return json.loads(observation.stdout)


def check_desktop(executable, pointer, portal, tray_items=None, *, scenario=None):
    identity = executable + (f"-{scenario}" if scenario else "")
    profile = FIXTURE / ("profile-" + identity)
    data = profile / "data"
    database = data / "io.github.qiyuanhuakai.dezirclip" / "clipboard.db"
    database.parent.mkdir(parents=True)
    env = dict(os.environ, HOME=str(profile), XDG_DATA_HOME=str(data),
               XDG_CONFIG_HOME=str(profile / "config"), XDG_CACHE_HOME=str(profile / "cache"),
               DEZIRCLIP_DB_PATH=str(database), GTK_MODULES="gail:atk-bridge", GTK_A11Y="atspi",
               WAYLAND_DEBUG="client")
    binary = str(FIXTURE / executable)
    tagged_text = f"Private {executable} tagged Wayland history" if scenario is None else None
    quick_text = f"Private {executable} Wayland Quick Paste sample"
    for text in (MARKER, quick_text):
        subprocess.run(["/fixture/dzc", "add", text], env=env, check=True,
                       stdout=subprocess.DEVNULL, timeout=8)
    if tagged_text:
        subprocess.run(["/fixture/dzc", "add", tagged_text], env=env, check=True,
                       stdout=subprocess.DEVNULL, timeout=8)
    with sqlite3.connect(database) as db:
        if tagged_text:
            tagged_id, = db.execute("SELECT id FROM clipboard_history WHERE content=?", (tagged_text,)).fetchone()
        db.executemany("INSERT OR REPLACE INTO settings(key,value) VALUES (?,?)", [
            ("app.language", "en"), ("app.window_pinned", "true"),
            ("app.update_auto_check", "false"), ("app.edge_docking", "false"),
            ("app.follow_mouse", "true" if scenario is None else "false"),
            ("app.emoji_panel_enabled", "true"),
        ])
        if scenario == "sequence":
            db.execute("INSERT OR REPLACE INTO settings(key,value) VALUES ('app.sequential_mode','true')")
        if scenario == "search":
            db.execute("INSERT OR REPLACE INTO settings(key,value) VALUES ('app.show_search_box','false')")
            db.executemany("INSERT OR REPLACE INTO settings(key,value) VALUES (?,?)", [
                ("app.search_hotkey", "Ctrl+Alt+NumpadEnter"),
                ("app.hotkey", "MouseMiddle\nCtrl+Alt+ContextMenu"),
            ])
        if scenario == "ring":
            db.execute("INSERT OR REPLACE INTO settings(key,value) VALUES ('app.quick_paste_layout','ring')")
        if scenario == "privacy":
            db.execute("INSERT OR REPLACE INTO settings(key,value) VALUES ('app.privacy_session_hotkey','Ctrl+Alt+P')")
            # Startup can advance the privacy epoch when applying policy. Count changes of the session itself.
            db.executescript("""
                CREATE TABLE fixture_privacy_transitions (session_enabled INTEGER NOT NULL);
                CREATE TRIGGER fixture_record_privacy_toggle AFTER UPDATE OF session_enabled ON privacy_runtime_state
                WHEN NEW.session_enabled != OLD.session_enabled BEGIN
                    INSERT INTO fixture_privacy_transitions VALUES (NEW.session_enabled);
                END;
            """)

    if tagged_text:
        subprocess.run(["/fixture/dzc", "tag", "add", str(tagged_id), "Acceptance tag"], env=env, check=True,
                       stdout=subprocess.DEVNULL, timeout=8)

    if scenario == "sequence":
        subprocess.run(["/fixture/dzc", "clipboard", "write", "", "--mime", "text/plain"],
                       env=env, check=True, stdout=subprocess.DEVNULL, timeout=5)
    trace = FIXTURE / (identity + "-startup.log")
    flag = {"settings": "--settings", "search": "--search", "ring": "--quick-paste", "privacy": "--toggle-privacy"}.get(scenario)
    launch = [binary, flag] if flag else [binary]
    if scenario == "privacy":
        enabled, _ = privacy_session_state(database)
        assert not enabled, "The test must begin without a privacy session"
    if scenario is None:
        point_at(pointer, 325, 110)
    if scenario == "ring":
        point_at(pointer, 640, 360)
    with trace.open("wb") as log:
        resident = subprocess.Popen(launch, env=env, stdout=log, stderr=subprocess.STDOUT)
        privacy_keyboard = None
        try:
            if scenario == "ring":
                return check_quick_ring(resident, executable, trace, pointer, env, quick_text)
            if scenario == "privacy":
                def toggles():
                    with sqlite3.connect(database) as db:
                        return tuple(value for (value,) in db.execute(
                            "SELECT session_enabled FROM fixture_privacy_transitions ORDER BY rowid"))

                wait(resident, lambda: toggles() == (1,),
                     f"{executable} did not start privacy from a cold launcher")
                assert privacy_session_state(database)[0] == 1
                assert main_window() is None and not mapped_layers(trace)
                subprocess.run(launch, env=env, stdout=log, stderr=subprocess.STDOUT, check=True, timeout=8)
                wait(resident, lambda: toggles() == (1, 0),
                     f"{executable} did not end privacy in the resident process")
                assert privacy_session_state(database)[0] == 0
                assert main_window() is None and not mapped_layers(trace)
                with sqlite3.connect(database) as db:
                    assert db.execute("SELECT value FROM settings WHERE key='app.privacy_session_hotkey'").fetchone() == ("Ctrl+Alt+P",)
                result = {"cold_start": True, "resident_toggle": True, "kept_window_hidden": True,
                          "saved_x11_chord_preserved": True}
                if portal is None:
                    return result

                original = wait(resident, lambda: portal.binding("ctrl+alt+p", resident.pid),
                                f"{executable} did not register the saved privacy shortcut")
                portal.activate(original)
                wait(resident, lambda: toggles() == (1, 0, 1), f"{executable} did not start privacy from the portal")
                assert main_window() is None and not mapped_layers(trace)
                portal.activate(original)
                wait(resident, lambda: toggles() == (1, 0, 1, 0), f"{executable} did not end privacy from the portal")
                assert main_window() is None and not mapped_layers(trace)

                recorder_label = "Toggle privacy session shortcut"
                recorder_role = Atspi.Role.PUSH_BUTTON if executable == "dzc-desktop" else None

                def control(*labels, role=None):
                    def available():
                        for label in labels:
                            button = visible_control(label, exact=True, include_offscreen=True, role=role)
                            if button and button.get_state_set().contains(Atspi.StateType.SENSITIVE):
                                return button
                        return None
                    return wait(resident, available, f"{executable} did not expose {labels[0]}")

                def press(*labels):
                    assert activate_control(control(*labels), trace, pointer), f"{executable} did not accept {labels[0]}"

                def recording_ready():
                    for node in descendants(Atspi.get_desktop(0)):
                        try:
                            if node.get_name() != recorder_label or (recorder_role is not None and node.get_role() != recorder_role):
                                continue
                            state = node.get_state_set()
                            if not state.contains(Atspi.StateType.BUSY) and (
                                    state.contains(Atspi.StateType.PRESSED)
                                    or "Recording..." in (node.get_description() or "").splitlines()):
                                return True
                        except GLib.Error as error:
                            # GTK may replace the recorder after its label was read.
                            if not retired_accessible(error):
                                raise
                            return False
                    if recorder_role is not None:
                        manual = visible_control("Enter shortcut manually", exact=True)
                        return manual is not None and manual.get_state_set().contains(Atspi.StateType.SENSITIVE)
                    return False

                def saved_chord(expected):
                    with sqlite3.connect(database) as db:
                        return db.execute("SELECT value FROM settings WHERE key='app.privacy_session_hotkey'").fetchone() == (expected,)

                # Keep a keyboard on the seat between virtual key sequences.
                privacy_keyboard = subprocess.Popen(["/fixture/wtype", "-s", "60000"], env=env)
                subprocess.run([binary, "--settings"], env=env, stdout=log, stderr=subprocess.STDOUT, check=True, timeout=8)
                press("Privacy")
                if recorder_role is not None:
                    button = control(recorder_label, role=recorder_role)
                    assert click_native_control(button, trace, pointer), f"{executable} did not accept the shortcut recorder action"
                else:
                    Atspi.Component.scroll_to(control(recorder_label), Atspi.ScrollType.ANYWHERE)
                    button = wait(resident, lambda: visible_control(recorder_label, exact=True),
                                  f"{executable} did not scroll to the privacy shortcut recorder")
                    rect = Atspi.Component.get_extents(button, Atspi.CoordType.WINDOW)
                    x, y = history_origin(trace)
                    point_at(pointer, x + rect.x + rect.width // 2, y + rect.y + rect.height // 2)
                    time.sleep(.05)
                    change_left_button(pointer, True)
                    time.sleep(.05)
                    change_left_button(pointer, False)
                wait(resident, recording_ready, f"{executable} did not focus the privacy shortcut recorder")
                subprocess.run(["/fixture/wtype", "-s", "120", "-M", "ctrl", "-M", "alt", "-k", "F11", "-m", "alt", "-m", "ctrl"],
                               env=env, check=True, timeout=5)
                wait(resident, lambda: saved_chord("Ctrl+Alt+F11"), f"{executable} did not save the recorded privacy shortcut")
                replacement = wait(resident, lambda: portal.binding("ctrl+alt+f11", resident.pid),
                                   f"{executable} did not replace the portal privacy shortcut")
                wait(resident, lambda: portal.binding("ctrl+alt+p", resident.pid) is None,
                     f"{executable} kept the retired portal privacy shortcut")
                portal.activate(replacement)
                wait(resident, lambda: toggles() == (1, 0, 1, 0, 1),
                     f"{executable} did not toggle privacy with the replacement shortcut")
                press("Setting help: Toggle privacy session shortcut")
                press("Clear shortcut", "CLEAR SHORTCUT")
                wait(resident, lambda: saved_chord("") and portal.binding("ctrl+alt+f11", resident.pid) is None,
                     f"{executable} did not release the cleared portal privacy shortcut")
                assert mapped_layers(trace) and visible_control("Privacy session", exact=True, include_offscreen=True)
                result["portal"] = {"toggled_when_hidden": True, "recorded_replacement": True, "cleared": True}
                return result

            def hide_main():
                if executable == "dzc-desktop":
                    activate_mapped_native(resident, "Hide", trace, pointer)
                else:
                    hide = wait(resident, lambda: visible_control("Hide", exact=True), f"{executable} has no Hide control")
                    if not activate_control(hide, trace, pointer):
                        raise RuntimeError(f"{executable} did not accept the Hide action")
                wait(resident, lambda: main_window() is None and not mapped_layers(trace) and visible_control(MARKER) is None,
                     f"{executable} window stayed mapped after Hide")

            if scenario == "settings":
                general = "General Settings" if executable == "dezirclip" else "General"
                close = "Close" if executable == "dezirclip" else "Back"

                def dismiss_settings(stage):
                    wait(resident, lambda: visible_control(general, exact=True),
                         f"{executable} {stage} --settings did not open Settings")
                    if executable == "dzc-desktop":
                        accepted = activate_mapped_native(resident, close, trace, pointer)
                    else:
                        accepted = activate_row(close)
                    if not accepted:
                        raise RuntimeError(f"{executable} could not return from Settings")
                    return wait(resident, lambda: history_surface(trace),
                                f"{executable} did not return to its history window")

                original = dismiss_settings("cold")
                hide_main()
                subprocess.run(launch, env=env, stdout=log, stderr=subprocess.STDOUT, check=True, timeout=8)
                if dismiss_settings("resident") != original:
                    raise RuntimeError(f"{executable} resident --settings replaced the original renderer")
                return {"cold_settings": True, "resident_settings": True, "same_renderer": True}

            if tray_items is not None:
                wait_for_tray(resident, tray_items, executable)

            native_history = executable == "dzc-desktop" and scenario is None

            def presented_history(description, *, first_reopen=False):
                if native_history:
                    if first_reopen:
                        wait_for_native_frame(resident, trace, description)
                        connect_accessibility(live_tree=True)
                    else:
                        wait(resident, lambda: native_history_mapped(trace), description, accessibility=False)
                return wait(resident, lambda: history_surface(trace), description)

            follow_mouse = None
            if native_history:
                original, width, height = isolated_cold_history(resident, trace, pointer)
            elif scenario is None:
                original, width, height = observe_cold_history(trace, resident, executable)
            else:
                original = presented_history(f"{executable} did not render history on a native Wayland surface")
            if scenario is None and original["surface_role"] == "layer-shell":
                cold_position = (325 - width // 2, 122)
            if scenario == "sequence":
                return check_sequential_paste(resident, executable, env, portal, database, trace, pointer)
            if scenario == "search":
                wait(resident, history_search_focused, f"{executable} cold --search did not focus the search field")
            if not native_history:
                hide_main()
            if scenario is None and original["surface_role"] == "layer-shell":
                point_at(pointer, 850, 620)

            subprocess.run(launch, env=env, stdout=log, stderr=subprocess.STDOUT,
                           check=True, timeout=8)
            reopened = presented_history(f"{executable} repeat launch did not reveal its history", first_reopen=True)
            if reopened != original:
                raise RuntimeError(f"{executable} repeat launch did not reuse the original renderer")
            if scenario is None and original["surface_role"] == "layer-shell":
                resident_position = (850 - width // 2, 620 - height - 12)
                wait(resident, lambda: history_origin(trace, committed=True) == resident_position,
                     f"{executable} did not reopen above the pointer near the bottom of the output")
                if executable == "dzc-desktop":
                    # Exercise both sides again while AT-SPI observes the same
                    # renderer. The invisible pointer probe must unmap each time.
                    for px, py, position in ((325, 110, cold_position), (850, 620, resident_position)):
                        hide_main()
                        point_at(pointer, px, py)
                        subprocess.run(launch, env=env, stdout=log, stderr=subprocess.STDOUT, check=True, timeout=8)
                        if presented_history("Missing history after pointer probe") != original:
                            raise RuntimeError("Pointer probe replaced the original renderer")
                        wait(resident, lambda: history_origin(trace, committed=True) == position,
                             f"Repeated pointer probe did not position history at {position}")
                set_general_toggle(resident, executable, database, "app.follow_mouse", "Follow Mouse Position",
                                   False, trace, pointer)
                hide_main()
                point_at(pointer, 325, 110)
                subprocess.run(launch, env=env, stdout=log, stderr=subprocess.STDOUT, check=True, timeout=8)
                presented_history(f"{executable} did not reopen with follow disabled")
                if history_origin(trace, committed=True) != resident_position:
                    raise RuntimeError(f"{executable} changed position with follow disabled")
                follow_mouse = {"cold": list(cold_position), "resident": list(resident_position), "disabled_preserved": True}
            if scenario == "search":
                wait(resident, history_search_focused, f"{executable} repeat --search did not focus the search field")
                search_result = {"cold_search": "passed", "resident_search": "passed", "preference_preserved": True}
                if portal is not None:
                    binding = wait(resident, lambda: portal.binding("ctrl+alt+kp_enter", resident.pid),
                                   f"{executable} did not bind keypad Enter for search")
                    main_binding = wait(resident, lambda: portal.binding("ctrl+alt+menu", resident.pid),
                                        f"{executable} did not bind the context menu key alongside an old mouse binding")
                    hide_main()
                    portal.activate(binding)
                    reopened = wait(resident, lambda: history_surface(trace) if history_search_focused() else None,
                                    f"{executable} portal shortcut did not map and focus the history search")
                    if reopened != original:
                        raise RuntimeError(f"{executable} portal search replaced {original} with {reopened}")
                    search_result["portal_search"] = "passed"
                    hide_main()
                    portal.activate(main_binding)
                    if wait(resident, lambda: history_surface(trace),
                            f"{executable} did not open history from the portal menu key") != original:
                        raise RuntimeError(f"{executable} portal history shortcut replaced the renderer")
                    search_result["portal_history_with_legacy_mouse"] = "passed"
                with sqlite3.connect(database) as db:
                    if db.execute("SELECT value FROM settings WHERE key='app.show_search_box'").fetchone() != ("false",):
                        raise RuntimeError(f"{executable} changed the saved search visibility preference")
                    if db.execute("SELECT value FROM settings WHERE key='app.hotkey'").fetchone() != ("MouseMiddle\nCtrl+Alt+ContextMenu",):
                        raise RuntimeError(f"{executable} discarded existing shortcut preferences on Wayland")
                return search_result
            result = {"resident_pid": resident.pid, "renderer_pid": reopened["pid"],
                      "native_app_id": reopened["app_id"], "surface_role": reopened["surface_role"],
                      "layer_namespace": reopened.get("layer_namespace"), "cold_and_repeat_launch": "passed",
                      "tray_host_fixture": tray_items is not None}
            if reopened["surface_role"] == "layer-shell":
                result["follow_mouse"] = follow_mouse
                result["live_history_drag"] = check_live_history_drag(
                    resident, trace, pointer, check_batched_motion=True)
                set_docking_setting(resident, executable, database, True, trace, pointer)
                if executable == "dezirclip":
                    def search_from_edge():
                        subprocess.run([binary, "--search"], env=env, stdout=log, stderr=subprocess.STDOUT,
                                       check=True, timeout=8)
                    result["search_from_edge"] = check_live_history_drag(
                        resident, trace, pointer, docking_edge="left", reopen=search_from_edge)
                result["layer_shell_docking"] = {
                    edge: check_live_history_drag(resident, trace, pointer, docking_edge=edge)
                    for edge in ("top", "left", "right")
                }
                set_docking_setting(resident, executable, database, False, trace, pointer)
                result["edge_docking_disabled_after_toggle"] = check_live_history_drag(resident, trace, pointer)
                result["layer_shell_docking_setting_write"] = "passed"
            result["privacy_session_switch_and_end"] = check_privacy_session(resident, executable, database, trace, pointer, portal)
            print(f"{executable} privacy switch and end passed: {result['privacy_session_switch_and_end']}", flush=True)
            result["hover_preview_switch_and_close"] = check_hover_preview(
                resident, trace, pointer, quick_text, check_footprint=executable == "dezirclip")
            if tagged_text:
                check_tag_copy(resident, executable, trace, pointer, env, tagged_text)
                result["tag_copy_without_target"] = "passed"
                close = wait(resident, lambda: visible_control("Close" if executable == "dezirclip" else "Back", exact=True),
                             f"{executable} tag library has no back action")
                if not activate_control(close, trace, pointer):
                    raise RuntimeError(f"{executable} did not close the tag library")
                wait(resident, lambda: visible_control(MARKER), f"{executable} did not return to the main history")
            check_edit_conflict(resident, executable, trace, pointer, database, env)
            result["entry_edit_conflict_and_reopen"] = "passed"
            check_qr_copy(resident, executable, trace, pointer, database, env, quick_text)
            result["qr_content_binding_and_copy"] = "passed"
            check_quick_copy(resident, executable, trace, pointer, env, quick_text)
            result["quick_copy_without_target"] = "passed"
            check_ocr_preview_and_copy(resident, binary, trace, pointer, env)
            result["ocr_preview_and_copy"] = "passed"
            faulthandler.dump_traceback_later(12, repeat=True)
            try:
                result["exclusive_file_drop_destinations"] = check_file_drop_destinations(
                    resident, executable, trace, pointer, database, env)
            finally:
                faulthandler.cancel_dump_traceback_later()
            if portal is not None and executable == "dezirclip":
                result.update(check_sequential_paste(resident, executable, env, portal, database, trace, pointer))
                print(f"{executable} sequential and history paste into focused editor passed", flush=True)
            return result
        finally:
            if privacy_keyboard is not None and privacy_keyboard.poll() is None:
                privacy_keyboard.terminate()
                privacy_keyboard.wait(timeout=5)
            if resident.poll() is None:
                resident.terminate()
                try:
                    resident.wait(timeout=5)
                except subprocess.TimeoutExpired:
                    resident.kill()
                    resident.wait(timeout=5)
            if executable == "dzc-desktop":
                try:
                    stop_fixture_service("/fixture/dzc", env, log)
                finally:
                    lifecycle = database.with_name("service-lifecycle.log")
                    if lifecycle.is_file():
                        (FIXTURE / f"{identity}-service.log").write_bytes(lifecycle.read_bytes())


class ProfileTree:
    """Query AT-SPI directly during the profile restart.

    libatspi can dispose a live application's cache as GTK drops its sizing
    window or replaces a folder chooser. Read the registry and the rendered
    tree on the private bus instead. Never repeat a dispatched action.
    """

    accessible = "org.a11y.atspi.Accessible"

    def __init__(self):
        session = Gio.bus_get_sync(Gio.BusType.SESSION, None)
        address, = session.call_sync("org.a11y.Bus", "/org/a11y/bus", "org.a11y.Bus", "GetAddress",
                                     None, None, Gio.DBusCallFlags.NONE, 1500, None).unpack()
        self.bus = Gio.DBusConnection.new_for_address_sync(address, Gio.DBusConnectionFlags.AUTHENTICATION_CLIENT |
                                                         Gio.DBusConnectionFlags.MESSAGE_BUS_CONNECTION, None, None)

    def read(self, node, method, args=None, interface=accessible):
        return self.bus.call_sync(*node, interface, method, args, None,
                                  Gio.DBusCallFlags.NONE, 1500, None).unpack()[0]

    def roots(self, pid=None):
        for app in self.read(("org.a11y.atspi.Registry", "/org/a11y/atspi/accessible/root"), "GetChildren"):
            try:
                owner = self.read(("org.freedesktop.DBus", "/org/freedesktop/DBus"), "GetConnectionUnixProcessID",
                                  GLib.Variant("(s)", (app[0],)), "org.freedesktop.DBus")
                if pid is not None:
                    if pid != owner:
                        continue
                elif os.readlink(f"/proc/{owner}/exe") != str(FIXTURE / "dzc-desktop"):
                    continue
                yield from self.read(app, "GetChildren")
            except (OSError, GLib.Error):
                continue

    def nodes(self, root):
        # GTK replaces its virtual rows while the focus moves. Read each
        # branch anew and discard retired nodes between requests.
        pending = list(self.roots()) if root is None else [root]
        while pending:
            node = pending.pop()
            try:
                props = self.read(node, "GetAll", GLib.Variant("(s)", (self.accessible,)),
                                  "org.freedesktop.DBus.Properties")
                if props.get("ChildCount", 0):
                    pending.extend(reversed(self.read(node, "GetChildren")))
                yield node, props.get("Name", "")
            except GLib.Error:
                continue

    def state(self, node, state):
        bits = self.read(node, "GetState")
        return bool(bits[int(state) // 32] & (1 << (int(state) % 32)))

    def find(self, label, *, root=None, button=False, include_offscreen=False):
        for node, name in self.nodes(root):
            if (name != label if button else label not in name):
                continue
            if not include_offscreen and not self.state(node, Atspi.StateType.SHOWING):
                continue
            if button and (self.read(node, "GetRole") != Atspi.Role.PUSH_BUTTON
                           or not self.state(node, Atspi.StateType.SENSITIVE)):
                continue
            return node
        return None

    def chooser(self, title, window):
        if window is None:
            return None
        for node in self.roots(window["pid"]):
            name = self.read(node, "Get", GLib.Variant("(ss)", (self.accessible, "Name")),
                             "org.freedesktop.DBus.Properties")
            if name != title or not self.state(node, Atspi.StateType.SHOWING):
                continue
            role = self.read(node, "GetRole")
            if role == Atspi.Role.FILE_CHOOSER or (
                    role == Atspi.Role.DIALOG and self.find("Cancel", root=node, button=True)):
                return node

    def location(self, chooser):
        for node, _ in self.nodes(chooser):
            if (self.read(node, "GetRole") in (Atspi.Role.TEXT, Atspi.Role.ENTRY)
                    and self.state(node, Atspi.StateType.FOCUSED)
                    and "org.a11y.atspi.Text" in self.read(node, "GetInterfaces")):
                return self.read(node, "GetText", GLib.Variant("(ii)", (0, -1)), "org.a11y.atspi.Text")
        return None


def check_profile_migration(executable):
    tree = ProfileTree()

    def observe(process, condition, message):
        def read_current_tree():
            try:
                return condition()
            except GLib.Error as error:
                if not retired_accessible(error):
                    raise
        return wait(process, read_current_tree, message, accessibility=False)

    profile = FIXTURE / ("profile-migration-" + executable)
    data = profile / "data"
    source = data / "io.github.qiyuanhuakai.dezirclip"
    destination = profile / "Moved clipboard data"
    destination.mkdir(parents=True)
    env = dict(os.environ, HOME=str(profile), XDG_DATA_HOME=str(data),
               XDG_CONFIG_HOME=str(profile / "config"), XDG_CACHE_HOME=str(profile / "cache"),
               GTK_MODULES="gail:atk-bridge", GTK_A11Y="atspi", GTK_USE_PORTAL="0", WAYLAND_DEBUG="client")
    for override in ("DEZIRCLIP_DB_PATH", "TIEZ_DB_PATH"):
        env.pop(override, None)
    source_marker = f"Original profile history for {executable}"
    destination_marker = f"Destination-only history for {executable}"
    binary = str(FIXTURE / executable)
    cli = str(FIXTURE / "dzc")

    trace = FIXTURE / (executable + "-profile-migration.log")
    with trace.open("wb") as log:
        def run(*args):
            subprocess.run(args, env=env, stdout=log, stderr=subprocess.STDOUT, timeout=10, check=True)

        run(cli, "add", source_marker)
        with sqlite3.connect(source / "clipboard.db") as db:
            db.executemany("INSERT OR REPLACE INTO settings(key,value) VALUES (?,?)", [
                ("app.language", "en"), ("app.silent_start", "false"), ("app.window_pinned", "true"),
                ("app.update_auto_check", "false"), ("app.window_width", "740"), ("app.window_height", "690"),
            ])
        resident = subprocess.Popen([binary], env=env, stdout=log, stderr=subprocess.STDOUT,
                                    start_new_session=True)

        def click(*labels, include_offscreen=False, root=None):
            def sensitive_button():
                for label in labels:
                    node = tree.find(label, root=root, button=True, include_offscreen=include_offscreen)
                    if node:
                        return node
                return None

            button = observe(resident, sensitive_button, f"{executable} did not expose {labels}")
            if root is None:
                activated = activate_native_keyboard(sensitive_button, env, tree=tree)
            else:
                activated = tree.read(button, "DoAction", GLib.Variant("(i)", (0,)), "org.a11y.atspi.Action")
            if not activated:
                raise RuntimeError(f"{executable} did not activate {labels}")

        def select_directory(title):
            confirmation = f"move the data to {destination}?"
            def mapped():
                window = compositor_window(title)
                chooser = tree.chooser(title, window)
                return (window, chooser) if chooser is not None else None

            window, chooser = observe(resident, mapped, f"{executable} could not locate the native directory selector")
            window_id = int(window["id"])

            def focused():
                window = compositor_window(title)
                return window and window["id"] == window_id and window["focused"]

            if not focused():
                subprocess.run(["/fixture/swaymsg", f"[con_id={window_id}] focus"],
                               check=True, capture_output=True, timeout=4)
            observe(resident, focused, f"{executable} directory selector did not gain focus")
            keyboard_env = {**env, "WAYLAND_DEBUG": ""}

            # GTK can temporarily show the whole path with its untyped
            # suffix still selected. Do not press End during completion,
            # or the remaining keystrokes can create an extra subfolder.
            stable_from = None
            input_start = trace.stat().st_size
            typed = re.compile(rb'\.set_surrounding_text\("([^"]*)", (\d+), (\d+)\)')

            def entered_destination():
                nonlocal stable_from
                # Some GTK versions omit FOCUSED from the chooser entry.
                # The active Wayland input context reports both ends of the
                # selection as byte offsets. A completed suffix on its own
                # must never count as the user having typed the whole path.
                with trace.open("rb") as stream:
                    stream.seek(input_start)
                    updates = typed.findall(stream.read())
                if updates:
                    value, cursor, anchor = updates[-1]
                    raw = os.fsencode(destination)
                    complete = (value in (raw, raw + b"/") and int(cursor) >= len(raw)
                                and int(anchor) >= len(raw))
                else:
                    text = tree.location(chooser)
                    complete = text and Path(text) == destination
                if not complete:
                    stable_from = None
                    return False
                now = time.monotonic()
                if stable_from is None:
                    stable_from = now
                return now - stable_from >= .65

            # Keep one keyboard and keymap throughout text entry. Replacing
            # it between Ctrl+L and typing can move GTK focus back to Files.
            # Hold it open until the path is confirmed. Never post Return
            # on a timer or while a different dialog owns keyboard input.
            keys = ["/fixture/wtype", "-s", "180"]
            if tree.read(chooser, "GetRole") == Atspi.Role.FILE_CHOOSER:
                keys += ["-M", "alt", "-k", "Home", "-m", "alt", "-s", "600"]
            keys += ["-M", "ctrl", "-k", "l", "-m", "ctrl", "-s", "350",
                     "-M", "ctrl", "-k", "a", "-m", "ctrl", "-d", "15",
                     str(destination), "-s", "25000"]
            keyboard = subprocess.Popen(keys, env=keyboard_env)
            try:
                observe(resident, entered_destination, f"{executable} did not enter the destination directory")
                if keyboard.poll() is not None or not focused() or not entered_destination():
                    raise RuntimeError("Directory chooser changed before accepting the selected path")
                subprocess.run(["/fixture/wtype", "-s", "120", "-k", "End", "-k", "Return", "-s", "400"],
                               env=keyboard_env, check=True, timeout=5)
            finally:
                keyboard.terminate()
                keyboard.wait(timeout=5)

            def path_committed():
                if tree.find(confirmation) or compositor_window(title) is None:
                    return True
                for label in ("Select", "Open"):
                    if tree.find(label, button=True, root=chooser):
                        return True
                return False

            observe(resident, path_committed, f"{executable} did not accept the directory path")
            if not tree.find(confirmation) and compositor_window(title) is not None:
                click("Select", "Open", root=chooser)

        def layer_restored(offset):
            with trace.open("rb") as file:
                file.seek(offset)
                events = file.read()
                changes = re.findall(rb"zwlr_layer_surface_v1[@#]\d+\.set_layer\(([13])\)", events)
            if executable == "dzc-desktop":
                modes = re.findall(rb"zwlr_layer_surface_v1[@#]\d+\.set_keyboard_interactivity\(([01])\)", events)
                if not modes or modes[0] != b"0" or modes[-1] != b"1":
                    return False
            return len(changes) >= 2 and changes[0] == b"1" and changes[-1] == b"3"

        try:
            # Only inspect the settled history, never the transient sizing layer.
            wait_for_native_frame(resident, trace, f"{executable} did not map the source profile")
            observe(resident, lambda: tree.find(source_marker), f"{executable} did not open the source profile")
            click("Settings")
            click("Data Management", include_offscreen=True)
            observe(resident, lambda: tree.find(str(source), include_offscreen=True),
                 f"{executable} did not display its original data directory")
            backup = "Import Clipboard History"
            click(backup, backup.upper(), include_offscreen=True)
            offset = trace.stat().st_size
            click("Browse File...", "BROWSE FILE...", include_offscreen=True)
            chooser = observe(resident, lambda: tree.chooser(backup, compositor_window(backup)),
                           f"{executable} did not map its native backup picker")
            click("Cancel", root=chooser)
            observe(resident, lambda: compositor_window(backup) is None and layer_restored(offset),
                 f"{executable} did not restore the history layer after cancelling the backup picker")
            click("Cancel", "CANCEL")
            click("Change", "CHANGE", include_offscreen=True)
            select_directory("Change Data Path")
            observe(resident, lambda: tree.find(f"move the data to {destination}?"),
                 f"{executable} did not confirm the selected directory")
            redirect = source / "datapath.txt"
            assert not redirect.exists() and not (destination / "clipboard.db").exists()
            click("Confirm")
            observe(resident, lambda: tree.find("Data moved successfully.")
                 or tree.find("Data moved. Reconnect to the new Service to continue."),
                 f"{executable} did not complete the migration")
            assert Path(redirect.read_text().strip()) == destination
            assert (destination / "clipboard.db").is_file()
            run(cli, "add", destination_marker)
            click("OK", "Ok", "Confirm")
            if resident.wait(timeout=15) != 0:
                raise RuntimeError(f"{executable} could not exit for restart")
            observe(None, lambda: tree.find(source_marker), f"{executable} did not recover its original history")
            observe(None, lambda: tree.find(destination_marker), f"{executable} did not start on the destination profile")
            return {"backup_picker_cancel": True, "profile_restart": True}
        finally:
            try:
                os.killpg(resident.pid, signal.SIGTERM)
            except ProcessLookupError:
                pass
            try:
                resident.wait(timeout=5)
            except subprocess.TimeoutExpired:
                resident.kill()
                resident.wait(timeout=5)
            tree.bus.close_sync(None)
            stop_fixture_service(cli, env, log)


class ScreenshotPortal:
    path = "/org/freedesktop/portal/desktop"
    interface = "org.freedesktop.portal.Screenshot"

    def __init__(self, frame):
        self.frame = frame
        self.requests = []
        self.bus = Gio.bus_get_sync(Gio.BusType.SESSION, None)
        self.info = Gio.DBusNodeInfo.new_for_xml(f"""
          <node><interface name="{self.interface}">
          <method name="Screenshot"><arg type="s" direction="in"/><arg type="a{{sv}}" direction="in"/>
            <arg type="o" direction="out"/></method>
          <property name="version" type="u" access="read"/>
          </interface></node>""")
        assert self.bus.register_object(self.path, self.info.interfaces[0], self.capture,
                                        lambda *_: GLib.Variant("u", 2), None)
        reply = self.bus.call_sync("org.freedesktop.DBus", "/org/freedesktop/DBus",
                                   "org.freedesktop.DBus", "RequestName",
                                   GLib.Variant("(su)", ("org.freedesktop.portal.Desktop", 4)),
                                   None, Gio.DBusCallFlags.NONE, 2000, None)
        assert reply.unpack() == (1,)

    def capture(self, _bus, sender, _path, _interface, _method, params, request):
        _, options = params.unpack()
        path = f"{self.path}/request/{sender[1:].replace('.', '_')}/{options['handle_token']}"
        if options.get("interactive") is not False:
            request.return_dbus_error("org.freedesktop.DBus.Error.InvalidArgs", "Expected non-interactive screenshot request")
            return
        self.requests.append(path)
        request.return_value(GLib.Variant("(o)", (path,)))

        def respond(*_):
            self.bus.emit_signal(sender, path, "org.freedesktop.portal.Request", "Response",
                                 GLib.Variant("(ua{sv})", (0, {"uri": GLib.Variant("s", self.frame.as_uri())})))
            return False

        delivery = GLib.timeout_source_new(50)
        delivery.set_callback(respond)
        delivery.attach(GLib.MainContext.get_thread_default())


def check_screenshot_launchers(executable, portal, pointer):
    profile = FIXTURE / f"profile-{executable}-screenshot-launch"
    data = profile / "data"
    database = data / "io.github.qiyuanhuakai.dezirclip/clipboard.db"
    database.parent.mkdir(parents=True)
    env = dict(os.environ, HOME=str(profile), XDG_DATA_HOME=str(data),
               XDG_CONFIG_HOME=str(profile / "config"), XDG_CACHE_HOME=str(profile / "cache"),
               DEZIRCLIP_DB_PATH=str(database), GTK_MODULES="gail:atk-bridge", GTK_A11Y="atspi",
               WAYLAND_DEBUG="client")
    cli = "/fixture/dzc"
    binary = "/fixture/" + executable
    subprocess.run([cli, "add", MARKER], env=env, check=True, stdout=subprocess.DEVNULL, timeout=8)
    with sqlite3.connect(database) as db:
        db.executemany("INSERT OR REPLACE INTO settings(key,value) VALUES (?,?)", [
            ("app.language", "en"), ("app.update_auto_check", "false"), ("app.screenshot_enabled", "true"),
        ])
    subprocess.run([cli, "clipboard", "write", "before screen capture", "--mime", "text/plain"], env=env, check=True,
                   stdout=subprocess.DEVNULL, timeout=5)
    baseline = len(portal.requests)
    trace = FIXTURE / f"{executable}-screenshot-launch.log"

    def clipboard_size():
        cmd = subprocess.run([cli, "clipboard", "read", "--mime", "image/png"], env={**env, "WAYLAND_DEBUG": ""},
                             timeout=5, capture_output=True)
        if cmd.returncode == 0 and cmd.stdout.startswith(b"\x89PNG\r\n\x1a\n"):
            return struct.unpack(">II", cmd.stdout[16:24])

    def no_history():
        assert visible_control(MARKER) is None, executable + " showed history for a screenshot"

    def select_region(resident, trace_offset, requests, start, end):
        def selector_ready():
            if len(portal.requests) != requests:
                return False
            with trace.open("rb") as stream:
                stream.seek(trace_offset)
                log_text = stream.read().decode(errors="replace")
            if executable == "dezirclip":
                return re.search(r"xdg_toplevel[@#]\d+\.configure\(1280, 720,", log_text) and visible_control(
                    "DezirClip", role=Atspi.Role.DOCUMENT_WEB)
            x, y = start
            return "Screenshot selector ready" in log_text and re.search(
                rf"wl_pointer[@#]\d+\.enter\(\d+, wl_surface[@#]\d+, {x}(?:\.0+)?, {y}(?:\.0+)?\)", log_text)

        wait(resident, selector_ready, executable + " did not display its region selector")
        change_left_button(pointer, True)
        try:
            point_at(pointer, *end)
        finally:
            change_left_button(pointer, False)
        size = tuple(last - first for first, last in zip(start, end))
        wait(resident, lambda: clipboard_size() == size, executable + " did not deliver its selected region")
        no_history()
        return list(size)

    with trace.open("wb") as log:
        resident = subprocess.Popen([binary, "--screenshot"], env=env, stdout=log, stderr=subprocess.STDOUT)
        try:
            wait(resident, lambda: len(portal.requests) == baseline + 1 and clipboard_size() == (1280, 720),
                 executable + " did not deliver its cold full screenshot")
            print(executable, "cold full screenshot passed", flush=True)
            no_history()

            # Full capture feedback is transient. Wait for the next mapped layer
            # to be the region selector, not the screenshot-feedback overlay.
            wait(resident, lambda: not mapped_layer_roles(trace), executable + " feedback did not close")
            # Place the pointer first so the compositor confirms the new
            # selector owns it before any selection input is sent.
            point_at(pointer, 200, 220)
            selector_trace_start = trace.stat().st_size
            subprocess.run([binary, "--screenshot-region"], env=env, check=True, stdout=log, stderr=subprocess.STDOUT,
                           timeout=8)

            resident_crop = select_region(resident, selector_trace_start, baseline + 2, (200, 220), (480, 385))
            print(executable, "resident region screenshot passed", flush=True)

            if executable == "dzc-desktop":
                lifecycle = database.with_name("desktop-lifecycle-resident.log")

                def capture_released():
                    events = (json.loads(line) for line in lifecycle.read_text().splitlines(keepends=True)
                              if line.endswith("\n"))
                    return sum(event["pid"] == resident.pid and event["event"] == "screenshot-cleared"
                               for event in events) == 2

                # Clipboard delivery can precede release of the active region capture.
                wait(resident, capture_released, "MyGo did not release the region capture")

            with sqlite3.connect(database) as db:
                db.execute("UPDATE settings SET value='false' WHERE key='app.screenshot_enabled'")
            start = trace.stat().st_size
            subprocess.run([binary, "--screenshot"], env=env, check=True, stdout=log, stderr=subprocess.STDOUT,
                           timeout=8)
            def denied():
                with trace.open("rb") as f:
                    f.seek(start)
                    body = f.read()
                return b"unsupported_capability" in body or b"ScreenshotUnavailable" in body
            wait(resident, denied, executable + " did not reject disabled screenshot capture")
            assert len(portal.requests) == baseline + 2 and clipboard_size() == (280, 165)
            no_history()
            print(executable, "disabled screenshot did not request authorization", flush=True)
        finally:
            if resident.poll() is None:
                resident.terminate()
                resident.wait(timeout=5)
            if executable == "dzc-desktop":
                stop_fixture_service(cli, env, log)

        result = {"cold_full": [1280, 720], "resident_region": resident_crop, "disabled_without_portal_request": True}
        if executable == "dezirclip":
            with sqlite3.connect(database) as db:
                db.execute("UPDATE settings SET value='true' WHERE key='app.screenshot_enabled'")
            point_at(pointer, 180, 210)
            start = trace.stat().st_size
            cold = subprocess.Popen([binary, "--screenshot-region"], env=env, stdout=log, stderr=subprocess.STDOUT)
            try:
                result["cold_region"] = select_region(cold, start, baseline + 3, (180, 210), (420, 360))
                print(executable, "cold region screenshot passed", flush=True)
            finally:
                if cold.poll() is None:
                    cold.terminate()
                    cold.wait(timeout=5)
        return result


def screenshot_launcher_results(pointer):
    frame = FIXTURE / "private-selected-screen.png"

    def chunk(tag, body):
        return struct.pack(">I", len(body)) + tag + body + struct.pack(">I", zlib.crc32(tag + body))

    row = b"\0" + b"\x37\x62\x91" * 1280
    frame.write_bytes(b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", 1280, 720, 8, 2, 0, 0, 0))
                      + chunk(b"IDAT", zlib.compress(row * 720)) + chunk(b"IEND", b""))
    portal = start_portal(lambda: ScreenshotPortal(frame))
    return {edition: check_screenshot_launchers(edition, portal, pointer)
            for edition in ("dzc-desktop",)}


def desktop_startup_result(pointer, edition, case):
    portal = start_portal(ShortcutPortal) if (FIXTURE / "wtype").is_file() else None
    scenario = None if case == "history" else case
    if edition == "dezirclip":
        return check_desktop(edition, pointer, portal, scenario=scenario)
    tray_bus, tray_items = register_tray_host()
    try:
        items = tray_items if case in ("history", "search", "ring") else None
        return check_desktop(edition, pointer, portal, items, scenario=scenario)
    finally:
        tray_bus.close_sync(None)


if __name__ == "__main__":
    if (os.environ.get("XDG_RUNTIME_DIR") != "/fixture/runtime"
            or os.environ.get("DISPLAY")
            or (FIXTURE / "runtime/dezirclip-isolated-wayland-fixture").read_text()
            != "private synthetic clipboard only\n"):
        raise SystemExit("Run this check through scripts/test-native-wayland.py")
    if len(sys.argv) == 4 and sys.argv[1] == "--observe-native-cold":
        from types import SimpleNamespace
        with os.fdopen(int(sys.argv[2]), "wb", buffering=0) as commands, os.fdopen(int(sys.argv[3]), "rb", buffering=0) as replies:
            cold = observe_and_hide_native(SimpleNamespace(stdin=commands, stdout=replies))
        print(json.dumps(cold))
        raise SystemExit(0)
    if sys.argv[1:] not in (["--startup", "dzc-desktop", "ring"], ["--startup", "dzc-desktop", "history"],
                            ["--profile-migration", "dzc-desktop"]):
        connect_accessibility()
    if len(sys.argv) == 3 and sys.argv[1] == "--profile-migration" and sys.argv[2] in ("dzc-desktop",):
        edition = sys.argv[2]
        scenario = "profile-migration-" + edition
        pointer_log = scenario + "-pointer.stderr.log"

        def exercise(pointer):
            return check_profile_migration(edition)
    elif sys.argv[1:] == ["--screenshot-launchers"]:
        scenario, exercise, pointer_log = "screenshot-launchers", screenshot_launcher_results, "screenshot-pointer.stderr.log"
    elif (len(sys.argv) == 4 and sys.argv[1] == "--startup" and sys.argv[2] in ("dzc-desktop",)
          and sys.argv[3] in ("history", "search", "privacy", "settings", "ring", "sequence")):
        edition, case = sys.argv[2:]
        scenario = f"desktop-startup-{edition}-{case}"
        pointer_log = scenario + "-pointer.stderr.log"

        def exercise(pointer):
            return desktop_startup_result(pointer, edition, case)
    else:
        raise SystemExit("Unknown private Wayland desktop scenario")
    with (FIXTURE / pointer_log).open("wb") as errors:
        pointer = subprocess.Popen(
            ["/fixture/platform-tests", "--ignored", "--exact",
             "wayland::pointer_fixture::move_private_wayland_pointer", "--nocapture"],
            stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=errors, bufsize=0,
        )
        try:
            pointer_reply(pointer, b"fixture-pointer-ready")
            results = exercise(pointer)
        finally:
            pointer.stdin.close()
            try:
                if pointer.wait(timeout=5):
                    raise RuntimeError("Private virtual pointer fixture failed")
            except subprocess.TimeoutExpired:
                pointer.kill()
                pointer.wait(timeout=5)
                raise
            finally:
                pointer.stdout.close()
    (FIXTURE / f"{scenario}.json").write_text(json.dumps(results, indent=2) + "\n")
