"""Summarize and verify the exact Windows Tauri main-history ABBA receipts."""
import argparse
from hashlib import sha256
import json
from pathlib import Path, PurePosixPath, PureWindowsPath
from statistics import median

from compare_mygo_history_x11 import timings


BASELINE = '02d378d1e397ce996bf544791ff2a05d9b1da912'
CANDIDATE = '216a827117a41f1baa9a02e9e1a019b42696bf59'
ORDER = (BASELINE, CANDIDATE, CANDIDATE, BASELINE)
PHASES = ('visible_resources', 'hidden_initial_resources', 'hidden_resources', 'reopened_resources')
ROWS, PAGE = 160, 120
CORPUS = [f'R8Entry{i:04d} synthetic desktop performance record' for i in range(1, ROWS + 1)]
QUERIES = (9, 65, 14, 98, 21, 57, 33, 75, 3, 69, 18, 82)


def require(condition, message):
    if not condition:
        raise ValueError(message)


def load(path):
    return json.loads(path.read_text(encoding='utf-8-sig'))


def presentation(view):
    require(view['document_visible'] and view['value'] == '' and CORPUS[-1] in view['records'],
            'The original main history was not editable with the expected first row')
    return (view['viewport']['width'], view['viewport']['height'], view['device_pixel_ratio'])


def resources(arm):
    samples = {}
    expected = (arm['native_ownership']['pid'], arm['native_ownership']['creation_time_100ns'])
    for phase in PHASES:
        observation = arm[phase]
        require(observation['ownership_scope']['complete'], 'The process scope could not be verified')
        processes = {(p['pid'], p['creation_time_100ns']): p for p in observation['processes'] if p['running']}
        require(expected in processes, 'Missing original Desktop')
        webview = [p for p in processes.values() if PureWindowsPath(p['image']).name.lower() == 'msedgewebview2.exe']
        require(webview, 'Missing the WebView2 processes')
        require(all(p['memory_query']['succeeded'] for p in processes.values()), 'Missing process memory observation')
        samples[phase] = {
            'working_set_mib': sum(p['working_set_bytes'] for p in processes.values()) / 1024**2,
            'private_commit_mib': sum(p['private_commit_bytes'] for p in processes.values()) / 1024**2,
            'time_ns': int(observation['observed_monotonic_ns']),
            'processes': processes,
            'webview_versions': {PureWindowsPath(p['image']).parent.name for p in webview},
        }
    return samples


def summarize(directory):
    comparison = load(directory / 'comparison.json')
    require(comparison['status'] == 'passed' and comparison['kind'] == 'windows_tauri_main_history_abba',
            'The original Tauri history run did not pass')
    arms = comparison['arms']
    wave = tuple(arm['revision'] for arm in arms)
    require(wave and len(wave) % len(ORDER) == 0 and wave == ORDER * (len(wave) // len(ORDER)),
            'The history reports do not make up complete ABBA waves')
    require(comparison.get('planned_waves', 1) * len(ORDER) == len(wave), 'An announced wave is missing')
    require((comparison['rows'], comparison['firstPage']) == (ROWS, PAGE)
            and comparison['corpus_sha256'] == sha256('\n'.join(CORPUS).encode()).hexdigest(),
            'The corpus or page size differs from the planned comparison')
    groups = {revision: [] for revision in set(ORDER)}
    viewport, webviews, process_instances = set(), set(), set()
    for index, record in enumerate(arms):
        revision = record['revision']
        build = comparison['builds'][revision]
        receipt = PurePosixPath(record['report'])
        require(len(receipt.parts) == 2 and receipt.parts[0].startswith('dezirclip-surface-')
                and receipt.parts[1] == 'report.json', 'Invalid relative arm report path')
        arm = load(directory.joinpath(*receipt.parts))
        require((arm['status'], arm['index'], record['index'], arm['revision'], arm['identity']['source_revision'])
                == ('passed', index, index, revision, revision)
                and arm['desktop_copy']['sha256'] == build['desktop_hash']
                and arm['db_copy']['sha256'] == comparison['seed_sha256']
                and arm['desktop_exit_verdict']['allowed'], 'Mismatched arm, binary, input database or exit receipt')
        instance = (arm['native_ownership']['pid'], arm['native_ownership']['creation_time_100ns'])
        require(instance not in process_instances, 'An original Desktop process was reused across arms')
        process_instances.add(instance)
        require([x['query'] for x in arm['searches']] == [f'R8Entry{i:04d}' for i in QUERIES]
                and all(x['visible_records'] == [CORPUS[i - 1]] for x, i in zip(arm['searches'], QUERIES)),
                'A real search did not show its exact result')
        require(len(arm['page_loads']) == 1 and 1 <= arm['page_loads'][0]['wheel_events'] <= 8
                and any(text in CORPUS[:ROWS - PAGE] for text in arm['page_loads'][0]['presentation']['records']),
                'No qualifying first record beyond the initial page')
        require(len(arm['warm_reopens']) == 3, 'Incorrect warm reopen sample count')
        viewport.add(presentation(arm['initial']['presentation']))
        viewport.update(presentation(x['presentation']) for x in arm['warm_reopens'])
        memory = resources(arm)
        for phase in memory.values():
            webviews.update(phase['webview_versions'])
        groups[revision].append((arm, memory))
    require(len(viewport) == 1 and len(webviews) == 1, 'Viewport or WebView2 runtime varied between observations')

    report = {'workflow_source_revision': comparison['source_revision'], 'run_id': comparison['run_id'],
              'attempt': comparison['run_attempt'], 'viewport': list(viewport)[0], 'webview2': list(webviews)[0],
              'waves': len(arms) // 4, 'sample_counts_are_per_variant': True, 'variants': {}}
    for revision, data in groups.items():
        reports = [arm for arm, _ in data]
        phase_memory = {
            phase: {name: round(median(memory[phase][name] for _, memory in data), 2)
                    for name in ('working_set_mib', 'private_commit_mib')}
            for phase in PHASES
        }
        hidden_cpu = []
        for _, memory in data:
            initial, hidden = memory['hidden_initial_resources'], memory['hidden_resources']
            if initial['processes'].keys() != hidden['processes'].keys():
                continue
            cpu = sum(end[f'cpu_{kind}_100ns'] - initial['processes'][identity][f'cpu_{kind}_100ns']
                      for identity, end in hidden['processes'].items() for kind in ('user', 'kernel'))
            seconds = (hidden['time_ns'] - initial['time_ns']) / 1e9
            require(cpu >= 0 and seconds >= 2.9, 'Invalid hidden resource interval')
            hidden_cpu.append(100 * cpu / 1e7 / seconds)
        report['variants'][revision] = {
            'first_observed_editable_history': timings([x['initial']['spawn_to_observed_ready_ms'] for x in reports]),
            'startup_explicit_show': timings([x['initial']['show_to_observed_ready_ms'] for x in reports]),
            'search': timings([trial['ms'] for x in reports for trial in x['searches']]),
            'pagination': timings([x['page_loads'][0]['ms'] for x in reports]),
            'pagination_wheel_events': [x['page_loads'][0]['wheel_events'] for x in reports],
            'warm_reopen': timings([trial['ms'] for x in reports for trial in x['warm_reopens']]),
            'memory_medians_by_phase': phase_memory,
            'hidden_cpu_across_stable_tree_percent_of_one_logical_cpu': {
                'n': len(hidden_cpu), 'median': round(median(hidden_cpu), 4) if hidden_cpu else None,
            },
        }
    return report


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('directory', type=Path, help='Directory containing the original comparison.json')
    args = parser.parse_args()
    print(json.dumps(summarize(args.directory), indent=2))
