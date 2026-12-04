"""Opt-in history measurements inside the existing private X11 desktop fixture."""

import hashlib
import json
from pathlib import Path
import re
import sqlite3
import subprocess
import time


ENTRY = re.compile(r'R8Entry(\d{4})')
ROWS = 112
PAGE_SIZE = 40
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


def binary_identity(executable, info_args):
    with executable.open('rb') as handle:
        digest = hashlib.file_digest(handle, 'sha256').hexdigest()
    return {
        'sha256': digest,
        'build_info': json.loads(subprocess.check_output([executable, *info_args], timeout=5)),
    }


def measure(desktop, home, fixture):
    import gi
    gi.require_version('Atspi', '2.0')
    gi.require_version('Gdk', '3.0')
    from gi.repository import Atspi, Gdk

    cli = desktop.with_name('dzc')
    service = desktop.with_name('dzc-service')
    rows = [f'R8Entry{index:04d} synthetic desktop performance record' for index in range(1, ROWS+1)]
    for text in rows:
        subprocess.run([cli, 'add', text], check=True, stdout=subprocess.DEVNULL, timeout=8)
    with sqlite3.connect(home / 'data/clipboard.db') as db:
        db.executemany("INSERT OR REPLACE INTO settings(key,value) VALUES(?,?)", [
            ('app.language', 'en'),
            ('app.compact_mode', 'true'),
            ('app.silent_start', 'false'),
            ('app.idle_destroy_enabled', 'false'),
            ('app.hotkey', 'Ctrl+Shift+F8'),
        ])
    result = {
        'schema_version': 1, 'scope': 'native-x11-with-running-service',
        'renderer': binary_identity(desktop, ['--build-info']),
        'service': binary_identity(service, ['--build-info']),
        'cli': binary_identity(cli, ['build-info', '--json']),
        'rows': ROWS, 'initial_page_size': PAGE_SIZE,
        'corpus_sha256': hashlib.sha256('\n'.join(rows).encode()).hexdigest(),
        'poll_ms': POLL_SECONDS * 1000, 'search_ms': [], 'pagination': [],
    }

    def nodes():
        return list(fixture['mygo_nodes'](Atspi, desktop))

    def row_at(predicate, items=None):
        for item, name, interfaces, text in nodes() if items is None else items:
            if 'Component' not in interfaces:
                continue
            match = ENTRY.search(name) or ENTRY.search(text)
            if match and predicate(int(match[1])):
                return item
        return None

    def editor():
        return next((item for item, name, interfaces, _ in nodes()
                     if 'EditableText' in interfaces and name.rstrip('.…') == 'Search clipboard'), None)

    def edit(value):
        field = observe(editor, 'editable search field')
        assert Atspi.EditableText.set_text_contents(field, value), 'Search did not accept AT-SPI input'

    def elapsed(start):
        return round((time.monotonic() - start) * 1000, 2)

    subprocess.run([cli, 'service', 'start', '--no-capture', '--json'],
                   check=True, stdout=subprocess.DEVNULL, timeout=10)
    with fixture['observed_service_cleanup'](cli):
        peer = json.loads(subprocess.check_output([cli, 'service', 'desktop-endpoint'], timeout=5))
        start = time.monotonic()
        process = subprocess.Popen([desktop, '--show'], stdout=subprocess.DEVNULL)
        try:
            def visible():
                return fixture['visible_main_window'](process.pid, desktop)

            def ready():
                return visible() and editor() and row_at(lambda index: index == ROWS)

            try:
                observe(ready, 'first editable history with seeded row', timeout=14)
            except AssertionError:
                snapshot = [(name, list(interfaces), text) for _, name, interfaces, text in nodes()]
                print(f'X11 visible={visible()!r}, accessible entries={snapshot[:32]!r}', flush=True)
                raise
            result['first_interactive_ms'] = elapsed(start)
            window = visible()
            owner = subprocess.check_output(['xprop', '-id', str(window), '_NET_WM_PID'], text=True)
            renderer_pid = int(owner.split()[-1])

            def scroll_to_next_page():
                first = observe(lambda: row_at(lambda index: index == ROWS), 'first history row')
                bounds = Atspi.Component.get_extents(first, Atspi.CoordType.SCREEN)
                x, y = bounds.x + bounds.width//2, bounds.y + bounds.height//2
                assert bounds.width > 0 and bounds.height > 0, 'The starting history row is not visible'
                assert not row_at(lambda index: index <= ROWS - PAGE_SIZE), 'Next page appeared before scroll'
                page_start = time.monotonic()
                for gesture in range(120):
                    assert Atspi.generate_mouse_event(x, y, 'b5c')
                    if row_at(lambda index: index <= ROWS - PAGE_SIZE):
                        return {'to_next_page_ms': elapsed(page_start), 'wheel_steps': gesture + 1}
                    time.sleep(POLL_SECONDS)
                raise AssertionError('Wheel input never exposed a record from the next page')

            result['pagination'].append(scroll_to_next_page())
            for target in (9, 65, 14, 98, 21, 57, 33, 75, 3, 69, 18, 82):
                # Locate the accessible editor before starting each timed observation.
                field = observe(editor, 'editable search field')
                start = time.monotonic()
                assert Atspi.EditableText.set_text_contents(field, f'R8Entry{target:04d}')
                def current_result():
                    items = nodes()
                    return row_at(lambda index: index == target, items) and not row_at(lambda index: index != target, items)
                observe(current_result, f'updated query {target}')
                result['search_ms'].append(elapsed(start))
            edit('')
            observe(lambda: row_at(lambda index: index == ROWS), 'full history restored')

            processes = [(process.pid, 'resident'), (renderer_pid, 'renderer'), (peer['pid'], 'service')]
            time.sleep(1)
            result['visible_resources'] = resource_snapshot(processes)
            hide = observe(lambda: next((item for item, name, interfaces, _ in nodes()
                                         if name == 'Hide' and 'Action' in interfaces), None), 'Hide action')
            assert Atspi.Action.do_action(hide, 0)
            observe(lambda: not visible(), 'main window hidden')
            result['hidden_initial_resources'] = resource_snapshot(processes)
            time.sleep(3)
            result['hidden_resources'] = resource_snapshot(processes)
            reopen = time.monotonic()
            fixture['send_x11_shortcut'](Atspi, Gdk, (Gdk.KEY_Control_L, Gdk.KEY_Shift_L, Gdk.KEY_F8))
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
