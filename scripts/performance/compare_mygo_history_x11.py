"""Summarize complete ABBA waves of private X11 history measurements."""

import argparse
import json
import math
from pathlib import Path
import re
from statistics import median

from native_capture import percentile


ORDER = ('baseline', 'candidate', 'candidate', 'baseline')
PHASES = ('visible_resources', 'hidden_initial_resources', 'hidden_resources', 'reopened_resources')
SHARED = ('scope', 'schema_version', 'cli', 'rows', 'initial_page_size', 'corpus_sha256', 'poll_ms')
ACTION_METRICS = ('event_refresh_ms', 'copy_ms', 'paste_ms')
ACTION_SHARED = ('scope', 'schema_version', 'activation', 'cli', 'corpus_sha256', 'poll_ms', 'warmup_count')
ACTION_ACTIVATIONS = ('history-row-primary-click', 'focused-history-row-primary-click')


def same(values, label):
    first, *remaining = values
    if any(value != first for value in remaining):
        raise ValueError(f'Incomparable {label}')
    return first


def timings(samples):
    if not samples or not all(math.isfinite(value) and value >= 0 for value in samples):
        raise ValueError('Invalid or missing timing samples')
    return {
        'n': len(samples),
        'p50_ms': round(median(samples), 2),
        'p95_ms': round(percentile(samples, .95), 2),
        'min_ms': min(samples),
        'max_ms': max(samples),
    }


def read_wave_directory(directory, waves, tauri_builds=None, *, actions=False):
    groups = {'baseline': [], 'candidate': []}
    if actions:
        scope = 'tauri-x11-history-actions' if tauri_builds else 'native-x11-history-actions'
    else:
        scope = 'tauri-x11-with-embedded-host' if tauri_builds else 'native-x11-with-running-service'
    for position, name in enumerate(ORDER * waves, 1):
        path = directory / f'{position:02d}-{name}.json'
        with path.open(encoding='utf-8') as file:
            case = json.load(file)
        schema = case['schema_version']
        if case['scope'] != scope or schema not in ((1, 2) if actions else (1,)):
            raise ValueError(f'Unexpected scope or schema in {path.name}')
        if actions:
            if schema == 2 and (case.get('clipboard_source'), case.get('input_driver')) != ('xclip', 'xtest-main-window-hit'):
                raise ValueError(f'Unexpected clipboard source or input driver in {path.name}')
            if case['activation'] not in ACTION_ACTIVATIONS or case['warmup_count'] != 2 or len(case['samples']) != 6 or any(
                set(sample) != set(ACTION_METRICS) for sample in case['samples']
            ):
                raise ValueError(f'Incomplete action receipts in {path.name}')
        elif len(case['pagination']) != 1 or len(case['search_ms']) != 12:
            raise ValueError(f'Incomplete history actions in {path.name}')
        if tauri_builds:
            if case['renderer']['sha256'] != tauri_builds[name]['sha256']:
                raise ValueError(f'Unexpected Tauri binary in {path.name}')
        else:
            renderer = case['renderer']['build_info']
            if renderer['component'] != 'mygo-desktop' or renderer['source_state'] != 'verified_checkout':
                raise ValueError(f'Unexpected renderer in {path.name}')
        groups[name].append(case)
    return groups


def timed_metrics(cases):
    return {
        'first_interactive': timings([case['first_interactive_ms'] for case in cases]),
        'search': timings([sample for case in cases for sample in case['search_ms']]),
        'scroll_to_next_page': timings([case['pagination'][0]['to_next_page_ms'] for case in cases]),
        'reopen': timings([case['reopen_ms'] for case in cases]),
        'scroll_wheel_steps': [case['pagination'][0]['wheel_steps'] for case in cases],
    }


def resource_metrics(cases, roles):
    samples = []
    for case in cases:
        phases = {phase: {entry['role']: entry for entry in case[phase]} for phase in PHASES}
        for phase in PHASES:
            if len(case[phase]) != len(roles) or set(phases[phase]) != set(roles):
                raise ValueError(f'Unexpected process membership in {phase}')
        for role in roles:
            same([(phases[p][role]['pid'], phases[p][role]['start_ticks']) for p in PHASES], f'{role} process identity')
        samples.append(phases)

    return {
        role: {
            'pss_median_mib': {
                phase: round(median(s[phase][role]['pss_kib'] for s in samples) / 1024, 2)
                for phase in PHASES
            },
            'hidden_interval_deltas': {
                key: [
                    s['hidden_resources'][role][key] - s['hidden_initial_resources'][role][key]
                    for s in samples
                ]
                for key in ('cpu_ticks', 'minor_faults', 'major_faults')
            },
        }
        for role in roles
    }


def compare(directory, waves, tauri_builds=None, *, actions=False):
    if tauri_builds is not None:
        if set(tauri_builds) != set(ORDER) or any(
            not re.fullmatch(r'[0-9a-f]{40}', build['source_revision'])
            or not re.fullmatch(r'[0-9a-f]{64}', build['sha256'])
            for build in tauri_builds.values()
        ):
            raise ValueError('Expected verified source revisions and SHA-256 of both release builds')
        if tauri_builds['baseline']['source_revision'] == tauri_builds['candidate']['source_revision']:
            raise ValueError('Expected distinct Tauri source revisions')
    groups = read_wave_directory(directory, waves, tauri_builds, actions=actions)
    all_cases = [case for cases in groups.values() for case in cases]
    resident_runs = {
        (entry['pid'], entry['start_ticks'])
        for case in all_cases
        for entry in ([case['resident']] if actions else case['visible_resources'])
        if entry['role'] == 'resident'
    }
    if len(resident_runs) != len(all_cases):
        raise ValueError('Each timed case must come from its own resident process')
    shared = ACTION_SHARED if actions else SHARED
    matching = {key: same([case[key] for case in all_cases], key) for key in shared}
    if actions and matching['schema_version'] == 2:
        matching.update({key: same([case[key] for case in all_cases], key)
                         for key in ('clipboard_source', 'input_driver')})
    if tauri_builds:
        roles = ('resident', 'renderer', 'network')
    else:
        roles = ('resident', 'renderer', 'service')
        matching['service'] = same([case['service'] for case in all_cases], 'service')
        for key in ('toolkit_patch_id', 'target', 'protocol_version'):
            same([case['renderer']['build_info'][key] for case in all_cases], key)
    identities = {name: same([case['renderer'] for case in cases], name) for name, cases in groups.items()}
    if identities['baseline']['sha256'] == identities['candidate']['sha256']:
        raise ValueError('The same renderer was used for both versions')

    if actions:
        latency = {
            name: {key: timings([sample[key] for case in cases for sample in case['samples']])
                   for key in ACTION_METRICS}
            for name, cases in groups.items()
        }
    else:
        latency = {name: timed_metrics(cases) for name, cases in groups.items()}
    checks = {}
    for key in ACTION_METRICS if actions else ('search', 'scroll_to_next_page'):
        base = latency['baseline'][key]['p95_ms']
        value = latency['candidate'][key]['p95_ms']
        threshold = base + max(base * .1, 20)
        checks[key] = {'allowed_p95_ms': round(threshold, 2), 'within_bound': value <= threshold}
    result = {
        'waves': waves,
        'fixture': matching,
        'renderers': tauri_builds if tauri_builds else identities,
        'latency': latency,
        'p95_checks': checks,
    }
    if not actions:
        result['resources'] = {name: resource_metrics(cases, roles) for name, cases in groups.items()}
    return result


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('receipts', type=Path)
    parser.add_argument('--waves', type=int, default=10)
    parser.add_argument('--actions', action='store_true', help='compare copy, paste and event refresh receipts')
    parser.add_argument('--tauri-builds', type=Path, help='JSON with both Tauri release SHA-256 and source revisions')
    arguments = parser.parse_args()
    if not 1 <= arguments.waves <= 25:
        parser.error('expected 1 to 25 complete waves')
    tauri_builds = json.loads(arguments.tauri_builds.read_text(encoding='utf-8')) if arguments.tauri_builds else None
    print(json.dumps(compare(arguments.receipts, arguments.waves, tauri_builds, actions=arguments.actions), indent=2))
