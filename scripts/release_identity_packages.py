"""Inspect the final desktop packages for the current release."""
import argparse
import hashlib
import plistlib
import stat
import subprocess
import zipfile
import json
import os
from pathlib import Path
import re
import struct
import sys
import tempfile
from dzc_compat import inspect_machine
from release_identities import ROLES, TARGETS, find_members, require, run, safe_member, sha
from release_version import deb_version, rpm_parts

def require_rehearsal_runtime(receipt, environment):
    provenance = receipt.get('rehearsal', {})
    require(environment.get('GITHUB_ACTIONS') == 'true'
            and environment.get('RUNNER_ENVIRONMENT') == 'github-hosted'
            and environment.get('GITHUB_REPOSITORY') == 'qiyuanhuakai/dezirclip'
            and environment.get('GITHUB_EVENT_NAME') == 'workflow_dispatch'
            and environment.get('GITHUB_REF_TYPE') == 'branch'
            and environment.get('GITHUB_WORKFLOW_REF', '').startswith(
                'qiyuanhuakai/dezirclip/.github/workflows/release.yml@refs/heads/'),
            'Native rehearsal requires a disposable Release branch job')
    require(str(receipt.get('run_id')) == environment.get('GITHUB_RUN_ID')
            and str(receipt.get('run_attempt')) == environment.get('GITHUB_RUN_ATTEMPT')
            and provenance.get('workflow_source_revision') == environment.get('GITHUB_SHA')
            and isinstance(provenance.get('receipt_sha256'), str)
            and re.fullmatch('[0-9a-f]{64}', provenance['receipt_sha256'])
            and provenance.get('run_id') != receipt['run_id']
            and all(type(value) is int and value > 0 for value in (
                provenance.get('run_id'), provenance.get('run_attempt'), provenance.get('receipt_artifact_id')))
            and re.fullmatch('[1-9][0-9]*', str(receipt.get('producer_artifact_id'))),
            'Native rehearsal provenance differs from this run or its original producer')

def check_tree(root):
    for path in root.rglob('*'):
        require(path.resolve().is_relative_to(root.resolve()),'Extracted package link escapes root')

def squashfs_offset(path):
    with path.open('rb') as source:data=source.read(16*1024*1024)
    found=[];start=0
    while True:
        start=data.find(b'hsqs',start)
        if start<0:break
        if start+96<=len(data):
            major,minor=struct.unpack_from('<HH',data,start+28);used=struct.unpack_from('<Q',data,start+40)[0]
            if (major,minor)==(4,0) and 96<=used<=path.stat().st_size-start:found.append(start)
        start+=4
    require(len(found)==1,'Expected one bounded AppImage SquashFS superblock');return found[0]

def unpack(archive, root, logs):
    root.mkdir()
    if archive.name.endswith('.exe'):
        listing=run(['7z','l','-slt','-sccUTF-8',archive],logs,'list').replace('\r\n','\n').split('\n----------\n')
        require(len(listing)==2,'Unrecognized NSIS listing')
        for block in listing[1].split('\n\n'):
            fields=dict(line.split(' = ',1) for line in block.splitlines() if ' = ' in line)
            if 'Path' in fields:
                safe_member(fields['Path'].replace('\\','/').removeprefix('./'))
                require('Symbolic Link' not in fields and 'Hard Link' not in fields,'NSIS links unsupported')
        run(['7z','x','-y','-sccUTF-8','-o'+str(root),archive],logs,'extract')
    elif archive.name.endswith('.AppImage'):
        run(['unsquashfs','-no-progress','-no-xattrs','-offset',str(squashfs_offset(archive)),'-dest',root,archive],logs,'extract')
    elif archive.name.endswith('.deb'):
        run(['dpkg-deb','--extract',archive,root],logs,'extract')
    elif archive.name.endswith(('.rpm', '.pkg.tar.zst', '.src.tar.gz')):
        listing=run(['bsdtar','-tf',archive],logs,'list')
        for name in listing.splitlines():safe_member(name.removeprefix('./').rstrip('/'))
        run(['bsdtar','--no-same-owner','--no-same-permissions','-xf',archive,'-C',root],logs,'extract')
    else:raise ValueError('Unsupported final package')
    check_tree(root)

def check_native_deps(text):
    dependencies = text.lower()
    require('gtk4' in dependencies or 'libgtk-4' in dependencies, 'Missing GTK 4 dependency')
    require(not any(token in dependencies for token in ('webkit', 'gtk3', 'gtk-3', 'webview2')),
            'Native package includes a retired WebView runtime')


def package_fields(text, separator):
    fields = {}
    for line in text.splitlines():
        key, delimiter, value = line.partition(separator)
        if delimiter:
            fields[key.strip()] = value.strip()
    return fields


def linux_package_paths(root, mygo):
    directory = root / ('usr/lib/DezirClip-MyGo' if mygo else 'usr/bin')
    return {
        'desktop': directory / ('dzc-desktop' if mygo else ROLES['desktop']),
        'cli': directory / ROLES['cli'],
        'service': directory / ROLES['service'],
        'launcher': root / 'usr/bin' / ('dezirclip-mygo' if mygo else 'dezirclip'),
        'desktop_file': root / 'usr/share/applications' / ('DezirClip-MyGo.desktop' if mygo else 'DezirClip.desktop'),
    }


def desktop_package_files(root, target, mygo, revision):
    roles = {**ROLES, 'desktop': 'dzc-desktop'} if mygo else ROLES
    members = find_members(root, target, roles)
    if target.startswith('windows-'):
        directory, extension = root, '.exe'
    else:
        installed = linux_package_paths(root, mygo)
        directory, extension = installed['desktop'].parent, ''
        launcher, desktop_file = installed['launcher'], installed['desktop_file']
        require(launcher.is_file() and os.access(launcher, os.X_OK) and desktop_file.is_file(), 'Missing Linux desktop launcher')
    result = {}
    for role, path in members.items():
        require(path == directory / (roles[role] + extension), 'Unexpected installed path for ' + role)
        require(extension or os.access(path, os.X_OK), 'Missing executable permission for ' + role)
        result[role] = {'path': path.relative_to(root).as_posix(), 'sha256': sha(path, revision=revision)}
    return result


def verify_arch_recipe(root, name, version, deb, digest):
    paths = [path.relative_to(root).as_posix() for path in root.rglob('*') if not path.is_dir()]
    require(sorted(paths) == [name+'/.SRCINFO', name+'/PKGBUILD'], 'Unexpected AUR recipe contents')
    recipe, srcinfo = (root / name / file for file in ('PKGBUILD', '.SRCINFO'))
    require(all(path.is_file() and not path.is_symlink() and path.stat().st_size < 16*1024
                for path in (recipe, srcinfo)), 'Invalid AUR recipe files')
    source = f'https://github.com/qiyuanhuakai/dezirclip/releases/download/v{version}/{deb}'
    fields = package_fields(srcinfo.read_text(encoding='utf-8'), '=')
    require(fields.get('source') == source and fields.get('sha256sums') == digest
            and fields.get('pkgname') == name and fields.get('arch') == 'x86_64', 'AUR metadata differs from the staged Debian package')
    fields = package_fields(recipe.read_text(encoding='utf-8'), '=')
    require(fields.get('source') == f"('{source}')" and fields.get('sha256sums') == f"('{digest}')",
            'AUR build recipe refers to different source bytes')


def check_macos_target(data, offset, length):
    count, size = struct.unpack_from('<II', data, offset + 16)
    cursor, end = offset + 32, offset + 32 + size
    require(end <= offset + length and count <= size // 8, 'Invalid Mach-O command list')
    versions = []
    for _ in range(count):
        require(cursor + 8 <= end, 'Truncated Mach-O command')
        kind, width = struct.unpack_from('<II', data, cursor)
        require(8 <= width <= end - cursor, 'Invalid Mach-O command length')
        if kind == 0x32:  # LC_BUILD_VERSION
            require(width >= 24, 'Truncated Mach-O build version')
            versions.append(struct.unpack_from('<II', data, cursor + 8))
        cursor += width
    require(cursor == end and versions == [(1, 13 << 16)], 'Expected macOS 13 deployment target')


def verify_mac_dmg(archive, target, version, revision):
    arch = target.removeprefix('darwin-')
    cpu = {'aarch64': 0x0100000c, 'x86_64': 0x01000007}[arch]
    require(archive.name == f'DezirClip-MyGo_{version}_{arch}.dmg', 'Unexpected DMG name')
    # Read the HFS+ members without mounting or following the Applications symlink.
    with tempfile.TemporaryDirectory() as tmp:
        subprocess.run(['7z', 'x', '-y', '-o' + tmp, str(archive.resolve()), 'DezirClip/DezirClip.app'],
                       check=True, stdout=subprocess.DEVNULL, timeout=60)
        root = Path(tmp)
        check_tree(root)
        apps = list(root.rglob('DezirClip.app'))
        require(len(apps) == 1, 'Expected one app in the DMG')
        contents = apps[0] / 'Contents'
        paths = {'desktop': 'MacOS/DezirClip', 'helper': 'Helpers/dzc-darwin-host'}
        if not version.startswith(('0.2.', '0.3.')):
            paths['cli'] = 'Helpers/dzc'
        allowed = set(paths.values()) | {'Info.plist', 'Resources/DezirClip.icns', '_CodeSignature/CodeResources'}
        files = set()
        for path in contents.rglob('*'):
            require(not path.is_symlink() and path.stat().st_size < 512 * 1024**2, 'Unsafe DMG member')
            if path.is_file():
                files.add(path.relative_to(contents).as_posix())
        require(files == allowed, 'Unexpected DMG app layout')
        info = plistlib.loads((contents / 'Info.plist').read_bytes())
        require(info.get('CFBundleExecutable') == 'DezirClip' and info.get('CFBundlePackageType') == 'APPL'
                and info.get('CFBundleIdentifier') == 'io.github.qiyuanhuakai.dezirclip.mygo'
                and info.get('LSMinimumSystemVersion') == '13.0'
                and info.get('DezirClipCoreVersion') == version and info.get('DezirClipSource') == revision,
                'DMG version or source differs')
        members = {}
        for role, path in paths.items():
            data = (contents / path).read_bytes()
            require(len(data) >= 32 and struct.unpack_from('<II', data) == (0xfeedfacf, cpu),
                    'Unexpected Mach-O architecture')
            check_macos_target(data, 0, len(data))
            members[role] = {'path': 'DezirClip.app/Contents/' + path, 'sha256': hashlib.sha256(data).hexdigest()}
        return members


def verify_universal_app(archive, version, revision):
    # The macOS producer already checks both signatures after unpacking. Bind
    # those exact archived Mach-O members to the independent release readback.
    prefix = 'DezirClip.app/Contents/'
    paths = {'desktop': 'MacOS/DezirClip', 'helper': 'Helpers/dzc-darwin-host'}
    allowed = set(paths.values()) | {'Info.plist', 'Resources/DezirClip.icns', '_CodeSignature/CodeResources'}
    members = {}
    with zipfile.ZipFile(archive) as bundle:
        names = [item.filename for item in bundle.infolist() if not item.is_dir()]
        require(sorted(names) == sorted(prefix + name for name in allowed), 'Unexpected macOS archive layout')
        for item in bundle.infolist():
            require(not stat.S_ISLNK(item.external_attr >> 16) and item.file_size < 512 * 1024**2
                    and not item.filename.startswith('/') and '..' not in item.filename.split('/'), 'Unsafe app member')
        info = plistlib.loads(bundle.read(prefix + 'Info.plist'))
        require(info.get('CFBundleExecutable') == 'DezirClip' and info.get('CFBundlePackageType') == 'APPL'
                and info.get('CFBundleIdentifier') == 'io.github.qiyuanhuakai.dezirclip.mygo'
                and info.get('LSMinimumSystemVersion') == '13.0'
                and info.get('DezirClipCoreVersion') == version and info.get('DezirClipSource') == revision,
                'macOS app version or source differs')
        for role, path in paths.items():
            item = bundle.getinfo(prefix + path)
            data = bundle.read(item)
            require((item.external_attr >> 16) & 0o111 and data[:8] == bytes.fromhex('cafebabe00000002'),
                    'Expected executable Universal binary')
            architectures = set()
            for i in range(2):
                cpu, _, offset, length, _ = struct.unpack_from('>5I', data, 8 + 20*i)
                require(length >= 32 and offset + length <= len(data)
                        and struct.unpack_from('<II', data, offset) == (0xfeedfacf, cpu), 'Invalid Mach-O slice')
                # A universal archive can otherwise silently raise the deployment
                # target in just one of the two executable slices.
                check_macos_target(data, offset, length)
                architectures.add(cpu)
            require(architectures == {0x01000007, 0x0100000c}, 'Missing macOS architecture')
            members[role] = {'path': item.filename, 'sha256': hashlib.sha256(data).hexdigest()}
    return members


def verify_candidate_packages(version, revision, assets):
    rpm_version, rpm_release = rpm_parts(version)
    debs = {}
    verified = []
    # Verify Debian first, since the Arch package and recipe derive from those files.
    for asset in sorted(assets, key=lambda entry: not entry['name'].endswith('.deb')):
        name, target, archive = asset['name'], asset['target'], Path(asset['path'])
        if target in ('darwin-aarch64', 'darwin-x86_64'):
            require(name == archive.name and archive.is_file() and not archive.is_symlink()
                    and sha(archive) == asset['sha256'], 'macOS DMG differs')
            verified.append({'name': name, 'target': target, 'sha256': asset['sha256'],
                             'members': verify_mac_dmg(archive, target, version, revision)})
            continue
        if target == 'darwin-universal':
            require(name == archive.name == f'DezirClip-MyGo_{version}_universal.app.zip'
                    and archive.is_file() and not archive.is_symlink() and sha(archive) == asset['sha256'],
                    'macOS candidate differs')
            verified.append({'name': name, 'target': target, 'sha256': asset['sha256'],
                             'members': verify_universal_app(archive, version, revision)})
            continue
        require(target in TARGETS and name == archive.name and archive.is_file() and not archive.is_symlink()
                and sha(archive) == asset['sha256'], 'Candidate archive differs: ' + name)
        mygo = name.startswith(('DezirClip-MyGo', 'dezirclip-mygo-bin-')) or name.endswith('-MyGo-setup.exe')
        deb_name = 'dezir-clip-my-go' if mygo else 'dezir-clip'
        arch_name = 'dezirclip-mygo-bin' if mygo else 'dezirclip-bin'
        with tempfile.TemporaryDirectory(prefix='dezirclip-package-check-') as directory:
            logs = Path(directory)
            root = logs / 'root'
            try:
                unpack(archive, root, logs)
                members = {}
                if name.endswith('.src.tar.gz'):
                    deb = debs[(target, mygo)]
                    verify_arch_recipe(root, arch_name, version, deb['name'], deb['sha256'])
                else:
                    members = desktop_package_files(root, target, mygo, revision)
                if name.endswith('.AppImage'):
                    inspect_machine(archive, target)
                elif name.endswith('.deb'):
                    if mygo and not version.startswith(("0.2.", "0.3.")):
                        check_native_deps(run(["dpkg-deb", "-f", archive, "Depends"], logs, "deb-depends"))
                    fields = package_fields(run(['dpkg-deb', '-f', archive, 'Package', 'Version', 'Architecture'],
                                                logs, 'package-metadata'), ':')
                    require(fields == {'Package': deb_name, 'Version': deb_version(version),
                                       'Architecture': 'arm64' if target.endswith('aarch64') else 'amd64'},
                            'Debian package metadata differs')
                    debs[(target, mygo)] = {**asset, 'members': members}
                elif name.endswith('.rpm'):
                    if mygo and not version.startswith(("0.2.", "0.3.")):
                        check_native_deps(run(["rpm", "-qpR", archive], logs, "rpm-requires"))
                    metadata = run(['rpm', '-qp', '--qf', '%{NAME} %{VERSION} %{RELEASE} %{ARCH}', archive],
                                   logs, 'package-metadata').split()
                    require(metadata == [deb_name, rpm_version, rpm_release, target.split('-', 1)[1]], 'RPM package metadata differs')
                elif name.endswith('.pkg.tar.zst'):
                    fields = package_fields((root / '.PKGINFO').read_text(encoding='utf-8'), '=')
                    require(fields.get('pkgname') == arch_name and fields.get('arch') == 'x86_64'
                            and name == f"{arch_name}-{fields.get('pkgver')}-x86_64.pkg.tar.zst", 'Arch package metadata differs')
                    require(members == debs[(target, mygo)]['members'], 'Arch executable payload differs from Debian')
            except (OSError, ValueError, KeyError) as error:
                raise ValueError(f'{name}: {error}') from error
        verified.append({'name': name, 'target': target, 'sha256': asset['sha256'], 'members': members})
    return verified


def windows_environment(logs):
    allowed={'SYSTEMROOT','WINDIR','COMSPEC','PATH','PATHEXT','PROGRAMFILES','PROGRAMFILES(X86)','PROGRAMW6432','PROCESSOR_ARCHITECTURE','NUMBER_OF_PROCESSORS'}
    env={key:value for key,value in os.environ.items() if key.upper() in allowed};profile=logs/'profile'
    from release_identity_windows_paths import profile_layout
    for name,path in profile_layout(profile).items():
        path.mkdir(mode=0o700,parents=True,exist_ok=True)
        if name!='LOCALLOW':env[name]=str(path)
    for name in ('GITHUB_ACTIONS','RUNNER_ENVIRONMENT','RUNNER_TEMP','GITHUB_REPOSITORY','GITHUB_REF','GITHUB_REF_NAME',
                 'GITHUB_SHA','GITHUB_EVENT_NAME','GITHUB_WORKFLOW_REF','GITHUB_RUN_ID','GITHUB_RUN_ATTEMPT',
                 'DZC_RELEASE_RECOVERY','DZC_RELEASE_TOOLING_SOURCE', 'DZC_PUBLISHED_REPLAY_TAG',
                 'DZC_PUBLISHED_REPLAY_RUN', 'DZC_PUBLISHED_REPLAY_ATTEMPT'):
        if name in os.environ:env[name]=os.environ[name]
    database=Path(env['APPDATA'])/'io.github.qiyuanhuakai.dezirclip/clipboard.db';database.parent.mkdir(parents=True,exist_ok=True)
    env['DEZIRCLIP_DB_PATH']=str(database);env['WEBVIEW2_USER_DATA_FOLDER']=str(profile/'webview')
    return env

if __name__ == '__main__':
    parser = argparse.ArgumentParser()
    parser.add_argument('--candidate-version', required=True)
    parser.add_argument('--candidate-revision', required=True)
    args = parser.parse_args()
    print(json.dumps(verify_candidate_packages(args.candidate_version, args.candidate_revision, json.load(sys.stdin))))
