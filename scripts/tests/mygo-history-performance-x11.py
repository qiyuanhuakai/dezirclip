"""Opt-in history measurements inside the existing private X11 desktop fixture."""

from contextlib import closing, nullcontext
import hashlib
import json
from pathlib import Path
import re
import sqlite3
import subprocess
import time

from x11_input import X11Input


ENTRY = re.compile(r'R8Entry(\d{4})')
POLL_SECONDS = 0.02


def observe(probe, name, timeout=8):
    limit = time.monotonic() + timeout
    while time.monotonic() < limit:
        if result := probe():
            return result
        time.sleep(POLL_SECONDS)
    raise AssertionError(f'No visible completion for {name}')


def resource_snapshot(processes):
    result = []
    for pid, role in processes:
        proc = Path(f'/proc/{pid}')
        stat = (proc / 'stat').read_text().rsplit(')', 1)[1].split()
        memory = dict(
            (line.split()[0].rstrip(':'), int(line.split()[1]))
            for line in (proc / 'smaps_rollup').read_text().splitlines()
            if line.startswith(('Pss:', 'Rss:'))
        )
        result.append({
            'role': role, 'pid': pid, 'start_ticks': int(stat[19]),
            'pss_kib': memory['Pss'], 'rss_kib': memory['Rss'],
            'minor_faults': int(stat[7]), 'major_faults': int(stat[9]),
            'cpu_ticks': int(stat[11]) + int(stat[12]),
        })
    return result


def binary_identity(executable, info_args=None):
    with executable.open('rb') as handle:
        digest = hashlib.file_digest(handle, 'sha256').hexdigest()
    info = {'sha256': digest}
    if info_args is not None:
        info['build_info'] = json.loads(subprocess.check_output([executable, *info_args], timeout=5))
    return info


def visible_tauri_window(pid):
    clients = subprocess.check_output(['xprop', '-root', '_NET_CLIENT_LIST'], text=True)
    for window in re.findall(r'0x[0-9a-fA-F]+', clients):
        properties = subprocess.run(['xprop', '-id', window, '_NET_WM_PID', '_NET_WM_NAME'],
                                    capture_output=True, text=True)
        if f'_NET_WM_PID(CARDINAL) = {pid}\n' not in properties.stdout:
            continue
        if '_NET_WM_NAME(UTF8_STRING) = "DezirClip"' not in properties.stdout:
            continue
        geometry = subprocess.run(['xwininfo', '-id', window], capture_output=True, text=True)
        if 'Map State: IsViewable' in geometry.stdout:
            return window
    return None


def webkit_processes(resident):
    children = set()
    for thread in Path(f'/proc/{resident}/task').glob('*/children'):
        try:
            children.update(map(int, thread.read_text().split()))
        except FileNotFoundError:
            continue
    roles = {'WebKitWebProcess': 'renderer', 'WebKitNetworkProcess': 'network'}
    processes = []
    for pid in sorted(children):
        try:
            name = Path(f'/proc/{pid}/exe').resolve(strict=True).name
        except (FileNotFoundError, ProcessLookupError):
            continue
        if name in roles:
            processes.append((pid, roles[name]))
    return processes


def observe_tauri_startup(resident, start, visible, nodes, latest):
    first = {}
    probes = 0
    scan_total = 0.0

    def mark(phase):
        first.setdefault(phase, round((time.monotonic() - start) * 1000, 2))

    def check():
        nonlocal probes, scan_total
        if 'web_process' not in first and any(role == 'renderer' for _, role in webkit_processes(resident)):
            mark('web_process')
        mapped = visible()
        if mapped:
            mark('mapped_window')
        scan_started = time.monotonic()
        probes += 1
        search_ready = row_ready = False
        for _, name, interfaces, text in nodes():
            if 'Component' not in interfaces:
                continue
            if name.rstrip('.…') in ('Search clipboard', '搜索剪切板'):
                search_ready = True
                mark('search_field')
            if text.startswith(latest):
                row_ready = True
                mark('latest_row')
            if search_ready and row_ready:
                break
        scan_total += time.monotonic() - scan_started
        return mapped and search_ready and row_ready and 'web_process' in first

    observe(check, 'mapped Tauri window, WebKit, accessible search and latest row', timeout=14)
    return {
        'first_observed_ms': first, 'scan_count': probes,
        'scan_elapsed_ms': round(scan_total * 1000, 2),
        'startup_ready_ms': round((time.monotonic() - start) * 1000, 2),
    }


def measure(desktop, home, fixture, *, tauri=False, startup_only=False):
    import gi
    gi.require_version('Atspi', '2.0')
    gi.require_version('Gdk', '3.0')
    from gi.repository import Atspi, Gdk

    cli = desktop.with_name('dzc')
    service = desktop.with_name('dzc-service')
    row_count, page_size = (160, 120) if tauri else (112, 40)
    rows = [f'R8Entry{index:04d} synthetic desktop performance record' for index in range(1, row_count + 1)]
    for text in rows:
        subprocess.run([cli, 'add', text], check=True, stdout=subprocess.DEVNULL, timeout=8)
    with sqlite3.connect(home / 'data/clipboard.db') as db:
        db.executemany("INSERT OR REPLACE INTO settings(key,value) VALUES(?,?)", [
            ('app.language', 'en'),
            ('app.compact_mode', 'false' if tauri else 'true'),
            ('app.silent_start', 'false'),
            ('app.idle_destroy_enabled', 'false'),
            ('app.hotkey', 'Ctrl+Shift+F8'),
        ])
        if tauri:
            db.executemany("INSERT OR REPLACE INTO settings(key,value) VALUES(?,?)", [
                ('app.disable_webview_gpu', 'true'),
                ('app.show_search_box', 'true'),
            ])
    result = {
        'schema_version': 1, 'scope': 'tauri-x11-with-embedded-host' if tauri else 'native-x11-with-running-service',
        'renderer': binary_identity(desktop, None if tauri else ['--build-info']),
        'cli': binary_identity(cli, ['build-info', '--json']),
        'rows': row_count, 'initial_page_size': page_size,
        'corpus_sha256': hashlib.sha256('\n'.join(rows).encode()).hexdigest(),
        'poll_ms': POLL_SECONDS * 1000, 'search_ms': [], 'pagination': [],
    }
    if not tauri:
        result['service'] = binary_identity(service, ['--build-info'])

    def nodes():
        return list(fixture['mygo_nodes'](Atspi, desktop))

    def row_at(predicate, items=None):
        for item, name, interfaces, text in nodes() if items is None else items:
            if 'Component' not in interfaces:
                continue
            if tauri and not text.startswith('R8Entry'):
                continue
            match = ENTRY.search(name) or ENTRY.search(text)
            if match and predicate(int(match[1])):
                return item
        return None

    def editor():
        for item, name, interfaces, _ in nodes():
            label = name.rstrip('.…')
            if tauri and 'Component' in interfaces and label in ('Search clipboard', '搜索剪切板'):
                return item
            if not tauri and 'EditableText' in interfaces and label == 'Search clipboard':
                return item
        return None

    def replace_search(field, value):
        if not tauri:
            assert Atspi.EditableText.set_text_contents(field, value), 'Search did not accept AT-SPI input'
            return
        assert Atspi.Component.grab_focus(field), 'Search did not accept keyboard focus'
        fixture['send_x11_shortcut'](Atspi, Gdk, (Gdk.KEY_Control_L, Gdk.KEY_a))
        if value:
            assert Atspi.generate_keyboard_event(0, value, Atspi.KeySynthType.STRING)
        else:
            fixture['send_x11_shortcut'](Atspi, Gdk, (Gdk.KEY_BackSpace,))

    def elapsed(start):
        return round((time.monotonic() - start) * 1000, 2)

    def toggle_hotkey():
        fixture['send_x11_shortcut'](Atspi, Gdk, (Gdk.KEY_Control_L, Gdk.KEY_Shift_L, Gdk.KEY_F8))

    if not tauri:
        subprocess.run([cli, 'service', 'start', '--no-capture', '--json'],
                       check=True, stdout=subprocess.DEVNULL, timeout=10)
    with nullcontext() if tauri else fixture['observed_service_cleanup'](cli):
        if not tauri:
            peer = json.loads(subprocess.check_output([cli, 'service', 'desktop-endpoint'], timeout=5))
        start = time.monotonic()
        process = subprocess.Popen([desktop] if tauri else [desktop, '--show'], stdout=subprocess.DEVNULL)
        try:
            def visible():
                if tauri:
                    return visible_tauri_window(process.pid)
                return fixture['visible_main_window'](process.pid, desktop)

            if startup_only:
                assert tauri
                del result['pagination'], result['search_ms']
                result['scope'] = 'tauri-x11-startup'
                result['startup'] = observe_tauri_startup(
                    process.pid, start, visible, nodes, f'R8Entry{row_count:04d} ')
                print('history_startup ' + json.dumps(result, separators=(',', ':')), flush=True)
                return

            def ready():
                return visible() and editor() and row_at(lambda index: index == row_count)

            try:
                observe(ready, 'first editable history with seeded row', timeout=14)
            except AssertionError:
                snapshot = [(name, list(interfaces), text[:80]) for _, name, interfaces, text in nodes()]
                fields = [entry for entry in snapshot if 'EditableText' in entry[1] or '搜索' in entry[0] or 'Search' in entry[0]]
                print(f'X11 visible={visible()!r}, editors={fields!r}, accessible entries={snapshot[:16]!r}', flush=True)
                raise
            result['first_interactive_ms'] = elapsed(start)
            window = visible()
            if tauri:
                children = webkit_processes(process.pid)
                assert sorted(role for _, role in children) == ['network', 'renderer'], children
            else:
                owner = subprocess.check_output(['xprop', '-id', str(window), '_NET_WM_PID'], text=True)
                children = [(int(owner.split()[-1]), 'renderer'), (peer['pid'], 'service')]

            def scroll_to_next_page():
                first = observe(lambda: row_at(lambda index: index == row_count), 'first history row')
                bounds = Atspi.Component.get_extents(first, Atspi.CoordType.SCREEN)
                x, y = bounds.x + bounds.width//2, bounds.y + bounds.height//2
                assert bounds.width > 0 and bounds.height > 0, 'The starting history row is not visible'
                assert not row_at(lambda index: index <= row_count - page_size), 'Next page appeared before scroll'
                page_start = time.monotonic()
                for gesture in range(3 * page_size):
                    assert Atspi.generate_mouse_event(x, y, 'b5c')
                    if row_at(lambda index: index <= row_count - page_size):
                        return {'to_next_page_ms': elapsed(page_start), 'wheel_steps': gesture + 1}
                    time.sleep(POLL_SECONDS)
                raise AssertionError('Wheel input never exposed a record from the next page')

            result['pagination'].append(scroll_to_next_page())
            for target in (9, 65, 14, 98, 21, 57, 33, 75, 3, 69, 18, 82):
                # Locate the accessible editor before starting each timed observation.
                field = observe(editor, 'editable search field')
                start = time.monotonic()
                replace_search(field, f'R8Entry{target:04d}')
                def current_result():
                    items = nodes()
                    return row_at(lambda index: index == target, items) and not row_at(lambda index: index != target, items)
                observe(current_result, f'updated query {target}')
                result['search_ms'].append(elapsed(start))
            replace_search(observe(editor, 'editable search field'), '')
            observe(lambda: row_at(lambda index: index == row_count), 'full history restored')

            processes = [(process.pid, 'resident'), *children]
            time.sleep(1)
            result['visible_resources'] = resource_snapshot(processes)
            if tauri:
                toggle_hotkey()
            else:
                hide = observe(lambda: next((item for item, name, interfaces, _ in nodes()
                                             if name == 'Hide' and 'Action' in interfaces), None), 'Hide action')
                assert Atspi.Action.do_action(hide, 0)
            observe(lambda: not visible(), 'main window hidden')
            result['hidden_initial_resources'] = resource_snapshot(processes)
            time.sleep(3)
            result['hidden_resources'] = resource_snapshot(processes)
            reopen = time.monotonic()
            toggle_hotkey()
            observe(ready, 'reopened editable history')
            result['reopen_ms'] = elapsed(reopen)
            assert visible() == window, 'Reopen replaced the measured window'
            time.sleep(1)
            result['reopened_resources'] = resource_snapshot(processes)
            assert [p['start_ticks'] for p in result['visible_resources']] == [
                p['start_ticks'] for p in result['reopened_resources']
            ], 'Observed process identity changed'
        finally:
            if process.poll() is None:
                process.terminate()
                process.wait(timeout=15)
    print('history_performance ' + json.dumps(result, separators=(',', ':')), flush=True)


def measure_hover_preview(desktop, home, fixture):
    import gi
    gi.require_version('Atspi', '2.0')
    gi.require_version('Gdk', '3.0')
    from gi.repository import Atspi, Gdk, GdkX11
    from PIL import Image

    cli = desktop.with_name('dzc')
    source = home / 'hover-preview.png'
    with Image.new('RGB', (1600, 1000), (255, 0, 255)) as image:
        image.paste((0, 255, 0), (800, 0, 1600, 1000))
        image.save(source)
    subprocess.run([cli, 'add', '@' + str(source), '--type', 'image'],
                   stdout=subprocess.DEVNULL, check=True, timeout=10)
    with sqlite3.connect(home / 'data/clipboard.db') as db:
        db.executemany("INSERT OR REPLACE INTO settings(key,value) VALUES(?,?)", [
            ('app.language', 'en'), ('app.theme', 'macos'), ('app.color_mode', 'light'),
            ('app.compact_mode', 'false'), ('app.idle_destroy_enabled', 'false'),
            ('app.update_auto_check', 'false'), ('app.edge_docking', 'false'),
            ('app.hotkey', 'Ctrl+Shift+F8'), ('app.preview_opacity', '100'),
        ])
    report = {
        'schema_version': 1, 'scope': 'native-x11-hover-image-preview',
        'renderer': binary_identity(desktop, ['--build-info']),
        'cli': binary_identity(cli, ['build-info', '--json']),
        'service': binary_identity(desktop.with_name('dzc-service'), ['--build-info']),
        'fixture_sha256': binary_identity(source)['sha256'], 'poll_ms': POLL_SECONDS * 1000,
        'hidden_wait_ms': 120, 'samples': [],
    }
    screen = Gdk.Screen.get_default()
    display = screen.get_display()
    pointer = display.get_default_seat().get_pointer()

    def move(x, y):
        pointer.warp(screen, x, y)
        display.sync()

    def card_bounds():
        for node, label, interfaces, _ in fixture['mygo_nodes'](Atspi, desktop):
            if label == 'Clipboard image thumbnail' and node.get_role() == Atspi.Role.IMAGE:
                bounds = Atspi.Component.get_extents(node, Atspi.CoordType.SCREEN)
                if bounds.width > 0 and bounds.height > 0:
                    return bounds

    def preview_window():
        windows = subprocess.check_output(['xwininfo', '-root', '-tree'], text=True)
        return next((int(line.strip().split()[0], 16) for line in windows.splitlines()
                     if '"DezirClip 悬浮预览"' in line), None)

    def mapped(xid):
        return xid and 'Map State: IsViewable' in subprocess.run(
            ['xwininfo', '-id', str(xid)], text=True, capture_output=True).stdout

    def frame_contains_image(xid):
        if not mapped(xid):
            return False
        frame = GdkX11.X11Window.foreign_new_for_display(display, xid)
        if not frame:
            return False
        pixels = Gdk.pixbuf_get_from_window(frame, 0, 0, frame.get_width(), frame.get_height())
        if not pixels:
            return False
        data, stride, channels = pixels.get_pixels(), pixels.get_rowstride(), pixels.get_n_channels()
        colors = [0, 0]
        for y in range(8, pixels.get_height() - 8, 12):
            for x in range(8, pixels.get_width() - 8, 12):
                offset = y * stride + x * channels
                red, green, blue = data[offset:offset + 3]
                if red >= 230 and green <= 24 and blue >= 230:
                    colors[0] += 1
                if red <= 24 and green >= 230 and blue <= 24:
                    colors[1] += 1
        return min(colors) >= 12

    move(2, 2)
    subprocess.run([cli, 'service', 'start', '--no-capture', '--json'],
                   stdout=subprocess.DEVNULL, check=True, timeout=10)
    with fixture['observed_service_cleanup'](cli):
        peer = json.loads(subprocess.check_output([cli, 'service', 'desktop-endpoint'], timeout=5))
        process = subprocess.Popen([desktop, '--show'], stdout=subprocess.DEVNULL)
        try:
            def main_window():
                return fixture['visible_main_window'](process.pid, desktop)

            main = observe(main_window, 'visible native main', timeout=15)
            owner = subprocess.check_output(['xprop', '-id', str(main), '_NET_WM_PID'], text=True)
            processes = [(process.pid, 'resident'), (int(owner.split()[-1]), 'renderer'), (peer['pid'], 'service')]
            report['original'] = resource_snapshot(processes)
            report['window'] = main
            for cycle in range(6):
                try:
                    rect = observe(card_bounds, 'accessible history thumbnail')
                except AssertionError:
                    print([(label, node.get_role().value_nick) for node, label, _, _ in
                           fixture['mygo_nodes'](Atspi, desktop) if label], flush=True)
                    raise
                assert not mapped(preview_window()), 'A preview was visible before the hover'
                start = time.monotonic()
                move(rect.x + rect.width // 2, rect.y + rect.height // 2)
                xid = observe(lambda: (window := preview_window()) and mapped(window) and window, 'mapped hover preview')
                mapped_ms = (time.monotonic() - start) * 1000
                observe(lambda: frame_contains_image(xid), 'rendered hover preview image')
                report['samples'].append({'cycle': cycle, 'mapped_ms': mapped_ms,
                                          'image_ms': (time.monotonic() - start) * 1000})
                if cycle == 5:
                    break
                move(2, 2)
                for visible in (False, True):
                    fixture['send_x11_shortcut'](Atspi, Gdk, (Gdk.KEY_Control_L, Gdk.KEY_Shift_L, Gdk.KEY_F8))
                    observe(lambda: bool(main_window()) is visible, 'native main visibility')
                    if not visible:
                        observe(lambda: not mapped(xid), 'closed hover preview')
                        time.sleep(.12)
                assert main_window() == main, 'Reopen replaced the measured main window'
            report['after'] = resource_snapshot(processes)
            assert [p['start_ticks'] for p in report['original']] == [p['start_ticks'] for p in report['after']]
        finally:
            if process.poll() is None:
                process.terminate()
                process.wait(timeout=15)
    print('hover_preview_performance ' + json.dumps(report, separators=(',', ':')), flush=True)


def measure_actions(desktop, home, fixture, *, tauri=False, activate_window=False):
    import gi
    gi.require_version('Atspi', '2.0')
    gi.require_version('Gdk', '3.0')
    gi.require_version('Gtk', '3.0')
    gi.require_version('GdkX11', '3.0')
    from gi.repository import Atspi, Gdk, Gtk, GdkX11

    cli = desktop.with_name('dzc')
    corpus = [f'R8Action{index:03d} synthetic clipboard payload' for index in range(9)]
    subprocess.run([cli, 'add', corpus[0]], check=True, stdout=subprocess.DEVNULL, timeout=8)
    with sqlite3.connect(home / 'data/clipboard.db') as db:
        db.executemany('INSERT OR REPLACE INTO settings(key,value) VALUES(?,?)', [
            ('app.language', 'en'),
            ('app.compact_mode', 'true'),
            ('app.silent_start', 'false'),
            ('app.hotkey', 'Ctrl+Shift+F8'),
            ('app.idle_destroy_enabled', 'false'),
            ('app.delete_after_paste', 'false'),
            ('app.disable_webview_gpu', 'true'),
        ])

    result = {
        'schema_version': 2,
        'clipboard_source': 'xclip',
        'input_driver': 'xtest-main-window-hit',
        'scope': 'tauri-x11-history-actions' if tauri else 'native-x11-history-actions',
        'activation': 'focused-history-row-primary-click' if activate_window else 'history-row-primary-click',
        'renderer': binary_identity(desktop, None if tauri else ['--build-info']),
        'cli': binary_identity(cli, ['build-info', '--json']),
        'corpus_sha256': hashlib.sha256('\n'.join(corpus).encode()).hexdigest(),
        'poll_ms': POLL_SECONDS * 1000,
        'warmup_count': 2,
        'samples': [],
    }
    if not tauri:
        result['service'] = binary_identity(desktop.with_name('dzc-service'), ['--build-info'])
        subprocess.run([cli, 'service', 'start', '--json'], check=True, stdout=subprocess.DEVNULL, timeout=10)

    clipboard = Gtk.Clipboard.get(Gdk.SELECTION_CLIPBOARD)
    target = Gtk.Window(title='Independent history paste target')
    entry = Gtk.Entry()
    target.add(entry)
    target.set_default_size(300, 110)
    target.move(16, 32)
    target.show_all()
    target.present()
    entry.grab_focus()

    def wait(probe, description):
        def pump():
            while Gtk.events_pending():
                Gtk.main_iteration_do(False)
            return probe()
        return observe(pump, description)

    def nodes():
        return list(fixture['mygo_nodes'](Atspi, desktop))

    def row(marker):
        return next((item for item, label, interfaces, content in nodes()
                     if 'Component' in interfaces and marker in (label, content.strip())), None)

    def pointer_at(item, window):
        bounds = Atspi.Component.get_extents(item, Atspi.CoordType.SCREEN)
        assert bounds.width > 0 and bounds.height > 0
        pointer.move(bounds.x + bounds.width//2, bounds.y + bounds.height//2)
        actual = pointer.pointer_windows()
        assert window in actual, f'Click would miss main window {window:#x}; pointer chain {list(map(hex, actual))}'

    last_toggle = 0
    def toggle():
        nonlocal last_toggle
        # The application's hotkey debounce belongs to setup, outside the timed action.
        time.sleep(max(0, last_toggle + .55 - time.monotonic()))
        fixture['send_x11_shortcut'](Atspi, Gdk, (Gdk.KEY_Control_L, Gdk.KEY_Shift_L, Gdk.KEY_F8))
        last_toggle = time.monotonic()

    def elapsed(started):
        return round((time.monotonic() - started) * 1000, 2)

    with closing(X11Input()) as pointer, (nullcontext() if tauri else fixture['observed_service_cleanup'](cli)):
        wait(target.is_active, 'independent X11 editor before launch')
        process = subprocess.Popen([desktop] if tauri else [desktop, '--show'], stdout=subprocess.DEVNULL)
        try:
            def visible():
                if tauri:
                    window = visible_tauri_window(process.pid)
                    return int(window, 16) if window else None
                return fixture['visible_main_window'](process.pid, desktop)

            wait(lambda: visible() and row(corpus[0]), 'main window with seeded history')
            result['resident'] = resource_snapshot([(process.pid, 'resident')])[0]
            toggle()
            wait(lambda: not visible() and target.is_active(), 'returned to independent edit target')
            toggle()
            wait(lambda: visible() and row(corpus[0]), 'opened main history from the independent edit target')

            for index, (previous, captured) in enumerate(zip(corpus, corpus[1:])):
                assert not row(captured), 'New clipboard content already exists in the visible history'
                start = time.monotonic()
                # A separate owner must be able to answer X11 selection requests
                # while this process is blocked in an AT-SPI tree scan.
                subprocess.run(['xclip', '-selection', 'clipboard', '-i'], input=captured.encode(),
                               stdout=subprocess.DEVNULL, check=True, timeout=2)
                try:
                    wait(lambda: row(captured), 'new clipboard event refreshed visible main history')
                except AssertionError:
                    print(f'Capture state: row={index}, editor={target.get_window().get_xid():#x}, '
                          f'focus={pointer.focus():#x}, main_visible={bool(visible())}', flush=True)
                    raise
                refresh_ms = elapsed(start)

                paste_row = wait(lambda: row(previous), 'previous history row to paste')
                assert clipboard.wait_for_text() == captured, 'Copy receipt needs distinct previous clipboard contents'
                assert not entry.get_text(), 'Paste receipt needs an empty independent input'
                copy_ms = paste_ms = None

                def delivered():
                    nonlocal copy_ms, paste_ms
                    if copy_ms is None and clipboard.wait_for_text() == previous:
                        copy_ms = elapsed(start)
                    if paste_ms is None and target.is_active() and entry.get_text() == previous:
                        paste_ms = elapsed(start)
                    return copy_ms is not None and paste_ms is not None

                window = visible()
                assert window, 'The history window closed before the action'
                if activate_window:
                    surface = GdkX11.X11Window.foreign_new_for_display(Gdk.Display.get_default(), window)
                    assert surface is not None, 'Expected a mapped main window'
                    surface.focus(Gdk.CURRENT_TIME)
                    wait(lambda: subprocess.check_output(['xprop', '-root', '_NET_ACTIVE_WINDOW'],
                                                         text=True, timeout=2).strip().endswith(hex(window)),
                         'focused main window before timed row activation')
                pointer_at(paste_row, window)
                focus_before = pointer.focus()
                start = time.monotonic()
                pointer.click_at_pointer()
                try:
                    wait(delivered, 'clipboard publication and exact paste in independent input')
                except AssertionError:
                    print(f'Paste state: copied={copy_ms is not None}, target_active={target.is_active()}, '
                          f'target_length={len(entry.get_text())}, main_visible={bool(visible())}, '
                          f'row={index}, editor={target.get_window().get_xid():#x}, before={focus_before:#x}, '
                          f'after={pointer.focus():#x}, main={window:#x}', flush=True)
                    raise
                if index >= result['warmup_count']:
                    result['samples'].append({'event_refresh_ms': refresh_ms, 'copy_ms': copy_ms, 'paste_ms': paste_ms})

                wait(lambda: not visible() and target.is_active(), 'restored target after paste')
                entry.set_text('')
                toggle()
                wait(lambda: visible() and row(captured), 'reopen main history after paste')
        finally:
            target.destroy()
            if process.poll() is None:
                process.terminate()
                process.wait(timeout=15)
    print('history_actions_performance ' + json.dumps(result, separators=(',', ':')), flush=True)
