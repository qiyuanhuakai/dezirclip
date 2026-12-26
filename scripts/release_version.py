"""Read the checkout's release version and derive distro-specific package identifiers."""
import json
from pathlib import Path
import re


ROOT = Path(__file__).resolve().parents[1]
NUMBER = r'(?:0|[1-9][0-9]*)'
RPM_VERSION = re.compile(
    rf'({NUMBER}\.{NUMBER}\.{NUMBER})(?:-((?:alpha|beta|rc)\.{NUMBER}|rc{NUMBER}))?'
    r'(?:\+[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?'
)


def rpm_parts(version):
    match = RPM_VERSION.fullmatch(version) if isinstance(version, str) else None
    if match is None:
        raise ValueError('Unsupported RPM release version')
    base, prerelease = match.group(1, 2)
    release = f'0.{prerelease}' if prerelease else '1'
    return base, release


def deb_version(version):
    # dpkg sorts a hyphenated release suffix *after* the final release.
    # Historical releases must still be identified by their published bytes.
    rpm_parts(version)
    if version.startswith(('0.2.', '0.3.')):
        return version
    return version.replace('-', '~', 1) if '-' in version.split('+', 1)[0] else version


def release_version(root=None):
    path = (Path(root) if root is not None else ROOT) / 'package.json'
    package = json.loads(path.read_text(encoding='utf-8'))
    version = package.get('version') if isinstance(package, dict) else None
    rpm_parts(version)
    return version
