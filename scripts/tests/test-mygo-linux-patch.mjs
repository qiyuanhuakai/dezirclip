import { execFileSync } from 'node:child_process';
import { mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { prepareMyGoPatch } from '../mygo-surface-patch.mjs';

// Exercise the Go methods produced by the same patcher as the desktop build.
// The overlay keeps test code out of both the dependency cache and the package.
if (process.platform !== 'linux') throw new Error('Run the GTK regression tests on Linux');
const moduleRoot = fileURLToPath(new URL('../../frontends/dzc-surface/', import.meta.url));
const fixture = fileURLToPath(new URL('./fixtures/mygo-linux/placement_focus_test.go', import.meta.url));
const outputRoot = mkdtempSync(join(tmpdir(), 'dzc-gtk-test-'));
const env = { ...process.env, GOWORK: 'off', CGO_ENABLED: '0' };
try {
  const patch = prepareMyGoPatch({ run: execFileSync, go: 'go', moduleRoot, outputRoot, env });
  const overlay = join(outputRoot, 'overlay.json');
  const virtual = join(patch.patchedModule, 'internal/linux/dzc_regression_test.go');
  writeFileSync(overlay, JSON.stringify({ Replace: { [virtual]: fixture } }));
  execFileSync('go', [
    'test', '-count=1', '-v', '-run', '^TestDezirClip',
    '-tags=mygo_noinspector,mygo_nodownload', '-overlay', overlay, './internal/linux',
  ], { cwd: patch.patchedModule, env, stdio: 'inherit' });
  patch.verifyUnchanged();
} finally {
  rmSync(outputRoot, { recursive: true, force: true });
}
