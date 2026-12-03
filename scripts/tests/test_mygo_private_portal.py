import runpy
import unittest
from unittest.mock import patch
from pathlib import Path


fixture = runpy.run_path(str(Path(__file__).with_name('mygo-desktop-x11.py')))
mounted = fixture['private_desktop_mounts']


class PrivatePortalTests(unittest.TestCase):
    def setUp(self):
        self.home = Path('/tmp/dzc-mygo-private fixture')

    def mount(self, path, kind='fuse.portal'):
        escaped = str(path).replace(' ', r'\040')
        return f'7 5 0:6 / {escaped} rw,nosuid,nodev - {kind} portal rw'

    def test_only_the_exact_private_mounts_are_selected(self):
        unrelated = self.mount(Path('/run/user/1000/doc'))
        sibling = self.mount(self.home / 'runtime/doc-other')
        portal = self.home / 'runtime/doc'
        gvfs = self.home / 'runtime/gvfs'
        self.assertFalse(mounted(self.home, unrelated + '\n' + sibling))
        self.assertEqual(mounted(self.home, '\n'.join([
            unrelated, sibling, self.mount(portal), self.mount(gvfs, 'fuse.gvfsd-fuse'),
        ])), [portal, gvfs])

    def test_non_portal_filesystems_are_rejected(self):
        with self.assertRaisesRegex(RuntimeError, 'Unexpected filesystem'):
            mounted(self.home, self.mount(self.home / 'runtime/doc', 'ext4'))

    def test_absent_mount_needs_no_unmount(self):
        self.assertFalse(mounted(self.home, ''))

    def test_context_detaches_only_its_mounts_before_removing_profile(self):
        remaining = {}
        detached = []

        def read_mounts(path):
            self.assertEqual(path, Path('/proc/self/mountinfo'))
            unrelated = self.mount(Path('/run/user/1000/gvfs'), 'fuse.gvfsd-fuse')
            return '\n'.join([unrelated, *(self.mount(point, kind) for point, kind in remaining.items())])

        def detach(command, **options):
            self.assertEqual(command[:3], ['fixture-fusermount', '-u', '-z'])
            mount = Path(command[3])
            self.assertEqual(options['timeout'], 10)
            self.assertTrue(mount.parent.is_dir())
            self.assertIn(mount, remaining)
            remaining.pop(mount)
            detached.append(mount)
            return fixture['subprocess'].CompletedProcess(command, 0, '', '')

        with patch.object(Path, 'read_text', autospec=True, side_effect=read_mounts), \
                patch.object(fixture['shutil'], 'which', return_value='fixture-fusermount'), \
                patch.object(fixture['subprocess'], 'run', side_effect=detach) as run:
            with self.assertRaisesRegex(ValueError, 'original test failure'):
                with fixture['private_desktop_directory']() as path:
                    home = Path(path).resolve(strict=True)
                    (home / 'runtime').mkdir()
                    remaining.update({home / 'runtime/doc': 'fuse.portal', home / 'runtime/gvfs': 'fuse.gvfsd-fuse'})
                    raise ValueError('original test failure')
            self.assertEqual(run.call_count, 2)
        self.assertEqual(detached, [home / 'runtime/doc', home / 'runtime/gvfs'])
        self.assertFalse(home.exists())


if __name__ == '__main__':
    unittest.main()
