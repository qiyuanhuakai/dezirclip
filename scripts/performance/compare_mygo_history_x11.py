"""Summarize complete ABBA waves of private X11 history measurements."""

import argparse
import json
import math
from pathlib import Path
from statistics import median

from native_capture import percentile


ORDER = ('baseline', 'candidate', 'candidate', 'baseline')
ROLES = ('resident', 'renderer', 'service')
PHASES = ('visible_resources', 'hidden_initial_resources', 'hidden_resources', 'reopened_resources')
SHARED = ('scope', 'schema_version', 'service', 'cli', 'rows', 'initial_page_size', 'corpus_sha256', 'poll_ms')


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


def read_wave_directory(directory, waves):
    groups = {'baseline': [], 'candidate': []}
    for position, name in enumerate(ORDER * waves, 1):
        path = directory / f'{position:02d}-{name}.json'
        with path.open(encoding='utf-8') as file:
            case = json.load(file)
        if case['scope'] != 'native-x11-with-running-service' or case['schema_version'] != 1:
            raise ValueError(f'Unexpected scope or schema in {path.name}')
        if len(case['pagination']) != 1 or len(case['search_ms']) != 12:
            raise ValueError(f'Incomplete history actions in {path.name}')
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


def resource_metrics(cases):
    samples = []
    for case in cases:
        phases = {phase: {entry['role']: entry for entry in case[phase]} for phase in PHASES}
        for phase in PHASES:
            if len(case[phase]) != len(ROLES) or set(phases[phase]) != set(ROLES):
                raise ValueError(f'Unexpected process membership in {phase}')
        for role in ROLES:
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
        for role in ROLES
    }


def compare(directory, waves):
    groups = read_wave_directory(directory, waves)
    all_cases = [case for cases in groups.values() for case in cases]
    resident_runs = {
        (entry['pid'], entry['start_ticks'])
        for case in all_cases
        for entry in case['visible_resources']
        if entry['role'] == 'resident'
    }
    if len(resident_runs) != len(all_cases):
        raise ValueError('Each timed case must come from its own resident process')
    matching = {key: same([case[key] for case in all_cases], key) for key in SHARED}
    for key in ('toolkit_patch_id', 'target', 'protocol_version'):
        same([case['renderer']['build_info'][key] for case in all_cases], key)
    identities = {name: same([case['renderer'] for case in cases], name) for name, cases in groups.items()}
    if identities['baseline']['sha256'] == identities['candidate']['sha256']:
        raise ValueError('The same renderer was used for both versions')

    latency = {name: timed_metrics(cases) for name, cases in groups.items()}
    checks = {}
    for key in ('search', 'scroll_to_next_page'):
        base = latency['baseline'][key]['p95_ms']
        value = latency['candidate'][key]['p95_ms']
        threshold = base + max(base * .1, 20)
        checks[key] = {'allowed_p95_ms': round(threshold, 2), 'within_bound': value <= threshold}
    return {
        'waves': waves,
        'fixture': matching,
        'renderers': identities,
        'latency': latency,
        'p95_checks': checks,
        'resources': {name: resource_metrics(cases) for name, cases in groups.items()},
    }


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('receipts', type=Path)
    parser.add_argument('--waves', type=int, default=10)
    arguments = parser.parse_args()
    if not 1 <= arguments.waves <= 25:
        parser.error('expected 1 to 25 complete waves')
    print(json.dumps(compare(arguments.receipts, arguments.waves), indent=2))
