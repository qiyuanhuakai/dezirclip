"""Verify comparable X11 MyGo hover-preview arms and report latency."""

import argparse
import json
from pathlib import Path

from compare_mygo_history_x11 import same, timings


ORDER = ('baseline', 'candidate', 'candidate', 'baseline') * 5


def identities(snapshot):
    return {(p['role'], p['pid'], p['start_ticks']) for p in snapshot}


def summarize(directory):
    files = sorted(directory.glob('[0-9][0-9]-*.json'))
    if len(files) != len(ORDER):
        raise ValueError('Expected five complete hover-preview comparison waves')
    groups = {'baseline': [], 'candidate': []}
    processes = set()
    for index, (path, variant) in enumerate(zip(files, ORDER), 1):
        if path.name != f'{index:02d}-{variant}.json':
            raise ValueError(f'Invalid comparison position: {path.name}')
        report = json.loads(path.read_text(encoding='utf-8'))
        if (report['scope'] != 'native-x11-hover-image-preview' or report['schema_version'] != 1
                or report['renderer']['build_info']['source_state'] != 'verified_checkout'
                or [sample['cycle'] for sample in report['samples']] != list(range(6))
                or any(sample['mapped_ms'] > sample['image_ms'] for sample in report['samples'])):
            raise ValueError(f'Incomplete or invalid hover preview report: {path.name}')
        original = identities(report['original'])
        if (original & processes or original != identities(report['after'])
                or {item[0] for item in original} != {'resident', 'renderer', 'service'}):
            raise ValueError(f'Unexpected process identities: {path.name}')
        processes.update(original)
        groups[variant].append(report)

    reports = groups['baseline'] + groups['candidate']
    shared = {key: same([report[key] for report in reports], key)
              for key in ('fixture_sha256', 'poll_ms', 'hidden_wait_ms', 'cli', 'service')}
    measurements = {}
    for variant, cases in groups.items():
        renderer = same([case['renderer'] for case in cases], variant)
        cold = [case['samples'][0] for case in cases]
        reopened = [sample for case in cases for sample in case['samples'][1:]]
        measurements[variant] = {
            'revision': renderer['build_info']['source_revision'],
            'desktop_sha256': renderer['sha256'],
            'initial_map': timings([sample['mapped_ms'] for sample in cold]),
            'initial_image': timings([sample['image_ms'] for sample in cold]),
            'reopen_map': timings([sample['mapped_ms'] for sample in reopened]),
            'reopen_image': timings([sample['image_ms'] for sample in reopened]),
        }
    if measurements['baseline']['revision'] == measurements['candidate']['revision']:
        raise ValueError('Both groups use the same source revision')
    return {'shared': shared, 'measurements': measurements}


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('directory', type=Path)
    args = parser.parse_args()
    print(json.dumps(summarize(args.directory), indent=2))
