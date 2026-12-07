"""Drive the self-drawn fixture under the private X11 session."""

import os
from pathlib import Path
import subprocess
import sys
import time

import gi

gi.require_version("Atspi", "2.0")
gi.require_version("Gtk", "3.0")
gi.require_version("Gdk", "3.0")
gi.require_version("GdkX11", "3.0")

from gi.repository import Atspi, Gdk, GdkX11, GLib, Gtk

sys.path.insert(0, str(Path(__file__).resolve().parents[2]))
from mygo_x11_input import active_x11_window, native_control_point, press_x11_button
from x11_input import X11Input


HISTORY = "Self-drawn history fixture"
LAUNCHER = "History fixture launcher"


def descendants(node):
    try:
        for index in range(node.get_child_count()):
            child = node.get_child_at_index(index)
            if child is not None:
                yield child
                yield from descendants(child)
    except GLib.Error:
        return


def roots(title):
    return [node for node in descendants(Atspi.get_desktop(0)) if node.get_name() == title
            and node.get_role() == Atspi.Role.FRAME
            and node.get_state_set().contains(Atspi.StateType.SHOWING)]


def control(title, label, interface=None):
    for frame in roots(title):
        for node in descendants(frame):
            try:
                if node.get_name() == label and (interface is None or interface in node.get_interfaces()):
                    return node
            except GLib.Error:
                continue
    return None


def wait_for(predicate, message):
    end = time.monotonic() + 7
    while time.monotonic() < end:
        while Gtk.events_pending():
            Gtk.main_iteration_do(False)
        try:
            result = predicate()
        except GLib.Error:
            result = None
        if result:
            return result
        time.sleep(.035)
    tree = {title: [node.get_name() for frame in roots(title) for node in descendants(frame)][:65]
            for title in (HISTORY, LAUNCHER)}
    raise AssertionError(f"{message}: {tree}")


def window_id(title):
    info = subprocess.run(["xwininfo", "-name", title], text=True, capture_output=True, timeout=3)
    return next((int(line.split()[3], 16) for line in info.stdout.splitlines() if "Window id:" in line), None)


def activate(title, label):
    window = wait_for(lambda: window_id(title), f"{title}: window was not mapped")
    if active_x11_window() != window:
        foreign = GdkX11.X11Window.foreign_new_for_display(Gdk.Display.get_default(), window)
        foreign.focus(Gdk.CURRENT_TIME)

    def enabled():
        node = control(title, label, "Component")
        if node and node.get_state_set().contains(Atspi.StateType.SENSITIVE):
            return native_control_point(Atspi, node, window, press_x11_button)
        return None

    press_x11_button(1, *wait_for(enabled, f"{title}: {label} was unavailable"))


def key_with_modifier(input_device, keysym, modifier):
    code = input_device.x11.XKeysymToKeycode(input_device.display, modifier)
    assert code and input_device.xtest.XTestFakeKeyEvent(input_device.display, code, 1, 0)
    try:
        input_device.key(keysym)
    finally:
        assert input_device.xtest.XTestFakeKeyEvent(input_device.display, code, 0, 0)
        input_device.x11.XSync(input_device.display, False)


def set_search(text):
    activate(HISTORY, "Search history")
    input_device = X11Input()
    try:
        key_with_modifier(input_device, ord("a"), Gdk.KEY_Control_L)
        for letter in text:
            if letter.isupper():
                key_with_modifier(input_device, ord(letter.lower()), Gdk.KEY_Shift_L)
            else:
                input_device.key(ord(letter))
    finally:
        input_device.close()


def painted_selection():
    window = window_id(HISTORY)
    if not window:
        return False
    window = GdkX11.X11Window.foreign_new_for_display(Gdk.Display.get_default(), window)
    if not window:
        return False
    bitmap = Gdk.pixbuf_get_from_window(window, 0, 0, window.get_width(), window.get_height())
    if not bitmap:
        return False
    pixels, stride, channels = bitmap.get_pixels(), bitmap.get_rowstride(), bitmap.get_n_channels()
    blue = bytes((42, 86, 145))
    hits = 0
    for y in range(0, bitmap.get_height(), 4):
        for x in range(0, bitmap.get_width(), 4):
            index = y * stride + x * channels
            if pixels[index:index + 3] == blue:
                hits += 1
                if hits >= 80:
                    return True
    return False


def exercise():
    wait_for(lambda: control(HISTORY, "Loaded 40 entries"), "First page was not visible")
    activate(HISTORY, "Load older entries")
    wait_for(lambda: control(HISTORY, "Loaded 43 entries"), "Last page did not append")
    activate(HISTORY, "Last row")
    wait_for(lambda: control(HISTORY, "History consumer fixture 00"), "Oldest row was not selected")
    wait_for(painted_selection, "The selected row was not painted on the X11 screen")

    activate(HISTORY, "Copy selected")
    clipboard = Gtk.Clipboard.get(Gdk.SELECTION_CLIPBOARD)
    wait_for(lambda: clipboard.wait_for_text() == "History consumer fixture 00", "Native clipboard did not receive the selected row")
    activate(HISTORY, "Pin selected")
    wait_for(lambda: control(HISTORY, "Pinned · History consumer fixture 00"), "Real Host event did not update the selected row")

    set_search("no row matches this fixture")
    wait_for(lambda: control(HISTORY, "No history entries"), "Unmatched search did not show the empty state")
    set_search("History consumer fixture 17")
    wait_for(lambda: control(HISTORY, "History consumer fixture 17"), "Native search did not display the selected query's row")
    activate(HISTORY, "Hold next read")
    wait_for(lambda: control(HISTORY, "Read held for delivery"), "No authenticated page was held for closure")
    activate(HISTORY, "Close history")
    wait_for(lambda: not roots(HISTORY), "The first history window did not close")
    activate(LAUNCHER, "Open history")
    wait_for(lambda: control(HISTORY, "Loaded 40 entries"), "The reopened window did not read fresh history")
    activate(LAUNCHER, "Deliver retired read")
    wait_for(lambda: control(LAUNCHER, "Retired read rejected"), "The closed window's response was accepted")
    assert control(HISTORY, "Loaded 40 entries")
    activate(LAUNCHER, "Exit fixture")


def run(binary):
    assert os.environ.get("DISPLAY") and os.environ.get("DEZIRCLIP_DB_PATH")
    os.environ.update(XDG_SESSION_TYPE="x11", GDK_BACKEND="x11", MYGO_GPU="0")
    command = [binary.with_name("dzc")]
    Gtk.init()
    Atspi.init()
    with open("canvas.log", "w+b") as log, subprocess.Popen(["openbox"], stdout=log, stderr=log) as manager:
        try:
            subprocess.run([*command, "service", "start", "--no-capture"], check=True, timeout=20, stdout=log, stderr=log)
            for index in range(43):
                subprocess.run([*command, "add", f"History consumer fixture {index:02d}"], check=True,
                               timeout=5, stdout=log, stderr=log)
            with subprocess.Popen([binary], stdout=log, stderr=log) as consumer:
                try:
                    exercise()
                    assert consumer.wait(timeout=5) == 0
                finally:
                    if consumer.poll() is None:
                        consumer.terminate()
                        consumer.wait(timeout=5)
        except BaseException:
            log.seek(0)
            print(log.read().decode(errors="replace"), file=sys.stderr)
            raise
        finally:
            try:
                subprocess.run([*command, "service", "stop"], check=True, timeout=20, stdout=log, stderr=log)
            finally:
                manager.terminate()
    print("Self-drawn history passed native X11 paint, input, paging, clipboard, real pin event, and closed-window read rejection")


if __name__ == "__main__":
    run(Path(sys.argv[1]).resolve())
