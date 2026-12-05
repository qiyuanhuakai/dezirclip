import assert from 'node:assert/strict';
import test from 'node:test';
import { mainWebviewTargets, managedDesktopVersion, validateNativeGuiVersion } from '../release-windows-desktop.mjs';

test('native GUI bridge binds the managed release or a debug installer label to the verified CLI version', () => {
  for (const expectedVersion of new Set([managedDesktopVersion, '0.2.0-alpha.1', '0.2.0-alpha.2'])) {
    assert.doesNotThrow(() => validateNativeGuiVersion(expectedVersion, { component_version: expectedVersion }));
    assert.throws(() => validateNativeGuiVersion(expectedVersion, { component_version: '0.0.0' }), /verified packaged CLI/);
    assert.throws(() => validateNativeGuiVersion(expectedVersion, null), /verified packaged CLI/);
  }
  for (const unexpected of [null, 3, '', 'vv' + managedDesktopVersion, managedDesktopVersion + '-unmanaged']) {
    assert.throws(() => validateNativeGuiVersion(unexpected, { component_version: unexpected }), /managed release/);
  }
});

const page = url => ({ type: 'page', url, webSocketDebuggerUrl: 'ws://127.0.0.1:12345/devtools/page/synthetic' });

test('Desktop discovery identifies main application targets among auxiliary WebViews', () => {
  const main = page('http://tauri.localhost/index.html');
  const auxiliary = [page('http://tauri.localhost/?window=quick-paste'),
    page('http://tauri.localhost/?window=region-select'), page('http://tauri.localhost/region-select.html?instance=42')];
  assert.deepEqual(mainWebviewTargets([...auxiliary, main]), [main]);
  assert.deepEqual(mainWebviewTargets(auxiliary), []);
  assert.equal(mainWebviewTargets([main, { ...main }]).length, 2);
  assert.equal(mainWebviewTargets([page('tauri://localhost/')]).length, 1);
});

test('Desktop discovery rejects foreign pages, query windows and malformed target lists', () => {
  const bad = ['https://example.invalid/', 'http://tauri.localhost.example.invalid/', 'http://tauri.localhost@example.invalid/',
    'http://user:password@tauri.localhost/', 'tauri://other/', 'http://tauri.localhost/?window=',
    'http://tauri.localhost/?%77indow=auxiliary', 'not a URL'];
  assert.deepEqual(mainWebviewTargets(bad.map(page)), []);
  assert.deepEqual(mainWebviewTargets([null, {}, { ...page('http://tauri.localhost/'), type: 'worker' },
    { ...page('http://tauri.localhost/'), webSocketDebuggerUrl: '' }]), []);
  for (const value of [null, {}, Array(257).fill(null)]) {
    assert.throws(() => mainWebviewTargets(value), /bounded Desktop target list/);
  }
});
