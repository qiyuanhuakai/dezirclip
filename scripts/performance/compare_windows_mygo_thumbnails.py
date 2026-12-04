"""Verify and compare Windows native history thumbnail measurements."""

import argparse
import json
import re
import struct
from pathlib import Path

from compare_mygo_history_x11 import timings
from compare_windows_mygo_main_history import BASELINE, SIDECARS, load, require


CANDIDATE = 'a6afac366a8e6bede43e15d8752000c989759517'
ORDER = (BASELINE, CANDIDATE, CANDIDATE, BASELINE) * 5


def verify_frame(path):
    with path.open('rb') as stream:
        header = stream.read(24)
    require(len(header) == 24 and header[:16] == b'\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR',
            f'Missing or invalid desktop frame: {path.name}')
    width, height = struct.unpack('>II', header[16:])
    require(0 < width <= 1920 and 0 < height <= 1200, f'Invalid frame bounds: {path.name}')


def summarize(build_dir, report_dir):
    builds = {revision: load(build_dir / revision / 'build.json') for revision in (BASELINE, CANDIDATE, SIDECARS)}
    workflow = builds[BASELINE]['workflow_sha']
    sidecar_hashes = builds[SIDECARS]['executable_sha256']
    require(set(sidecar_hashes) == {'dzc.exe', 'dzc-service.exe'}, 'Incorrect sidecar inventory')
    for revision, build in builds.items():
        require(build['workflow_sha'] == workflow and build['source_revision'] == revision
                and build['fixed_sidecar_revision'] == SIDECARS
                and all(build['executable_sha256'].get(name) == sha for name, sha in sidecar_hashes.items()),
                'Build receipts do not identify the same original sidecars')
        if revision != SIDECARS:
            proof = load(build_dir / revision / 'dzc-desktop.exe.proof.json')
            require(proof['build_info']['source_revision'] == revision
                    and proof['build_info']['source_state'] == 'verified_checkout'
                    and proof['sha256'] == build['executable_sha256']['dzc-desktop.exe'],
                    'A desktop build proof does not match its build receipt')

    samples = sorted(report_dir.glob('*.json'))
    require(len(samples) == len(ORDER), 'Expected five complete ABBA waves')
    arms = {BASELINE: [], CANDIDATE: []}
    sessions = set()
    fixture_hashes = set()
    for index, (path, source) in enumerate(zip(samples, ORDER), 1):
        require(path.name == f'{index:02d}-{source}.json', 'ABBA positions changed')
        arm = load(path)
        require(arm['kind'] == 'windows_mygo_main_thumbnail_arm' and arm['status'] == 'passed'
                and arm['workflow_revision'] == workflow and arm['window_handle'] > 0
                and arm['component_sha256'] == builds[source]['executable_sha256']['dzc-desktop.exe']
                and arm['image_size'] == [1600, 1000] and arm['observation_delay_ms'] == 20
                and arm['hidden_interval_ms'] == 120 and len(arm['reopens_ms']) == 5
                and len(set(arm['process_ids'])) == 3 and re.fullmatch('[a-f0-9]{64}', arm['image_sha256']),
                f'Incomplete thumbnail arm: {path.name}')
        sessions.add((arm['run_id'], arm['run_attempt']))
        fixture_hashes.add(arm['image_sha256'])
        for frame in ('initial', 'reopened'):
            verify_frame(path.with_suffix(f'.{frame}.png'))
        arms[source].append(arm)
    require(len(sessions) == 1 and len(fixture_hashes) == 1, 'Mixed run attempts or fixture images')

    by_revision = {
        revision: {
            'initial_thumbnail': timings([arm['first_thumbnail_ms'] for arm in group]),
            'thumbnail_after_reopen': timings([ms for arm in group for ms in arm['reopens_ms']]),
        } for revision, group in arms.items()
    }
    run, attempt = sessions.pop()
    return {'run_id': run, 'attempt': attempt, 'fixture_sha256': fixture_hashes.pop(),
            'fixed_sidecars': SIDECARS, 'by_revision': by_revision}


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('build_dir', type=Path)
    parser.add_argument('report_dir', type=Path)
    args = parser.parse_args()
    print(json.dumps(summarize(args.build_dir, args.report_dir), indent=2))
