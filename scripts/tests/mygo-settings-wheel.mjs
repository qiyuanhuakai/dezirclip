// Reproduce a Windows frame queued before the next mouse-wheel notch.
// Only the virtual input clock in MyGo's Tester is changed. The scroll
// engine, shipped module copy and user's Go cache are left untouched.
import { spawnSync } from 'node:child_process';
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = fileURLToPath(new URL('../../', import.meta.url));
const proofPath = join(root, 'artifacts/dzc-desktop/x86_64-pc-windows-msvc/dzc-desktop.exe.proof.json');
function builtModule() {
  const proof = JSON.parse(readFileSync(proofPath, 'utf8'));
  const flag = proof.command.find(arg => arg.startsWith('-modfile='));
  if (!flag) throw new Error('Build the Windows MyGo desktop first');
  return flag.slice('-modfile='.length);
}

const mod = resolve(process.argv[2] || builtModule());
const input = join(dirname(mod), 'mygo/ui/tester_text.go');
const source = readFileSync(input, 'utf8');
const send = 't.e.event(platform.SurfaceEvent{Kind: platform.PointerScroll,';
if (source.split(send).length !== 2) throw new Error('Review the MyGo wheel test clock for this toolkit');
const temp = mkdtempSync(join(tmpdir(), 'dzc-wheel-'));
try {
  const tester = join(temp, 'tester_text.go');
  const overlay = join(temp, 'overlay.json');
  // Tester.Wheel renders at t.now + refresh. Deliver the input 6 ms later
  // than that queued timestamp, as a native display wait can do.
  writeFileSync(tester, source.replace(send, 't.h.clock = t.now.Add(refresh + 6_000_000)\n\t' + send));
  writeFileSync(overlay, JSON.stringify({ Replace: { [input]: tester } }));
  const name = 'TestSettingsAboutWheelReversesAtBothEnds';
  const result = spawnSync(process.env.DZC_GO || 'go', ['test', '-v', '-count=1', '-mod=readonly', '-modfile=' + mod,
    '-overlay=' + overlay, '-run', '^' + name + '$', './cmd/dzc-desktop'], {
    cwd: join(root, 'frontends/dzc-surface'), encoding: 'utf8', stdio: ['ignore', 'pipe', 'inherit'], windowsHide: true,
    env: { ...process.env, GOWORK: 'off', CGO_ENABLED: '0' },
  });
  if (result.error) throw result.error;
  process.stdout.write(result.stdout);
  if (result.status !== 0 || !result.stdout.includes('--- PASS: ' + name + ' (')) {
    throw new Error('The delayed-frame About wheel test must run and pass');
  }
} finally {
  rmSync(temp, { recursive: true, force: true });
}
