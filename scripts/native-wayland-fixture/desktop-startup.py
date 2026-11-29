"""Desktop startup assertions run inside the private Wayland test session."""

import json
import os
from pathlib import Path
import sqlite3
import subprocess
import time

import gi

gi.require_version("Atspi", "2.0")
from gi.repository import Atspi, Gio, GLib

FIXTURE = Path("/fixture")
MARKER = "Private Wayland desktop history sample"


def descendants(node):
    try:
        for index in range(node.get_child_count()):
            child = node.get_child_at_index(index)
            if child is not None:
                yield child
                yield from descendants(child)
    except GLib.Error:
        return


def visible_control(label, *, exact=False):
    for node in descendants(Atspi.get_desktop(0)):
        try:
            if not node.get_state_set().contains(Atspi.StateType.SHOWING):
                continue
            name = node.get_name()
            if exact:
                if name == label and "Action" in node.get_interfaces():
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
    tree = json.loads(subprocess.check_output(
        ["/fixture/swaymsg", "-t", "get_tree", "-r"], timeout=4))
    pending = [tree]
    while pending:
        node = pending.pop()
        if node.get("name") == "DezirClip" and node.get("app_id") and node.get("pid"):
            return node
        pending.extend(node.get("nodes", []))
        pending.extend(node.get("floating_nodes", []))
    return None


def wait(process, condition, description):
    deadline = time.monotonic() + 15
    context = GLib.MainContext.default()
    while time.monotonic() < deadline:
        while context.pending():
            context.iteration(False)
        if process.poll() is not None:
            raise RuntimeError(f"{description}: desktop exited with {process.returncode}")
        result = condition()
        if result:
            return result
        time.sleep(.1)
    raise RuntimeError(description)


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


def check_desktop(executable, tray_items=None):
    profile = FIXTURE / ("profile-" + executable)
    data = profile / "data"
    database = data / "io.github.qiyuanhuakai.dezirclip" / "clipboard.db"
    database.parent.mkdir(parents=True)
    env = dict(os.environ, HOME=str(profile), XDG_DATA_HOME=str(data),
               XDG_CONFIG_HOME=str(profile / "config"), XDG_CACHE_HOME=str(profile / "cache"),
               DEZIRCLIP_DB_PATH=str(database), GTK_MODULES="gail:atk-bridge", GTK_A11Y="atspi")
    binary = str(FIXTURE / executable)
    subprocess.run(["/fixture/dzc", "add", MARKER], env=env, check=True,
                   stdout=subprocess.DEVNULL, timeout=8)
    with sqlite3.connect(database) as db:
        db.executemany("INSERT OR REPLACE INTO settings(key,value) VALUES (?,?)", [
            ("app.language", "en"), ("app.window_pinned", "true"),
            ("app.update_auto_check", "false"),
        ])

    with (FIXTURE / (executable + "-startup.log")).open("wb") as log:
        resident = subprocess.Popen([binary], env=env, stdout=log, stderr=subprocess.STDOUT)
        try:
            if tray_items is not None:
                wait(resident, lambda: tray_items, f"{executable} did not register with the test tray")
            original = wait(resident, main_window, f"{executable} did not map a native Wayland window")
            wait(resident, lambda: visible_control(MARKER), f"{executable} did not render the saved history")
            hide = wait(resident, lambda: visible_control("Hide", exact=True), f"{executable} has no Hide control")
            if not Atspi.Action.do_action(hide, 0):
                raise RuntimeError(f"{executable} did not accept the Hide action")
            wait(resident, lambda: main_window() is None, f"{executable} window stayed mapped after Hide")

            subprocess.run([binary], env=env, stdout=log, stderr=subprocess.STDOUT,
                           check=True, timeout=8)
            reopened = wait(resident, main_window, f"{executable} repeat launch did not reveal its window")
            if reopened["pid"] != original["pid"] or reopened["app_id"] != original["app_id"]:
                raise RuntimeError(f"{executable} repeat launch did not reuse the original renderer")
            wait(resident, lambda: visible_control(MARKER), f"{executable} repeat launch lost the visible history")
            return {"resident_pid": resident.pid, "renderer_pid": reopened["pid"],
                    "native_app_id": reopened["app_id"], "cold_and_repeat_launch": "passed",
                    "tray_host_fixture": tray_items is not None}
        finally:
            if resident.poll() is None:
                resident.terminate()
                try:
                    resident.wait(timeout=5)
                except subprocess.TimeoutExpired:
                    resident.kill()
                    resident.wait(timeout=5)
            if executable == "dzc-desktop":
                subprocess.run(["/fixture/dzc", "service", "stop"], env=env,
                               stdout=log, stderr=subprocess.STDOUT, timeout=8)


if __name__ == "__main__":
    if (os.environ.get("XDG_RUNTIME_DIR") != "/fixture/runtime"
            or os.environ.get("DISPLAY")
            or (FIXTURE / "runtime/dezirclip-isolated-wayland-fixture").read_text()
            != "private synthetic clipboard only\n"):
        raise SystemExit("Run this check through scripts/test-native-wayland.py")
    Atspi.init()
    results = {"dezirclip": check_desktop("dezirclip")}
    tray_bus, tray_items = register_tray_host()
    try:
        results["dzc-desktop"] = check_desktop("dzc-desktop", tray_items)
    finally:
        tray_bus.close_sync(None)
    (FIXTURE / "desktop-startup.json").write_text(json.dumps(results, indent=2) + "\n")
