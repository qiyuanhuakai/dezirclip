"""Verify and summarize Windows MyGo main-history experiment receipts."""
import argparse
import json
from pathlib import Path
from statistics import median

from compare_mygo_history_x11 import timings


BASELINE = '02d378d1e397ce996bf544791ff2a05d9b1da912'
CANDIDATE = 'b1d0b1e39cf37480d8ad69e4fb9647486b574f4a'
SIDECARS = '33e57cbbe633a8c9504d50e96e5287b313e83dcf'
ORDER = (BASELINE, CANDIDATE, CANDIDATE, BASELINE)
ROLES = {'resident', 'renderer', 'service'}
PHASES = ('visible_resources', 'hidden_initial_resources', 'hidden_resources', 'reopened_resources')
TARGETS = (9, 65, 14, 98, 21, 57, 33, 75, 3, 69, 18, 82)


def load(path):
    return json.loads(path.read_text(encoding='utf-8-sig'))


def require(condition, message):
    if not condition:
        raise ValueError(message)


def summarize(builds, reports):
    builds = {revision: load(builds / revision / 'build.json') for revision in (BASELINE, CANDIDATE, SIDECARS)}
    identity = {record['workflow_sha'] for record in builds.values()}
    require(len(identity) == 1, 'Mixed workflow source revisions')
    sidecars = builds[SIDECARS]['executable_sha256']
    paths = sorted(reports.glob('*.json'))
    require(len(paths) == len(ORDER) * 5, 'Expected all five ABBA waves')
    arms = {BASELINE: [], CANDIDATE: []}
    process_keys, sessions = set(), set()
    for index, path in enumerate(paths, 1):
        source = ORDER[(index - 1) % len(ORDER)]
        require(path.name == f'{index:02d}-{source}.json', 'The recorded positions do not match the ABBA plan')
        build = builds[source]
        require(build['source_revision'] == source and build['fixed_sidecar_revision'] == SIDECARS
                and all(build['executable_sha256'].get(name) == sidecars[name] for name in sidecars),
                'The measured variants used different sidecars')
        arm = load(path)
        require(arm['status'] in ('passed', 'partial') and arm['kind'] == 'windows_mygo_main_history_arm'
                and arm['workflow_revision'] in identity and arm['rows'] == 112 and arm['initial_page'] == 40
                and arm['pagination_input'] == 'original-window-arrow-down'
                and arm['tag_suggestions_dismissed_before_pagination'] is True
                and arm['component_sha256'] == build['executable_sha256']['dzc-desktop.exe'],
                'The original Native acceptance, source identity or input scope does not qualify')
        sessions.add((arm['run_id'], arm['run_attempt']))
        require(tuple(trial['number'] for trial in arm['searches']) == TARGETS
                and all(trial['visible_ids'] == [number] for trial, number in zip(arm['searches'], TARGETS)),
                'Incomplete or incorrect native search results')
        page = arm['pagination']
        reached = any(1 <= value <= 72 for value in page['visible_ids'])
        require(1 <= page['keypresses'] <= 80 and
                (page['status'], arm['status'], reached) in (
                    ('passed', 'passed', True), ('not_observed', 'partial', False)),
                'Invalid native pagination observation')
        require(len(arm['reopens']) == 3, 'Expected three warm reopens on the original HWND')
        phase_ids = []
        for phase in PHASES:
            members = arm[phase]
            require(len(members) == 3 and {process['role'] for process in members} == ROLES, 'Incomplete resource phase')
            phase_ids.append({(p['pid'], p['created_at_utc'], p['image'], p['role']) for p in members})
        require(all(ids == phase_ids[0] for ids in phase_ids), 'Original process membership changed between resource phases')
        require(not (process_keys & phase_ids[0]), 'An original process was reused across arms')
        process_keys.update(phase_ids[0])
        arms[source].append(arm)
    require(len(sessions) == 1, 'Mixed run IDs or attempts')
    def measure(cases):
        pages = [case['pagination'] for case in cases if case['pagination']['status'] == 'passed']
        return {
            'cold_editable_history': timings([case['first_observed_editable_ms'] for case in cases]),
            'search': timings([trial['ms'] for case in cases for trial in case['searches']]),
            'pagination': timings([page['ms'] for page in pages]) if pages else None,
            'pagination_not_observed': len(cases) - len(pages),
            'pagination_keypresses': [page['keypresses'] for page in pages],
            'warm_reopen': timings([value for case in cases for value in case['reopens']]),
            'process_memory_medians_mib': {
                phase: {
                    role: {
                        counter: round(median(
                            next(p[counter] for p in case[phase] if p['role'] == role) for case in cases) / 1024**2, 2)
                        for counter in ('working_set_bytes', 'private_commit_bytes')}
                    for role in sorted(ROLES)}
                for phase in PHASES},
        }

    run, attempt = sessions.pop()
    return {'run_id': run, 'attempt': attempt, 'workflow_revision': identity.pop(), 'waves': len(paths) // len(ORDER),
            'variant': {source: measure(cases) for source, cases in arms.items()}}


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('builds', type=Path)
    parser.add_argument('reports', type=Path)
    args = parser.parse_args()
    print(json.dumps(summarize(args.builds, args.reports), indent=2))
