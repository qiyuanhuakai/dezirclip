"""Pure version/catalog checks; no release, product or native API execution."""
import json
import os
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
from release_version import deb_version, release_version, rpm_parts


class ReleaseVersionTests(unittest.TestCase):
    def test_debian_prereleases_sort_before_final_and_keep_historical_identity(self):
        self.assertEqual(deb_version("0.3.0-rc.4"), "0.3.0-rc.4")
        self.assertEqual(deb_version("0.4.0-rc.1"), "0.4.0~rc.1")
        self.assertEqual(deb_version("0.4.0"), "0.4.0")
        self.assertEqual(deb_version("1.0.0-beta.4+sha-abc"), "1.0.0~beta.4+sha-abc")

    def test_only_legacy_transactions_require_webkit(self):
        from release_linux_package_manager import transaction_dependencies
        pair = {'previous': {'name': 'DezirClip-MyGo_a', 'tag': 'v0.4.0-rc.1'},
                'current': {'name': 'DezirClip-MyGo_b', 'tag': 'v0.4.0'}}
        fixture = {'packages': [pair]}
        for manager in ('dpkg', 'rpm', 'pacman'):
            self.assertNotIn('webkit', transaction_dependencies(manager, fixture))
        pair['previous']['tag'] = 'v0.3.3'
        for manager in ('dpkg', 'rpm'):
            self.assertIn('webkit', transaction_dependencies(manager, fixture))
        self.assertNotIn('webkit', transaction_dependencies('pacman', fixture))

    def test_native_runtime_has_no_webview_driver_or_webkit_environment(self):
        from release_linux_runtime import sandbox
        for driver in (None, Path('/legacy-driver')):
            with tempfile.TemporaryDirectory() as directory:
                result = Path(directory)
                (result / 'archive-0').mkdir()
                (result / 'archive-0/runtime.json').write_text('{"checked":true}', encoding='utf-8')
                with patch('release_linux_runtime.run') as run, patch('os.readlink', return_value='fixture'):
                    self.assertEqual(sandbox(Path('/archives'), result, driver, Path('/bsdtar'), 0), {'checked': True})
                args = run.call_args.args[0]
                self.assertEqual('/tools/WebKitWebDriver' in args, driver is not None)
                self.assertEqual(any('WEBKIT' in str(arg) for arg in args), driver is not None)


    def test_rpm_naming_matches_bundle_rpm_for_supported_releases(self):
        for version, expected in [
            ('0.2.0-alpha.3', ('0.2.0', '0.alpha.3')),
            ('0.2.0-alpha.2', ('0.2.0', '0.alpha.2')),
            ('1.2.3-beta.10+build.4', ('1.2.3', '0.beta.10')),
            ('1.2.3-rc.0', ('1.2.3', '0.rc.0')),
            ('0.2.0-rc1', ('0.2.0', '0.rc1')),
            ('1.2.3', ('1.2.3', '1')),
            ('1.2.3+build.4', ('1.2.3', '1')),
        ]:
            with self.subTest(version=version):
                self.assertEqual(rpm_parts(version), expected)

    def test_unsupported_or_noncanonical_versions_are_rejected(self):
        for version in (None, True, 123, '', 'v0.2.0-alpha.3', '01.2.3', '1.02.3', '1.2.03',
                        '1.2.3-alpha.03', '1.2.3-dev.1', '1.2.3-alpha', '1.2.3-alpha.1\n',
                        '1.2.3+', '1.2.3+bad..metadata', '1.2.3-rc.1+bad_name'):
            with self.subTest(version=version), self.assertRaises(ValueError):
                rpm_parts(version)

    def test_version_only_comes_from_the_requested_checkout(self):
        with tempfile.TemporaryDirectory(prefix='dezirclip-version-test-') as temp:
            root = Path(temp)
            (root / 'package.json').write_text(json.dumps({'version': '0.2.0-alpha.3'}), encoding='utf-8')
            with patch.dict(os.environ, {'DZC_RELEASE_VERSION': '0.2.0-alpha.2',
                                         'GITHUB_REF_NAME': 'v0.2.0-alpha.2'}):
                self.assertEqual(release_version(root), '0.2.0-alpha.3')

    def test_missing_or_invalid_manifest_version_fails_closed(self):
        with tempfile.TemporaryDirectory(prefix='dezirclip-version-test-') as temp:
            root = Path(temp)
            with self.assertRaises(FileNotFoundError):
                release_version(root)
            for package in ({}, {'version': True}, {'version': '0.2.0-alpha.03'}, []):
                (root / 'package.json').write_text(json.dumps(package), encoding='utf-8')
                with self.subTest(package=package), self.assertRaises(ValueError):
                    release_version(root)


if __name__ == '__main__':
    unittest.main()
