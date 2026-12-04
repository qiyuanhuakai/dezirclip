"""Opt-in history measurements inside the existing private X11 desktop fixture."""

from contextlib import nullcontext
import hashlib
import json
from pathlib import Path
import re
import sqlite3
import subprocess
import time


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


def measure(desktop, home, fixture, *, tauri=False):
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
