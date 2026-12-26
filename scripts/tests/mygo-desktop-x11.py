"""Inspect the packaged MyGo desktop and copy a synthetic row in a private Xvfb session."""
import array
import contextlib
import json
import ctypes
import errno
import os
from pathlib import Path
import secrets
import re
import runpy
import select
import shutil
import signal
import sqlite3
import subprocess
import sys
import tempfile
import time

from mygo_x11_input import active_x11_window, click_native_control
from x11_input import X11Input


def private_desktop_mounts(home, mount_table):
    expected = {str(home / 'runtime/doc'): 'fuse.portal', str(home / 'runtime/gvfs'): 'fuse.gvfsd-fuse'}
    mounted = set()
    for line in mount_table.splitlines():
        fields = line.split()
        if len(fields) < 7:
            continue
        point = re.sub(r'\\([0-7]{3})', lambda match: chr(int(match[1], 8)), fields[4])
        if point not in expected:
            continue
        separator = fields.index('-')
        if fields[separator + 1] != expected[point]:
            raise RuntimeError(f'Unexpected filesystem at the private desktop mount {point}')
        mounted.add(Path(point))
    return sorted(mounted)


@contextlib.contextmanager
def private_desktop_directory():
    with tempfile.TemporaryDirectory(prefix='dzc-mygo-') as path:
        home = Path(path).resolve(strict=True)
        try:
            yield path
        finally:
            # Detach the private GTK file chooser's FUSE mounts before walking
            # the temporary profile, including mounts disconnected with D-Bus.
            mounts = Path('/proc/self/mountinfo')
            runtime = home / 'runtime'
            for mount in private_desktop_mounts(home, mounts.read_text()):
                if runtime.is_symlink() or runtime.resolve(strict=True) != runtime:
                    raise RuntimeError('Private runtime directory escaped the fixture')
                helper = shutil.which('fusermount3') or shutil.which('fusermount')
                if not helper:
                    raise RuntimeError('Cannot detach a private desktop mount without fusermount')
                result = subprocess.run([helper, '-u', '-z', str(mount)],
                                        capture_output=True, text=True, timeout=10)
                if mount in private_desktop_mounts(home, mounts.read_text()):
                    raise RuntimeError(f'Private desktop mount remained mounted at {mount}: {result.stderr.strip()}')


@contextlib.contextmanager
def observed_service_cleanup(cli):
    # Retain the original kernel process identity before signaling the desktop.
    endpoint = json.loads(subprocess.check_output([cli, 'service', 'desktop-endpoint']))
    service = os.pidfd_open(endpoint['pid'])
    try:
        yield
    finally:
        try:
            if not select.select([service], [], [], 0)[0]:
                subprocess.run([cli, 'service', 'stop', '--from-instance', endpoint['instance']], check=True)
            assert select.select([service], [], [], 5)[0], 'Original Service survived fixture cleanup'
        finally:
            os.close(service)


@contextlib.contextmanager
def held_x11_keyboard():
    x = ctypes.CDLL('libX11.so.6')
    x.XOpenDisplay.argtypes = [ctypes.c_char_p]
    x.XOpenDisplay.restype = ctypes.c_void_p
    x.XDefaultRootWindow.argtypes = [ctypes.c_void_p]
    x.XDefaultRootWindow.restype = ctypes.c_ulong
    x.XGrabKeyboard.argtypes = [ctypes.c_void_p, ctypes.c_ulong, ctypes.c_int, ctypes.c_int, ctypes.c_int, ctypes.c_ulong]
    x.XUngrabKeyboard.argtypes = [ctypes.c_void_p, ctypes.c_ulong]
    x.XSync.argtypes = [ctypes.c_void_p, ctypes.c_int]
    x.XCloseDisplay.argtypes = [ctypes.c_void_p]
    display = x.XOpenDisplay(None)
    assert display, 'Could not connect the isolated keyboard grab'
    try:
        assert x.XGrabKeyboard(display, x.XDefaultRootWindow(display), False, 1, 1, 0) == 0
        x.XSync(display, False)
        yield
    finally:
        x.XUngrabKeyboard(display, 0)
        x.XSync(display, False)
        x.XCloseDisplay(display)


@contextlib.contextmanager
def assert_x11_stays_mapped(window):
    x = ctypes.CDLL('libX11.so.6')
    x.XOpenDisplay.argtypes = [ctypes.c_char_p]
    x.XOpenDisplay.restype = ctypes.c_void_p
    x.XSelectInput.argtypes = [ctypes.c_void_p, ctypes.c_ulong, ctypes.c_long]
    x.XSync.argtypes = [ctypes.c_void_p, ctypes.c_int]
    x.XCheckTypedWindowEvent.argtypes = [ctypes.c_void_p, ctypes.c_ulong, ctypes.c_int, ctypes.c_void_p]
    x.XCloseDisplay.argtypes = [ctypes.c_void_p]
    display = x.XOpenDisplay(None)
    assert display, 'Could not observe the settings window'
    try:
        x.XSelectInput(display, window, 1 << 17)  # StructureNotifyMask
        x.XSync(display, False)
        yield
        x.XSync(display, False)
        event = (ctypes.c_long * 24)()  # XEvent
        assert not x.XCheckTypedWindowEvent(display, window, 18, event), 'Settings briefly unmapped the main window'
    finally:
        x.XCloseDisplay(display)


def request_x11_activation(window, current):
    # Act as the task switcher in the private Openbox session. Openbox
    # makes the focus change and reports the resulting active window.
    class ClientMessage(ctypes.Structure):
        _fields_ = [('type', ctypes.c_int), ('serial', ctypes.c_ulong),
                    ('send_event', ctypes.c_int), ('display', ctypes.c_void_p),
                    ('window', ctypes.c_ulong), ('message_type', ctypes.c_ulong),
                    ('format', ctypes.c_int), ('data', ctypes.c_long * 5)]

    class Event(ctypes.Union):
        _fields_ = [('client', ClientMessage), ('padding', ctypes.c_long * 24)]

    x = ctypes.CDLL('libX11.so.6')
    x.XOpenDisplay.argtypes = [ctypes.c_char_p]
    x.XOpenDisplay.restype = ctypes.c_void_p
    x.XDefaultRootWindow.argtypes = [ctypes.c_void_p]
    x.XDefaultRootWindow.restype = ctypes.c_ulong
    x.XInternAtom.argtypes = [ctypes.c_void_p, ctypes.c_char_p, ctypes.c_int]
    x.XInternAtom.restype = ctypes.c_ulong
    x.XSendEvent.argtypes = [ctypes.c_void_p, ctypes.c_ulong, ctypes.c_int, ctypes.c_long, ctypes.POINTER(Event)]
    x.XCloseDisplay.argtypes = [ctypes.c_void_p]
    display = x.XOpenDisplay(None)
    assert display, 'Could not connect to the isolated X11 window manager'
    try:
        event = Event()
        atom = x.XInternAtom(display, b'_NET_ACTIVE_WINDOW', False)
        event.client = ClientMessage(33, 0, False, display, window, atom, 32,
                                     (ctypes.c_long * 5)(2, 0, current, 0, 0))
        mask = (1 << 19) | (1 << 20)  # SubstructureNotifyMask | SubstructureRedirectMask
        assert x.XSendEvent(display, x.XDefaultRootWindow(display), False, mask, ctypes.byref(event))
    finally:
        x.XCloseDisplay(display)


@contextlib.contextmanager
def private_audio(home):
    socket = home / 'audio.sock'
    os.environ.update(PULSE_SERVER=f'unix:{socket}', PULSE_RUNTIME_PATH=str(home/'runtime/pulse'))
    audio = home/'output.pcm'
    with subprocess.Popen(['pulseaudio', '-n', '--daemonize=no', '--use-pid-file=no', '--exit-idle-time=-1',
                           '--disable-shm=yes',
                           '-L', 'module-null-sink sink_name=fixture rate=22050 channels=1',
                           '-L', f'module-native-protocol-unix socket={socket} auth-anonymous=1'],
                          stdout=subprocess.DEVNULL) as server:
        try:
            deadline = time.monotonic() + 8
            while not socket.exists():
                assert server.poll() is None and time.monotonic() < deadline, 'Private audio server did not start'
                time.sleep(.025)
            with audio.open('wb') as stream, subprocess.Popen(
                    ['parec', '-d', 'fixture.monitor', '--raw', '--format=s16le', '--rate=22050',
                     '--channels=1', '--latency-msec=20'], stdout=stream) as recorder:
                try:
                    while audio.stat().st_size < 4096:
                        assert recorder.poll() is None and time.monotonic() < deadline, 'Private monitor unavailable'
                        time.sleep(.025)
                    yield audio
                finally:
                    recorder.terminate()
        finally:
            server.terminate()


def expect_cue(audio, byte_offset, paste):
    # Match the pitches and spacing of the Service cue. GTK and the window manager
    # share this private sink and may produce a UI sound before the clipboard cue.
    def tone(start, low, high):
        segment = pcm[start:start+440]
        cycles = sum(a < 0 <= b for a, b in zip(segment, segment[1:]))
        return max(segment, default=0) > 100 and low <= cycles <= high

    deadline = time.monotonic() + 5
    scanned = 0
    while time.monotonic() < deadline:
        with audio.open('rb') as source:
            source.seek(byte_offset)
            pcm = array.array('h')
            pcm.frombytes(source.read())
        while scanned + 3800 <= len(pcm):
            start = scanned
            scanned += 44
            first_pitch = (17, 21) if paste else (8, 11)
            if not tone(start, *first_pitch):
                continue
            # The monitor may drop the start of a short sound as its sink wakes up.
            # Require two distinct pitched bursts separated by quiet, even then.
            if paste:
                quiet = False
                for sample_offset in range(start+550, start+3300, 110):
                    if max(abs(x) for x in pcm[sample_offset:sample_offset+110]) < 50:
                        quiet = True
                    elif quiet and tone(sample_offset, 20, 25):
                        return
            elif max(abs(x) for x in pcm[start+1500:start+3050]) < 50:
                return
        time.sleep(.04)
    active = []
    for i in range(0, len(pcm)-220, 220):
        frame = pcm[i:i+220]
        peak = max(abs(x) for x in frame)
        if peak > 100:
            active.append((i//220, peak, sum(a < 0 <= b for a, b in zip(frame, frame[1:]))))
    raise AssertionError(f'Missing {"paste" if paste else "copy"} cue, active 10ms frames (index, peak, cycles): {active[:64]}')


def memory_sample(label, roots):
    parents = {}
    for path in Path('/proc').glob('[0-9]*/stat'):
        try:
            parents[int(path.parent.name)] = int(path.read_text().rsplit(')', 1)[1].split()[1])
        except (OSError, ValueError):
            continue
    selected = set(roots)
    while children := {pid for pid, parent in parents.items() if parent in selected} - selected:
        selected.update(children)
    pss = 0
    missing = 0
    for pid in selected:
        try:
            lines = Path(f'/proc/{pid}/smaps_rollup').read_text().splitlines()
            pss += int(next(line for line in lines if line.startswith('Pss:')).split()[1])
        except (OSError, StopIteration):
            missing += 1
    print(f'{label} PSS {pss/1024:.1f} MiB across {len(selected)-missing} processes, {missing} unreadable', flush=True)
    return selected


def check_native_panels(marker, desktop, service_pid, target, editor, paste_row, audio):
    import gi
    gi.require_version('Gtk', '3.0')
    from gi.repository import Gtk, Gdk, GdkPixbuf, GdkX11

    x11 = ctypes.CDLL('libX11.so.6')
    xtest = ctypes.CDLL('libXtst.so.6')
    ptr, xid = ctypes.c_void_p, ctypes.c_ulong
    x11.XOpenDisplay.argtypes, x11.XOpenDisplay.restype = [ctypes.c_char_p], ptr
    x11.XGetInputFocus.argtypes = [ptr, ctypes.POINTER(xid), ctypes.POINTER(ctypes.c_int)]
    x11.XKeysymToKeycode.argtypes = [ptr, xid]
    x11.XSync.argtypes = [ptr, ctypes.c_int]
    x11.XCloseDisplay.argtypes = [ptr]
    xtest.XTestFakeKeyEvent.argtypes = [ptr, ctypes.c_uint, ctypes.c_int, xid]
    xtest.XTestFakeMotionEvent.argtypes = [ptr, ctypes.c_int, ctypes.c_int, ctypes.c_int, xid]
    xtest.XTestFakeButtonEvent.argtypes = [ptr, ctypes.c_uint, ctypes.c_int, xid]
    display = x11.XOpenDisplay(None)
    assert display

    def pump():
        while Gtk.events_pending():
            Gtk.main_iteration_do(False)

    def chord(*syms):
        codes = [x11.XKeysymToKeycode(display, sym) for sym in syms]
        assert all(codes)
        for code in codes:
            assert xtest.XTestFakeKeyEvent(display, code, 1, 0)
        for code in reversed(codes):
            assert xtest.XTestFakeKeyEvent(display, code, 0, 0)
        x11.XSync(display, False)

    def focus():
        window, revert = xid(), ctypes.c_int()
        x11.XGetInputFocus(display, ctypes.byref(window), ctypes.byref(revert))
        return window.value

    try:
        roots = [desktop.pid, service_pid]
        processes = memory_sample('Main window open', roots)
        # Keep descriptors across close so a reparented WebKit process still
        # counts as live. A disappearing parent-child link is insufficient.
        peers = [pid for pid in processes - set(roots) if
                 Path(f'/proc/{pid}/comm').read_text().strip().startswith(('WebKit', 'dzc-desktop'))]
        assert any(Path(f'/proc/{pid}/exe').resolve() == Path(f'/proc/{desktop.pid}/exe').resolve() for pid in peers)
        watchers = [os.pidfd_open(pid) for pid in peers]
        main_id = subprocess.check_output(['xprop','-root','_NET_ACTIVE_WINDOW'], text=True).split()[-1]
        audio_start = audio.stat().st_size
        paste_row()
        deadline = time.monotonic() + 6
        while True:
            info = subprocess.run(['xwininfo', '-id', main_id], capture_output=True, text=True)
            if editor.get_text() == marker and 'Map State: IsUnMapped' in info.stdout:
                break
            assert time.monotonic() < deadline, f'Main row did not paste and hide (text={editor.get_text()!r})'
            pump()
            time.sleep(.05)
        assert info.returncode == 0, 'Paste destroyed the WebView before the configured idle timeout'
        deadline = time.monotonic() + 10
        while subprocess.run(['xwininfo', '-id', main_id], capture_output=True).returncode == 0:
            assert time.monotonic() < deadline, 'Hidden WebView survived the configured idle timeout'
            pump()
            time.sleep(.05)
        expect_cue(audio, audio_start, paste=True)
        assert target.is_active()
        assert subprocess.check_output(['xclip', '-selection', 'clipboard', '-o']).decode() == marker
        print('Verified shared React row pasted complete text, hid the main window and released it after idle', flush=True)
        try:
            ready, _, _ = select.select(watchers, [], [], 6)
            deadline = time.monotonic() + 6
            while len(ready) < len(watchers):
                pending = set(watchers)-set(ready)
                more, _, _ = select.select(list(pending), [], [], max(0, deadline-time.monotonic()))
                assert more, 'WebView child remained resident after closing the main window'
                ready.extend(more)
        finally:
            for fd in watchers: os.close(fd)
        assert desktop.poll() is None
        time.sleep(1)
        memory_sample('Main closed, before native panels', roots)
        editor.set_text('')
        audio_start = audio.stat().st_size
        other = 'Different quick-paste fixture ' + secrets.token_hex(8)
        subprocess.run(['xclip', '-selection', 'clipboard', '-i'], input=other.encode(),
                       stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, check=True)
        assert subprocess.check_output(['xclip', '-selection', 'clipboard', '-o']).decode() == other
        editor.grab_focus()
        pump()
        assert target.is_active(), 'Original editor lost focus before the resident shortcut'
        expect_cue(audio, audio_start, paste=False)
        original = focus()
        assert original not in (0, 1)
        screen = Gdk.Screen.get_default()
        work = screen.get_monitor_workarea(screen.get_primary_monitor())
        for lower in (False, True):
            target.present()
            editor.grab_focus()
            deadline = time.monotonic() + 6
            while focus() != original:
                assert time.monotonic() < deadline, 'Quick-paste placement target did not regain focus'
                pump()
                time.sleep(.025)
            px = work.x + work.width - 40 if lower else work.x + 40
            py = work.y + work.height - 40 if lower else work.y + 40
            assert xtest.XTestFakeMotionEvent(display, -1, px, py, 0)
            x11.XSync(display, False)
            chord(0xffe3, 0xffe1, ord('v'))
            deadline = time.monotonic() + 6
            while True:
                panel_id = visible_quick_panel(desktop.pid)
                if panel_id:
                    assert focus() == original, 'Positioned quick paste took keyboard focus'
                    break
                assert time.monotonic() < deadline, 'Positioned quick paste did not become visible'
                pump()
                time.sleep(.025)
            panel = GdkX11.X11Window.foreign_new_for_display(screen.get_display(), panel_id)
            assert panel
            _, left, top = panel.get_origin()
            _, _, pw, ph = panel.get_geometry()
            assert left >= work.x and top >= work.y and left+pw <= work.x+work.width and top+ph <= work.y+work.height
            edge_gap = work.x+work.width-left-pw if lower else left-work.x
            pointer_gap = py-top-ph if lower else top-py
            assert 8 <= edge_gap <= 24 and 8 <= pointer_gap <= 20, (lower, left, top, pw, ph, px, py)
            click_quick_search(desktop.pid)
            deadline = time.monotonic() + 6
            while active_x11_window() != panel_id:
                assert time.monotonic() < deadline, 'Search did not take focus'
                pump()
                time.sleep(.025)
            chord(0xff1b)
            deadline = time.monotonic() + 6
            while visible_quick_panel(desktop.pid):
                assert time.monotonic() < deadline, 'Positioned quick paste did not dismiss'
                pump()
                time.sleep(.025)
        print('Verified native quick paste follows each pointer position, flips above the bottom edge and stays in the working area', flush=True)
        target.present()
        editor.grab_focus()
        deadline = time.monotonic() + 6
        while focus() != original:
            assert time.monotonic() < deadline, 'Original editor did not regain focus after placement checks'
            pump()
            time.sleep(.025)
        chord(0xffe3, 0xffe1, ord('v'))
        deadline = time.monotonic() + 6
        while not visible_quick_panel(desktop.pid):
            assert time.monotonic() < deadline, 'Quick paste did not become visible'
            pump()
            time.sleep(.025)
        assert focus() == original
        click_quick_search(desktop.pid)
        while focus() in (0, 1, original):
            assert time.monotonic() < deadline, 'Native quick panel did not acquire input focus'
            pump()
            time.sleep(.025)
        time.sleep(.25)
        # Type the unique query into the actual native search box. Wait through
        # the IME debounce before submitting the selected row exactly once.
        for char in marker.split()[-1]:
            chord(ord(char))
        time.sleep(1)
        audio_start = audio.stat().st_size
        chord(0xff0d)
        deadline = time.monotonic() + 6
        while editor.get_text() != marker:
            assert time.monotonic() < deadline, 'Native selection did not paste full text into the original editor'
            pump()
            time.sleep(.025)
        expect_cue(audio, audio_start, paste=True)
        print('Recorded native copy and both main and closed-window quick paste cues on the private monitor')
        assert focus() == original
        print('Verified independent global shortcut, native search, Enter and full text in the original editor')

        root = Gdk.get_default_root_window()
        width, height = root.get_width(), root.get_height()
        start_x, start_y = width-150, height-150
        expected = Gdk.pixbuf_get_from_window(root, start_x+20, start_y+20, 1, 1).get_pixels()[:3]

        def read_png(w, h):
            deadline = time.monotonic() + 7
            while time.monotonic() < deadline:
                pump()
                result = subprocess.run(['xclip', '-selection', 'clipboard', '-t', 'image/png', '-o'],
                                        capture_output=True, timeout=2)
                if result.returncode == 0 and result.stdout.startswith(b'\x89PNG'):
                    loader = GdkPixbuf.PixbufLoader.new_with_type('png')
                    loader.write(result.stdout)
                    loader.close()
                    image = loader.get_pixbuf()
                    if (image.get_width(), image.get_height()) == (w, h):
                        return image
                time.sleep(.05)
            raise AssertionError(f'Expected clipboard screenshot {w}x{h}')

        chord(0xffe3, 0xffe1, ord('f'))
        read_png(width, height)
        chord(0xffe3, 0xffe1, ord('a'))
        deadline = time.monotonic()+7
        while focus() in (0, 1, original):
            assert time.monotonic() < deadline, 'Region selector did not acquire input focus'
            pump()
            time.sleep(.025)
        xtest.XTestFakeMotionEvent(display, -1, start_x, start_y, 0)
        xtest.XTestFakeButtonEvent(display, 1, 1, 50)
        xtest.XTestFakeMotionEvent(display, -1, start_x+80, start_y+65, 50)
        xtest.XTestFakeButtonEvent(display, 1, 0, 50)
        x11.XSync(display, False)
        image = read_png(80, 65)
        index = 20*image.get_rowstride()+20*image.get_n_channels()
        assert image.get_pixels()[index:index+3] == expected
        time.sleep(1)
        assert desktop.poll() is None
        memory_sample('Main closed, after native panels', roots)
        print('Verified full screenshot and native region selection with matching dimensions and frozen pixel')
    finally:
        target.destroy()
        x11.XCloseDisplay(display)


def mygo_nodes(atspi, executable):
    from gi.repository import GLib
    desktop = atspi.get_desktop(0)
    pending = []
    for index in range(desktop.get_child_count()):
        try:
            app = desktop.get_child_at_index(index)
            if app and Path(f'/proc/{app.get_process_id()}/exe').resolve(strict=True) == executable:
                pending.append(app)
        except (GLib.Error, FileNotFoundError, ProcessLookupError):
            continue
    yield from atspi_nodes(atspi, pending)


def atspi_nodes(atspi, pending):
    from gi.repository import GLib
    for _ in range(400):
        if not pending: return
        item = pending.pop()
        if item is None: continue
        try:
            name = item.get_name() or ''
            interfaces = item.get_interfaces()
            pending.extend(item.get_child_at_index(i) for i in range(item.get_child_count()))
        except GLib.Error:
            # The next scan starts with live application roots and the same deadline.
            continue
        text = ''
        if 'Text' in interfaces:
            with contextlib.suppress(GLib.Error):
                text = atspi.Text.get_text(item, 0, -1) or ''
        yield item, name, interfaces, text


def tray_item(pid, label, activate=True):
    from gi.repository import Gio, GLib
    from xml.etree import ElementTree
    bus = Gio.bus_get_sync(Gio.BusType.SESSION, None)
    def call(owner, path, interface, method, params=None):
        return bus.call_sync(owner, path, interface, method, params, None, Gio.DBusCallFlags.NONE, 2000, None).unpack()
    daemon = ('org.freedesktop.DBus', '/org/freedesktop/DBus', 'org.freedesktop.DBus')
    owners, = call(*daemon, 'ListNames')
    for name in owners:
        if not name.startswith(':'): continue
        try:
            server, = call(*daemon, 'GetConnectionUnixProcessID', GLib.Variant('(s)', (name,)))
            if server != pid: continue
        except GLib.Error:
            continue
        paths = ['/StatusNotifierItem']
        base = '/org/ayatana/NotificationItem'
        try:
            xml, = call(name, base, 'org.freedesktop.DBus.Introspectable', 'Introspect')
            paths.extend(base + '/' + node.get('name', '') for node in ElementTree.fromstring(xml).findall('node'))
        except GLib.Error:
            pass
        for path in paths:
            try:
                def prop(key):
                    value, = call(name, path, 'org.freedesktop.DBus.Properties', 'Get',
                                  GLib.Variant('(ss)', ('org.kde.StatusNotifierItem', key)))
                    return value
                if prop('Status') == 'Passive': continue
                menu = (name, prop('Menu'), 'com.canonical.dbusmenu')
                _, root = call(*menu, 'GetLayout', GLib.Variant('(iias)', (0, 1, ['label'])))
                item = next((item_id for item_id, props, _ in root[2] if props.get('label') == label), None)
                if item is not None:
                    if activate:
                        call(*menu, 'Event', GLib.Variant('(isvu)', (item, 'clicked', GLib.Variant('i', 0), 0)))
                    return True
            except GLib.Error:
                continue
    return False


def visible_main_window(resident_pid, executable):
    import re
    windows = subprocess.check_output(['xprop', '-root', '_NET_CLIENT_LIST'], text=True)
    for xid in re.findall(r'0x[0-9a-fA-F]+', windows):
        props = subprocess.run(['xprop', '-id', xid, '_NET_WM_NAME', '_NET_WM_PID'], capture_output=True, text=True)
        if '_NET_WM_NAME(UTF8_STRING) = "DezirClip"' not in props.stdout: continue
        pid = props.stdout.split()[-1]
        if not pid.isdecimal(): continue
        try:
            if Path(f'/proc/{pid}/exe').resolve(strict=True) != executable: continue
            if int(Path(f'/proc/{pid}/stat').read_text().rsplit(')', 1)[1].split()[1]) != resident_pid: continue
        except (FileNotFoundError, ProcessLookupError):
            continue
        info = subprocess.run(['xwininfo', '-id', xid], capture_output=True, text=True)
        if 'Map State: IsViewable' in info.stdout: return int(xid, 16)
    return False


def check_pinned(row, atspi, gtk, marker, target, editor, executable, resident, history_menus_only=False):
    def wait_for(check, message, timeout=8):
        deadline = time.monotonic() + timeout
        while time.monotonic() < deadline:
            while gtk.events_pending(): gtk.main_iteration_do(False)
            result = check()
            if result: return result
            time.sleep(.04)
        tree = [(name, text[:80]) for _, name, _, text in mygo_nodes(atspi, executable) if name or text]
        raise AssertionError(f'{message}: {tree}')

    def find_item(name, text=False):
        for item, label, interfaces, content in mygo_nodes(atspi, executable):
            if text:
                if content == name: return item
            elif label == name and 'Action' in interfaces: return item

    def find_menu_item(name):
        # A card's toolbar can publish its identically named button before the context menu.
        return next((item for item, label, interfaces, _ in mygo_nodes(atspi, executable)
                     if label == name and 'Action' in interfaces and item.get_role() == atspi.Role.MENU_ITEM
                     and item.get_state_set().contains(atspi.StateType.SENSITIVE)), None)

    main = subprocess.check_output(['xprop', '-root', '_NET_ACTIVE_WINDOW'], text=True).split()[-1]
    assert '_NET_WM_STATE_ABOVE' in subprocess.check_output(['xprop','-id',main,'_NET_WM_STATE'], text=True)
    bounds = atspi.Component.get_extents(row, atspi.CoordType.SCREEN)
    def click():
        assert atspi.generate_mouse_event(bounds.x + bounds.width//2, bounds.y + bounds.height//2, 'b1c')
    click()
    wait_for(lambda: target.is_active() and editor.get_text() == marker, 'First pinned paste failed')
    assert subprocess.run(['xwininfo','-id',main], capture_output=True).returncode == 0
    # Change the clipboard without adding another history row to the no-capture fixture.
    from gi.repository import Gdk
    clipboard = gtk.Clipboard.get(Gdk.SELECTION_CLIPBOARD)
    sentinel = 'pending manual copy'
    clipboard.set_text(sentinel, -1)
    click()
    wait_for(lambda: clipboard.wait_for_text() == marker, 'Missing target did not fall back to copying selected content')
    assert find_item('仅复制') is None and find_item('取消') is None
    assert editor.get_text() == marker
    print('Verified native pinned window, first delivery, and automatic copy fallback without dialog or replay')
    alternate = gtk.Window(title='Second independent paste target')
    other = gtk.Entry()
    alternate.add(other)
    alternate.show_all()
    other.grab_focus()
    alternate.present()
    try:
        wait_for(alternate.is_active, 'Second editor did not acquire focus')
        # A real configured global shortcut must bind the editor before the MyGo window regains focus.
        keymap = Gdk.Keymap.get_for_display(Gdk.Display.get_default())
        def shortcut(keys=(Gdk.KEY_Control_L, Gdk.KEY_Shift_L, Gdk.KEY_F8)):
            for pressed in (True, False):
                for sym in (keys if pressed else reversed(keys)):
                    mapped, entries = keymap.get_entries_for_keyval(sym)
                    assert mapped and entries
                    assert atspi.generate_keyboard_event(entries[0].keycode, None,
                        atspi.KeySynthType.PRESS if pressed else atspi.KeySynthType.RELEASE)
        def main_active():
            return subprocess.check_output(['xprop','-root','_NET_ACTIVE_WINDOW'], text=True).split()[-1] == main
        shortcut()
        wait_for(main_active, 'Configured keyboard shortcut did not focus the existing MyGo window')
        tags = wait_for(lambda: find_item('标签') or find_item('标签管理'), 'Missing tag library command')
        assert atspi.Action.do_action(tags, 0)
        wait_for(lambda: find_item('添加条目'), 'The tag library did not open with a selected tag')
        tag = wait_for(lambda: find_item('test-tag'), 'The fixture tag is absent from the tag library')
        assert atspi.Action.do_action(tag, 0)
        tagged = wait_for(lambda: find_item(marker, text=True), 'Tagged history row missing')
        bounds = atspi.Component.get_extents(tagged, atspi.CoordType.SCREEN)
        click()
        wait_for(lambda: alternate.is_active() and other.get_text() == marker, 'Tag row did not paste into the second editor')
        assert editor.get_text() == marker
        clipboard.set_text(sentinel, -1)
        tagged = wait_for(lambda: find_item(marker, text=True), 'Tag row disappeared after delivery')
        bounds = atspi.Component.get_extents(tagged, atspi.CoordType.SCREEN)
        click()
        wait_for(lambda: clipboard.wait_for_text() == marker, 'Tag-row manual copy did not write its source')
        assert find_item('仅复制') is None and find_item('取消') is None
        assert other.get_text() == marker and editor.get_text() == marker
        add = wait_for(lambda: find_item('添加条目'), 'Missing manual entry command')
        assert atspi.Action.do_action(add, 0)
        field = wait_for(lambda: next((item for item, name, interfaces, _ in mygo_nodes(atspi, executable)
                                   if name == '条目文本' and 'Text' in interfaces), None),
                         'Manual text editor did not open')
        note = 'manual' + secrets.token_hex(8)
        assert atspi.Component.grab_focus(field)
        for char in note:
            shortcut((ord(char),))
        wait_for(lambda: find_item(note, text=True), 'Manual editor did not receive the note')
        save = wait_for(lambda: find_item('保存'), 'Missing save action')
        assert atspi.Action.do_action(save, 0)
        wait_for(lambda: find_item(note, text=True) if find_item('保存') is None else None,
                 'Manual note did not appear in its original tag after saving')
        print('Verified creating a manual text entry in the native tag library')
        saved = find_item(note, text=True)
        bounds = atspi.Component.get_extents(saved, atspi.CoordType.SCREEN)
        assert atspi.generate_mouse_event(bounds.x + bounds.width//2, bounds.y + bounds.height//2, 'b3c')
        wait_for(lambda: find_menu_item('隐私管理'), 'Missing privacy branch on the saved entry')

        def focused_menu_item(label):
            item = find_menu_item(label)
            return item if item and item.get_state_set().contains(atspi.StateType.FOCUSED) else None

        def side_by_side(root, leaf):
            parent = atspi.Component.get_extents(root, atspi.CoordType.SCREEN)
            child = atspi.Component.get_extents(leaf, atspi.CoordType.SCREEN)
            return parent.width > 0 and child.width > 0 and (
                child.x + child.width <= parent.x or child.x >= parent.x + parent.width)

        shortcut((Gdk.KEY_End,))
        privacy = wait_for(lambda: focused_menu_item('隐私管理'), 'End did not reach the privacy branch')
        shortcut((Gdk.KEY_Right,))
        manage = wait_for(lambda: find_menu_item('管理隐私规则…'), 'Privacy submenu did not open')
        assert side_by_side(privacy, manage), 'Privacy submenu overlapped the root menu'
        shortcut((Gdk.KEY_Escape,))
        wait_for(lambda: focused_menu_item('隐私管理') and find_menu_item('管理隐私规则…') is None,
                 'Escape did not return focus to the privacy parent')
        shortcut((Gdk.KEY_Up,))
        transforms = wait_for(lambda: focused_menu_item('文本转换'), 'Up did not reach the text tools')
        shortcut((Gdk.KEY_Right,))
        uppercase = wait_for(lambda: find_menu_item('转大写'), 'Text conversion submenu did not load available actions')
        assert side_by_side(transforms, uppercase), 'Text conversion submenu overlapped the root menu'
        shortcut((Gdk.KEY_Escape,))
        wait_for(lambda: focused_menu_item('文本转换') and find_menu_item('转大写') is None,
                 'Escape did not return focus to the text conversion parent')
        shortcut((Gdk.KEY_Escape,))
        wait_for(lambda: not find_menu_item('文本转换') and main_active(),
                 'Escape did not dismiss just the root menu')
        assert atspi.generate_mouse_event(bounds.x + bounds.width//2, bounds.y + bounds.height//2, 'b3c')
        wait_for(lambda: find_menu_item('编辑标签'), 'The root menu could not be reopened')
        shortcut((Gdk.KEY_Home,))
        print('Verified the native history menu keeps both submenus beside the root and restores keyboard focus')
        edit_tags = wait_for(lambda: find_menu_item('编辑标签'), 'Missing edit-tags action on the saved entry')
        assert atspi.Action.do_action(edit_tags, 0)
        field = wait_for(lambda: next((item for item, name, interfaces, _ in mygo_nodes(atspi, executable)
                                       if name == '标签名称' and 'Text' in interfaces), None),
                         'The native tag name field did not open')
        assert atspi.Component.grab_focus(field)
        extra = 'tag' + secrets.token_hex(5)
        for char in extra:
            shortcut((ord(char),))
        save = wait_for(lambda: find_item('保存'), 'Missing save action in the entry tag editor')
        assert atspi.Action.do_action(save, 0)

        def entry_has_both_tags():
            with sqlite3.connect(os.environ['DEZIRCLIP_DB_PATH']) as db:
                tags = db.execute('SELECT tag FROM entry_tags JOIN clipboard_history ON clipboard_history.id = entry_tags.entry_id '
                                  'WHERE clipboard_history.content=? ORDER BY tag', (note,)).fetchall()
            return tags == [(extra,), ('test-tag',)] and find_item('保存') is None

        wait_for(entry_has_both_tags, 'The tag editor did not save the new tag alongside the original tag')
        print('Verified saving entry tags through the native editor and the real Service')
        saved = wait_for(lambda: find_item(note, text=True), 'The saved entry did not return after its tag update')
        bounds = atspi.Component.get_extents(saved, atspi.CoordType.SCREEN)
        assert atspi.generate_mouse_event(bounds.x + bounds.width//2, bounds.y + bounds.height//2, 'b3c')
        qr = wait_for(lambda: find_menu_item('二维码'), 'Missing QR action on the saved entry')
        assert atspi.Action.do_action(qr, 0)
        wait_for(lambda: any(name == '二维码' and item.get_role() == atspi.Role.IMAGE
                             for item, name, _, _ in mygo_nodes(atspi, executable)),
                 'The native QR dialog did not render its image')
        copy_svg = wait_for(lambda: find_item('复制 SVG'), 'Missing SVG copy action')
        assert atspi.Action.do_action(copy_svg, 0)
        wait_for(lambda: '<svg' in (clipboard.wait_for_text() or ''), 'SVG did not reach the system clipboard')
        assert other.get_text() == marker and editor.get_text() == marker
        close = wait_for(lambda: find_item('关闭'), 'Missing QR dialog close action')
        assert atspi.Action.do_action(close, 0)
        print('Verified QR preview and SVG copy from the shared tag row without pasting into either editor')
        if history_menus_only:
            return
        alternate.present()
        wait_for(alternate.is_active, 'Second editor did not regain focus')
        shortcut()
        wait_for(main_active, 'Shortcut failed to show the pinned window again')
        shortcut()
        wait_for(lambda: 'IsUnMapped' in subprocess.check_output(['xwininfo','-id',main], text=True),
                 'Foreground shortcut did not hide the window')
        shortcut()
        wait_for(main_active, 'Resident shortcut did not reveal the same window')
        wait_for(lambda: any(label == '搜索此标签内容' for _, label, _, _ in mygo_nodes(atspi, executable))
                 and find_item(note, text=True),
                 'Shortcut wake did not preserve the selected tag and its contents')
        back = wait_for(lambda: find_item('返回'), 'Missing tag panel back action')
        assert atspi.Action.do_action(back, 0)
        wait_for(lambda: find_item('图片'), 'Tag panel back action did not restore history')
        print('Verified tag-row paste and shortcut hide/show preserve the same native renderer and selected tag')
        def open_settings_group(name, control):
            if not find_item(control):
                heading = wait_for(lambda: find_item(name) or find_item(name, text=True), f'{name} settings unavailable')
                if 'Action' in heading.get_interfaces():
                    assert atspi.Action.do_action(heading, 0)
                else:
                    atspi.Component.scroll_to(heading, atspi.ScrollType.ANYWHERE)
                    box = atspi.Component.get_extents(heading, atspi.CoordType.SCREEN)
                    assert atspi.generate_mouse_event(box.x + box.width//2, box.y + box.height//2, 'b1c')
            return wait_for(lambda: find_item(control), f'{control} did not appear')

        def open_appearance(settings, group, theme):
            button = wait_for(lambda: find_item(settings), 'Settings button unavailable')
            box = atspi.Component.get_extents(button, atspi.CoordType.SCREEN)
            assert atspi.generate_mouse_event(box.x + box.width//2, box.y + box.height//2, 'b1c')
            return open_settings_group(group, theme)

        note_row = wait_for(lambda: find_item(note, text=True), 'Reopened history did not restore the saved note')
        def open_in_row(node):
            if node.get_name() == '打开' and 'Action' in node.get_interfaces():
                return node
            for index in range(node.get_child_count()):
                action = open_in_row(node.get_child_at_index(index))
                if action: return action
        bounds = atspi.Component.get_extents(note_row, atspi.CoordType.SCREEN)
        assert atspi.generate_mouse_event(bounds.x + bounds.width//2, bounds.y + bounds.height//2, 'abs')
        def row_action():
            parent = find_item(note, text=True)
            while parent and parent.get_role() != atspi.Role.DOCUMENT_WEB:
                button = open_in_row(parent)
                if button: return button
                parent = parent.get_parent()
        open_note = wait_for(row_action, 'Selected row did not expose its Open action')
        with sqlite3.connect(os.environ['DEZIRCLIP_DB_PATH']) as db:
            entry_id, used = db.execute('SELECT id, use_count FROM clipboard_history WHERE content=?', (note,)).fetchone()
            assert atspi.Action.do_action(open_note, 0)
            note += ' externally edited'
            wait_for(lambda: db.execute('SELECT content,use_count FROM clipboard_history WHERE id=?', (entry_id,)).fetchone() == (note, used + 1),
                     'Opening the row did not persist the external edit and exactly one use')
        wait_for(lambda: find_item(note, text=True), 'External edit notification did not refresh the history')
        print('Verified MyGo Open launches the system text handler and the Rust Service writes its edit back to the original row')
        cli = executable.with_name('dzc')
        subprocess.run([cli, 'privacy', 'on', '--seconds', '60'], check=True)
        try:
            (Path.home()/'finish-edit').touch()
            wait_for((Path.home()/'late-edit-written').is_file, 'External editor did not finish its late write')
        finally:
            subprocess.run([cli, 'privacy', 'off'], check=True)
        time.sleep(2.2)
        with sqlite3.connect(os.environ['DEZIRCLIP_DB_PATH']) as db:
            assert db.execute('SELECT content,use_count FROM clipboard_history WHERE id=?', (entry_id,)).fetchone() == (note, used + 1)
        print('Verified an editor retaining its original file cannot write through a changed privacy epoch')
        retro = open_appearance('设置', '界面设置', '复古')
        assert atspi.Action.do_action(retro, 0)
        dark = wait_for(lambda: find_item('深色'), 'Dark mode unavailable')
        assert atspi.Action.do_action(dark, 0)
        english = wait_for(lambda: find_item('English'), 'English language unavailable')
        assert atspi.Action.do_action(english, 0)
        with sqlite3.connect(os.environ['DEZIRCLIP_DB_PATH']) as db:
            wait_for(lambda: dict(db.execute("SELECT key, value FROM settings WHERE key IN ('app.theme','app.color_mode','app.language')"))
                     == {'app.theme': 'retro', 'app.color_mode': 'dark', 'app.language': 'en'}, 'Appearance changes did not reach the profile')
            font_input = wait_for(lambda: next((item for item, name, _, _ in mygo_nodes(atspi, executable)
                                                if name == 'Interface font' and item.get_role() == atspi.Role.COMBO_BOX), None),
                                  'UI font selector unavailable')
            atspi.Component.scroll_to(font_input, atspi.ScrollType.ANYWHERE)
            assert atspi.Component.grab_focus(font_input)
            shortcut((Gdk.KEY_Down,))
            wait_for(lambda: any(item.get_role() == atspi.Role.LIST_ITEM and 'Action' in interfaces
                                 and name != 'Default (Theme)'
                                 for item, name, interfaces, _ in mygo_nodes(atspi, executable)),
                     'Installed font options did not load')
            # Start on the theme default, then select the first installed proportional family.
            shortcut((Gdk.KEY_Home,))
            shortcut((Gdk.KEY_Down,))
            shortcut((Gdk.KEY_Return,))
            family = wait_for(lambda: next((value for value, in db.execute(
                "SELECT value FROM settings WHERE key='app.font_main'") if value), None), 'UI font selection was not saved')
        # AT-SPI can operate on background controls. Address the actual window
        # before asking the window manager to close it.
        def settings_window():
            for window in Gdk.Screen.get_default().get_window_stack() or []:
                xid = str(window.get_xid())
                props = subprocess.run(['xprop', '-id', xid, '_NET_WM_NAME', '_NET_WM_PID'],
                                       capture_output=True, text=True)
                if '_NET_WM_NAME(UTF8_STRING) = "DezirClip"' not in props.stdout:
                    continue
                pid = props.stdout.split()[-1]
                if pid.isdecimal() and Path(f'/proc/{pid}/exe').resolve() == executable:
                    return window
        settings_main = wait_for(settings_window, 'Cannot identify MyGo settings window')
        original = settings_main.get_xid()
        def client_size(xid):
            import re
            info = subprocess.check_output(['xwininfo','-id',str(xid)], text=True)
            return tuple(int(re.search(rf'^\s*{key}: (\d+)$', info, re.M).group(1)) for key in ('Width','Height'))
        assert client_size(original) == (660, 620), 'Existing profile size was not restored'
        settings_main.resize(689, 597)
        settings_main.get_display().sync()
        def saved_size(connection):
            return dict(connection.execute("SELECT key,value FROM settings WHERE key IN ('app.window_width','app.window_height')"))
        with sqlite3.connect(os.environ['DEZIRCLIP_DB_PATH']) as db:
            wait_for(lambda: saved_size(db) == {'app.window_width':'689', 'app.window_height':'597'},
                     'Resizing the real window did not persist the physical client size')
        settings_main.focus(Gdk.CURRENT_TIME)
        wait_for(lambda: subprocess.check_output(['xprop','-root','_NET_ACTIVE_WINDOW'], text=True).split()[-1]
                 == hex(original), 'Settings window did not receive focus')
        settings_main.resize(703, 585)
        settings_main.get_display().sync()
        wait_for(lambda: client_size(original) == (703, 585), 'Final native resize did not complete')
        shortcut((Gdk.KEY_Alt_L, Gdk.KEY_F4))
        wait_for(lambda: subprocess.run(['xwininfo','-id',str(original)], capture_output=True).returncode != 0,
                 'Settings window did not close')
        with sqlite3.connect(os.environ['DEZIRCLIP_DB_PATH']) as db:
            wait_for(lambda: saved_size(db) == {'app.window_width':'703', 'app.window_height':'585'},
                     'Closing the window lost its final resize')
        shortcut()
        wait_for(lambda: find_item('Images'), 'Recreated window did not restore the selected language')
        reopened = wait_for(settings_window, 'Cannot inspect recreated main window')
        measured = client_size(reopened.get_xid())
        assert measured == (703, 585), f'Recreated X11 client size {measured}, expected (703, 585)'
        print('Verified saved dimensions and a live resize survive window recreation')
        selected = open_appearance('Settings', 'Appearance', 'Retro')
        states = selected.get_state_set()
        selected_states = (atspi.StateType.CHECKED, atspi.StateType.SELECTED, atspi.StateType.PRESSED)
        assert any(states.contains(state) for state in selected_states), f'Retro theme is not selected: {states.get_states()}'
        def opacity_slider():
            return wait_for(lambda: next((node for node, name, interfaces, _ in mygo_nodes(atspi, executable)
                                          if name == 'Preview opacity' and 'Value' in interfaces
                                          and node.get_state_set().contains(atspi.StateType.SENSITIVE)), None),
                            'Enabled preview opacity slider')

        with sqlite3.connect(os.environ['DEZIRCLIP_DB_PATH']) as db:
            def saved_opacity(value):
                return db.execute("SELECT value FROM settings WHERE key='app.preview_opacity'").fetchone() == (str(value),)

            # The Linux MyGo adapter treats each AT-SPI SetValue as one step toward the requested value.
            current = int(atspi.Value.get_current_value(opacity_slider()))
            for value in (0, 100, 99):
                step = 1 if value > current else -1
                for expected in range(current + step, value + step, step):
                    opacity = opacity_slider()
                    assert atspi.Value.set_current_value(opacity, expected)
                    wait_for(lambda: saved_opacity(expected) and atspi.Value.get_current_value(opacity) == expected,
                             f'Preview opacity {expected} did not reach the Service')
                current = value
        print('Verified both preview opacity endpoints and the accessibility decrement through the real Service')
        wait_for(lambda: find_item(family, text=True), 'Recreated window did not restore the selected font family')
        print('Verified saved theme, color mode, language and installed UI font selection in the recreated window')
        details = open_settings_group('About', 'View build details')
        update_help = wait_for(lambda: find_item('Setting help: Software updates'), 'Software updates help button missing')
        assert atspi.Action.do_action(update_help, 0)
        portable_guidance = ('Portable copies need manual updates. Get the full package for your platform from the release page, '
                             'keep the data directory, then replace program files.')
        wait_for(lambda: any(portable_guidance in content for _, _, _, content in mygo_nodes(atspi, executable)),
                 'MyGo ZIP manual update guidance missing after opening help')
        assert atspi.Action.do_action(update_help, 0)
        with sqlite3.connect(os.environ['DEZIRCLIP_DB_PATH']) as db:
            for label, key, value in [('Stable','app.update_channel','stable'), ('Preview','app.update_channel','preview'),
                                      ('Check for updates automatically','app.update_auto_check','true'),
                                      ('Check for updates automatically','app.update_auto_check','false')]:
                def enabled_update_control():
                    node = find_item(label)
                    return node if node and node.get_state_set().contains(atspi.StateType.SENSITIVE) else None

                control = wait_for(enabled_update_control, f'{label} was unavailable')
                assert atspi.Action.do_action(control, 0)
                wait_for(lambda: db.execute("SELECT value FROM settings WHERE key=?", (key,)).fetchone() == (value,),
                         f'{key}={value} did not reach the Service')
        assert atspi.Action.do_action(wait_for(lambda: find_item('Check now'), 'Manual update check button'), 0)
        wait_for(lambda: find_item('Cannot reach the update service. Check your connection and retry. The app still works offline.', text=True),
                 'Manual update check did not report the isolated proxy failure', timeout=32)
        print('Verified shared updater settings, manual ZIP guidance and offline channel check')
        assert atspi.Action.do_action(details, 0)
        build = json.loads(subprocess.check_output([executable, '--build-info']))
        for value in [build['mygo_version'], build['target'], build['build_id']]:
            wait_for(lambda: find_item(value, text=True), f'Main window did not report its own build detail {value}')
        open_settings_group('Data Management', 'Export Clipboard History')
        directory = str(Path(os.environ['DEZIRCLIP_DB_PATH']).parent)
        wait_for(lambda: find_item(directory, text=True), 'Settings did not display the active Rust profile')
        print('Verified About shows the running MyGo binary identity and Data Management shows the isolated Service profile')
        login = open_settings_group('General', 'Launch at Startup')
        silent = wait_for(lambda: find_item('Silent Start'), 'Silent Start checkbox missing')
        hide_tray = wait_for(lambda: find_item('Hide Tray Icon'), 'Hide Tray Icon checkbox missing')
        with sqlite3.connect(os.environ['DEZIRCLIP_DB_PATH']) as db:
            for label, key, enabled in [('Preview with arrow keys', 'app.preview_keyboard_enabled', True),
                                        ('Preview with arrow keys', 'app.preview_keyboard_enabled', False),
                                        ('Tag manager', 'app.tag_manager_enabled', False),
                                        ('Tag manager', 'app.tag_manager_enabled', True),
                                        ('Sound Effects', 'app.sound_enabled', True),
                                        ('Paste Sound', 'app.sound_paste_enabled', False),
                                        ('Paste Sound', 'app.sound_paste_enabled', True),
                                        ('Sound Effects', 'app.sound_enabled', False)]:
                checkbox = wait_for(lambda: find_item(label), f'{label} checkbox missing')
                wait_for(lambda: checkbox.get_state_set().contains(atspi.StateType.SENSITIVE), f'{label} did not become editable')
                assert atspi.Action.do_action(checkbox, 0)
                wait_for(lambda: db.execute("SELECT value FROM settings WHERE key=?", (key,)).fetchone() == (str(enabled).lower(),)
                         and checkbox.get_state_set().contains(atspi.StateType.CHECKED) == enabled,
                         f'{label} did not reflect the committed setting')
            follow = wait_for(lambda: find_item('Follow Mouse Position'), 'Follow Mouse Position checkbox missing')
            assert follow.get_state_set().contains(atspi.StateType.CHECKED) and atspi.Action.do_action(follow, 0)
            wait_for(lambda: db.execute("SELECT value FROM settings WHERE key='app.follow_mouse'").fetchone() == ('false',)
                     and not follow.get_state_set().contains(atspi.StateType.CHECKED), 'Follow Mouse setting did not persist')
            dock = wait_for(lambda: find_item('Edge Docking'), 'Edge Docking checkbox missing')
            window = wait_for(settings_window, 'Cannot identify window for docking')
            screen = Gdk.Screen.get_default()
            pointer = screen.get_display().get_default_seat().get_pointer()
            original = window.get_frame_extents()
            pointer.warp(screen, 50, 170)
            window.move(0,140)
            screen.get_display().sync()
            wait_for(lambda: window.get_frame_extents().x <= 5, 'Test window did not reach left edge')
            expected_frame = window.get_frame_extents()
            assert atspi.Action.do_action(dock, 0)
            wait_for(lambda: db.execute("SELECT value FROM settings WHERE key='app.edge_docking'").fetchone() == ('true',),
                     'Edge docking preference not committed')
            assert atspi.generate_mouse_event(50, 170, 'b1p')
            try:
                pointer.warp(screen, screen.get_width()-15, 170)
                screen.get_display().sync()
                time.sleep(1.1)
                assert visible_main_window(resident, executable), 'Docked during a mouse drag'
            finally:
                assert atspi.generate_mouse_event(screen.get_width()-15, 170, 'b1r')
            wait_for(lambda: not visible_main_window(resident, executable), 'Left-edge window did not retract')
            pointer.warp(screen, 1, 20)
            screen.get_display().sync()
            time.sleep(.4)
            assert not visible_main_window(resident, executable), 'Unrelated part of screen edge revealed the window'
            pointer.warp(screen, 1, 180)
            screen.get_display().sync()
            wait_for(lambda: visible_main_window(resident, executable), 'Hover did not restore the docked window')

            def restored_frame():
                frame = window.get_frame_extents()
                return abs(frame.x - expected_frame.x) <= 5 and abs(frame.y - expected_frame.y) <= 5 \
                    and (frame.width, frame.height) == (expected_frame.width, expected_frame.height)

            wait_for(restored_frame, 'Hover moved or resized the docked window')
            for _ in range(2):
                pointer.warp(screen, screen.get_width()-15, 180)
                screen.get_display().sync()
                wait_for(lambda: not visible_main_window(resident, executable), 'Repeated docking did not retract')
                pointer.warp(screen, 1, 180)
                screen.get_display().sync()
                wait_for(lambda: visible_main_window(resident, executable) and restored_frame(),
                         'Repeated docking lost the saved position or size')
            assert atspi.Action.do_action(wait_for(lambda: find_item('Edge Docking'), 'Restored settings missing'), 0)
            wait_for(lambda: db.execute("SELECT value FROM settings WHERE key='app.edge_docking'").fetchone() == ('false',),
                     'Turning off docking did not persist')
            pointer.warp(screen, screen.get_width()-15,180)
            screen.get_display().sync()
            time.sleep(1)
            assert visible_main_window(resident, executable), 'Disabled docking still concealed the window'
            window.move(original.x,original.y)
            screen.get_display().sync()
            print('Verified native edge docking from Settings, mouse drag suppression, bounded edge reveal and disabling')
            for hidden in [True, False]:
                assert atspi.Action.do_action(hide_tray, 0)
                wait_for(lambda: db.execute("SELECT value FROM settings WHERE key='app.hide_tray_icon'").fetchone() == (str(hidden).lower(),)
                         and hide_tray.get_state_set().contains(atspi.StateType.CHECKED) == hidden
                         and tray_item(resident, '显示／隐藏', activate=False) != hidden,
                         'Resident tray visibility did not match the saved choice')
        print('Verified Hide Tray Icon removes and restores the live native tray from the shared WebView')
        assert not silent.get_state_set().contains(atspi.StateType.CHECKED)
        assert atspi.Action.do_action(silent, 0)
        with sqlite3.connect(os.environ['DEZIRCLIP_DB_PATH']) as db:
            wait_for(lambda: db.execute("SELECT value FROM settings WHERE key='app.silent_start'").fetchone() == ('true',)
                     and silent.get_state_set().contains(atspi.StateType.CHECKED), 'Silent Start did not persist')
        entry = Path(os.environ['XDG_CONFIG_HOME'])/'autostart/dezirclip.desktop'
        assert login.get_state_set().contains(atspi.StateType.CHECKED)
        assert atspi.Action.do_action(login, 0)
        wait_for(lambda: not entry.exists()
                 and not login.get_state_set().contains(atspi.StateType.CHECKED)
                 and login.get_state_set().contains(atspi.StateType.SENSITIVE),
                 'Turning off login did not remove the owned desktop entry and re-enable the control')
        assert atspi.Action.do_action(login, 0)
        wait_for(lambda: entry.is_file() and login.get_state_set().contains(atspi.StateType.CHECKED),
                 'Turning on login did not register the MyGo desktop')
        assert json.loads(subprocess.check_output([executable.with_name('dzc'), 'desktop-tools', 'login-status']))
        open_settings_group('Data Management', 'Export Clipboard History')
        print('Verified the shared Launch at Startup checkbox reads and toggles the real isolated login registration')
        open_settings_group('Default Applications', 'Text')
        def text_handler():
            return next((item for item, name, _, _ in mygo_nodes(atspi, executable)
                         if name == 'Text' and item.get_role() == atspi.Role.COMBO_BOX), None)
        select_app = wait_for(text_handler, 'Text application selector unavailable')
        wait_for(lambda: any('dzc-system-fixture.desktop' in text for _, _, _, text in mygo_nodes(atspi, executable)),
                 'The operating system default text handler did not appear')
        atspi.Component.scroll_to(select_app, atspi.ScrollType.ANYWHERE)
        assert atspi.Component.grab_focus(select_app)
        for char in 'dzcfixture':
            shortcut((ord(char),))
        wait_for(lambda: any('DzcFixture Viewer' in (name + text) for _, name, _, text in mygo_nodes(atspi, executable)),
                 'Installed user application did not appear')
        shortcut((Gdk.KEY_Return,))
        with sqlite3.connect(os.environ['DEZIRCLIP_DB_PATH']) as db:
            def saved_app():
                return db.execute("SELECT value FROM settings WHERE key='app.text'").fetchone()
            wait_for(lambda: saved_app() == ('/bin/cat',), 'Rust Service did not save the installed text handler')
            def focus_saved_selector():
                selector = text_handler()
                return selector and selector.get_state_set().contains(atspi.StateType.SENSITIVE) and atspi.Component.grab_focus(selector)
            wait_for(focus_saved_selector, 'Text application selector did not reactivate after saving')
            shortcut((Gdk.KEY_Down,))
            system_default = wait_for(lambda: next((item for item, name, interfaces, _ in mygo_nodes(atspi, executable)
                                    if name.startswith('[System Default]') and 'dzc-system-fixture.desktop' in name
                                    and item.get_role() == atspi.Role.LIST_ITEM and 'Action' in interfaces), None),
                                      'Text selector did not expose the system option')
            assert atspi.Action.do_action(system_default, 0)
            wait_for(lambda: saved_app() == ('',), 'Returning to the system handler did not clear the override')
        open_settings_group('Data Management', 'Export Clipboard History')
        print('Verified system association, selection of an installed application and restoration of the default')
        imported_note = 'import-' + secrets.token_hex(8)
        backup = Path(os.environ['HOME'])/'fixture-backup.json'
        backup.write_text(json.dumps({'version': 'dezirclip-export-v2', 'exported_at': 1, 'entries': [{
            'id': 1000000, 'content_type': 'text', 'content': imported_note, 'created_at': 1, 'updated_at': 1, 'tags': []
        }]}))
        def action(name):
            return next((item for item, label, interfaces, _ in mygo_nodes(atspi, executable)
                         if label.casefold() == name.casefold() and 'Action' in interfaces), None)
        assert atspi.Action.do_action(action('Import Clipboard History'), 0)
        browse = wait_for(lambda: action('Browse File...'), 'Backup file chooser button unavailable')
        def choose_file(browse, path):
            previous_main = subprocess.check_output(['xprop','-root','_NET_ACTIVE_WINDOW'], text=True).split()[-1]
            assert atspi.Action.do_action(browse, 0)
            wait_for(lambda: subprocess.check_output(['xprop','-root','_NET_ACTIVE_WINDOW'], text=True).split()[-1] != previous_main
                     and action('Open'), 'Native file chooser did not open')
            shortcut((Gdk.KEY_Control_L, Gdk.KEY_l))
            location = wait_for(lambda: next((item for item, _, interfaces, _ in mygo_nodes(atspi, executable)
                                if 'EditableText' in interfaces and item.get_state_set().contains(atspi.StateType.FOCUSED)), None),
                                'Native file chooser location field did not take focus')
            assert atspi.EditableText.set_text_contents(location, str(path))
            accept_file = wait_for(lambda: next((item for item, label, interfaces, _ in mygo_nodes(atspi, executable)
                                   if label == 'Open' and item.get_role() == atspi.Role.PUSH_BUTTON and 'Action' in interfaces
                                   and item.get_state_set().contains(atspi.StateType.SENSITIVE)), None),
                                   'Native chooser did not enable Open')
            assert atspi.Action.do_action(accept_file, 0)
        backup_window = wait_for(settings_window, 'Backup settings window unavailable')
        def active_xid():
            return int(subprocess.check_output(
                ['xprop', '-root', '_NET_ACTIVE_WINDOW'], text=True).split()[-1], 16)
        def backup_focused():
            return active_xid() == backup_window.get_xid()
        def focus_backup():
            current = active_xid()
            if current != backup_window.get_xid():
                request_x11_activation(backup_window.get_xid(), current)
            wait_for(backup_focused, 'The backup dialog did not regain window-manager focus')
        focus_backup()
        choose_file(browse, backup)
        wait_for(lambda: find_item(str(backup), text=True), 'The chooser did not return the selected backup')
        focus_backup()
        wait_for(lambda: find_item(imported_note, text=True), 'Selected backup did not show its preview')
        editor_window = alternate.get_window().get_xid()
        request_x11_activation(editor_window, active_xid())
        wait_for(lambda: active_xid() == editor_window, 'Independent editor did not regain focus during backup preview')
        wait_for(lambda: not find_item(imported_note, text=True), 'Backup preview remained visible after losing focus')
        focus_backup()
        wait_for(lambda: find_item(imported_note, text=True), 'Backup preview did not return on refocus')
        def import_submit():
            for item, label, interfaces, _ in mygo_nodes(atspi, executable):
                if (label != 'Import Clipboard History' or item.get_role() != atspi.Role.PUSH_BUTTON
                        or 'Action' not in interfaces or not item.get_state_set().contains(atspi.StateType.SENSITIVE)):
                    continue
                ancestor = item.get_parent()
                while ancestor and ancestor.get_role() != atspi.Role.DIALOG:
                    ancestor = ancestor.get_parent()
                if ancestor:
                    return item
        submit = wait_for(import_submit, 'Backup dialog did not enable Import')
        assert atspi.Action.do_action(submit, 0)
        with sqlite3.connect(os.environ['DEZIRCLIP_DB_PATH']) as db:
            wait_for(lambda: db.execute('SELECT COUNT(*) FROM clipboard_history WHERE content=?', (imported_note,)).fetchone()[0] == 1,
                     'Confirmed import did not persist the previewed entry')
        print('Verified native backup selection, focus-bound preview recovery and import through MyGo Native settings')
        main_recorder = open_settings_group('Clipboard', 'Global Hotkey')
        atspi.Component.scroll_to(main_recorder, atspi.ScrollType.ANYWHERE)
        assert atspi.Action.do_action(main_recorder, 0)
        wait_for(lambda: main_recorder.get_state_set().contains(atspi.StateType.PRESSED)
                 and not main_recorder.get_state_set().contains(atspi.StateType.BUSY),
                 'Main shortcut recorder did not acquire its recording connection')
        shortcut((Gdk.KEY_Alt_L, Gdk.KEY_c))
        wait_for(lambda: any('already registered' in name + text for _, name, _, text in mygo_nodes(atspi, executable)),
                 'Availability probe did not reject the resident quick-paste shortcut')
        assert find_item('Delete Alt+C') is None
        print('Verified the resident availability probe rejects its existing shortcut without adding a main binding', flush=True)
        assert atspi.Action.do_action(main_recorder, 0)
        wait_for(lambda: main_recorder.get_state_set().contains(atspi.StateType.PRESSED)
                 and not main_recorder.get_state_set().contains(atspi.StateType.BUSY),
                 'Main shortcut recorder did not restart for a new binding')
        shortcut((Gdk.KEY_Control_L, Gdk.KEY_Shift_L, Gdk.KEY_F9))
        wait_for(lambda: find_item('Delete Ctrl+Shift+F9'), 'New main shortcut was not shown after saving')
        with sqlite3.connect(os.environ['DEZIRCLIP_DB_PATH']) as db:
            wait_for(lambda: db.execute("SELECT value FROM settings WHERE key='app.hotkey'").fetchone() == ('Ctrl+Shift+F8\nCtrl+Shift+F9',),
                     'Main shortcut list was not persisted by the Host')
        shortcut_window = settings_window().get_xid()
        alternate.present()
        wait_for(alternate.is_active, 'Independent editor did not regain focus before testing the new shortcut')
        shortcut((Gdk.KEY_Control_L, Gdk.KEY_Shift_L, Gdk.KEY_F9))
        wait_for(lambda: int(subprocess.check_output(['xprop', '-root', '_NET_ACTIVE_WINDOW'], text=True).split()[-1], 16) == shortcut_window,
                 'New main shortcut did not focus the shared WebView from another application')
        shortcut((Gdk.KEY_Control_L, Gdk.KEY_Shift_L, Gdk.KEY_F9))
        wait_for(lambda: 'IsUnMapped' in subprocess.check_output(['xwininfo', '-id', str(shortcut_window)], text=True),
                 'New main shortcut did not hide the WebView')
        shortcut((Gdk.KEY_Control_L, Gdk.KEY_Shift_L, Gdk.KEY_F9))
        wait_for(lambda: settings_window() and settings_window().get_xid() == shortcut_window,
                 'New main shortcut did not reveal the same WebView')
        remove_main = wait_for(lambda: find_item('Delete Ctrl+Shift+F9'), 'Saved shortcut did not survive WebView recreation')
        assert atspi.Action.do_action(remove_main, 0)
        wait_for(lambda: not find_item('Delete Ctrl+Shift+F9'), 'Removed main shortcut remained in the editor')
        with sqlite3.connect(os.environ['DEZIRCLIP_DB_PATH']) as db:
            wait_for(lambda: db.execute("SELECT value FROM settings WHERE key='app.hotkey'").fetchone() == ('Ctrl+Shift+F8',),
                     'Removing a main shortcut did not preserve the original binding')
        print('Verified main shortcut addition, persistence, native activation, WebView recreation and removal', flush=True)
        def focused_search():
            return next((item for item, name, interfaces, _ in mygo_nodes(atspi, executable)
                         if item.get_state_set().contains(atspi.StateType.FOCUSED)
                         and name == 'Search clipboard...'), None)
        alternate.present()
        wait_for(alternate.is_active, 'Independent editor did not regain focus before search')
        shortcut((Gdk.KEY_Alt_L, Gdk.KEY_f))
        wait_for(focused_search, 'Search shortcut did not leave Settings and focus the search input')
        search_window = settings_window().get_xid()
        wait_for(lambda: int(subprocess.check_output(['xprop', '-root', '_NET_ACTIVE_WINDOW'], text=True).split()[-1], 16) == search_window,
                 'Search shortcut focused the input but did not activate its native window')
        shortcut((Gdk.KEY_Control_L, Gdk.KEY_Shift_L, Gdk.KEY_F8))
        wait_for(lambda: 'IsUnMapped' in subprocess.check_output(['xwininfo', '-id', str(search_window)], text=True),
                 'Main shortcut did not hide the search WebView')
        alternate.present()
        wait_for(alternate.is_active, 'Independent editor did not regain focus before cold search')
        shortcut((Gdk.KEY_Alt_L, Gdk.KEY_f))
        wait_for(focused_search, 'Search shortcut did not recreate the WebView with a focused search input')
        grabbed_window = settings_window().get_xid()
        assert grabbed_window == search_window, 'Shortcut wake replaced the hidden WebView'
        grabbed_pid = wait_for(main_pid, 'No main process for the keyboard grab regression')
        assert Path(f'/proc/{grabbed_pid}/exe').resolve() == executable
        assert int(next(line.split()[1] for line in Path(f'/proc/{grabbed_pid}/status').read_text().splitlines()
                        if line.startswith('PPid:'))) == resident
        wait_for(lambda: int(subprocess.check_output(['xprop', '-root', '_NET_ACTIVE_WINDOW'], text=True).split()[-1], 16) == grabbed_window,
                 'Cold search did not activate its native window')
        # Force the cross-process focus-loss ordering, then deliver the same
        # private resident command. Actual keyboard routing is checked above.
        with held_x11_keyboard():
            time.sleep(.3)
            assert int(subprocess.check_output(['xprop', '-root', '_NET_ACTIVE_WINDOW'], text=True).split()[-1], 16) == grabbed_window
            with open(f'/proc/{grabbed_pid}/fd/0', 'wb', buffering=0) as commands:
                commands.write(b'toggle\n')
            wait_for(lambda: 'IsUnMapped' in subprocess.check_output(['xwininfo', '-id', str(grabbed_window)], text=True),
                     'Active main window did not hide while another client held the keyboard')
        alternate.present()
        wait_for(alternate.is_active, 'Editor did not regain focus after the keyboard grab')
        shortcut((Gdk.KEY_Alt_L, Gdk.KEY_f))
        wait_for(focused_search, 'Search did not recreate the window after closing during a keyboard grab')
        open_appearance('Settings', 'Privacy', 'Toggle privacy session shortcut')
        print('Verified resident search shortcut focuses shared React search from Settings and after WebView recreation', flush=True)
        def begin_privacy_recording():
            button = wait_for(lambda: find_item('Toggle privacy session shortcut'), 'Privacy shortcut recorder unavailable')
            atspi.Component.scroll_to(button, atspi.ScrollType.ANYWHERE)
            assert atspi.Action.do_action(button, 0)
            wait_for(lambda: button.get_state_set().contains(atspi.StateType.PRESSED)
                     and not button.get_state_set().contains(atspi.StateType.BUSY),
                     'Privacy shortcut recorder did not acquire its native recording connection')
            return button
        privacy = wait_for(lambda: find_item('Privacy session'), 'Privacy session toggle unavailable')
        was_private = privacy.get_state_set().contains(atspi.StateType.CHECKED)
        for chord in [(Gdk.KEY_Alt_L, Gdk.KEY_c),
                      (Gdk.KEY_Control_L, Gdk.KEY_Shift_L, Gdk.KEY_a),
                      (Gdk.KEY_Control_L, Gdk.KEY_Shift_L, Gdk.KEY_F8)]:
            button = begin_privacy_recording()
            shortcut(chord)
            wait_for(lambda: not button.get_state_set().contains(atspi.StateType.PRESSED),
                     'Existing native shortcut was not routed into the recorder')
            wait_for(lambda: button.get_state_set().contains(atspi.StateType.SENSITIVE),
                     'Privacy shortcut validation did not finish')
            print(f'Verified native shortcut recording for {chord}', flush=True)
            assert privacy.get_state_set().contains(atspi.StateType.CHECKED) == was_private
            wait_for(lambda: find_item('Toggle privacy session shortcut'), 'Recording activated a native panel or hid the main window')
        with sqlite3.connect(os.environ['DEZIRCLIP_DB_PATH']) as db:
            assert db.execute("SELECT value FROM settings WHERE key='app.privacy_session_hotkey'").fetchone() in (None, ('',))
        print('Verified main, quick-paste and screenshot shortcuts reach the recorder and remain unavailable to the privacy shortcut')
        snapshot = open_settings_group('Clipboard', 'Rich Text Snapshot Preview')
        assert atspi.Action.do_action(snapshot, 0)
        with sqlite3.connect(os.environ['DEZIRCLIP_DB_PATH']) as db:
            wait_for(lambda: db.execute("SELECT value FROM settings WHERE key='app.rich_text_snapshot_preview'").fetchone() == ('true',),
                     'Rich text snapshots were not enabled')
            field = wait_for(lambda: next((i for i,n,_,_ in mygo_nodes(atspi, executable)
                             if n == 'Snapshot cache size' and i.get_state_set().contains(atspi.StateType.EDITABLE)), None),
                             'Snapshot cache size unavailable')
            atspi.Component.scroll_to(field, atspi.ScrollType.ANYWHERE)
            assert atspi.Component.grab_focus(field)
            shortcut((Gdk.KEY_Control_L, Gdk.KEY_a))
            shortcut((Gdk.KEY_0,))
            shortcut((Gdk.KEY_Return,))
            wait_for(lambda: db.execute("SELECT value FROM settings WHERE key='app.rich_text_snapshot_cache_limit'").fetchone() == ('0',),
                     'Turning off snapshot caching did not persist')
            assert atspi.Action.do_action(snapshot, 0)
            wait_for(lambda: db.execute("SELECT value FROM settings WHERE key='app.rich_text_snapshot_preview'").fetchone() == ('false',),
                     'Turning off rich text snapshots did not persist')
        print('Verified the shared tag-manager switch, rich text snapshot switch and zero-cache setting persist through the Rust Service')
        persistent = wait_for(lambda: find_item('Persistent Storage'), 'Persistent storage switch unavailable')
        if not persistent.get_state_set().contains(atspi.StateType.CHECKED):
            assert atspi.Action.do_action(persistent, 0)
        with sqlite3.connect(os.environ['DEZIRCLIP_DB_PATH']) as db:
            def saved(key):
                return db.execute('SELECT value FROM settings WHERE key=?', (key,)).fetchone()
            for value in ('false', 'true'):
                switch = wait_for(lambda: find_item('Enable Storage Limit'), 'Storage limit switch unavailable')
                wait_for(lambda: switch.get_state_set().contains(atspi.StateType.SENSITIVE), 'Storage limit switch busy')
                assert atspi.Action.do_action(switch, 0)
                wait_for(lambda: saved('app.persistent_limit_enabled') == (value,), 'Storage limit switch did not persist')
            field = wait_for(lambda: next((item for item, name, _, _ in mygo_nodes(atspi, executable)
                             if name == 'Storage Limit' and item.get_state_set().contains(atspi.StateType.EDITABLE)),
                             None), 'Storage limit field unavailable')
            atspi.Component.scroll_to(field, atspi.ScrollType.ANYWHERE)
            assert atspi.Component.grab_focus(field)
            shortcut((Gdk.KEY_Control_L, Gdk.KEY_a))
            for char in '52':
                shortcut((ord(char),))
            shortcut((Gdk.KEY_Return,))
            wait_for(lambda: saved('app.persistent_limit') == ('52',), 'Storage limit value did not persist')
        print('Verified shared storage limit switch and numeric field save through the MyGo WebView')
        custom_rules = open_settings_group('Privacy', 'Custom Rules')
        assert atspi.Action.do_action(custom_rules, 0)
        rules_field = wait_for(lambda: next((item for item, name, interfaces, _ in mygo_nodes(atspi, executable)
                               if name == 'Custom Rules' and item.get_state_set().contains(atspi.StateType.EDITABLE)), None),
                               'Custom privacy rule editor did not open')
        atspi.Component.scroll_to(rules_field, atspi.ScrollType.ANYWHERE)
        assert atspi.Component.grab_focus(rules_field)
        shortcut((Gdk.KEY_Control_L, Gdk.KEY_a))
        rule = 'qvx' + secrets.token_hex(7)
        for char in rule:
            shortcut((ord(char),))
        with sqlite3.connect(os.environ['DEZIRCLIP_DB_PATH']) as db:
            read_rule = lambda: db.execute("SELECT value FROM settings WHERE key='app.privacy_protection_custom_rules'").fetchone()
            try:
                wait_for(lambda: read_rule() == (rule,), 'Continuous typing lost the final privacy rule')
            except AssertionError as error:
                raise AssertionError(f'Synthetic rule expected {rule!r}, persisted {read_rule()!r}, editor {atspi.Text.get_text(rules_field, 0, -1)!r}') from error
        print('Verified the last custom privacy rule edit persisted during continuous keyboard input')
        mica = open_settings_group('Appearance', 'Mica')
        assert atspi.Action.do_action(mica, 0)
        wait_for(lambda: action('Choose Background'), 'Custom background picker unavailable')
        window = settings_window()
        xid = window.get_xid()
        window.focus(Gdk.CURRENT_TIME)
        shortcut((Gdk.KEY_Alt_L, Gdk.KEY_F4))
        wait_for(lambda: subprocess.run(['xwininfo','-id', str(xid)], capture_output=True).returncode != 0,
                 'WebView did not close after switching themes')
        assert tray_item(resident, '设置')
        choose = open_settings_group('Appearance', 'Choose Background')
        from gi.repository import GdkPixbuf
        wallpaper = Path(os.environ['HOME'])/'mygo-background.png'
        pixels = GdkPixbuf.Pixbuf.new(GdkPixbuf.Colorspace.RGB, False, 8, 128, 128)
        pixels.fill(0xff00ffff)
        pixels.savev(str(wallpaper), 'png', [], [])
        observed = {}
        def painted():
            window = settings_window()
            if not window: return False
            _, left, top = window.get_origin()
            frame = Gdk.pixbuf_get_from_window(Gdk.get_default_root_window(), left, top, window.get_width(), window.get_height())
            if not frame: return False
            data = frame.get_pixels()
            hits = 0
            peak = 0
            for y in range(0, frame.get_height(), 12):
                for x in range(0, frame.get_width(), 12):
                    offset = y * frame.get_rowstride() + x * frame.get_n_channels()
                    r, g, b = data[offset:offset+3]
                    chroma = min(r-g, b-g)
                    peak = max(peak, chroma)
                    hits += chroma > 60
            observed.update(hits=hits, peak=peak)
            return hits > 25
        assert not painted()
        baseline = observed.copy()
        choose_file(choose, wallpaper)
        wait_for(lambda: action('Clear Background'), 'Selected file did not appear in Settings')
        def show_history():
            close = wait_for(lambda: find_item('Close'), 'Settings close action unavailable')
            assert atspi.Action.do_action(close, 0)
            wait_for(lambda: find_item('Stickers'), 'Main window did not return to history')
            window = settings_window()
            window.focus(Gdk.CURRENT_TIME)
            wait_for(lambda: int(subprocess.check_output(['xprop', '-root', '_NET_ACTIVE_WINDOW'], text=True).split()[-1], 16) == window.get_xid(),
                     'History window did not finish its requested activation')
        show_history()
        try:
            wait_for(painted, 'Selected wallpaper did not paint its magenta pixels in the MyGo WebView')
        except AssertionError as error:
            with sqlite3.connect(os.environ['DEZIRCLIP_DB_PATH']) as db:
                settings = dict(db.execute("SELECT key,value FROM settings WHERE key IN ('app.custom_background','app.surface_opacity','app.custom_background_opacity','app.theme')"))
            raise AssertionError(f'Isolated wallpaper config {settings}, original {baseline}, observed {observed}') from error
        saved_window = settings_window().get_xid()
        shortcut((Gdk.KEY_Alt_L, Gdk.KEY_F4))
        wait_for(lambda: subprocess.run(['xwininfo', '-id', str(saved_window)], capture_output=True).returncode != 0,
                 'WebView did not close with its background saved')
        shortcut()
        wait_for(lambda: find_item('Stickers'), 'New WebView did not show its prepared history')
        assert painted(), 'Prepared WebView appeared before its saved background'
        clear_bg = open_appearance('Settings', 'Appearance', 'Clear Background')
        assert atspi.Action.do_action(clear_bg, 0)
        wait_for(lambda: action('Choose Background'), 'Clear did not remove the selected file')
        show_history()
        wait_for(lambda: not painted(), 'Clearing the background left its pixels visible')
        print('Verified selecting, visibly painting and clearing a custom background in the shared MyGo WebView')
        assert tray_item(resident, '设置')
        full = open_settings_group('Tools', 'Full Screen Capture')
        check_packaged_cli_tools(executable, atspi, wait_for, action)
        print('Verified the real tray Settings action in both a new and an existing MyGo WebView')
        def saved_panel(key):
            connection = sqlite3.connect(os.environ['DEZIRCLIP_DB_PATH'])
            try:
                return connection.execute('SELECT value FROM settings WHERE key=?', (key,)).fetchone()
            finally:
                connection.close()
        for label, key in [('Screenshot', 'app.screenshot_enabled'), ('Quick Paste', 'app.quick_paste_enabled')]:
            for enabled in (False, True):
                control = wait_for(lambda: find_item(label), f'{label} switch unavailable')
                wait_for(lambda: control.get_state_set().contains(atspi.StateType.SENSITIVE), f'{label} switch busy')
                assert atspi.Action.do_action(control, 0)
                wait_for(lambda: saved_panel(key) == ('true' if enabled else 'false',), f'{label} switch did not persist')
                wait_for(lambda: control.get_state_set().contains(atspi.StateType.CHECKED) == enabled,
                         f'{label} switch did not acknowledge the saved state')
        full = wait_for(lambda: action('Full Screen Capture'), 'Screenshot controls did not return after enabling')
        print('Verified native panel switches persist and acknowledge changes in the shared MyGo WebView')
        def begin_panel_recording(label):
            button = wait_for(lambda: find_item(label), f'{label} recorder unavailable')
            atspi.Component.scroll_to(button, atspi.ScrollType.ANYWHERE)
            assert atspi.Action.do_action(button, 0)
            wait_for(lambda: button.get_state_set().contains(atspi.StateType.PRESSED)
                     and not button.get_state_set().contains(atspi.StateType.BUSY), f'{label} recorder not ready')
            return button
        def active_native_panel(title):
            window = subprocess.check_output(['xprop', '-root', '_NET_ACTIVE_WINDOW'], text=True).split()[-1]
            props = subprocess.run(['xprop', '-id', window, '_NET_WM_NAME', '_NET_WM_PID'], capture_output=True, text=True)
            if title in props.stdout:
                pid = props.stdout.split()[-1]
                if pid.isdecimal() and Path(f'/proc/{pid}/exe').resolve() == executable:
                    return int(pid)
        previous_quick = saved_panel('app.quick_paste_hotkey')
        begin_panel_recording('Quick Paste Hotkey')
        shortcut((Gdk.KEY_Control_L, Gdk.KEY_Shift_L, Gdk.KEY_a))
        wait_for(lambda: find_item('Hotkey is unavailable', text=True), 'Conflicting panel shortcut did not show a failure')
        assert saved_panel('app.quick_paste_hotkey') == previous_quick
        for label, key, original, original_keys, title in [
            ('Quick Paste Hotkey', 'app.quick_paste_hotkey', 'Alt+C', (Gdk.KEY_Alt_L, Gdk.KEY_c), 'DezirClip 快速粘贴'),
            ('Screenshot Hotkey', 'app.screenshot_hotkey', 'Ctrl+Shift+A', (Gdk.KEY_Control_L, Gdk.KEY_Shift_L, Gdk.KEY_a), 'DezirClip 截图'),
            ('Full Screen Capture Hotkey', 'app.screenshot_full_hotkey', 'Ctrl+Shift+F', (Gdk.KEY_Control_L, Gdk.KEY_Shift_L, Gdk.KEY_f), None),
        ]:
            button = begin_panel_recording(label)
            shortcut((Gdk.KEY_Control_L, Gdk.KEY_Shift_L, Gdk.KEY_F9))
            wait_for(lambda: saved_panel(key) == ('Ctrl+Shift+F9',) and button.get_state_set().contains(atspi.StateType.SENSITIVE)
                     and not button.get_state_set().contains(atspi.StateType.PRESSED), f'{label} did not save its new binding')
            clipboard.set_text('waiting for reassigned panel shortcut', -1)
            alternate.present()
            wait_for(alternate.is_active, f'Independent editor did not regain focus before {label}')
            shortcut((Gdk.KEY_Control_L, Gdk.KEY_Shift_L, Gdk.KEY_F9))
            if title:
                if key == 'app.quick_paste_hotkey':
                    wait_for(lambda: visible_quick_panel(resident), 'Reassigned quick paste did not appear')
                    assert alternate.is_active()
                    click_quick_search(resident)
                panel_pid = wait_for(lambda: active_native_panel(title), f'{label} did not open its native panel')
                assert panel_pid == resident
                shortcut((Gdk.KEY_Escape,))
                wait_for(lambda: not active_native_panel(title), f'{label} panel did not dismiss')
            else:
                wait_for(lambda: clipboard.wait_for_image() is not None, 'Reassigned full-screen shortcut did not capture an image')
            alternate.present()
            wait_for(alternate.is_active, 'Independent editor did not regain focus after native panel use')
            shortcut()
            wait_for(lambda: int(subprocess.check_output(['xprop', '-root', '_NET_ACTIVE_WINDOW'], text=True).split()[-1], 16) == settings_window().get_xid(),
                     'Main window did not regain focus after native shortcut testing')
            button = begin_panel_recording(label)
            shortcut(original_keys)
            wait_for(lambda: saved_panel(key) == (original,) and button.get_state_set().contains(atspi.StateType.SENSITIVE)
                     and not button.get_state_set().contains(atspi.StateType.PRESSED), f'{label} did not restore its original binding')
        print('Verified conflict rejection and live reassignment of quick-paste, region and full-screen native shortcuts', flush=True)
        full = wait_for(lambda: action('Full Screen Capture'), 'Full-screen capture button unavailable after shortcut changes')
        clipboard.set_text('waiting for explicit capture', -1)
        assert atspi.Action.do_action(full, 0)
        screen = Gdk.get_default_root_window()
        def copied_screen():
            image = clipboard.wait_for_image()
            return image is not None and (image.get_width(), image.get_height()) == (screen.get_width(), screen.get_height())
        wait_for(copied_screen, 'Settings full-screen capture did not copy the display')
        wait_for(lambda: find_item('Copied to clipboard', text=True), 'Full-screen capture was not acknowledged')
        region = wait_for(lambda: action('Region Capture'), 'Region capture button unavailable')
        assert atspi.Action.do_action(region, 0)
        def active_region():
            window = subprocess.check_output(['xprop','-root','_NET_ACTIVE_WINDOW'], text=True).split()[-1]
            props = subprocess.run(['xprop','-id',window,'_NET_WM_NAME','_NET_WM_PID'], capture_output=True, text=True)
            if 'DezirClip 截图' in props.stdout:
                pid = props.stdout.split()[-1]
                if pid.isdecimal() and Path(f'/proc/{pid}/exe').resolve() == executable:
                    return int(pid)
        resident_pid = wait_for(active_region, 'Settings did not present the native screenshot window')
        assert '--main-window' not in Path(f'/proc/{resident_pid}/cmdline').read_bytes().decode().split('\0')
        shortcut((Gdk.KEY_Escape,))
        wait_for(lambda: not active_region(), 'Resident screenshot selector did not dismiss')
        assert copied_screen()
        print('Verified full-screen and region capture buttons reached the resident screenshot implementation')
        show_history()
        alternate.present()
        wait_for(alternate.is_active, 'Emoji editor did not acquire focus')
        other.set_text('')
        shortcut()
        wait_for(lambda: not alternate.is_active(), 'Shortcut did not focus MyGo before selecting an emoji')
        stickers = wait_for(lambda: find_item('Stickers'), 'Emoji panel was not available in the restored main window')
        assert atspi.Action.do_action(stickers, 0)
        button, emoji = wait_for(lambda: next(((item, name) for item, name, interfaces, _ in mygo_nodes(atspi, executable)
                                               if 'Action' in interfaces and any(ord(char) >= 0x1f000 for char in name)), None),
                                 'No emoji button in the shared panel')
        assert atspi.Action.do_action(button, 0)
        wait_for(lambda: alternate.is_active() and other.get_text() == emoji,
                 'Selected emoji did not reach its original editor')
        assert clipboard.wait_for_text() == emoji and editor.get_text() == marker
        print('Verified generated emoji pasted into the original editor through the shared Host')
    finally:
        alternate.destroy()


def check(desktop, pinned, audio, pin_preview=False, history_menus_only=False):
    import gi
    gi.require_version('Atspi', '2.0')
    gi.require_version('Gtk', '3.0')
    from gi.repository import Atspi, Gtk

    cli = desktop.with_name('dzc')
    marker = 'MyGo desktop fixture ' + secrets.token_hex(12)
    subprocess.run([cli, 'add', marker], check=True, stdout=subprocess.DEVNULL)
    with sqlite3.connect(os.environ['DEZIRCLIP_DB_PATH']) as db:
        db.execute("INSERT OR REPLACE INTO settings(key,value) VALUES('app.compact_mode','true')")
        db.execute("INSERT OR REPLACE INTO settings(key,value) VALUES('app.arrow_key_selection','true')")
        # This scenario starts with Chinese controls and explicitly switches to English.
        db.execute("INSERT OR REPLACE INTO settings(key,value) VALUES('app.language','zh')")
        if not pinned:
            db.execute("INSERT OR REPLACE INTO settings(key,value) VALUES('app.preview_keyboard_enabled','true')")
        db.execute("INSERT OR REPLACE INTO settings(key,value) VALUES('app.silent_start','false')")
        db.execute("INSERT OR REPLACE INTO settings(key,value) VALUES('app.idle_destroy_enabled','true')")
        db.execute("INSERT OR REPLACE INTO settings(key,value) VALUES('app.idle_destroy_seconds','5')")
        if audio is not None:
            db.execute("INSERT OR REPLACE INTO settings(key,value) VALUES('app.sound_enabled','true')")
        if not pinned:
            db.execute("INSERT OR REPLACE INTO settings(key,value) VALUES('app.preview_opacity','0')")
        if pinned:
            db.executemany("INSERT OR REPLACE INTO settings(key,value) VALUES(?,?)",
                           [('app.window_width','660'),('app.window_height','620')])
            db.execute("INSERT OR REPLACE INTO settings(key,value) VALUES('app.custom_background_opacity','100')")
            db.execute("INSERT OR REPLACE INTO settings(key,value) VALUES('app.emoji_panel_enabled','true')")
            db.execute("INSERT OR REPLACE INTO settings(key,value) VALUES('app.window_pinned','true')")
            db.execute("INSERT OR REPLACE INTO settings(key,value) VALUES('app.hotkey','Ctrl+Shift+F8')")
    if pinned:
        installed = json.loads(subprocess.check_output([cli, 'desktop-tools', 'installed-apps'], timeout=12))
        assert any(app['path'] == '/linked-fixture' for app in installed)
        assert not any(app['path'] == '/oversized-fixture' for app in installed)
        (Path(os.environ['XDG_DATA_HOME'])/'applications/blocked.desktop').unlink()
        entry = subprocess.check_output([cli, 'list', '1', '--ids'], text=True).strip()
        subprocess.run([cli, 'tag', 'add', str(int(entry)), 'test-tag'], check=True, stdout=subprocess.DEVNULL)
        subprocess.run([cli, 'service', 'start', '--no-capture', '--json'], check=True, stdout=subprocess.DEVNULL)
    target = Gtk.Window(title='Independent paste target')
    editor = Gtk.Entry()
    target.add(editor)
    target.show_all()
    editor.grab_focus()
    target.present()
    deadline = time.monotonic() + 5
    while not target.is_active():
        while Gtk.events_pending(): Gtk.main_iteration_do(False)
        assert time.monotonic() < deadline, 'No focused editor before opening MyGo'
        time.sleep(.025)
    launch = [desktop]
    if pinned:
        from gi.repository import Gio, GLib
        # A second installation records the arguments handed to it by the real desktop-entry launcher.
        second = Path(os.environ['HOME'])/'second 配置 "%u$'
        second.mkdir()
        second_cli = second/'dzc'
        os.link(cli, second_cli)
        second_desktop = second/'dzc-desktop'
        second_desktop.write_text('#!/bin/sh\nprintf "%s\\n" "$0" "$@" > "$HOME/login-command"\n')
        second_desktop.chmod(0o700)
        def login_tool(binary, action):
            return json.loads(subprocess.check_output([binary, 'desktop-tools', action]))
        assert json.loads(subprocess.check_output([cli, 'desktop-tools', 'enable-login']))
        entry = Path(os.environ['XDG_CONFIG_HOME'])/'autostart/dezirclip.desktop'
        assert login_tool(second_cli, 'enable-login')
        assert not login_tool(cli, 'disable-login') and login_tool(second_cli, 'login-status')
        assert Gio.DesktopAppInfo.new_from_filename(str(entry)).launch([], None)
        receipt = Path(os.environ['HOME'])/'login-command'
        deadline = time.monotonic() + 5
        while not receipt.exists() or receipt.read_text().splitlines() != [str(second_desktop), '--minimized']:
            assert time.monotonic() < deadline, 'Desktop entry did not preserve the selected executable and arguments'
            time.sleep(.05)
        assert login_tool(cli, 'enable-login') and not login_tool(second_cli, 'disable-login')
        info = Gio.DesktopAppInfo.new_from_filename(str(entry))
        ok, launch = GLib.shell_parse_argv(info.get_commandline())
        assert ok and launch == [str(desktop), '--minimized'], 'Desktop login entry does not start this resident'
    from gi.repository import Gdk, GdkX11
    screen = Gdk.Screen.get_default()
    pointer = screen.get_display().get_default_seat().get_pointer()
    work = screen.get_display().get_primary_monitor().get_workarea()
    def move_pointer():
        pointer.warp(screen, work.x+work.width-14, work.y+64)
        screen.get_display().sync()

    def check_placement(follows):
        deadline = time.monotonic() + 12
        geometry = None
        while time.monotonic() < deadline:
            xid = visible_main_window(process.pid, desktop)
            if xid:
                frame = GdkX11.X11Window.foreign_new_for_display(screen.get_display(), xid)
                if frame:
                    geometry = frame.get_frame_extents()
                    right = geometry.x+geometry.width
                    aligned = abs(right-(work.x+work.width-16)) <= 5 and abs(geometry.y-(work.y+76)) <= 5
                    if follows and aligned or not follows and abs(right-(work.x+work.width)) > 30:
                        return
            time.sleep(.05)
        raise AssertionError(f'Expected follow={follows}, work area={work}, window={geometry}')
    move_pointer()
    process = subprocess.Popen(launch, stdout=subprocess.DEVNULL)
    def quit_resident(label):
        endpoint = json.loads(subprocess.check_output([cli, 'service', 'desktop-endpoint']))
        service = os.pidfd_open(endpoint['pid'])
        try:
            assert tray_item(process.pid, label)
            assert process.wait(timeout=20) == 0
            import select
            assert select.select([service], [], [], 5)[0], 'Tray Exit left the Service running'
        finally:
            os.close(service)
    try:
        if not pinned:
            check_placement(True)
        if pinned:
            deadline = time.monotonic() + 15
            while not tray_item(process.pid, '显示／隐藏', activate=False):
                assert process.poll() is None and time.monotonic() < deadline, 'Minimized resident did not provide a tray'
                time.sleep(.1)
            members = memory_sample('login before opening main window', [process.pid])
            assert all(Path(f'/proc/{pid}/exe').resolve() != desktop for pid in members if pid != process.pid)
            assert not any('WebKit' in Path(f'/proc/{pid}/exe').resolve().name for pid in members)
            assert tray_item(process.pid, '显示／隐藏')
            print('Verified minimized login keeps the resident alive without a main WebView until the tray is clicked')
        deadline = time.monotonic() + 35
        last = []
        filter_stage = 0
        while time.monotonic() < deadline:
            if process.poll() is not None:
                raise RuntimeError(f'Desktop exited before presenting history ({process.returncode})')
            names, row = [], None
            filter_button = None
            for item, name, interfaces, text in mygo_nodes(Atspi, desktop):
                names.append((name or '') + ' ' + (text or ''))
                if name == ('图片' if filter_stage == 0 else '文本') and 'Action' in interfaces:
                    filter_button = item
                if text == marker:
                    row = item
            last = names
            has_marker = any(marker in name for name in names)
            if filter_stage == 0 and has_marker and filter_button and not any('无法确认桌面能力' in name for name in names):
                assert Atspi.Action.do_action(filter_button, 0), 'Image filter did not accept input'
                filter_stage = 1
            elif filter_stage == 1 and not has_marker and filter_button:
                assert Atspi.Action.do_action(filter_button, 0), 'Text filter did not accept input'
                filter_stage = 2
            elif filter_stage == 2 and has_marker:
                print('Verified shared React main window: image filter excluded the live text fixture and text filter restored it', flush=True)
                filter_stage = 3
            if filter_stage == 3 and row and has_marker:
                if pinned:
                    check_pinned(row, Atspi, Gtk, marker, target, editor, desktop, process.pid, history_menus_only)
                    if history_menus_only:
                        return
                    quit_resident('退出')
                    # Launch normally from the same profile after changing the setting in the real UI.
                    process = subprocess.Popen([desktop], stdout=subprocess.DEVNULL)
                    deadline = time.monotonic() + 15
                    while not tray_item(process.pid, 'Show/Hide', activate=False):
                        assert process.poll() is None and time.monotonic() < deadline, 'Silent Start lost its tray'
                        time.sleep(.1)
                    members = memory_sample('ordinary startup with Silent Start enabled', [process.pid])
                    assert all(Path(f'/proc/{pid}/exe').resolve() != desktop for pid in members if pid != process.pid)
                    assert not any('WebKit' in Path(f'/proc/{pid}/exe').resolve().name for pid in members)
                    assert tray_item(process.pid, 'Show/Hide')
                    deadline = time.monotonic() + 15
                    while not any(name == 'Settings' for _, name, _, _ in mygo_nodes(Atspi, desktop)):
                        assert process.poll() is None and time.monotonic() < deadline, 'Tray did not reopen the silent desktop'
                        time.sleep(.1)
                    print('Verified ordinary Silent Start retains only the native resident, and its tray opens the main window')
                    # Xvfb exports tray objects but runs no notification-area host.
                    watcher = Gio.bus_get_sync(Gio.BusType.SESSION, None).call_sync(
                        'org.freedesktop.DBus', '/org/freedesktop/DBus', 'org.freedesktop.DBus', 'NameHasOwner',
                        GLib.Variant('(s)', ('org.kde.StatusNotifierWatcher',)), None, Gio.DBusCallFlags.NONE, 2000, None)
                    assert watcher.unpack() == (False,)
                    for args, key in [([], ''), (['--show'], 'Ctrl+Shift+F8')]:
                        quit_resident('Quit')
                        with sqlite3.connect(os.environ['DEZIRCLIP_DB_PATH']) as db:
                            db.execute("UPDATE settings SET value=? WHERE key='app.hotkey'", (key,))
                            db.execute("INSERT OR REPLACE INTO settings(key,value) VALUES('app.search_hotkey','')")
                        move_pointer()
                        process = subprocess.Popen([desktop, *args], stdout=subprocess.DEVNULL)
                        deadline = time.monotonic() + 15
                        while not visible_main_window(process.pid, desktop):
                            assert process.poll() is None and time.monotonic() < deadline, f'No visible startup recovery for {args}'
                            time.sleep(.1)
                        check_placement(False)
                    print('Verified saved Follow Mouse off leaves reopened windows away from the pointer')
                    print('Verified ordinary startup without a tray host or shortcut and explicit --show with a registered shortcut')
                    return
                # The Host closes idle desktop streams after 30 seconds.
                # Exercise copy and both resident shortcuts after that deadline.
                if pin_preview:
                    check_preview(row, Atspi, (desktop, process.pid, marker))
                    return
                time.sleep(32)
                check_preview(row, Atspi)
                break
            time.sleep(.15)
        else:
            raise RuntimeError(f'History actions not available (filter stage {filter_stage}): {last}')
        state = json.loads(subprocess.check_output([cli, 'service', 'status', '--json']))
        assert state['mode'] == 'service' and state['capture_owner']
        endpoint = json.loads(subprocess.check_output([cli, 'service', 'desktop-endpoint']))
        def paste_row():
            rect = Atspi.Component.get_extents(row, Atspi.CoordType.SCREEN)
            assert rect.width > 0 and rect.height > 0
            assert Atspi.generate_mouse_event(rect.x + rect.width//2, rect.y + rect.height//2, 'b1c')
        check_native_panels(marker, process, endpoint['pid'], target, editor, paste_row, audio)
        print('Verified independent MyGo WebView, visible synthetic history, native Copy action and clipboard text')
    finally:
        with observed_service_cleanup(cli):
            if process.poll() is None:
                process.terminate()
            process.wait(timeout=20)
    check_storage_limit(cli)


def send_x11_shortcut(Atspi, Gdk, keys):
    keymap = Gdk.Keymap.get_for_display(Gdk.Display.get_default())
    for pressed in (True, False):
        for sym in keys if pressed else reversed(keys):
            mapped, entries = keymap.get_entries_for_keyval(sym)
            assert mapped and entries
            assert Atspi.generate_keyboard_event(entries[0].keycode, None,
                Atspi.KeySynthType.PRESS if pressed else Atspi.KeySynthType.RELEASE)


def check_reset_settings(desktop, *, native_main=False):
    import gi
    gi.require_version('Atspi', '2.0')
    gi.require_version('Gdk', '3.0')
    from gi.repository import Atspi, Gdk
    cli = desktop.with_name('dzc')
    marker = 'reset-preserves-history-' + secrets.token_hex(6)
    subprocess.run([cli, 'add', marker], check=True, stdout=subprocess.DEVNULL)
    with sqlite3.connect(os.environ['DEZIRCLIP_DB_PATH']) as db:
        db.executemany('INSERT OR REPLACE INTO settings(key,value) VALUES(?,?)', [
            ('app.language', 'en'), ('app.theme', 'retro'), ('app.hotkey', 'Ctrl+Shift+F8'),
            ('app.search_hotkey', 'Ctrl+Alt+V'), ('app.emoji_panel_enabled', 'true'),
            ('app.silent_start', 'false'), ('app.hide_tray_icon', 'true'),
            ('app.update_channel', 'stable'), ('app.update_auto_check', 'false'),
            ('app.window_width', '720'), ('app.window_height', '610')])
    subprocess.run([cli, 'service', 'start', '--no-capture', '--json'], check=True, stdout=subprocess.DEVNULL)
    resident = subprocess.Popen([desktop, '--show'], stdout=subprocess.DEVNULL)
    def wait(check, message):
        deadline = time.monotonic() + 15
        while time.monotonic() < deadline:
            result = check()
            if result: return result
            time.sleep(.05)
        raise AssertionError((message, [(name, text[:80]) for _, name, _, text in mygo_nodes(Atspi, desktop) if name or text]))
    def control(label, role=None):
        return next((node for node, name, interfaces, _ in mygo_nodes(Atspi, desktop)
                     if name.casefold() == label.casefold() and (role is None or node.get_role() == role)
                     and (node.get_state_set().contains(Atspi.StateType.FOCUSABLE)
                          if native_main else 'Action' in interfaces)), None)
    def click(node):
        if native_main:
            label, role = node.get_name(), node.get_role()
            click_native_control(Atspi, lambda: control(label, role), lambda _: original, wait, label)
            return
        Atspi.Component.scroll_to(node, Atspi.ScrollType.ANYWHERE)
        bounds = Atspi.Component.get_extents(node, Atspi.CoordType.SCREEN)
        assert Atspi.generate_mouse_event(bounds.x + bounds.width//2, bounds.y + bounds.height//2, 'b1c')
    try:
        original = wait(lambda: visible_main_window(resident.pid, desktop), 'Main window did not open')
        click(wait(lambda: control('Settings'), 'Settings did not open'))
        if native_main:
            with contextlib.closing(X11Input()) as keyboard, assert_x11_stays_mapped(original):
                def setting_is(key, value):
                    with sqlite3.connect(os.environ['DEZIRCLIP_DB_PATH']) as db:
                        return db.execute('SELECT value FROM settings WHERE key=?', (key,)).fetchone() == (value,)

                def enabled(label):
                    node = control(label)
                    return node if node and node.get_state_set().contains(Atspi.StateType.SENSITIVE) else None

                for pinned in ('true', 'false'):
                    click(wait(lambda: enabled('Keep on top'), 'Pin control unavailable'))
                    wait(lambda: setting_is('app.window_pinned', pinned), f'Pinned state {pinned} was not saved')
                    assert visible_main_window(resident.pid, desktop) == original

                click(wait(lambda: enabled('Sound Effects'), 'Sound control unavailable'))
                wait(lambda: setting_is('app.sound_enabled', 'true'), 'Sound setting was not saved')
                wait(lambda: any('Sound Volume' in (name, text) for _, name, _, text in mygo_nodes(Atspi, desktop)),
                     'Sound options did not expand in place')
                assert visible_main_window(resident.pid, desktop) == original
                click(wait(lambda: enabled('About'), 'About rail item unavailable'))

                def build_details_expanded(expanded):
                    node = control('View build details', Atspi.Role.PUSH_BUTTON)
                    if node:
                        states = node.get_state_set()
                        details = any('Target platform' in (name, text)
                                      for _, name, _, text in mygo_nodes(Atspi, desktop))
                        if (states.contains(Atspi.StateType.SENSITIVE) and states.contains(Atspi.StateType.EXPANDABLE)
                                and states.contains(Atspi.StateType.EXPANDED) == expanded and details == expanded):
                            return node

                click(wait(lambda: build_details_expanded(False), 'Build details did not start collapsed'))
                wait(lambda: any('Database schema version' in (name, text)
                                 for _, name, _, text in mygo_nodes(Atspi, desktop)),
                     'Expanded build details did not load the database schema')
                wait(lambda: (node := build_details_expanded(True)) and node.get_state_set().contains(Atspi.StateType.FOCUSED),
                     'Build details did not report expansion and retain keyboard focus')
                keyboard.key(Gdk.KEY_Return, hold=.03)
                wait(lambda: build_details_expanded(False), 'Build details did not report collapse')
                for label, channel in [('Preview', 'preview'), ('Stable', 'stable')]:
                    click(wait(lambda: enabled(label), f'{label} channel unavailable'))
                    wait(lambda: setting_is('app.update_channel', channel), f'{label} channel was not saved')
                    wait(lambda: enabled('Check for updates automatically'), 'The update controls disappeared')
                    assert visible_main_window(resident.pid, desktop) == original
                click(wait(lambda: enabled('Privacy'), 'Privacy rail item unavailable'))
                click(wait(lambda: enabled('Privacy Protection'), 'Privacy Protection control unavailable'))
                wait(lambda: setting_is('app.privacy_protection', 'false'), 'Privacy Protection was not saved')
                wait(lambda: enabled('Privacy Protection'), 'Privacy Protection did not re-enable')
                assert visible_main_window(resident.pid, desktop) == original
                click(wait(lambda: enabled('Tools'), 'Tools rail item unavailable'))
                for label, layout in [('Double ring', 'ring'), ('Single ring', 'single-ring'), ('List', 'list')]:
                    click(wait(lambda: enabled(label), f'{label} layout unavailable'))
                    wait(lambda: setting_is('app.quick_paste_layout', layout), f'{label} layout was not saved')
                    wait(lambda: any(name == 'Full ring sectors' or text == 'Full ring sectors'
                                     for _, name, _, text in mygo_nodes(Atspi, desktop)) == (layout in ('ring', 'single-ring')),
                         f'Sector settings did not follow the {label} layout')
                    assert visible_main_window(resident.pid, desktop) == original
                click(wait(lambda: enabled('Appearance'), 'Appearance rail item unavailable'))
                for label, key, value in [('FlatWhite', 'app.theme', 'macos'),
                                          ('Dark', 'app.color_mode', 'dark'),
                                          ('Compact history', 'app.compact_mode', 'true')]:
                    click(wait(lambda: enabled(label), f'{label} control unavailable'))
                    wait(lambda: setting_is(key, value), f'{label} was not saved')
                    wait(lambda: enabled(label), f'{label} did not remain in the Appearance pane')
                    assert visible_main_window(resident.pid, desktop) == original

                def preview_opacity():
                    return next((node for node, label, interfaces, _ in mygo_nodes(Atspi, desktop)
                                 if label == 'Preview opacity' and node.get_role() == Atspi.Role.SLIDER
                                 and 'Value' in interfaces and node.get_state_set().contains(Atspi.StateType.SENSITIVE)), None)

                for key, value in [(Gdk.KEY_End, 100), (Gdk.KEY_Left, 99), (Gdk.KEY_Home, 0)]:
                    def opacity_focused():
                        node = preview_opacity()
                        return node and node.get_state_set().contains(Atspi.StateType.FOCUSED)

                    # A saved value can briefly disable the slider and end its focus.
                    for _ in range(64):
                        if opacity_focused():
                            break
                        keyboard.key(Gdk.KEY_Tab, hold=.03)
                        time.sleep(.06)
                    assert opacity_focused(), 'Preview opacity slider did not take keyboard focus'
                    keyboard.key(key, hold=.03)
                    wait(lambda: setting_is('app.preview_opacity', str(value)) and (node := preview_opacity())
                         and Atspi.Value.get_current_value(node) == value, f'Preview opacity did not reach {value}')
                    assert visible_main_window(resident.pid, desktop) == original

                print('Verified keyboard endpoints and step on the native Preview opacity slider', flush=True)
                print('Verified in-place pin, sound, updater channel, privacy, quick-paste layout and appearance', flush=True)
                click(wait(lambda: enabled('Close'), 'Close settings control unavailable'))
                click(wait(lambda: enabled('Emoji'), 'Emoji panel unavailable'))
                def character_tab(label):
                    node = control(label, Atspi.Role.PAGE_TAB)
                    return node if node and node.get_state_set().contains(Atspi.StateType.SENSITIVE) else None

                for label, tab in [('Symbols', 'symbols'), ('Favorites', 'favorites'), ('Emoji', 'emoji')]:
                    click(wait(lambda: character_tab(label), f'{label} tab unavailable'))
                    wait(lambda: setting_is('app.emoji_panel_tab', tab), f'{label} tab was not saved')
                    def selected():
                        item = character_tab(label)
                        return item and item.get_state_set().contains(Atspi.StateType.SELECTED)
                    wait(selected, f'{label} did not expose the selected state')
                    if tab == 'favorites':
                        wait(lambda: enabled('Add emoji'), 'Favorites content unavailable')
                    assert visible_main_window(resident.pid, desktop) == original
                click(wait(lambda: enabled('Back'), 'Emoji back control unavailable'))
                click(wait(lambda: enabled('Settings'), 'Settings did not reopen'))
                print('Verified in-place Emoji, Symbols and Favorites navigation', flush=True)

        click(wait(lambda: control('Reset to Defaults'), 'Reset control unavailable'))
        if native_main:
            wait(lambda: (cancel := control('Cancel')) and cancel.get_state_set().contains(Atspi.StateType.FOCUSED),
                 'Reset confirmation did not focus the cancel action')
        confirm = wait(lambda: control('Confirm'), 'Reset confirmation unavailable')
        if native_main:
            click(confirm)
        else:
            assert Atspi.Action.do_action(confirm, 0)
        with sqlite3.connect(os.environ['DEZIRCLIP_DB_PATH']) as db:
            def defaults_saved():
                settings = dict(db.execute('SELECT key,value FROM settings'))
                return (settings.get('app.theme') == 'mica' and settings.get('app.hotkey') == 'Ctrl+Alt+V'
                        and settings.get('app.quick_paste_hotkey') == 'Alt+C'
                        and settings.get('app.search_hotkey') != 'Ctrl+Alt+V' and settings.get('app.hide_tray_icon') == 'false')
            wait(defaults_saved, 'Default preferences did not persist')
            assert db.execute('SELECT count(*) FROM clipboard_history WHERE content=?', (marker,)).fetchone() == (1,)
        wait(lambda: tray_item(resident.pid, 'Quit', activate=False), 'Reset did not restore the native tray')
        assert resident.poll() is None and visible_main_window(resident.pid, desktop) == original
        click(wait(lambda: control('关闭') or control('Close'), 'Settings did not stay open after reset'))
        wait(lambda: any(text == marker for _, _, _, text in mygo_nodes(Atspi, desktop)), 'Reset did not preserve visible history')
        click(wait(lambda: control('隐藏') or control('Hide'), 'Hide action unavailable'))
        wait(lambda: not visible_main_window(resident.pid, desktop), 'Window did not hide')
        send_x11_shortcut(Atspi, Gdk, (Gdk.KEY_Control_L, Gdk.KEY_Shift_L, Gdk.KEY_F8))
        time.sleep(.25)
        assert not visible_main_window(resident.pid, desktop), 'Reset left the old shortcut registered'
        send_x11_shortcut(Atspi, Gdk, (Gdk.KEY_Control_L, Gdk.KEY_Alt_L, Gdk.KEY_v))
        assert wait(lambda: visible_main_window(resident.pid, desktop), 'Default shortcut did not open history') == original
        print('Verified in-place reset, restored tray, default shortcut and preserved history', flush=True)
    finally:
        with observed_service_cleanup(cli):
            if resident.poll() is None: resident.terminate()
            resident.wait(timeout=20)


def check_packaged_cli_tools(desktop, atspi, wait, action):
    def contains(value):
        return any(value in name or value in text for _, name, _, text in mygo_nodes(atspi, desktop))

    cli = desktop.with_name('dzc')
    wait(lambda: contains(str(cli)), 'Tools did not report the bundled Rust CLI')
    if not shutil.which('dzc'):
        add = wait(lambda: action('Add to PATH'), 'Tools did not offer to link the bundled CLI')
        assert atspi.Action.do_action(add, 0)
        link = Path.home()/'.local/bin/dzc'
        wait(lambda: link.is_symlink() and link.resolve() == cli, 'Tools did not link the bundled CLI')
        wait(lambda: not action('Add to PATH') and contains('dzc (configured for this user)'),
             'Tools did not distinguish the saved user link from the current PATH')
        print('Verified Add to PATH links the actual sibling CLI in the isolated home', flush=True)
    opened = Path.home()/'opened-guide'
    for guide, label in [('dzc-cli', 'CLI workflows'), ('dezirclip-theme', 'Theme authoring')]:
        button = wait(lambda: action(f'Open Skill folder: {label}'), f'{label} folder button unavailable')
        assert atspi.Action.do_action(button, 0)
        expected = desktop.parent/'skills'/guide
        wait(lambda: opened.is_file() and opened.read_text().strip() == str(expected),
             f'{label} button did not open the matching packaged guide')
    print('Verified both guide buttons passed the packaged folders to the desktop opener', flush=True)
    wait(lambda: contains('MyGo Native'), 'Tools did not identify the resident Quick Paste renderer')
    print('Verified the fixed Quick Paste renderer in Tools', flush=True)


def check_theme_preview(desktop, home):
    """A constrained initial size must survive GTK's first configure event."""
    import gi
    gi.require_version('Atspi', '2.0')
    from gi.repository import Atspi

    cli = desktop.with_name('dzc')
    source, package = home/'studio', home/'sample.dzctheme'
    for args in (['init', '--template', 'iris', '--directory', '-o', source],
                 ['pack', source, '-o', package], ['init', '--template', 'minimal', '-o', home/'other.json']):
        subprocess.run([cli, 'theme', *args], check=True, timeout=10)
    proc = subprocess.Popen([cli, 'theme', 'preview', package, '--watch', '--time-ms', '2400'], start_new_session=True)

    def observe(label):
        end = time.monotonic() + 15
        seen = []
        while time.monotonic() < end:
            assert proc.poll() is None, 'Preview closed unexpectedly'
            seen = [value for _, name, _, text in mygo_nodes(Atspi, desktop) for value in (name, text) if value]
            if any(label in item for item in seen):
                return
            time.sleep(.08)
        raise AssertionError((label, seen[:15]))

    try:
        observe('image-blur')
        package.write_bytes(b'{broken')
        observe('Showing last good preview')
        observe('image-blur')
        package.write_bytes((home/'other.json').read_bytes())
        observe('minimal')
        assert not Path(os.environ['DEZIRCLIP_DB_PATH']).exists(), 'Preview touched the clipboard profile'
    finally:
        with contextlib.suppress(ProcessLookupError):
            os.killpg(proc.pid, signal.SIGTERM)
        proc.wait(timeout=5)


def check_cli_tools(desktop):
    import gi
    gi.require_version('Atspi', '2.0')
    from gi.repository import Atspi

    cli = desktop.with_name('dzc')
    assert not shutil.which('dzc'), 'The clean package scenario requires a PATH without dzc'
    subprocess.run([cli, 'add', 'CLI settings seed'], check=True, stdout=subprocess.DEVNULL)
    with sqlite3.connect(os.environ['DEZIRCLIP_DB_PATH']) as db:
        db.executemany('INSERT OR REPLACE INTO settings(key,value) VALUES(?,?)', [
            ('app.language', 'en'), ('app.theme', 'macos'), ('app.silent_start', 'false'),
            ('app.update_auto_check', 'false'), ('app.quick_paste_enabled', 'true'),
            ('app.window_width', '720'), ('app.window_height', '650')])
    subprocess.run([cli, 'service', 'start', '--no-capture', '--json'], check=True, stdout=subprocess.DEVNULL)
    resident = subprocess.Popen([desktop, '--show'], stdout=subprocess.DEVNULL)

    def wait(check, message):
        deadline = time.monotonic() + 15
        while time.monotonic() < deadline:
            assert resident.poll() is None, 'Native resident exited'
            result = check()
            if result:
                return result
            time.sleep(.05)
        raise AssertionError((message, [(name, text[:80]) for _, name, _, text in mygo_nodes(Atspi, desktop) if name or text]))

    def action(label):
        return next((node for node, name, interfaces, _ in mygo_nodes(Atspi, desktop)
                     if name == label and 'Action' in interfaces), None)

    try:
        wait(lambda: visible_main_window(resident.pid, desktop), 'Main window did not open')
        for label in ('Settings', 'Tools'):
            assert Atspi.Action.do_action(wait(lambda: action(label), f'{label} unavailable'), 0)
        check_packaged_cli_tools(desktop, Atspi, wait, action)
    finally:
        with observed_service_cleanup(cli):
            if resident.poll() is None:
                resident.terminate()
            resident.wait(timeout=20)


def visible_quick_panel(pid):
    clients = subprocess.check_output(['xprop', '-root', '_NET_CLIENT_LIST'], text=True)
    for xid in re.findall(r'0x[0-9a-fA-F]+', clients):
        props = subprocess.run(['xprop', '-id', xid, '_NET_WM_NAME', '_NET_WM_PID'], capture_output=True, text=True)
        if '_NET_WM_NAME(UTF8_STRING) = "DezirClip 快速粘贴"' in props.stdout and props.stdout.split()[-1] == str(pid):
            info = subprocess.run(['xwininfo', '-id', xid], capture_output=True, text=True)
            if 'IsViewable' in info.stdout:
                return int(xid, 16)
    return None


def quick_panel_rect(Atspi, item, pid):
    xid = visible_quick_panel(pid)
    assert xid
    return x11_control_rect(Atspi, item, xid)


def x11_control_rect(Atspi, item, xid):
    from gi.repository import Gdk, GdkX11
    panel = GdkX11.X11Window.foreign_new_for_display(Gdk.Display.get_default(), xid)
    _, x, y = panel.get_origin()
    rect = Atspi.Component.get_extents(item, Atspi.CoordType.WINDOW)
    rect.x += x
    rect.y += y
    return rect


def click_quick_search(pid):
    import gi
    gi.require_version('Atspi', '2.0')
    from gi.repository import Atspi
    executable = Path(f'/proc/{pid}/exe').resolve(strict=True)
    deadline = time.monotonic() + 5
    while time.monotonic() < deadline:
        for node, _, interfaces, _ in mygo_nodes(Atspi, executable):
            if (node.get_process_id() == pid and node.get_role() in (Atspi.Role.TEXT, Atspi.Role.ENTRY)
                    and 'Text' in interfaces and node.get_state_set().contains(Atspi.StateType.SHOWING)):
                rect = quick_panel_rect(Atspi, node, pid)
                if rect.width > 0 and rect.height > 0:
                    assert Atspi.generate_mouse_event(rect.x + rect.width // 2, rect.y + rect.height // 2, 'b1c')
                    return
        time.sleep(.04)
    raise AssertionError('Quick Paste search field not available')


def check_quick_paste_picker(desktop):
    import gi
    gi.require_version('Gtk', '3.0')
    gi.require_version('Gdk', '3.0')
    gi.require_version('Atspi', '2.0')
    from gi.repository import Atspi, Gdk, GLib, Gtk

    cli = desktop.with_name('dzc')
    query = 'picker' + secrets.token_hex(5)
    matching = {f'{query} Orchard map', f'{query} Orchard budget'}
    decoy = 'Unmatched picker fixture'
    for value in (*sorted(matching), decoy):
        subprocess.run([cli, 'add', value], check=True, stdout=subprocess.DEVNULL)
    with sqlite3.connect(os.environ['DEZIRCLIP_DB_PATH']) as db:
        db.executemany('INSERT OR REPLACE INTO settings(key,value) VALUES(?,?)', [
            ('app.silent_start', 'true'), ('app.quick_paste_enabled', 'true'), ('app.window_pinned', 'true'),
            ('app.quick_paste_hotkey', 'Alt+C'), ('app.quick_paste_layout', 'list'),
            ('app.hotkey', 'Ctrl+Shift+F8'), ('app.update_auto_check', 'false'),
        ])
    subprocess.run([cli, 'service', 'start', '--no-capture', '--json'], check=True, stdout=subprocess.DEVNULL)
    resident = subprocess.Popen([desktop, '--minimized'], stdout=subprocess.DEVNULL,
                                env={**os.environ, 'LC_ALL': 'C.UTF-8'})
    window = Gtk.Window(title='Independent picker target')
    editor = Gtk.Entry()
    window.add(editor)
    window.show_all()

    def wait(check, message):
        deadline = time.monotonic() + 8
        while time.monotonic() < deadline:
            while Gtk.events_pending():
                Gtk.main_iteration_do(False)
            assert resident.poll() is None, 'Native resident exited'
            try:
                result = check()
            except GLib.Error as error:
                # Filtering replaces the virtual search and result nodes. Scan
                # the live application again without sending another key.
                retired = error.domain == 'atspi_error' and error.message in (
                    'The application no longer exists', 'Process is defunct')
                if not retired and not any(part in str(error) for part in ('No such interface', 'UnknownObject', 'does not exist at path')):
                    raise
                result = None
            if result:
                return result
            time.sleep(.04)
        raise AssertionError(message)

    def shortcut(*keys):
        send_x11_shortcut(Atspi, Gdk, keys)

    def matching_rows():
        rows = {}
        for item, name, _, _ in mygo_nodes(Atspi, desktop):
            if name in matching | {decoy} and item.get_role() == Atspi.Role.PUSH_BUTTON:
                if item.get_state_set().contains(Atspi.StateType.SHOWING):
                    rows[name] = quick_panel_rect(Atspi, item, resident.pid)
        return rows

    def focused_query(value):
        return any(item.get_role() in (Atspi.Role.TEXT, Atspi.Role.ENTRY)
                   and 'Text' in interfaces and text == value
                   and item.get_state_set().contains(Atspi.StateType.FOCUSED)
                   for item, _, interfaces, text in mygo_nodes(Atspi, desktop))

    def filter_files():
        window.present()
        editor.grab_focus()
        wait(window.is_active, 'The original editor did not regain focus')
        shortcut(Gdk.KEY_Alt_L, Gdk.KEY_c)
        wait(lambda: decoy in matching_rows(), 'The unfiltered picker was not ready')
        assert window.is_active() and editor.has_focus(), 'Showing the picker took input from the editor'
        click_quick_search(resident.pid)
        wait(lambda: focused_query('') and not window.is_active(), 'Explicit search click did not acquire focus')
        for char in query:
            shortcut(ord(char))
        wait(lambda: focused_query(query), 'The picker query did not receive real X11 input')
        def filtered_rows():
            rows = matching_rows()
            return rows if rows.keys() == matching else None

        return wait(filtered_rows, 'The matching rows did not replace the full result list')

    try:
        wait(lambda: tray_item(resident.pid, 'Quit', activate=False), 'The resident did not register its shortcuts')
        window.present()
        editor.grab_focus()
        wait(lambda: window.is_active() and editor.has_focus(), 'The external editor did not receive keyboard focus')
        losses = []
        shortcut(Gdk.KEY_Alt_L, Gdk.KEY_c)
        row = wait(lambda: matching_rows().get(decoy), 'Passive picker did not show the synthetic row')
        # XGrabKey sends NotifyGrab/NotifyUngrab even with an unchanged focus window.
        assert window.is_active() and editor.has_focus(), 'Showing Quick Paste interrupted external editing'
        handler = editor.connect('focus-out-event', lambda *_: losses.append(True))
        assert Atspi.generate_mouse_event(row.x + row.width // 2, row.y + row.height // 2, 'b1c')
        wait(lambda: editor.get_text() == decoy, 'Passive pointer paste did not reach the original editor')
        assert window.is_active() and not losses, 'Clicking a Quick Paste row interrupted external editing'
        editor.disconnect(handler)
        editor.set_text('')
        keyboard_rows = filter_files()
        expected = max(keyboard_rows, key=lambda label: keyboard_rows[label].y)
        shortcut(Gdk.KEY_Down)
        assert focused_query(query), 'Moving the selection took focus from the query'
        shortcut(Gdk.KEY_Return)
        wait(lambda: editor.get_text() == expected and window.is_active(), 'Keyboard activation did not paste into the original editor')
        editor.set_text('')
        mouse_rows = filter_files()
        target = next(label for label in mouse_rows if label != expected)
        row = mouse_rows[target]
        assert row.width > 0 and row.height > 0
        assert Atspi.generate_mouse_event(row.x + row.width // 2, row.y + row.height // 2, 'b1c')
        wait(lambda: editor.get_text() == target and window.is_active(), 'Pointer selection did not paste into the original editor')
        assert not visible_main_window(resident.pid, desktop), 'Quick Paste opened the main window'
        print('Verified native Quick Paste search, keyboard selection and pointer click in the original GTK editor', flush=True)
        shortcut(Gdk.KEY_Control_L, Gdk.KEY_Shift_L, Gdk.KEY_F8)
        main = wait(lambda: visible_main_window(resident.pid, desktop), 'MyGo main did not appear')
        def main_control(search=False):
            for node, name, interfaces, text in mygo_nodes(Atspi, desktop):
                if node.get_process_id() == resident.pid or not node.get_state_set().contains(Atspi.StateType.SHOWING):
                    continue
                if search:
                    if node.get_role() not in (Atspi.Role.TEXT, Atspi.Role.ENTRY) or 'Text' not in interfaces:
                        continue
                elif decoy not in name and decoy not in text:
                    continue
                rect = x11_control_rect(Atspi, node, main)
                if rect.width > 0 and rect.height > 0:
                    return rect

        wait(main_control, 'No native main row')
        alternate = Gtk.Window(title='Second independent editor')
        other = Gtk.Entry()
        alternate.add(other)
        alternate.move(12, 12)
        alternate.show_all()
        alternate.present()
        other.grab_focus()
        wait(lambda: alternate.is_active() and other.has_focus(), 'Second editor not focused')
        losses.clear()
        other.connect('focus-out-event', lambda *_: losses.append(True))
        row = wait(main_control, 'Main row disappeared after changing targets')
        assert Atspi.generate_mouse_event(row.x + row.width // 2, row.y + row.height // 2, 'b1c')
        wait(lambda: other.get_text() == decoy, f'Pinned row missed second editor: {row.x} {row.y} {row.width} {row.height}')
        assert not losses and alternate.is_active() and editor.get_text() == target
        search = wait(lambda: main_control(True), 'Pinned main search not exposed')
        assert Atspi.generate_mouse_event(search.x + search.width // 2, search.y + search.height // 2, 'b1c')
        wait(lambda: not alternate.is_active(), 'Main search did not take focus')
        shortcut(Gdk.KEY_z)
        wait(lambda: focused_query('z'), 'Main search did not receive typing')
        alternate.destroy()
        print('Verified inactive pinned history targets the new editor without blur and search takes input', flush=True)
    finally:
        window.destroy()
        with observed_service_cleanup(cli):
            if resident.poll() is None:
                resident.terminate()
            resident.wait(timeout=20)


def check_paste_hotkeys(desktop, middle=False):
    import gi
    gi.require_version('Gtk', '3.0')
    gi.require_version('Atspi', '2.0')
    from gi.repository import Gtk, Gdk, Atspi
    cli = desktop.with_name('dzc')
    subprocess.run([cli, 'add', 'shortcut seed'], check=True, stdout=subprocess.DEVNULL)
    with sqlite3.connect(os.environ['DEZIRCLIP_DB_PATH']) as db:
        db.executemany('INSERT OR REPLACE INTO settings(key,value) VALUES(?,?)', [
            ('app.persistent', 'true'), ('app.sequential_mode', 'true'), ('app.silent_start', 'true'),
            ('app.hotkey', 'Ctrl+Shift+F8'), ('app.delete_after_paste', 'false')])
        if middle:
            db.execute("INSERT OR REPLACE INTO settings(key,value) VALUES('app.rich_paste_hotkey','MButton')")
    subprocess.run([cli, 'service', 'start', '--json'], check=True, stdout=subprocess.DEVNULL)
    resident = subprocess.Popen([desktop, '--minimized'], stdout=subprocess.DEVNULL,
                                env={**os.environ, 'LC_ALL': 'C.UTF-8'})
    window = Gtk.Window(title='Independent shortcut paste target')
    editor = Gtk.Entry()
    window.add(editor)
    window.show_all()
    window.present()
    editor.grab_focus()
    def wait(check, message):
        deadline = time.monotonic() + 8
        while time.monotonic() < deadline:
            while Gtk.events_pending(): Gtk.main_iteration_do(False)
            assert resident.poll() is None, 'Native resident exited'
            if check(): return
            time.sleep(.04)
        raise AssertionError(message)
    def shortcut(keys):
        send_x11_shortcut(Atspi, Gdk, keys)
    try:
        wait(lambda: tray_item(resident.pid, 'Quit', activate=False), 'Resident shortcut registration did not finish')
        wait(window.is_active, 'Editor did not acquire focus')
        with sqlite3.connect(os.environ['DEZIRCLIP_DB_PATH']) as db:
            markers = ['queue-first-' + secrets.token_hex(6), 'queue-second-' + secrets.token_hex(6)]
            for marker in markers:
                subprocess.run(['xclip', '-selection', 'clipboard', '-i'], input=marker.encode(), check=True,
                               stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
                wait(lambda: db.execute('SELECT 1 FROM clipboard_history WHERE content=?', (marker,)).fetchone(),
                     'Service did not capture the next queue fixture')
            # The first captured row proves the Service was ready; both rows must
            # be delivered from its queue without opening the main renderer.
            for expected in (markers[0], ''.join(markers)):
                shortcut((Gdk.KEY_Alt_L, Gdk.KEY_v))
                try:
                    wait(lambda: editor.get_text() == expected, 'Resident sequential shortcut did not deliver the ordered queue')
                except AssertionError:
                    print(f'Expected queue text={expected!r}; actual={editor.get_text()!r}; focused={window.is_active()}', flush=True)
                    raise
            editor.set_text('')
            shortcut((Gdk.KEY_Alt_L, Gdk.KEY_v))
            deadline = time.monotonic() + .3
            while time.monotonic() < deadline:
                while Gtk.events_pending(): Gtk.main_iteration_do(False)
                time.sleep(.02)
            assert editor.get_text() == '', 'An empty queue replayed an item'
            rich_text = 'formatted-' + secrets.token_hex(6)
            rich_html = '<b>' + rich_text + '</b>'
            backup = Path(os.environ['HOME'])/'shortcut-rich.json'
            stamp = int(time.time() * 1000)
            backup.write_text(json.dumps({'version': 'dezirclip-export-v2', 'exported_at': stamp, 'entries': [
                {'id': 9001, 'content_type': 'rich_text', 'content': rich_text, 'html_content': rich_html,
                 'created_at': stamp, 'updated_at': stamp, 'is_pinned': False, 'tags': []}]}))
            subprocess.run([cli, 'import', backup, '--mode', 'merge'], check=True, stdout=subprocess.DEVNULL)
            if middle:
                assert Atspi.generate_mouse_event(0, 0, 'b2p')
                deadline = time.monotonic() + .25
                while time.monotonic() < deadline:
                    while Gtk.events_pending(): Gtk.main_iteration_do(False)
                    time.sleep(.02)
                assert editor.get_text() == '', 'Middle paste started before the trigger was released'
                assert Atspi.generate_mouse_event(0, 0, 'b2r')
            else:
                shortcut((Gdk.KEY_Control_L, Gdk.KEY_Shift_L, Gdk.KEY_z))
            wait(lambda: editor.get_text() == rich_text, 'Resident rich shortcut did not paste the latest entry')
            html = subprocess.check_output(['xclip', '-selection', 'clipboard', '-t', 'text/html', '-o']).decode()
            assert rich_html in html, 'Rich paste shortcut discarded the HTML format'
        assert not visible_main_window(resident.pid, desktop), 'Paste shortcut created a main WebView'
        children = Path(f'/proc/{resident.pid}/task/{resident.pid}/children').read_text().split()
        assert not any(Path(f'/proc/{pid}/exe').resolve() == desktop for pid in children), 'Paste shortcut spawned a hidden main WebView'
        print('Verified resident sequential queue order, empty queue and latest-entry HTML paste without a main WebView', flush=True)
    finally:
        window.destroy()
        with observed_service_cleanup(cli):
            resident.terminate()
            resident.wait(timeout=20)


def check_storage_limit(cli):
    rows = [{'id': 10000+i, 'content_type': 'text', 'content': f'Old test row {i}',
             'created_at': i+1, 'updated_at': i+1, 'is_pinned': i == 0,
             'tags': ['keep'] if i == 1 else []} for i in range(57)]
    backup = Path(os.environ['HOME'])/'retention.json'
    backup.write_text(json.dumps({'version':'dezirclip-export-v2','exported_at':1,'entries':rows}))
    subprocess.run([cli, 'import', backup, '--mode', 'merge'], check=True, stdout=subprocess.DEVNULL)
    with sqlite3.connect(os.environ['DEZIRCLIP_DB_PATH']) as db:
        db.executemany('INSERT OR REPLACE INTO settings(key,value) VALUES(?,?)', [
            ('app.persistent', 'true'), ('app.persistent_limit', '50'), ('app.persistent_limit_enabled', 'false')])
        db.commit()
        subprocess.run([cli, 'service', 'start', '--json'], check=True, stdout=subprocess.DEVNULL)
        try:
            verify_storage_captures(db)
        finally:
            subprocess.run([cli, 'service', 'stop'], check=True)


def verify_storage_captures(db):
    def count():
        return db.execute("SELECT count(*) FROM clipboard_history WHERE is_pinned=0 AND COALESCE(tags,'[]')='[]'").fetchone()[0]
    def exists(content):
        return db.execute('SELECT 1 FROM clipboard_history WHERE content=?', (content,)).fetchone()
    for enabled in (False, True):
        if enabled:
            db.execute("UPDATE settings SET value='true' WHERE key='app.persistent_limit_enabled'")
            db.commit()
        marker = 'Retention capture ' + secrets.token_hex(8)
        subprocess.run(['xclip','-selection','clipboard','-i'], input=marker.encode(), check=True,
                       stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        deadline = time.monotonic() + 8
        while time.monotonic() < deadline:
            if exists(marker) and (not enabled or count() == 50): break
            time.sleep(.05)
        assert exists(marker), 'Private X11 selection was not saved'
        assert (count() == 50 if enabled else count() > 50), 'Unexpected evictable history size'
    assert exists('Old test row 0') and exists('Old test row 1') and not exists('Old test row 2')
    print('Verified real captures enforce the enabled limit and preserve pinned and tagged rows')


def check_preview(button, atspi, pin=None):
    import gi
    gi.require_version('Gdk', '3.0')
    from gi.repository import Gdk, GdkX11
    screen = Gdk.Screen.get_default()
    pointer = screen.get_display().get_default_seat().get_pointer()
    rect = atspi.Component.get_extents(button, atspi.CoordType.SCREEN)
    assert rect.width > 0 and rect.height > 0
    def visible():
        info = subprocess.run(['xwininfo', '-id', str(preview_id)], capture_output=True, text=True)
        return info.returncode == 0 and 'Map State: IsViewable' in info.stdout
    def active():
        return subprocess.check_output(['xprop', '-root', '_NET_ACTIVE_WINDOW'], text=True)
    focus = active()
    pointer.warp(screen, rect.x + rect.width//2, rect.y + rect.height//2)
    screen.get_display().sync()
    def preview_bounds():
        deadline = time.monotonic() + 5
        while time.monotonic() < deadline:
            tree = subprocess.check_output(['xwininfo','-root','-tree'], text=True)
            for line in tree.splitlines():
                if '"DezirClip 悬浮预览"' in line:
                    xid = int(line.strip().split()[0], 16)
                    frame = GdkX11.X11Window.foreign_new_for_display(screen.get_display(), xid)
                    info = subprocess.run(['xwininfo', '-id', str(xid)], capture_output=True, text=True)
                    if frame and 'Map State: IsViewable' in info.stdout: return xid, frame.get_frame_extents()
            time.sleep(.05)
        raise AssertionError('No visible native preview for the selected history row')
    preview_id, hover = preview_bounds()
    assert (hover.x+hover.width <= rect.x or hover.x >= rect.x+rect.width or
            hover.y+hover.height <= rect.y or hover.y >= rect.y+rect.height), 'Native preview covered its trigger'
    frame = GdkX11.X11Window.foreign_new_for_display(screen.get_display(), preview_id)
    def clear_background_and_visible_ink():
        pixels = Gdk.pixbuf_get_from_window(frame, 0, 0, frame.get_width(), frame.get_height())
        if not pixels or not pixels.get_has_alpha(): return False
        data = pixels.get_pixels()
        stride = pixels.get_rowstride()
        width, height = pixels.get_width(), pixels.get_height()
        # Sample the bottom padding, inside the rounded outline. The corner
        # at width-4/height-4 is now border ink, not the panel background.
        return (data[(height-8)*stride+(width//2)*4+3] == 0
                and any(data[y*stride+x*4+3] >= 220 for y in range(5,height-5) for x in range(5,width-5)))
    deadline = time.monotonic()+4
    while not clear_background_and_visible_ink():
        assert time.monotonic() < deadline, 'Zero preview opacity must clear only the background and leave opaque content'
        time.sleep(.05)
    assert active() == focus, 'Hover preview took keyboard focus'
    if pin:
        desktop, resident, marker = pin
        def wait(check, message):
            deadline = time.monotonic()+7
            while time.monotonic()<deadline:
                value=check()
                if value: return value
                time.sleep(.05)
            raise AssertionError((message, [(n,t[:80]) for _,n,_,t in mygo_nodes(atspi,desktop) if n or t]))
        def pinned_window():
            tree=subprocess.check_output(['xwininfo','-root','-tree'],text=True)
            return next((int(line.split()[0],16) for line in tree.splitlines() if '"DezirClip 固定预览"' in line),None)
        def click(x,y):
            assert atspi.generate_mouse_event(x,y,'b1c')
        def hover_button(names):
            for item,name,interfaces,_ in mygo_nodes(atspi,desktop):
                if name in names and 'Action' in interfaces:
                    box=atspi.Component.get_extents(item,atspi.CoordType.SCREEN)
                    if box.width>0 and box.height>0:
                        return box
        def opacity_slider():
            for item,name,interfaces,_ in mygo_nodes(atspi,desktop):
                if name in ('Background opacity','背景不透明度') and 'Value' in interfaces:
                    return atspi.Component.get_extents(item,atspi.CoordType.SCREEN)
        def set_opacity(fraction):
            slider=wait(opacity_slider,'No native opacity slider')
            x,y=slider.x+int(slider.width*fraction),slider.y+slider.height//2
            pointer.warp(screen,x,y)
            screen.get_display().sync()
            assert atspi.generate_mouse_event(x,y,'b1p')
            try:
                time.sleep(.15)
            finally:
                assert atspi.generate_mouse_event(x,y,'b1r')
            def saved():
                with sqlite3.connect(os.environ['DEZIRCLIP_DB_PATH']) as db:
                    value=int(db.execute("SELECT value FROM settings WHERE key='app.preview_opacity'").fetchone()[0])
                return value if abs(value-100*fraction)<12 else None
            return wait(saved,'Native opacity control did not persist through the Rust Host')
        def matches_opacity(xid,percent):
            win=GdkX11.X11Window.foreign_new_for_display(screen.get_display(),xid)
            pixels=Gdk.pixbuf_get_from_window(win,win.get_width()//2,win.get_height()-8,1,1)
            return pixels and pixels.get_has_alpha() and abs(pixels.get_pixels()[3]-round(percent*2.55))<=2
        saved=set_opacity(.4)
        wait(lambda:matches_opacity(preview_id,saved),'Hover background did not follow the native slider')
        close=wait(lambda:hover_button(('Close preview','关闭预览','關閉預覽')), 'Hover preview has no close button')
        click(close.x+close.width//2,close.y+close.height//2)
        wait(lambda:not visible(),'Hover close button did not dismiss the preview')
        assert active()==focus,'Closing the hover preview took focus'
        pointer.warp(screen,rect.x+rect.width//2,rect.y+rect.height//2)
        screen.get_display().sync()
        preview_id,hover=preview_bounds()
        wait(lambda:matches_opacity(preview_id,saved),'Reopened hover preview did not use committed opacity')
        pin_box=wait(lambda:hover_button(('Pin this preview','固定此预览','固定此預覽')), 'Hover preview has no pin button')
        x,y=pin_box.x+pin_box.width//2,pin_box.y+pin_box.height//2
        pointer.warp(screen,x,y)
        screen.get_display().sync()
        time.sleep(.9)
        assert visible(), 'Hover preview closed before its pin button could be clicked'
        click(x,y)
        xid=wait(pinned_window,'Pin button did not create a resident preview')
        assert str(resident) in subprocess.check_output(['xprop','-id',str(xid),'_NET_WM_PID'],text=True)
        wait(lambda: '_NET_WM_STATE_ABOVE' in subprocess.check_output(['xprop','-id',str(xid),'_NET_WM_STATE'],text=True), 'Window manager did not pin the preview above other windows')
        main_xid=int(focus.split()[-1],16)
        main_pid=int(subprocess.check_output(['xprop','-id',str(main_xid),'_NET_WM_PID'],text=True).split()[-1])
        def close_window(window_id):
            window=GdkX11.X11Window.foreign_new_for_display(screen.get_display(),window_id)
            window.focus(Gdk.CURRENT_TIME)
            screen.get_display().sync()
            wait(lambda:int(active().split()[-1],16)==window_id,'Window to close did not gain focus')
            keymap=Gdk.Keymap.get_for_display(screen.get_display())
            for pressed in (True,False):
                for key in ((Gdk.KEY_Alt_L,Gdk.KEY_F4) if pressed else (Gdk.KEY_F4,Gdk.KEY_Alt_L)):
                    ok,codes=keymap.get_entries_for_keyval(key)
                    assert ok and atspi.generate_keyboard_event(codes[0].keycode,None,
                        atspi.KeySynthType.PRESS if pressed else atspi.KeySynthType.RELEASE)
        close_window(main_xid)
        wait(lambda: not Path(f'/proc/{main_pid}').exists(), 'Main WebView process did not exit')
        assert pinned_window()==xid
        wait(lambda:matches_opacity(xid,saved),'Pin did not inherit the hover opacity')
        saved=set_opacity(.75)
        wait(lambda:matches_opacity(xid,saved),'Pinned opacity failed after main WebView exit')
        def native_text(value):
            return next((i for i,n,_,t in mygo_nodes(atspi,desktop) if value in (n,t) or value in t),None)
        wait(lambda:native_text(marker),'Pinned native window did not retain the selected history')
        cli=desktop.with_name('dzc')
        subprocess.run([cli,'privacy','on'],check=True)
        wait(lambda: not native_text(marker),'Pinned native window retained private content')
        subprocess.run([cli,'privacy','off'],check=True)
        assert pinned_window()==xid and not native_text(marker)
        def native_button(names):
            return next((i for i,n,interfaces,_ in mygo_nodes(atspi,desktop) if n in names and 'Action' in interfaces),None)
        retry=wait(lambda:native_button(('Retry','重试','重試','Refresh state','重新读取','重新讀取')), 'Concealed preview has no restore control')
        retry_box=atspi.Component.get_extents(retry,atspi.CoordType.SCREEN)
        click(retry_box.x+retry_box.width//2,retry_box.y+retry_box.height//2)
        wait(lambda:native_text(marker),'An explicit retry did not restore the original row')
        close=wait(lambda:native_button(('Close preview','关闭预览','關閉預覽')), 'Pinned preview has no close control')
        close_box=atspi.Component.get_extents(close,atspi.CoordType.SCREEN)
        click(close_box.x+close_box.width//2,close_box.y+close_box.height//2)
        wait(lambda: not pinned_window(), 'Pinned preview did not close')
        print('Verified resident native pin, main WebView closure, original content, privacy concealment and explicit restore')
        return
    pointer.warp(screen, 0, 0)
    screen.get_display().sync()
    deadline = time.monotonic() + 5
    while visible():
        assert time.monotonic() < deadline, 'Hover preview did not close after leaving the row'
        time.sleep(.05)
    print('Verified native hover preview has transparent background and opaque content at 0%, keeps focus and dismisses on leave')
    keymap = Gdk.Keymap.get_for_display(screen.get_display())
    mapped, entries = keymap.get_entries_for_keyval(Gdk.KEY_Down)
    assert mapped and atspi.generate_keyboard_event(entries[0].keycode, None, atspi.KeySynthType.PRESSRELEASE)
    _, keyboard = preview_bounds()
    assert active() == focus
    assert abs(keyboard.x-hover.x) <= 16 and abs(keyboard.y-hover.y) <= rect.height + 16, 'Keyboard preview followed the distant pointer'
    assert not (keyboard.x <= rect.x+rect.width//2 < keyboard.x+keyboard.width and
                keyboard.y <= rect.y+rect.height//2 < keyboard.y+keyboard.height), 'Preview covered the selected row'
    print('Verified arrow-key preview stayed beside the selected history while the pointer remained at the screen corner')


def check_idle(executable, *, native_main=False):
    import gi
    gi.require_version('Atspi', '2.0')
    from gi.repository import Atspi
    cli = executable.with_name('dzc')
    subprocess.run([cli, 'add', 'Idle settings fixture'], check=True)
    db = sqlite3.connect(os.environ['DEZIRCLIP_DB_PATH'])
    with db:
        db.executemany("INSERT OR REPLACE INTO settings(key,value) VALUES(?,?)",
                       [('app.language','en'), ('app.hotkey','MButton'), ('app.idle_destroy_enabled','false'), ('app.idle_destroy_seconds','5')])
    subprocess.run([cli, 'service', 'start', '--no-capture', '--json'], check=True)
    process = subprocess.Popen([executable, '--show'])
    def wait(probe, message):
        deadline = time.monotonic() + 12
        while time.monotonic() < deadline:
            result = probe()
            if result: return result
            time.sleep(.06)
        raise AssertionError(message)
    def visible(): return visible_main_window(process.pid, executable)
    def hide():
        def hide_button():
            return next((node for node, name, interfaces, _ in mygo_nodes(Atspi, executable)
                         if name == 'Hide' and (node.get_state_set().contains(Atspi.StateType.FOCUSABLE)
                                                if native_main else 'Action' in interfaces)), None)

        if native_main:
            click_native_control(Atspi, hide_button, lambda _: visible(), wait, 'Hide')
        else:
            assert Atspi.Action.do_action(wait(hide_button, 'Missing Hide button'), 0)
        wait(lambda: not visible(), 'Manual hide did not hide the main WebView')
    def show():
        assert Atspi.generate_mouse_event(0, 0, 'b2p')
        assert Atspi.generate_mouse_event(0, 0, 'b1c')
        time.sleep(.25)
        assert not visible(), 'Middle hold or unrelated button woke the WebView'
        assert Atspi.generate_mouse_event(0, 0, 'b2r')
        return wait(visible, 'Main window did not return')
    try:
        xid = wait(visible, 'Initial WebView missing')
        pid = int(subprocess.check_output(['xprop','-id',str(xid),'_NET_WM_PID'],text=True).split()[-1])
        hide()
        time.sleep(5.5)
        assert Path(f'/proc/{pid}').exists() and show() == xid, 'Disabled idle release destroyed the WebView'
        with db:
            db.execute("UPDATE settings SET value='true' WHERE key='app.idle_destroy_enabled'")
        hide()
        time.sleep(1)
        assert show() == xid, 'Reopening before the deadline replaced the WebView'
        time.sleep(5)
        assert visible() == xid, 'An expired idle timer closed a reopened WebView'
        hide()
        wait(lambda: not Path(f'/proc/{pid}').exists(), 'Hidden WebView process survived the idle deadline')
        replacement = show()
        next_pid = int(subprocess.check_output(['xprop','-id',str(replacement),'_NET_WM_PID'],text=True).split()[-1])
        assert process.poll() is None and next_pid != pid, 'Resident did not recreate the main WebView'
        print('Verified middle-button wake, idle release off, cancel on reopen, expiration and recreation with the same resident')
    finally:
        db.close()
        with observed_service_cleanup(cli):
            process.terminate()
            process.wait(timeout=20)


def check_profile_move(executable, home, *, native_main=False):
    import gi
    gi.require_version('Atspi', '2.0')
    from gi.repository import Atspi, GLib
    assert sys.platform.startswith('linux') and home == Path.home() and Path(os.environ['XDG_DATA_HOME']) == home/'data'
    os.environ.pop('DEZIRCLIP_DB_PATH', None)
    os.environ.pop('TIEZ_DB_PATH', None)
    os.environ['PULSE_SERVER'] = f'unix:{home}/no-audio'
    package = home/'MyGo profile fixture'
    package.mkdir()
    for name in ('dzc', 'dzc-service', executable.name):
        shutil.copy2(executable.with_name(name), package/name)
    executable = package/executable.name
    cli = package/'dzc'
    def run(*args):
        return subprocess.check_output([cli, *args], text=True, timeout=15)
    marker = 'Resident relocation ' + secrets.token_hex(8)
    run('add', marker)
    config = home/'data/io.github.qiyuanhuakai.dezirclip'
    with sqlite3.connect(config/'clipboard.db') as db:
        db.executemany("INSERT OR REPLACE INTO settings(key,value) VALUES(?,?)", [
            ('app.language', 'en'), ('app.silent_start', 'false'), ('app.window_pinned', 'true'),
            ('app.window_width','740'), ('app.window_height','720')])
    parent = home/'profiles'
    target = parent/'destination'
    target.mkdir(parents=True)
    bookmarks = home/'config/gtk-3.0/bookmarks'
    bookmarks.parent.mkdir(exist_ok=True)
    bookmarks.write_text(parent.as_uri()+' Test profiles\n')
    obstruction = target/'clipboard.db-journal'
    obstruction.write_bytes(b'fixture')
    original = json.loads(run('service', 'start', '--no-capture', '--json'))['state']['service_instance_id']
    process = subprocess.Popen([executable, '--show'])
    def nodes(): return mygo_nodes(Atspi, executable)
    def wait(probe, message):
        deadline = time.monotonic() + 9
        while time.monotonic() < deadline:
            result = probe()
            if result: return result
            time.sleep(.06)
        raise AssertionError((message, [(n,t[:60]) for _,n,_,t in nodes() if n or t]))
    def button(name, role=None):
        return next((node for node, label, interfaces, _ in nodes()
                     if label.casefold() == name.casefold() and (role is None or node.get_role() == role)
                     and node.get_state_set().contains(Atspi.StateType.SENSITIVE)
                     and (node.get_state_set().contains(Atspi.StateType.FOCUSABLE)
                          if native_main else 'Action' in interfaces)), None)
    def press(action, label):
        if native_main:
            click_native_control(Atspi, action, lambda node: active_x11_window(node.get_process_id()), wait, label)
        else:
            assert Atspi.Action.do_action(wait(action, label), 0)
    def click(name):
        press(lambda: button(name), name)
    def labeled(name):
        return next((i for i,n,_,t in nodes() if n == name or t == name), None)

    def directory_chooser():
        main = visible_main_window(process.pid, executable)
        window = active_x11_window()
        if not main or not window or window == main:
            return None
        properties = subprocess.run(['xprop', '-id', str(window), '_NET_WM_PID', '_NET_WM_NAME',
                                     '_NET_WM_WINDOW_TYPE', 'WM_TRANSIENT_FOR'], capture_output=True, text=True)
        if (properties.returncode or '_NET_WM_NAME(UTF8_STRING) = "Change Data Path"' not in properties.stdout
                or '_NET_WM_WINDOW_TYPE_DIALOG' not in properties.stdout
                or f'WM_TRANSIENT_FOR(WINDOW): window id # {hex(main)}' not in properties.stdout.splitlines()):
            return None
        owner = re.search(r'^_NET_WM_PID\(CARDINAL\) = (\d+)$', properties.stdout, re.M)
        if owner is None:
            return None
        # GtkFileDialog may delegate to a separate portal process. Read only the
        # active chooser confirmed to be transient for this fixture's main window.
        pid = int(owner.group(1))
        desktop = Atspi.get_desktop(0)
        apps = []
        for index in range(desktop.get_child_count()):
            with contextlib.suppress(GLib.Error):
                app = desktop.get_child_at_index(index)
                if app and app.get_process_id() == pid:
                    apps.append(app)
        for node, name, _, _ in atspi_nodes(Atspi, apps):
            if name == 'Change Data Path' and node.get_role() in (Atspi.Role.DIALOG, Atspi.Role.FILE_CHOOSER, Atspi.Role.FRAME):
                return window, node

    def select_native_directory():
        window, dialog = wait(directory_chooser, 'Active directory chooser for the fixture window')

        def choose(labels, role=None):
            def control():
                return next((node for node, name, interfaces, text in atspi_nodes(Atspi, [dialog])
                             if (name in labels or text in labels) and 'Component' in interfaces
                             and (role is None or node.get_role() == role)
                             and node.get_state_set().contains(Atspi.StateType.SENSITIVE)), None)

            click_native_control(Atspi, control, lambda _: window, wait, '/'.join(labels))

        choose(('Test profiles',))
        choose(('destination',))
        choose(('Select', 'Open'), Atspi.Role.PUSH_BUTTON)

    def select_legacy_directory():
        def native_open():
            return button('Open', Atspi.Role.PUSH_BUTTON)
        wait(lambda: labeled('Change Data Path'), 'Directory chooser')
        def click_row(label):
            def visible_row():
                node = labeled(label)
                if node:
                    Atspi.Component.scroll_to(node, Atspi.ScrollType.ANYWHERE)
                    box = Atspi.Component.get_extents(node, Atspi.CoordType.SCREEN)
                    if box.width > 0 and box.height > 0:
                        return box
            box = wait(visible_row, f'{label} directory row did not finish layout')
            assert Atspi.generate_mouse_event(box.x+box.width//2, box.y+box.height//2, 'b1c')
        click_row('Test profiles')
        click_row('destination')
        press(native_open, 'Open directory')

    def select_target():
        click('Change')
        if native_main:
            select_native_directory()
        else:
            select_legacy_directory()
        click('Confirm')
    def residents():
        for proc in Path('/proc').glob('[0-9]*'):
            try:
                if (proc/'exe').resolve(strict=True) == executable and b'--main-window' not in (proc/'cmdline').read_bytes():
                    yield int(proc.name)
            except (ProcessLookupError, FileNotFoundError, PermissionError):
                continue
    try:
        wait(lambda: labeled(marker), 'Original history')
        wait(lambda: tray_item(process.pid, 'Settings'), 'Settings tray item')
        heading = wait(lambda: labeled('Data Management'), 'Data settings')
        if native_main:
            click('Data Management')
            wait(lambda: labeled(str(config)), 'Native Data Management did not show the current directory')
        elif not button('Change'):
            Atspi.Component.scroll_to(heading, Atspi.ScrollType.ANYWHERE)
            box = Atspi.Component.get_extents(heading, Atspi.CoordType.SCREEN)
            assert Atspi.generate_mouse_event(box.x+box.width//2, box.y+box.height//2, 'b1c')
        main = wait(lambda: visible_main_window(process.pid, executable), 'Original fixture window') if native_main else None
        select_target()
        click('Ok')
        assert json.loads(run('service','status','--json'))['state']['service_instance_id'] == original
        assert obstruction.read_bytes() == b'fixture' and not (config/'datapath.txt').exists()
        if native_main:
            # The window manager can retain the closed error dialog's XID as
            # active. Refocus the same mapped settings window before retrying.
            wait(lambda: not button('Ok') and visible_main_window(process.pid, executable) == main,
                 'Original settings window after rollback')
            active = active_x11_window()
            if active != main:
                request_x11_activation(main, active or 0)
            wait(lambda: active_x11_window() == main, 'Original settings window did not regain focus after rollback')
        obstruction.unlink()
        service = package/'dzc-service'
        unavailable = package/'dzc-service.unavailable'
        service.rename(unavailable)
        select_target()
        wait(lambda: labeled('Data moved. Reconnect to the new Service to continue.'), 'Committed relocation dialog')
        assert Path((config/'datapath.txt').read_text()) == target
        sentinel = 'Destination only ' + secrets.token_hex(8)
        run('add', sentinel)
        click('Ok')
        wait(lambda: any('Data moved. Select Retry to finish switching to the new directory.' in (n+t)
                         and 'the replacement Service could not start' in (n+t) for _,n,_,t in nodes()),
             'Reconnection failure dialog')
        click('Ok')
        # Close only this fixture's main window. The tray must recover without the old child.
        windows = {int(pid) for thread in Path(f'/proc/{process.pid}/task').glob('*/children')
                   for pid in thread.read_text().split()
                   if Path(f'/proc/{pid}/exe').resolve() == executable
                   and b'--main-window' in Path(f'/proc/{pid}/cmdline').read_bytes()}
        assert len(windows) == 1
        child = windows.pop()
        os.kill(child, 15)
        wait(lambda: not Path(f'/proc/{child}').exists(), 'Old main process exited')
        unavailable.rename(service)
        wait(lambda: tray_item(process.pid, 'Settings'), 'Retry from resident tray')
        process.wait(timeout=12)
        replacement = wait(lambda: next((p for p in residents() if visible_main_window(p, executable)), None), 'Replacement main window')
        assert replacement != process.pid
        wait(lambda: labeled(marker), 'Migrated history in the new main window')
        wait(lambda: labeled(sentinel), 'Destination-only history survived reconnection')
        status = json.loads(run('service','status','--json'))
        assert status['state']['service_instance_id'] != original and not status['capture_owner']
        assert Path((config/'datapath.txt').read_text()) == target and (config/'clipboard.db').is_file()
        print('Verified MyGo Settings folder selection, pre-commit rollback, post-commit restart failure, tray recovery after the main window exited, destination-only history and preserved capture mode')
    finally:
        with observed_service_cleanup(cli):
            exits = []
            try:
                for pid in residents():
                    try:
                        exits.append(os.pidfd_open(pid))
                        os.kill(pid, 15)
                    except ProcessLookupError:
                        pass
                process.wait(timeout=20)
                for descriptor in exits:
                    assert select.select([descriptor], [], [], 20)[0], 'Relocated resident did not exit'
            finally:
                for descriptor in exits:
                    os.close(descriptor)


if __name__ == '__main__':
    desktop = Path(sys.argv[1]).resolve(strict=True)
    if len(sys.argv) == 2 or sys.argv[2].startswith('--'):
        flags = sys.argv[2:] or ['--screenshots']
        with private_desktop_directory() as path:
            home = Path(path)
            for name in ('runtime', 'data', 'config', 'cache'):
                (home / name).mkdir(mode=0o700)
            env = {**os.environ, 'HOME':path, 'XDG_RUNTIME_DIR':str(home/'runtime'), 'XDG_DATA_HOME':str(home/'data'),
                   'XDG_CACHE_HOME':str(home/'cache'), 'XDG_CONFIG_HOME':str(home/'config'),
                   'DEZIRCLIP_DB_PATH':str(home/'data/clipboard.db'), 'GDK_BACKEND':'x11', 'XDG_SESSION_TYPE':'x11',
                   'GTK_A11Y':'atspi', 'NO_AT_BRIDGE':'0'}
            for name in ('DBUS_SESSION_BUS_ADDRESS', 'WAYLAND_DISPLAY', 'AT_SPI_BUS_ADDRESS'):
                env.pop(name, None)
            if '--webview-main' in flags:
                env['DZC_MYGO_NATIVE_MAIN'] = '0'
            else:
                env.pop('DZC_MYGO_NATIVE_MAIN', None)
                env['MYGO_GPU'] = '0'
            if {'--tauri-history-performance', '--tauri-history-actions-performance',
                '--tauri-startup-performance'}.intersection(flags):
                locator = home / 'data/io.github.qiyuanhuakai.dezirclip/datapath.txt'
                locator.parent.mkdir()
                locator.write_text(str(home / 'data'))
                temp = home / 'tmp'
                temp.mkdir(mode=0o700)
                env.update(TMPDIR=str(temp), LIBGL_ALWAYS_SOFTWARE='1')
            if '--screenshots' in flags:
                env.update(WAYLAND_DISPLAY='', WAYLAND_SOCKET='', XDG_CURRENT_DESKTOP='X-Cinnamon')
            if {'--pinned', '--history-context-menus'}.intersection(flags):
                env.update(HTTPS_PROXY='http://127.0.0.1:0', NO_PROXY='', no_proxy='')
                applications = home/'data/applications'
                applications.mkdir()
                os.mkfifo(applications/'blocked.desktop')
                with (applications/'oversized.desktop').open('wb') as oversized:
                    oversized.write(b'[Desktop Entry]\nType=Application\nName=Oversized Fixture\nExec=/oversized-fixture\n')
                    oversized.truncate(2 * 1024 * 1024)
                descriptor = home/'installed-viewer'
                descriptor.write_text('[Desktop Entry]\nType=Application\nName=Linked Fixture\nExec=/linked-fixture\n')
                (applications/'linked.desktop').symlink_to(descriptor)
                fixture_editor = home/'fixture-editor'
                fixture_editor.write_text("""#!/usr/bin/python3
from pathlib import Path
import sys, time
with open(sys.argv[1], 'r+') as document:
    document.seek(0, 2)
    document.write(' externally edited')
    document.flush()
    deadline = time.monotonic() + 25
    while not (Path.home() / 'finish-edit').exists() and time.monotonic() < deadline:
        time.sleep(.04)
    document.write(' private edit')
    document.flush()
    (Path.home() / 'late-edit-written').touch()
""")
                fixture_editor.chmod(0o700)
                for name, label, program in [('dzc-system-fixture', 'System text fixture', str(fixture_editor)),
                                             ('dzc-viewer-fixture', 'DzcFixture Viewer', '/bin/cat')]:
                    (applications/(name + '.desktop')).write_text(
                        f'[Desktop Entry]\nType=Application\nName={label}\nExec={program} %f\nMimeType=text/plain;\n')
                (home/'config/mimeapps.list').write_text('[Default Applications]\ntext/plain=dzc-system-fixture.desktop;\n')
            if {'--pinned', '--history-context-menus', '--cli-tools'}.intersection(flags):
                package = home/'MyGo test package'
                package.mkdir()
                for binary in (desktop, desktop.with_name('dzc'), desktop.with_name('dzc-service')):
                    try:
                        os.link(binary, package/binary.name)
                    except OSError as error:
                        if error.errno != errno.EXDEV: raise
                        shutil.copy2(binary, package/binary.name)
                desktop = package/desktop.name
                root = Path(__file__).resolve().parents[2]
                for relative, source in runpy.run_path(str(root/'scripts/package-dzc.py'))['skill_files'](root).items():
                    destination = package/relative
                    destination.parent.mkdir(parents=True, exist_ok=True)
                    shutil.copy2(source, destination)
                recorder = home/'bin/xdg-open'
                recorder.parent.mkdir()
                recorder.write_text('#!/bin/sh\nprintf "%s\\n" "$1" > "$HOME/opened-guide"\n')
                recorder.chmod(0o700)
                env['PATH'] = str(recorder.parent) + os.pathsep + env['PATH']
            display_options = ['-s','-screen 0 800x600x24'] if {'--pin-preview', '--theme-preview'}.intersection(flags) else []
            command = ['xvfb-run', '-a', *display_options, 'dbus-run-session', '--', sys.executable, __file__, desktop, path, *flags]
            with subprocess.Popen(command, env=env, start_new_session=True) as session:
                try:
                    result = session.wait(timeout=105)
                except (KeyboardInterrupt, subprocess.TimeoutExpired):
                    with contextlib.suppress(ProcessLookupError):
                        os.killpg(session.pid, signal.SIGKILL)
                    raise
                if result:
                    raise subprocess.CalledProcessError(result, command)
    else:
        home = Path(sys.argv[2]).resolve(strict=True)
        assert home == Path(os.environ['HOME']) and home/'data/clipboard.db' == Path(os.environ['DEZIRCLIP_DB_PATH'])
        # Rust checks which process owns the foreground window. A bare Xvfb
        # server has no window manager to maintain that desktop state.
        wm = subprocess.Popen(['openbox', '--sm-disable'], stdout=subprocess.DEVNULL)
        try:
            deadline = time.monotonic() + 5
            while '_NET_SUPPORTING_WM_CHECK(WINDOW)' not in subprocess.check_output(
                    ['xprop', '-root', '_NET_SUPPORTING_WM_CHECK'], text=True):
                assert wm.poll() is None and time.monotonic() < deadline, 'Window manager failed to start'
                time.sleep(.05)
            history_menus_only = '--history-context-menus' in sys.argv[3:]
            pinned = history_menus_only or '--pinned' in sys.argv[3:]
            native_main = '--webview-main' not in sys.argv[3:]
            if '--file-drag' in sys.argv[3:]:
                runpy.run_path(str(Path(__file__).with_name('mygo-file-drag-x11.py')))['check'](
                    desktop, globals(), native_main=native_main)
            elif '--screenshots' in sys.argv[3:]:
                runpy.run_path(str(Path(__file__).with_name('mygo-screenshot-x11.py')))['check'](
                    desktop, globals(), native_main=native_main)
            elif '--reset-settings' in sys.argv[3:]:
                check_reset_settings(desktop, native_main=native_main)
            elif '--quick-paste-picker' in sys.argv[3:]:
                check_quick_paste_picker(desktop)
            elif '--theme-preview' in sys.argv[3:]:
                check_theme_preview(desktop, home)
            elif '--cli-tools' in sys.argv[3:]:
                check_cli_tools(desktop)
            elif '--paste-hotkeys' in sys.argv[3:] or '--middle-paste-hotkeys' in sys.argv[3:]:
                check_paste_hotkeys(desktop, middle='--middle-paste-hotkeys' in sys.argv[3:])
            elif '--idle' in sys.argv[3:]:
                check_idle(desktop, native_main=native_main)
            elif {'--history-performance', '--tauri-history-performance',
                  '--tauri-startup-performance'}.intersection(sys.argv[3:]):
                startup_only = '--tauri-startup-performance' in sys.argv[3:]
                runpy.run_path(str(Path(__file__).with_name('mygo-history-performance-x11.py')))['measure'](
                    desktop, home, globals(), tauri=startup_only or '--tauri-history-performance' in sys.argv[3:],
                    startup_only=startup_only)
            elif {'--history-actions-performance', '--tauri-history-actions-performance'}.intersection(sys.argv[3:]):
                runpy.run_path(str(Path(__file__).with_name('mygo-history-performance-x11.py')))['measure_actions'](
                    desktop, home, globals(), tauri='--tauri-history-actions-performance' in sys.argv[3:],
                    activate_window='--history-actions-activate-window' in sys.argv[3:])
            elif '--native-quick' in sys.argv[3:]:
                runpy.run_path(str(Path(__file__).with_name('mygo-history-performance-x11.py')))['measure_quick'](
                    desktop, home, globals())
            elif '--hover-preview-performance' in sys.argv[3:]:
                runpy.run_path(str(Path(__file__).with_name('mygo-history-performance-x11.py')))['measure_hover_preview'](
                    desktop, home, globals())
            elif '--move-profile' in sys.argv[3:]:
                check_profile_move(desktop, home, native_main=native_main)
            else:
                with (contextlib.nullcontext() if pinned or '--pin-preview' in sys.argv else private_audio(home)) as audio:
                    check(desktop, pinned, audio, '--pin-preview' in sys.argv, history_menus_only)
        finally:
            wm.terminate()
            wm.wait(timeout=5)
