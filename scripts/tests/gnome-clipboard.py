#!/usr/bin/env python3
"""Run only against a private GNOME compositor, bus, home, and synthetic selections."""
import argparse
import json
import os
from pathlib import Path
import shutil
import sqlite3
import subprocess
import time

UUID = 'dezirclip@qiyuanhuakai.github.io'
NAME = 'io.github.qiyuanhuakai.DezirClip.Clipboard1'
ROOT = Path(__file__).resolve().parents[2]
BIN = '/usr/lib/DezirClip-MyGo'


def launch(cli, image, appimage, desktop):
    cli = cli.resolve(strict=True)
    prefix = '/app' if appimage else ''
    directory = prefix + ('/usr/bin' if desktop == 'dezirclip' else BIN)
    mounts = [(cli, directory + '/dzc'), (cli.with_name('dzc-service'), directory + '/dzc-service'),
              (ROOT / 'integrations/gnome-shell', '/opt/gnome-shell'), (Path(__file__), '/opt/scripts/tests/gnome.py')]
    if desktop:
        mounts.append((cli.with_name(desktop), f'{directory}/{desktop}'))
    env = {'PATH': f'{directory}:/usr/bin:/usr/sbin', 'HOME': '/home/test', 'XDG_SESSION_TYPE': 'wayland',
           'XDG_CURRENT_DESKTOP': 'GNOME', 'XDG_RUNTIME_DIR': '/tmp/runtime',
           'GDK_BACKEND': 'wayland', 'LIBGL_ALWAYS_SOFTWARE': '1',
           'LANG': 'C.UTF-8', 'GSETTINGS_BACKEND': 'dconf', 'NO_AT_BRIDGE': '1',
           'DEZIRCLIP_DB_PATH': '/home/test/.local/share/io.github.qiyuanhuakai.dezirclip/clipboard.db'}
    if image:
        command = ['docker', 'run', '--rm', '--network', 'none', '--user', 'test', '--workdir', '/home/test',
                   '--shm-size', '512m', '--entrypoint', '/bin/bash']
        for path, destination in mounts:
            command += ['--volume', f'{path.resolve(strict=True)}:{destination}:ro']
        for key, value in env.items():
            command += ['--env', f'{key}={value}']
        command.append(image)
    else:
        command = bubblewrap()
        for path, destination in mounts:
            command += ['--ro-bind', str(path.resolve(strict=True)), destination]
        for key, value in env.items():
            command += ['--setenv', key, value]
        command.append('bash')
    command += ['-ec', 'mkdir -m 700 "$XDG_RUNTIME_DIR"; '
                'timeout --foreground 75 xvfb-run -a dbus-run-session -- python3 -u /opt/scripts/tests/gnome.py --inside "$@"; '
                'echo "Isolated GNOME verification passed"', 'bash']
    if appimage:
        command.append('--appimage')
    if desktop:
        command += ['--desktop', desktop]
    subprocess.run(command, check=True, timeout=90)


def bubblewrap():
    command = ['bwrap', '--unshare-all', '--die-with-parent', '--new-session', '--clearenv',
               '--ro-bind', '/usr/bin', '/usr/bin', '--ro-bind', '/usr/share', '/usr/share',
               '--ro-bind', '/usr/libexec', '/usr/libexec', '--ro-bind', '/etc', '/etc',
               '--ro-bind', '/sys', '/sys', '--dev', '/dev', '--proc', '/proc',
               '--symlink', 'usr/bin', '/bin', '--symlink', 'usr/lib', '/lib',
               '--tmpfs', '/tmp', '--dir', '/run', '--dir', '/var', '--dir', '/home',
               '--dir', '/home/test', '--chdir', '/home/test']
    if Path('/usr/lib64').exists():
        command += ['--ro-bind', '/usr/lib64', '/usr/lib64', '--symlink', 'usr/lib64', '/lib64']
    for path in Path('/usr/lib').iterdir():
        if path.name != 'DezirClip-MyGo' and path.exists():
            command += ['--ro-bind', str(path), str(path)]
    return command


def run(*args, data=None, check=True):
    process = subprocess.run(args, input=data, capture_output=True, timeout=8)
    if check and process.returncode:
        raise ValueError(str(args[0]), process.stderr.decode(errors='replace')[:250])
    return process.stdout.decode()


def wait(fn, label, seconds=8):
    deadline = time.monotonic() + seconds
    while time.monotonic() < deadline:
        if fn():
            return
        time.sleep(.1)
    raise AssertionError(f'Timed out waiting for {label}')


def verify_desktop(edition, pump, copy, open_editor, click_native):
    """Check the packaged clients and the live manual/automatic transition."""
    import gi
    gi.require_version('Atspi', '2.0')
    from gi.repository import Atspi, GLib
    marker = 'copied in another window'
    native = edition == 'dzc-desktop'
    run('dzc', 'add', 'Test clipboard marker')
    Atspi.init()
    Atspi.set_timeout(1200, 2200)

    manual_buttons = []

    def labels():
        # Do not reuse an AT-SPI application after the window changes.
        result = []
        manual_buttons.clear()

        def walk(node, depth):
            if depth > 28 or len(result) > 160:
                return
            name = node.get_name()
            if name:
                result.append(name)
            if name == 'Save current clipboard':
                manual_buttons.append(node)
            for i in range(min(48, node.get_child_count())):
                child = node.get_child_at_index(i)
                if child:
                    walk(child, depth + 1)

        root = Atspi.get_desktop(0)
        root.set_cache_mask(Atspi.Cache.NONE)
        root.clear_cache()
        try:
            for i in range(root.get_child_count()):
                app = root.get_child_at_index(i)
                if app and 'dezirclip' in (app.get_name() or '').lower():
                    app.set_cache_mask(Atspi.Cache.NONE)
                    app.clear_cache()
                    walk(app, 1)
        except GLib.Error:
            return []
        return result

    def ready(manual, captured):
        pump()
        if gui.poll() is not None:
            raise RuntimeError(f'{edition} stopped before completing the test')
        controls = labels()
        if not any(label.startswith('Search clipboard') for label in controls):
            return False
        if ('Save current clipboard' in controls) != manual:
            return False
        if not captured:
            return True
        # WebKit exposes the card actions, not its text node, through AT-SPI.
        with sqlite3.connect(os.environ['DEZIRCLIP_DB_PATH']) as db:
            count, = db.execute('SELECT COUNT(*) FROM clipboard_history WHERE content=?', (marker,)).fetchone()
        return count == 1 and (marker in controls if native else controls.count('Delete') >= 2)

    env = dict(os.environ, GTK_A11Y='atspi', GTK_MODULES='gail:atk-bridge', GSK_RENDERER='cairo',
               WEBKIT_DISABLE_DMABUF_RENDERER='1')
    env.pop('NO_AT_BRIDGE', None)
    with open('desktop.log', 'wb') as log:
        gui = subprocess.Popen([edition], env=env, stdout=log, stderr=log)
        try:
            # Avoid querying the WebKit accessibility socket mid-registration.
            pump(1 if native else 3)
            wait(lambda: ready(True, False), 'manual button at startup', 20)
            run('gnome-extensions', 'enable', UUID)
            wait(lambda: ready(False, False), 'manual button hidden on activation')
            editor = open_editor()
            copy(marker)
            assert editor.is_active()
            editor.destroy()
            wait(lambda: ready(False, True), 'single new card without manual import', 15)
            run('gnome-extensions', 'disable', UUID)
            wait(lambda: ready(True, True), 'manual button restored')
            source = open_editor()
            fallback = 'copied with the extension disabled'
            copy(fallback)
            assert source.is_active()
            source.set_visible(False)
            pump(.7)
            def imported():
                pump()
                with sqlite3.connect(os.environ['DEZIRCLIP_DB_PATH']) as db:
                    return db.execute('SELECT COUNT(*) FROM clipboard_history WHERE content=?', (fallback,)).fetchone()[0]
            assert imported() == 0
            wait(lambda: ready(True, True) and manual_buttons, 'manual action available', 6)
            button = manual_buttons[0]
            if native:
                # The MyGo accessibility bridge exposes bounds but no AT-SPI Action.
                rect = button.get_extents(Atspi.CoordType.WINDOW)
                frame = button
                while frame and frame.get_role() != Atspi.Role.FRAME:
                    frame = frame.get_parent()
                assert frame
                bounds = frame.get_extents(Atspi.CoordType.WINDOW)
                click_native(rect, bounds)
            else:
                assert button.do_action(0)
            wait(lambda: imported() == 1, 'foreground manual import with extension disabled')
            print(edition, 'manual → automatic capture → manual import passed')
        except Exception:
            print(Path('desktop.log').read_text(errors='replace')[-1200:])
            raise
        finally:
            gui.terminate()
            gui.wait(timeout=8)


def verify(appimage, desktop):
    if (not __debug__ or Path.home() != Path('/home/test') or os.environ.get('WAYLAND_DISPLAY')
            or Path(__file__) != Path('/opt/scripts/tests/gnome.py')
            or os.environ.get('XDG_RUNTIME_DIR') != '/tmp/runtime'
            or os.environ.get('DEZIRCLIP_DB_PATH') != '/home/test/.local/share/io.github.qiyuanhuakai.dezirclip/clipboard.db'
            or not os.environ.get("XAUTHORITY", "").startswith("/tmp/xvfb-run.")):
        raise RuntimeError("Requires a private Xvfb, bus and throwaway profile")
    os.environ['DBUS_SYSTEM_BUS_ADDRESS'] = os.environ['DBUS_SESSION_BUS_ADDRESS']
    run('python3', '/opt/gnome-shell/install.py', *(['--appdir', '/app'] if appimage else []))
    # The isolated bus has no system locale daemon. Give the nested
    # compositor its own layout before Shell initializes input sources.
    run('gsettings', 'set', 'org.gnome.desktop.input-sources', 'sources', "[('xkb', 'us')]")
    if desktop:
        run('gsettings', 'set', 'org.gnome.mutter', 'center-new-windows', 'true')
    run('gsettings', 'set', 'org.gnome.shell', 'disable-user-extensions', 'false')
    run('gsettings', 'set', 'org.gnome.shell', 'enabled-extensions', '[]')
    with open('shell.log', 'wb') as log:
        mode = '--nested' if '--nested' in run('gnome-shell', '--help') else '--devkit'
        if mode == '--devkit':
            # This private compositor uses Mutter's development window from 49 on.
            subprocess.Popen(['pipewire'], stdout=log, stderr=log)
            wait(lambda: Path('/tmp/runtime/pipewire-0').is_socket(), 'private PipeWire')
            subprocess.Popen(['wireplumber'], stdout=log, stderr=log)
        shell = subprocess.Popen(['gnome-shell', mode, '--wayland', '--no-x11', '--wayland-display', 'wayland-test'],
                                 env={**os.environ, 'GDK_BACKEND': 'x11'}, stdout=log, stderr=log)
    try:
        os.environ['WAYLAND_DISPLAY'] = 'wayland-test'
        run('dbus-update-activation-environment', 'WAYLAND_DISPLAY', 'DBUS_SYSTEM_BUS_ADDRESS')
        wait(lambda: Path('/tmp/runtime/wayland-test').is_socket(), 'Wayland display')
        def available():
            if shell.poll() is not None:
                raise RuntimeError("GNOME Shell stopped during startup")
            return UUID in run('gnome-extensions', 'list', check=False)
        wait(available, 'GNOME Shell', 20)
        print(run('gnome-shell', '--version').strip())
        import gi
        gi.require_version('Gtk', '4.0')
        from gi.repository import Gtk, Gdk, GLib
        window = Gtk.Window()
        window.set_title('DezirClip synthetic selection source')
        window.set_default_size(460, 350)
        window.present()
        def pump(duration=.15):
            deadline = time.monotonic() + duration
            context = GLib.MainContext.default()
            while time.monotonic() < deadline:
                while context.iteration(False):
                    pass
                time.sleep(.005)
        pump(.5)
        # Close the initial GNOME overview inside the disposable Xvfb.
        import ctypes
        x11, xtst = ctypes.CDLL('libX11.so.6'), ctypes.CDLL('libXtst.so.6')
        x11.XOpenDisplay.restype = ctypes.c_void_p
        display = ctypes.c_void_p(x11.XOpenDisplay(None))
        assert display
        xtst.XTestFakeKeyEvent(display, 9, 1, 0)
        xtst.XTestFakeKeyEvent(display, 9, 0, 0)
        x11.XFlush(display)
        x11.XCloseDisplay(display)
        pump(.6)
        print('source active:', window.is_active())
        run('dzc', 'list', '--json')
        with sqlite3.connect(os.environ['DEZIRCLIP_DB_PATH']) as db:
            if desktop:
                # The CLI can create the DB before desktop defaults exist. Seed
                # empty bindings so first-run portal prompts do not take focus.
                # The separate Wayland desktop suite tests shortcut registration.
                db.executemany("INSERT OR REPLACE INTO settings(key, value) VALUES (?, '')", [
                    ('app.hotkey',), ('app.quick_paste_hotkey',), ('app.search_hotkey',),
                    ('app.screenshot_hotkey',), ('app.screenshot_full_hotkey',)])
            db.executemany("INSERT OR REPLACE INTO settings(key,value) VALUES (?, 'true')",
                           [('app.persistent',), ('app.capture_files',), ('app.capture_rich_text',)])
            db.executemany("INSERT OR REPLACE INTO settings(key,value) VALUES (?,?)", [
                ('app.language', 'en'), ('app.theme', 'mica'), ('app.window_pinned', 'true'),
                ('app.update_auto_check', 'false'), ('app.edge_docking', 'false'), ('app.follow_mouse', 'false')])

        def status():
            return json.loads(run('dzc', 'service', 'status', '--json'))
        def active():
            return status()['capture_owner']
        def latest():
            pump()
            return run('dzc', 'get', 'latest', check=False)
        def offer(formats, primary=False):
            if mode == '--devkit':
                # GTK needs an input serial for each owner change. Reusing the
                # previous serial silently rejects a second copy on Mutter 51.
                display = ctypes.c_void_p(x11.XOpenDisplay(None))
                assert display
                xtst.XTestFakeMotionEvent(display, -1, 320, 288, 0)
                xtst.XTestFakeButtonEvent(display, 1, 1, 0)
                xtst.XTestFakeButtonEvent(display, 1, 0, 0)
                for key, state in [(37, 1), (54, 1), (54, 0), (37, 0)]:
                    xtst.XTestFakeKeyEvent(display, key, state, 0)
                x11.XSync(display, 0)
                x11.XCloseDisplay(display)
                pump()
            providers = [Gdk.ContentProvider.new_for_bytes(mime, GLib.Bytes.new(data)) for mime, data in formats.items()]
            board = window.get_primary_clipboard() if primary else window.get_clipboard()
            assert board.set_content(Gdk.ContentProvider.new_union(providers))
            pump(.4)
        def copy(text):
            offer({'text/plain;charset=utf-8': text.encode()})
        def open_editor():
            nonlocal window
            window.destroy()
            window = Gtk.Window()
            window.set_title('Independent copy source')
            window.set_default_size(574, 415)
            window.present()
            pump(.8)
            return window

        def click_native(rect, frame):
            monitor = Gdk.Display.get_default().get_monitors().get_item(0).get_geometry()
            # A centered client in the disposable GNOME work area. Mutter
            # devkit adds a 51px title bar, GNOME reserves its 32px top panel.
            dx, dy = (5, 51) if mode == '--devkit' else (0, 0)
            x = dx + (monitor.width - frame.width) // 2 + rect.x + rect.width // 2
            y = dy + (monitor.height + 32 - frame.height) // 2 + rect.y + rect.height // 2
            display = ctypes.c_void_p(x11.XOpenDisplay(None))
            assert display
            xtst.XTestFakeMotionEvent(display, -1, x, y, 0)
            xtst.XTestFakeButtonEvent(display, 1, 1, 0)
            xtst.XTestFakeButtonEvent(display, 1, 0, 0)
            x11.XSync(display, 0)
            x11.XCloseDisplay(display)
            pump(.3)

        if desktop:
            return verify_desktop(desktop, pump, copy, open_editor, click_native)
        run('dzc', 'service', 'start', '--json')
        print('Default:', status()['capture_unavailable_reason'])
        assert not active() and status()['capture_unavailable_reason'] == 'native_listener_unavailable'
        conflict = subprocess.run(['dzc', 'service', 'start', '--no-capture', '--json'], capture_output=True, timeout=8)
        assert conflict.returncode != 0, 'a passive listener must not acknowledge --no-capture'
        copy('before activation')
        run('gnome-extensions', 'enable', UUID)
        wait(active, 'activation')
        print('Live subscription successful')
        assert 'before activation' not in latest()
        copy('first synthetic text 复制一')
        assert window.is_active()
        wait(lambda: 'first synthetic text 复制一' in latest(), 'first copy')
        print('Capture passed')
        # A random application may neither take over the subscription nor read.
        result = run('gdbus', 'call', '--session', '--dest', NAME, '--object-path',
                     '/io/github/qiyuanhuakai/DezirClip/Clipboard1', '--method', NAME + '.Subscribe')
        assert result.strip() == '(false,)', result
        revision = status()['state']['history_revision']
        offer({'text/plain': b'primary should be ignored'}, primary=True)
        assert status()['state']['history_revision'] == revision, 'PRIMARY captured'
        offer({'x-kde-passwordManagerHint': b'secret', 'text/plain': b'protected test selection'})
        assert status()['state']['history_revision'] == revision
        run('dzc', 'privacy', 'on', '--seconds', '60', '--json')
        copy('private synthetic selection')
        run('dzc', 'privacy', 'off', '--json')
        pump()
        assert 'first synthetic text' in latest()
        assert status()['state']['history_revision'] == revision
        print('Blocked unauthorized subscription, PRIMARY, password hints and private copies')
        run('gnome-extensions', 'disable', UUID)
        wait(lambda: not active(), 'manual fallback')
        copy('after disabling')
        time.sleep(.3)
        assert 'first synthetic text' in latest()
        run('gnome-extensions', 'enable', UUID)
        wait(active, 'reconnect')
        assert 'first synthetic text' in latest()
        copy('second synthetic text')
        wait(lambda: 'second synthetic text' in latest(), 'capture after reconnect')
        print('Reconnection passed')
        offer({'text/html': b'<b>rich synthetic</b>', 'text/plain': b'rich synthetic'})
        wait(lambda: 'rich synthetic' in latest(), 'rich copy')
        assert 'rich_text' in run('dzc', 'get', 'latest', '--json')
        file = Path.home() / 'clipboard fixture.txt'
        file.write_text('file data')
        offer({'text/uri-list': (file.as_uri() + '\r\n').encode()})
        wait(lambda: file.name in latest(), 'file copy')
        from gi.repository import GdkPixbuf
        pixels = GdkPixbuf.Pixbuf.new(GdkPixbuf.Colorspace.RGB, True, 8, 16, 16)
        pixels.fill(0x2e8bc0ff)
        ok, image = pixels.save_to_bufferv('png', [], [])
        assert ok
        offer({'image/png': image})
        wait(lambda: 'image' in run('dzc', 'get', 'latest', '--json', check=False), 'PNG copy')
        print('Captured HTML, file URI, PNG')
        run('dzc', 'service', 'stop')
        copy('while Host is offline')
        if appimage:
            # Match the mounted path suffix, but not the digest approved at install.
            fake = Path.home() / 'test-image' / BIN.lstrip('/') / 'dzc-service'
            fake.parent.mkdir(parents=True)
            shutil.copy(shutil.which('gdbus'), fake)
            denied = run(fake, 'call', '--session', '--dest', NAME, '--object-path',
                         '/io/github/qiyuanhuakai/DezirClip/Clipboard1', '--method', NAME + '.Subscribe')
            assert denied.strip() == '(false,)', denied
            print('Rejected an unpinned executable with the same name and layout')
        run('dzc', 'service', 'start', '--json')
        wait(active, 'subscription after Host restart')
        assert 'while Host is offline' not in latest()
        copy('after Host restart')
        wait(lambda: 'after Host restart' in latest(), 'new copy after Host restart')
        run('dzc', 'service', 'stop')
        run('dzc', 'service', 'start', '--no-capture', '--json')
        assert not active() and status()['capture_unavailable_reason'] == 'disabled_by_request'
        copy('while disabled by request')
        assert 'after Host restart' in latest()
        run('dzc', 'service', 'stop')
        print('Restart and explicit opt-out passed')
    except Exception:
        print(Path('shell.log').read_text(errors='replace')[-2400:])
        print(run('gnome-extensions', 'info', UUID, check=False))
        raise
    finally:
        shell.terminate()
        shell.wait(timeout=10)


if __name__ == '__main__':
    parser = argparse.ArgumentParser()
    parser.add_argument('--cli', type=Path)
    parser.add_argument('--image', help='Local disposable GNOME image with a test account, instead of bwrap')
    parser.add_argument('--appimage', action='store_true', help='Exercise a binary outside /usr with a pinned hash')
    parser.add_argument('--desktop', choices=['dezirclip', 'dzc-desktop'], help='Use the neighboring desktop executable and AT-SPI')
    parser.add_argument('--inside', action='store_true', help=argparse.SUPPRESS)
    options = parser.parse_args()
    if options.inside:
        verify(options.appimage, options.desktop)
    elif options.cli:
        launch(options.cli, options.image, options.appimage, options.desktop)
    else:
        parser.error('--cli is required')
