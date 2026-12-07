"""Physical pointer input for controls in the isolated MyGo X11 fixtures."""

import ctypes
import subprocess
import time


def active_x11_window(pid=None):
    active = subprocess.check_output(['xprop', '-root', '_NET_ACTIVE_WINDOW'], text=True).split()[-1]
    if not active.startswith('0x') or active == '0x0':
        return None
    if pid is not None:
        owner = subprocess.run(['xprop', '-id', active, '_NET_WM_PID'], capture_output=True, text=True)
        if owner.returncode or owner.stdout.partition(' = ')[2].strip() != str(pid):
            return None
    return int(active, 16)


def native_control_point(atspi, node, window, button_at):
    if not window or active_x11_window() != window:
        return None
    info = subprocess.run(['xwininfo', '-id', str(window)], capture_output=True, text=True)
    if info.returncode:
        return None
    sizes = dict(line.strip().split(':', 1) for line in info.stdout.splitlines() if ':' in line)
    origin_x, origin_y = (int(sizes[key]) for key in ('Absolute upper-left X', 'Absolute upper-left Y'))
    left, top, right, bottom = 0, 0, int(sizes['Width']), int(sizes['Height'])
    coord = atspi.CoordType.WINDOW
    bounds = atspi.Component.get_extents(node, coord)
    if bounds.width <= 0 or bounds.height <= 0:
        return None
    parent = node.get_parent()
    while parent and parent.get_role() not in (atspi.Role.FRAME, atspi.Role.APPLICATION):
        if 'Component' in parent.get_interfaces():
            clip = atspi.Component.get_extents(parent, coord)
            if clip.width > 0 and clip.height > 0:
                clipped = (max(left, clip.x), max(top, clip.y),
                           min(right, clip.x + clip.width), min(bottom, clip.y + clip.height))
                if clipped[0] < clipped[2] and clipped[1] < clipped[3]:
                    left, top, right, bottom = clipped
        parent = parent.get_parent()
    x0, y0 = max(left, bounds.x), max(top, bounds.y)
    x1, y1 = min(right, bounds.x + bounds.width), min(bottom, bounds.y + bounds.height)
    if x0 < x1 and y0 < y1:
        return origin_x + (x0+x1)//2, origin_y + (y0+y1)//2
    if x0 < x1:
        # GTK4 virtual children expose their geometry without implementing ScrollTo.
        button_at(4 if bounds.y < top else 5, origin_x + (x0+x1)//2, origin_y + (top+bottom)//2)
    return None


def press_x11_button(button, x_pos, y_pos):
    x11, xtest = ctypes.CDLL('libX11.so.6'), ctypes.CDLL('libXtst.so.6')
    ptr = ctypes.c_void_p
    x11.XOpenDisplay.argtypes, x11.XOpenDisplay.restype = [ctypes.c_char_p], ptr
    x11.XCloseDisplay.argtypes = [ptr]
    x11.XSync.argtypes = [ptr, ctypes.c_int]
    xtest.XTestFakeMotionEvent.argtypes = [ptr, ctypes.c_int, ctypes.c_int, ctypes.c_int, ctypes.c_ulong]
    xtest.XTestFakeButtonEvent.argtypes = [ptr, ctypes.c_uint, ctypes.c_int, ctypes.c_ulong]
    display = x11.XOpenDisplay(None)
    assert display, 'Could not connect XTest to the fixture display'
    try:
        assert xtest.XTestFakeMotionEvent(display, -1, x_pos, y_pos, 0)
        assert xtest.XTestFakeButtonEvent(display, button, True, 0)
        assert xtest.XTestFakeButtonEvent(display, button, False, 0)
        x11.XSync(display, False)
    finally:
        x11.XCloseDisplay(display)
    time.sleep(.12)


def click_native_control(atspi, find, window_for, wait, label):
    def point():
        node = find()
        if node:
            return native_control_point(atspi, node, window_for(node), press_x11_button)

    press_x11_button(1, *wait(point, f'{label} did not scroll into view in its active window'))
