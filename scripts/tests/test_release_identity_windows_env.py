"""Pure private-path contracts; no Windows KnownFolder API or product executes."""
import ctypes
import os
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import Mock, patch
from uuid import UUID

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import release_identity_packages as packages
import release_identity_windows_paths as paths


class WindowsPrivatePathTests(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory(prefix='dzc-windows-paths-pure-')
        self.root = Path(self.temporary.name).resolve()
        self.assertEqual(self.root.parent, Path(tempfile.gettempdir()).resolve())
        self.addCleanup(self.temporary.cleanup)
        self.logs = self.root / 'asset-1'
        self.environment = {'SYSTEMROOT': 'synthetic-system-root', 'PATH': 'synthetic-path',
                            'GITHUB_ACTIONS': 'true', 'RUNNER_ENVIRONMENT': 'github-hosted',
                            'GITHUB_REPOSITORY': 'qiyuanhuakai/dezirclip', 'RUNNER_TEMP': str(self.root),
                            'GITHUB_SHA': '1' * 40, 'GITHUB_RUN_ID': '12345', 'GITHUB_RUN_ATTEMPT': '2',
                            'DZC_RELEASE_RECOVERY': '1', 'DZC_RELEASE_TOOLING_SOURCE': '1' * 40}

    def build_environment(self, values=None):
        with patch.dict(packages.os.environ, values or self.environment, clear=True):
            return packages.windows_environment(self.logs)

    def test_profile_layout_aligns_appdata_local_and_database_with_private_home(self):
        environment = self.build_environment()
        home = self.logs / 'profile/home'
        expected = paths.profile_layout(self.logs / 'profile')
        self.assertEqual(Path(environment['USERPROFILE']), home)
        self.assertEqual(Path(environment['HOME']), home)
        self.assertEqual(Path(environment['APPDATA']), home / 'AppData/Roaming')
        self.assertEqual(Path(environment['LOCALAPPDATA']), home / 'AppData/Local')
        self.assertEqual(Path(environment['TEMP']), home / 'AppData/Local/Temp')
        self.assertEqual(environment['TEMP'], environment['TMP'])
        self.assertEqual(Path(environment['DEZIRCLIP_DB_PATH']).parent, expected['APPDATA'] / 'io.github.qiyuanhuakai.dezirclip')
        for value in expected.values():
            self.assertTrue(value.is_dir())
            self.assertTrue(value.resolve().is_relative_to(self.logs / 'profile'))

    def test_only_actual_non_sensitive_runner_context_is_forwarded(self):
        inherited = {**self.environment, 'GH_TOKEN': 'synthetic-token', 'GITHUB_TOKEN': 'synthetic-token',
                     'ACTIONS_RUNTIME_TOKEN': 'synthetic-token', 'TAURI_SIGNING_PRIVATE_KEY': 'synthetic-private',
                     'GITHUB_EVENT_NAME': 'workflow_dispatch',
                     'GITHUB_WORKFLOW_REF': 'qiyuanhuakai/dezirclip/.github/workflows/release.yml@refs/heads/master'}
        environment = self.build_environment(inherited)
        for name in ['GITHUB_SHA', 'GITHUB_RUN_ID', 'GITHUB_RUN_ATTEMPT', 'GITHUB_EVENT_NAME', 'GITHUB_WORKFLOW_REF',
                     'DZC_RELEASE_RECOVERY', 'DZC_RELEASE_TOOLING_SOURCE']:
            self.assertEqual(environment[name], inherited[name])
        for name in ['GH_TOKEN', 'GITHUB_TOKEN', 'ACTIONS_RUNTIME_TOKEN', 'TAURI_SIGNING_PRIVATE_KEY']:
            self.assertNotIn(name, environment)
        environment = self.build_environment({'SYSTEMROOT': 'synthetic', 'GITHUB_ACTIONS': 'false', 'RUNNER_ENVIRONMENT': 'local'})
        self.assertEqual(environment['GITHUB_ACTIONS'], 'false')
        self.assertEqual(environment['RUNNER_ENVIRONMENT'], 'local')
        self.assertNotIn('GITHUB_REPOSITORY', environment)

    def test_synthetic_runtime_results_require_real_success_existing_owned_exact_path(self):
        self.build_environment()
        profile = self.logs / 'profile'
        expected = paths.profile_layout(profile)['APPDATA']
        result = paths.assess_folder('roaming', {'hresult': 0, 'runtime_path': str(expected)}, expected, profile)
        self.assertEqual(result['status'], 'passed')
        self.assertEqual((result['exists'], result['owned'], result['matches_expected']), (True, True, True))
        for observation in [{'hresult': -2147024894, 'hresult_hex': '0x80070002', 'runtime_path': None},
                            {'hresult': 0, 'runtime_path': str(self.root)},
                            {'hresult': 0, 'runtime_path': str(expected / 'missing')}]:
            result = paths.assess_folder('roaming', observation, expected, profile)
            self.assertEqual(result['status'], 'failed')
            self.assertEqual(result['runtime_path'], observation['runtime_path'])
        self.assertFalse((expected / 'missing').exists())

    def test_pure_hosted_prefix_and_owned_path_checks_refuse_other_contexts(self):
        paths.assert_disposable_windows('win32', self.environment)
        for platform, values in [('linux', self.environment), ('win32', {**self.environment, 'GITHUB_ACTIONS': 'false'}),
                                 ('win32', {**self.environment, 'RUNNER_ENVIRONMENT': 'self-hosted'}),
                                 ('win32', {**self.environment, 'GITHUB_REPOSITORY': 'other/repository'})]:
            with self.assertRaises(ValueError):
                paths.assert_disposable_windows(platform, values)
        self.assertEqual(paths.owned(self.logs, self.environment), self.logs)
        with self.assertRaises(ValueError):
            paths.owned(self.root.parent / 'outside-synthetic-fixture', self.environment)

    def test_known_folder_query_rejects_unauthorized_context_before_loading_native_api(self):
        identifier, _ = paths.FOLDERS['roaming']
        with patch.object(ctypes, 'WinDLL', create=True) as load:
            for platform, changed in (
                ('linux', {}), ('win32', {'GITHUB_ACTIONS': 'false'}),
                ('win32', {'RUNNER_ENVIRONMENT': 'self-hosted'}),
                ('win32', {'GITHUB_REPOSITORY': 'other/repository'}),
            ):
                with (self.subTest(platform=platform, changed=changed), patch.object(sys, 'platform', platform),
                      patch.dict(os.environ, self.environment | changed, clear=True),
                      self.assertRaisesRegex(ValueError, 'actual disposable Windows runner')):
                    paths.query_known_folder(identifier)
            load.assert_not_called()

    def test_known_folder_query_reads_exact_guid_without_creation_and_frees_native_buffer(self):
        identifier, _ = paths.FOLDERS['roaming']
        expected = str(self.root / 'synthetic-roaming')
        buffer = ctypes.create_unicode_buffer(expected)
        address = ctypes.addressof(buffer)
        for hresult, reported_path in ((0, expected), (-2147024894, None)):
            shell, ole = Mock(), Mock()

            def get_folder(guid, flags, token, output):
                self.assertEqual(bytes(guid._obj), UUID(identifier).bytes_le)
                self.assertEqual(flags, 0)
                self.assertIsNone(token)
                output._obj.value = address
                return hresult

            shell.SHGetKnownFolderPath.side_effect = get_folder
            with (self.subTest(hresult=hresult), patch.object(sys, 'platform', 'win32'),
                  patch.dict(os.environ, self.environment, clear=True),
                  patch.dict(sys.modules, {'winreg': None}),
                  patch.object(ctypes, 'WinDLL', side_effect=[shell, ole], create=True) as load):
                actual = paths.query_known_folder(identifier)
                self.assertEqual(actual, {'hresult': hresult, 'hresult_hex': f'0x{hresult & 0xffffffff:08x}',
                                          'flags': 0, 'runtime_path': reported_path})
                self.assertEqual([record.args[0] for record in load.call_args_list], ['shell32', 'ole32'])
                self.assertEqual([record[0] for record in shell.mock_calls], ['SHGetKnownFolderPath'])
                self.assertEqual([record[0] for record in ole.mock_calls], ['CoTaskMemFree'])
                self.assertEqual(ole.CoTaskMemFree.call_args.args[0].value, address)


if __name__ == '__main__':
    unittest.main()
