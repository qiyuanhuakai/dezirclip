"""Package native desktop binaries alongside the release's existing Rust sidecars."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import runpy
import shutil
import subprocess
import tempfile

from release_identities import inspect_machine
from release_version import deb_version, rpm_parts

ROOT = Path(__file__).resolve().parents[1]
TARGETS = {
    'windows-x86_64': 'x86_64-pc-windows-msvc',
    'windows-aarch64': 'aarch64-pc-windows-msvc',
    'linux-x86_64': 'x86_64-unknown-linux-gnu',
    'linux-aarch64': 'aarch64-unknown-linux-gnu',
}
PRODUCT = 'DezirClip-MyGo'


def run(command, **options):
    subprocess.run(command, check=True, **options)


def stage(stage_dir, target, sidecars, native, version, revision):
    windows, arch = target.split('-')
    windows = windows == 'windows'
    ext = '.exe' if windows else ''
    if target == 'windows-aarch64':
        app = native / ('dzc-desktop' + ext)
        proof = json.loads(app.with_suffix('.exe.proof.json').read_text(encoding='utf-8'))
        expected = {'target': TARGETS[target], 'component_version': version, 'source_revision': revision,
                    'source_state': 'verified_checkout'}
        if any(proof['expected'].get(key) != value for key, value in expected.items()):
            raise ValueError('Unexpected Windows ARM64 desktop build proof')
        with app.open('rb') as stream:
            if hashlib.file_digest(stream, 'sha256').hexdigest() != proof['sha256']:
                raise ValueError('Windows ARM64 desktop differs from its build proof')
    for name, role, folder, args in (
        ('dzc-desktop', 'mygo-desktop', native, ['--build-info']),
        ('dzc', 'cli', sidecars, ['build-info', '--json']),
        ('dzc-service', 'service', sidecars, ['--build-info']),
    ):
        source = folder / (name + ext)
        inspect_machine(source, target)
        if target != 'windows-aarch64':
            info = json.loads(subprocess.check_output([source, *args], timeout=30))
            expected = {'component': role, 'target': TARGETS[target], 'component_version': version,
                        'source_revision': revision, 'source_state': 'verified_checkout'}
            if any(info.get(key) != value for key, value in expected.items()):
                raise ValueError(f'Unexpected {target} {role} build identity')
        shutil.copy2(source, stage_dir / source.name)
    skills = runpy.run_path(str(ROOT / 'scripts/package-dzc.py'))['skill_files'](ROOT)
    for name, source in skills.items():
        destination = stage_dir / name
        destination.parent.mkdir(parents=True, exist_ok=True)
        shutil.copy2(source, destination)


def linux_bundle(work, stage_dir, out, version, target):
    """Build one immutable file tree. Neither distro package uses a WebView bundler."""
    cpu = target.split('-', 1)[1]
    arch = {'x86_64': 'amd64', 'aarch64': 'arm64'}[cpu]
    tree = work / 'package'
    launcher = tree / 'usr/bin/dezirclip-mygo'
    launcher.parent.mkdir(parents=True)
    launcher.write_text(
        '#!/bin/sh\n'
        'case "$0" in /*) self="$0" ;; *) self="$(command -v -- "$0")" ;; esac\n'
        'desktop_dir="$(dirname -- "$(readlink -f -- "$self")")/../lib/DezirClip-MyGo"\n'
        'export LD_LIBRARY_PATH="$desktop_dir${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}"\n'
        'exec "$desktop_dir/dzc-desktop" "$@"\n', encoding='utf-8')
    launcher.chmod(0o755)
    layer_dir = os.environ.get('DZC_MYGO_GTK4_LAYER_SHELL')
    if not layer_dir:
        raise ValueError('Set DZC_MYGO_GTK4_LAYER_SHELL to the pinned library build directory')
    inspect_machine(Path(layer_dir) / 'libgtk4-layer-shell.so.0', target)
    for filename in ('libgtk4-layer-shell.so.0', 'gtk4-layer-shell.LICENSE'):
        shutil.copy2(Path(layer_dir) / filename, stage_dir / filename)
    shutil.copytree(stage_dir, tree / 'usr/lib' / PRODUCT)
    desktop = tree / 'usr/share/applications/DezirClip-MyGo.desktop'
    desktop.parent.mkdir(parents=True)
    desktop.write_text(
        '[Desktop Entry]\nType=Application\nCategories=Utility;\nName=DezirClip\n'
        'Comment=Clipboard history and quick paste\nComment[zh_CN]=剪贴板历史与快速粘贴\n'
        'Exec=dezirclip-mygo\nStartupWMClass=dezirclip-mygo\nIcon=dezirclip-mygo\nTerminal=false\n',
        encoding='utf-8')
    for side, icon in ((32, '32x32'), (128, '128x128'), (256, '128x128@2x')):
        dest = tree / f'usr/share/icons/hicolor/{side}x{side}/apps/dezirclip-mygo.png'
        dest.parent.mkdir(parents=True)
        shutil.copyfile(ROOT / f'packaging/icons/{icon}.png', dest)
    for entry in tree.rglob('*'):
        entry.chmod(0o755 if entry.is_dir() or entry.name in ('dezirclip-mygo', 'dzc', 'dzc-desktop', 'dzc-service') else 0o644)

    # RPM's usual brp-strip and build-id relocation would change signed members.
    # Only package the enumerated Native tree. Do not add dependencies inferred
    # from unrelated binaries present on the host.
    base, release = rpm_parts(version)
    spec = work / 'native.spec'
    spec.write_text(f"""%global __os_install_post %{{nil}}
%global _build_id_links none
%global _binary_payload w3.zstdio
Name: dezir-clip-my-go
Version: {base}
Release: {release}
Summary: DezirClip clipboard manager
License: GPL-3.0-only
URL: https://github.com/qiyuanhuakai/dezirclip
AutoReqProv: no
Requires: gtk4 >= 4.14, gstreamer1, gstreamer1-plugins-base, gstreamer1-plugins-good
Requires: libX11, libXi, libXrandr, libXtst, dbus-libs, xdg-utils
Recommends: polkit

%description
Clipboard history and quick paste with the MyGo Native desktop.

%install
mkdir -p "%{{buildroot}}"
cp -a "%{{_topdir}}/package/usr" "%{{buildroot}}/"

%files
/usr/bin/dezirclip-mygo
/usr/lib/{PRODUCT}
/usr/share/applications/{PRODUCT}.desktop
/usr/share/icons/hicolor/*/apps/dezirclip-mygo.png
""", encoding='utf-8')
    run(['rpmbuild', '-bb', '--define', f'_topdir {work}', str(spec)])
    rpm, = (work / 'RPMS' / cpu).glob('*.rpm')
    shutil.copyfile(rpm, out / f'{PRODUCT}-{base}-{release}.{cpu}.rpm')

    size = sum((f.stat().st_size + 1023) // 1024 for f in tree.rglob('*') if f.is_file())
    control = tree / 'DEBIAN'
    control.mkdir(mode=0o755)
    (control / 'control').write_text(f"""Package: dezir-clip-my-go
Version: {deb_version(version)}
Architecture: {arch}
Installed-Size: {size}
Maintainer: DezirClip contributors <qiyuanhuakai@users.noreply.github.com>
Section: utils
Priority: optional
Homepage: https://github.com/qiyuanhuakai/dezirclip
Depends: libgtk-4-1 (>= 4.14), libgstreamer1.0-0, gstreamer1.0-plugins-base, gstreamer1.0-plugins-good,
 libx11-6, libxi6, libxrandr2, libxtst6, libdbus-1-3, xdg-utils
Recommends: pkexec | policykit-1
Description: DezirClip clipboard manager
 Clipboard history and quick paste with the MyGo Native desktop.
""", encoding='utf-8')
    deb = out / f'{PRODUCT}_{version}_{arch}.deb'
    run(['dpkg-deb', '--root-owner-group', '-Zzstd', '-z3', '--build', tree, deb])
    run(['bash', ROOT / 'scripts/compat/build-appimage.sh', 'mygo', deb, out], cwd=ROOT)


def verify_linux(work, stage_dir, out, version, revision):
    deb, = out.glob('*.deb')
    image, = out.glob('*.AppImage')
    extraction = work / 'installed-deb'
    run(['dpkg-deb', '-x', deb, extraction])
    for source in stage_dir.rglob('*'):
        if source.is_file():
            extracted = extraction / 'usr/lib' / PRODUCT / source.relative_to(stage_dir)
            with source.open('rb') as expected, extracted.open('rb') as actual:
                if hashlib.file_digest(expected, 'sha256').digest() != hashlib.file_digest(actual, 'sha256').digest():
                    raise ValueError(f'Debian payload differs for {source.name}')
    for launcher, env in ((extraction / 'usr/bin/dezirclip-mygo', os.environ),
                          (image, {**os.environ, 'APPIMAGE_EXTRACT_AND_RUN': '1'})):
        info = json.loads(subprocess.check_output([launcher, '--build-info'], env=env, timeout=180))
        if (info.get('component'), info.get('component_version'), info.get('source_revision')) != ('mygo-desktop', version, revision):
            raise ValueError(f'Unexpected desktop identity from {launcher.name}')


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--target', choices=TARGETS, required=True)
    parser.add_argument('--sidecars', type=Path, required=True)
    parser.add_argument('--native', type=Path, required=True)
    parser.add_argument('--output', type=Path, required=True)
    parser.add_argument('--revision', required=True)
    parser.add_argument('--tag', required=True)
    parser.add_argument('--smoke', action='store_true')
    args = parser.parse_args()
    version = json.loads((ROOT / 'package.json').read_text(encoding='utf-8'))['version']
    if args.tag != 'v' + version:
        raise ValueError('Desktop package version differs from the tag')
    pnpm = shutil.which('pnpm')
    if not pnpm:
        raise ValueError('pnpm is required for packaging and signing')
    output = args.output.resolve()
    output.mkdir(parents=True, exist_ok=False)
    with tempfile.TemporaryDirectory(prefix='dezirclip-mygo-') as temporary:
        work = Path(temporary)
        stage_dir = work / 'stage'
        stage_dir.mkdir()
        stage(stage_dir, args.target, args.sidecars, args.native, version, args.revision)
        if args.target.startswith('linux-'):
            linux_bundle(work, stage_dir, output, version, args.target)
            image, = output.glob('*.AppImage')
            run(['node', ROOT / 'scripts/appimage-update.mjs', args.tag, image], cwd=ROOT)
            if args.smoke:
                verify_linux(work, stage_dir, output, version, args.revision)
        else:
            arm = args.target == 'windows-aarch64'
            arch = 'arm64' if arm else 'x64'
            installer = output / f'DezirClip-v{version}-windows-{arch}-MyGo-setup.exe'
            build = runpy.run_path(str(ROOT / 'scripts/build-mygo-installer.py'))['build']
            build(stage_dir, installer, version, arm64=arm, fast_compression=True)
            if args.smoke and not arm:
                verify = runpy.run_path(str(ROOT / 'scripts/tests/mygo-installer-windows.py'))['verify']
                verify(installer, stage_dir, native_main=True, focused=True)
    for file in output.iterdir():
        if file.suffix in {'.AppImage', '.exe', '.deb', '.rpm'}:
            run([pnpm, 'exec', 'tauri', 'signer', 'sign', '--app-version', version, file], cwd=ROOT)


if __name__ == '__main__':
    main()
