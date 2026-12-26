import { test } from 'node:test';
import assert from 'node:assert/strict';
import { imageUpdateInfo, verifyImageUpdate } from '../appimage-update.mjs';
import { expectedDesktopCandidateFiles } from '../updater-release.mjs';

test('standard AppImage updates follow the same architecture and release stream', () => {
  for (const [target, arch] of [['linux-x86_64', 'amd64'], ['linux-aarch64', 'aarch64']]) {
    const file = 'DezirClip-MyGo_0.3.3_' + arch + '.AppImage';
    const preview = file.replace('0.3.3', '0.4.0-rc.1');
    const legacy = file.replace('-MyGo', '');
    assert.equal(imageUpdateInfo(file, 'v0.3.3').info, 'gh-releases-zsync|qiyuanhuakai|dezirclip|latest|DezirClip-MyGo_*_' + arch + '.AppImage.zsync');
    assert.equal(imageUpdateInfo(legacy, 'v0.3.3').info, 'zsync|https://github.com/qiyuanhuakai/dezirclip/releases/download/v0.3.3/' + legacy + '.zsync');
    assert.equal(imageUpdateInfo(preview, 'v0.4.0-rc.1').info, 'zsync|https://github.com/qiyuanhuakai/dezirclip/releases/download/updater-channels/DezirClip-MyGo-preview-' + arch + '.AppImage.zsync');
    assert.throws(() => imageUpdateInfo(preview, 'v0.3.3'));
    assert.throws(() => imageUpdateInfo(file.replace(arch, '../x64'), 'v0.3.3'));
    assert.throws(() => verifyImageUpdate(file, 'v0.3.3', Buffer.alloc(4096), Buffer.alloc(64)));
    const names = tag => expectedDesktopCandidateFiles(tag, target).filter(name => name.endsWith('.zsync')).sort();
    assert.deepEqual(names('v0.3.2'), []);
    assert.deepEqual(names('v0.3.3'), [file + '.zsync', legacy + '.zsync'].sort());
  }
});
