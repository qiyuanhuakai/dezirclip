"""Validate identities and capture bounded diagnostics for release packages."""
import hashlib
import json
import os
from pathlib import Path
import platform
import re
import subprocess
import threading
from dzc_compat import inspect_machine

ROOT = Path(__file__).resolve().parents[1]
TARGETS = {'linux-x86_64': 'x86_64-unknown-linux-gnu', 'linux-aarch64': 'aarch64-unknown-linux-gnu',
           'windows-x86_64': 'x86_64-pc-windows-msvc', 'windows-aarch64': 'aarch64-pc-windows-msvc'}
WINDOWS_REPLAY_VERSIONS = {'windows-x86_64': ('v0.2.0-rc5', 'v0.2.0'),
                           'windows-aarch64': ('v0.2.0', 'v0.3.0-alpha.6')}
ROLES = {'desktop': 'dezirclip', 'cli': 'dzc', 'service': 'dzc-service'}
FIELDS = {'metadata_version', 'component', 'component_version', 'build_id', 'source_revision', 'source_state',
          'revision_origin', 'target', 'protocol_version', 'database_schema_version', 'linked_components'}

def require(ok, message):
    if not ok:
        raise ValueError(message)


def windows_validation_baseline(candidate_tag, target):
    """Use the migration bridge for Native-only rehearsals and published replays."""
    require(isinstance(candidate_tag, str), 'Invalid Windows candidate tag')
    version = re.match(r'^v([0-9]+)\.([0-9]+)\.', candidate_tag)
    require(version, 'Invalid Windows candidate tag')
    if tuple(map(int, version.groups())) >= (0, 4):
        return 'v0.3.3'
    return WINDOWS_REPLAY_VERSIONS[target][0]


def require_windows_published_replay(receipt, target, environment):
    previous_tag, pinned_tag = WINDOWS_REPLAY_VERSIONS[target]
    published_seal = receipt.get('published_seal')
    requested_tag = environment.get('DZC_PUBLISHED_REPLAY_TAG')
    requested_run = environment.get('DZC_PUBLISHED_REPLAY_RUN')
    requested_attempt = environment.get('DZC_PUBLISHED_REPLAY_ATTEMPT')
    candidate_tag = receipt.get('tag')
    if published_seal is not None:
        previous_tag = windows_validation_baseline(candidate_tag, target)
    require(receipt.get('origin') == 'published-replay'
            and environment.get('GITHUB_EVENT_NAME') == 'workflow_dispatch'
            and receipt.get('current', {}).get('tag') == candidate_tag
            and receipt.get('current', {}).get('source_revision') == receipt.get('source_revision')
            and receipt.get('previous', {}).get('tag') == previous_tag, 'Invalid read-only replay inputs')
    if published_seal is None:
        require(not any((requested_tag, requested_run, requested_attempt)) and candidate_tag == pinned_tag,
                'Invalid pinned Windows replay inputs')
        return
    require(target == 'windows-aarch64' and requested_tag == candidate_tag and bool(requested_tag)
            and isinstance(published_seal, dict)
            and all(type(published_seal.get(key)) is int and published_seal[key] > 0 for key in (
                'release_id', 'run_id', 'run_attempt', 'id', 'original_seal_job_id'))
            and requested_run == str(published_seal['run_id'])
            and requested_attempt == str(published_seal['run_attempt'])
            and isinstance(published_seal.get('sha256'), str)
            and re.fullmatch(r'[a-f0-9]{64}', published_seal['sha256']),
            'Invalid verified Windows ARM64 replay inputs')


def sha(path, *, revision=None):
    digest = hashlib.sha256()
    marker = None
    if revision is not None:
        require(re.fullmatch('[0-9a-f]{40}', revision), 'Exact source revision required')
        marker = revision.encode('ascii')
    overlap = b''
    with Path(path).open('rb') as source:
        for block in iter(lambda: source.read(1024 * 1024), b''):
            digest.update(block)
            if marker is not None:
                if marker in overlap + block:
                    marker = None
                else:
                    overlap = block[1 - len(marker):]
    require(marker is None, 'Packaged executable lacks the expected source revision: ' + Path(path).name)
    return digest.hexdigest()

def release_schema(version):
    # Both programs in an upgrade exercise have an independent, exact contract.
    # The pre-Host 0.2.0-alpha.1 archive has its own native_appimage_contract check.
    return 24 if version.startswith(('0.2.', '0.3.')) else 25


def validate_info(info, role, target, revision, *, version):
    require(isinstance(info, dict) and set(info) == FIELDS, 'BuildInfo fields differ')
    require(info['component'] == role and info['component_version'] == version, 'BuildInfo role/version differs')
    require(info['source_revision'] == revision and info['build_id'] == version + '@' + revision, 'BuildInfo source differs')
    require(info['target'] == TARGETS[target] and info['source_state'] == 'verified_checkout'
            and info['revision_origin'] in ('explicit_checkout', 'local_git'), 'BuildInfo target/provenance differs')
    require(type(info['metadata_version']) is int and info['metadata_version'] == 1
            and type(info['database_schema_version']) is int and info['database_schema_version'] == release_schema(version),
            f'BuildInfo schema differs for {version} (expected {release_schema(version)})')
    require(info['protocol_version'] == {'major': 1, 'minor': 0}
            and all(type(v) is int for v in info['protocol_version'].values()), 'BuildInfo protocol differs')
    names = ['dzc-core', 'dzc-platform', 'dzc-protocol', 'dzc-host'] + (['dzc-service'] if role == 'service' else [])
    require(isinstance(info['linked_components'], list) and len(info['linked_components']) == len(names), 'BuildInfo inventory count differs')
    require(all(isinstance(item, dict) and set(item) == {'component', 'version'} and item['version'] == version
                for item in info['linked_components']), 'BuildInfo linked version differs')
    require(sorted(item['component'] for item in info['linked_components']) == sorted(names), 'BuildInfo inventory differs')
    return info

def native_target(target, machine=None, system=None):
    machine = (machine or platform.machine()).lower()
    system = (system or platform.system()).lower()
    arch = {'amd64': 'x86_64', 'x86_64': 'x86_64', 'arm64': 'aarch64', 'aarch64': 'aarch64'}.get(machine)
    require(target == f'{system}-{arch}', 'Receipt execution requires the actual matching native runner')
    if system == 'windows':
        require(os.environ.get('PROCESSOR_ARCHITEW6432', '').upper() not in ('ARM64', 'AMD64'), 'Emulated Python is not native receipt execution')

def safe_member(name):
    require(isinstance(name, str) and name and '\\' not in name and '\0' not in name
            and not name.startswith('/') and ':' not in name and all(part not in ('', '.', '..') for part in name.split('/')), 'Unsafe archive member')
    return name

def run(command, directory, label, env=None, timeout=180):
    directory.mkdir(parents=True, exist_ok=True)
    overflow=threading.Event()
    with (directory / (label + '.stdout.log')).open('xb') as out, (directory / (label + '.stderr.log')).open('xb') as err:
        child=subprocess.Popen([str(v) for v in command],stdin=subprocess.DEVNULL,stdout=subprocess.PIPE,stderr=subprocess.PIPE,env=env)
        def pump(source,destination):
            total=0
            try:
                while True:
                    block=source.read(64*1024)
                    if not block:break
                    allowed=min(len(block),max(0,8*1024*1024-total))
                    destination.write(block[:allowed]);total+=len(block)
                    if total>8*1024*1024:
                        overflow.set();child.kill();break
            finally:source.close()
        threads=[threading.Thread(target=pump,args=(child.stdout,out),daemon=True),threading.Thread(target=pump,args=(child.stderr,err),daemon=True)]
        for thread in threads:thread.start()
        expired=False
        try:child.wait(timeout=timeout)
        except subprocess.TimeoutExpired:
            expired=True;child.kill();child.wait(timeout=5)
        for thread in threads:thread.join(timeout=5)
        require(not any(thread.is_alive() for thread in threads),label+' pipe-drain deadline')
    require(not expired,label+' execution deadline; retained original logs')
    require(not overflow.is_set(),label+' output exceeds bound; retained bounded original logs')
    require(child.returncode==0,label+' failed; retained original logs')
    return (directory / (label + '.stdout.log')).read_text(encoding='utf-8-sig')

def find_members(directory, target, roles=ROLES):
    extension = '.exe' if target.startswith('windows-') else ''
    result = {}
    for role, name in roles.items():
        paths = [p for p in directory.rglob('*') if p.name.lower() == name + extension and p.is_file()]
        require(len(paths) == 1, f'Expected exactly one final packaged {role}')
        path = paths[0]
        require(not path.is_symlink() and path.resolve().is_relative_to(directory.resolve()), 'Packaged executable escapes extraction root')
        inspect_machine(path, target)
        result[role] = path
    return result

def json_output(text):
    require(len(text.encode()) <= 64 * 1024, 'BuildInfo exceeds bound')
    return json.loads(text)
