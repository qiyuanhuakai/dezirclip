import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { createHash, randomUUID } from 'node:crypto';
import { closeSync, existsSync, fsyncSync, lstatSync, mkdirSync, openSync, readFileSync, realpathSync, writeSync } from 'node:fs';
import { createServer } from 'node:net';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import { Bridge, completedCommand, mainBridgeReady, settingWriteArgs, validateCiContext, validateDesktopIdentity } from './native-windows-surface-common.mjs';
import { mainWebviewTargets } from '../release-windows-desktop.mjs';
import { trackManagedChild, within, finalizeManagedChild, stopManagedChild, exitFailedController } from './native-windows-lifecycle.mjs';
import { desktopExitVerdict } from './native-windows-crash-events.mjs';

const repository = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../..');
const sha = bytes => createHash('sha256').update(bytes).digest('hex');
const normalized = value => path.resolve(value.replace(/^\\\\\?\\/, '')).toLowerCase();
const json = file => JSON.parse(readFileSync(file, 'utf8').replace(/^\uFEFF/, ''));
const delay = ms => new Promise(resolve => setTimeout(resolve, ms));
function regular(file) {
  const info = lstatSync(file); assert(info.isFile() && !info.isSymbolicLink());
  return { bytes: info.size, sha256: sha(readFileSync(file)) };
}
function owned(value, boundary) {
  const result = path.resolve(value), relative = path.relative(boundary, result);
  assert(relative && relative !== '..' && !relative.startsWith('..' + path.sep) && !path.isAbsolute(relative));
  for (let current = result; ; current = path.dirname(current)) {
    if (existsSync(current)) {
      assert(!lstatSync(current).isSymbolicLink(), 'Private fixture cannot cross a reparse point');
      assert.equal(normalized(realpathSync(current)), normalized(current));
    }
    if (normalized(current) === normalized(boundary)) break;
  }
  return result;
}
function save(file, value) {
  const bytes = Buffer.from(JSON.stringify(value, null, 2) + '\n'), fd = openSync(file, 'wx');
  try { writeSync(fd, bytes); fsyncSync(fd); } finally { closeSync(fd); }
  assert(readFileSync(file).equals(bytes)); return { path: file, bytes: bytes.length, sha256: sha(bytes) };
}
function copy(source, destination) {
  const receipt = regular(source), fd = openSync(destination, 'wx');
  try { writeSync(fd, readFileSync(source)); fsyncSync(fd); } finally { closeSync(fd); }
  assert.deepEqual(regular(destination), receipt); return { source: path.resolve(source), path: destination, ...receipt };
}
function environment(root) {
  const blocked = /^(?:GH_|GITHUB_|ACTIONS_|GIT_|TAURI_SIGNING_|SIGNING_|DZC_|DEZIRCLIP_|WEBVIEW2_|RUST|CARGO_|PYTHON)/i;
  const env = Object.fromEntries(Object.entries(process.env).filter(([key]) => !blocked.test(key)));
  const home = path.join(root, 'environment');
  for (const directory of ['AppData/Roaming', 'AppData/Local', 'temp']) mkdirSync(path.join(home, directory), { recursive: true });
  Object.assign(env, { HOME: home, USERPROFILE: home, APPDATA: path.join(home, 'AppData/Roaming'),
    LOCALAPPDATA: path.join(home, 'AppData/Local'), TEMP: path.join(home, 'temp'), TMP: path.join(home, 'temp'),
    DEZIRCLIP_DB_PATH: path.join(root, 'profile/clipboard.db'), PYTHONNOUSERSITE: '1', PYTHONDONTWRITEBYTECODE: '1' });
  for (const key of ['GITHUB_ACTIONS', 'RUNNER_ENVIRONMENT', 'GITHUB_REPOSITORY', 'GITHUB_SHA', 'GITHUB_RUN_ID', 'GITHUB_RUN_ATTEMPT', 'GITHUB_EVENT_NAME', 'RUNNER_TEMP']) env[key] = process.env[key];
  return env;
}
class Managed {
  constructor(executable, argv, root, label, env, channel = false) {
    this.root = root; this.label = label; this.stdout = Buffer.alloc(0); this.stderr = Buffer.alloc(0);
    this.pending = new Map(); this.sequence = 0; this.line = ''; this.overflow = false;
    this.files = ['stdout', 'stderr'].map(stream => openSync(path.join(root, label + '.' + stream + '.log'), 'wx'));
    this.child = spawn(executable, argv, { cwd: repository, env, windowsHide: true, stdio: ['pipe', 'pipe', 'pipe'] });
    this.record = { executable, argv, pid: this.child.pid ?? null, started_at: new Date().toISOString() };
    this.ready = new Promise((resolve, reject) => { this.onReady = resolve; this.rejectReady = reject; });
    this.ready.catch(() => {});
    this.closed = trackManagedChild(this.child, this.record, () => {
      const operations = [...this.pending.values()].map(request => request.operation);
      this.cancelPending(new Error(`${this.label} closed while waiting for ${operations.join(', ') || 'startup'}`));
      if (this.finishRequested) { try { this.finish(); } catch (error) { this.error = String(error); this.record.log_finalization_error = String(error); } }
    }, undefined,
      error => { this.error = String(error); this.cancelPending(error); });
    this.child.once('error', error => { this.error = String(error); this.cancelPending(error); });
    for (const [index, stream] of ['stdout', 'stderr'].entries()) this.child[stream].on('data', chunk => {
      if (this[stream].length + chunk.length > 4 * 1024 * 1024) { this.overflow = true; this.cancelPending(new Error('Raw log bound exceeded')); return; }
      this[stream] = Buffer.concat([this[stream], chunk]);
      try { writeSync(this.files[index], chunk); }
      catch (error) { this.error = String(error); this.record.log_error = String(error); this.cancelPending(error); return; }
      if (channel && stream === 'stdout') {
        this.line += chunk.toString('utf8');
        while (this.line.includes('\n')) {
          const at = this.line.indexOf('\n'), raw = this.line.slice(0, at); this.line = this.line.slice(at + 1);
          let value;
          try { value = JSON.parse(raw); } catch (error) { this.cancelPending(error); continue; }
          if (value.event === 'ready') this.onReady(value);
          const pending = this.pending.get(value.id);
          if (pending) { this.pending.delete(value.id); clearTimeout(pending.timer); value.error ? pending.reject(new Error(value.error)) : pending.resolve(value.value); }
        }
      }
    });
  }
  request(operation, args = {}, milliseconds = 20000) {
    assert(!this.overflow && !this.error && !this.record.process_exit.observed && !this.record.closed_at, 'Original channel unavailable');
    const id = ++this.sequence;
    return new Promise((resolve, reject) => {
      const timer = setTimeout(() => { this.pending.delete(id); reject(new Error('Service gate request deadline: ' + operation)); }, milliseconds);
      this.pending.set(id, { operation, resolve, reject, timer });
      this.child.stdin.write(JSON.stringify({ id, operation, ...args }) + '\n');
    });
  }
  cancelPending(error) {
    this.rejectReady(error);
    for (const pending of this.pending.values()) { clearTimeout(pending.timer); pending.reject(error); }
    this.pending.clear();
  }
  finish() {
    if (!this.record.closed_at && !this.record.teardown?.stdio_detached) { this.finishRequested = true; return; }
    if (!this.finished) {
      this.finished = true;
      for (const fd of this.files) { fsyncSync(fd); closeSync(fd); }
      save(path.join(this.root, this.label + '.process.json'), { ...this.record, overflow: this.overflow,
        stdout: regular(path.join(this.root, this.label + '.stdout.log')), stderr: regular(path.join(this.root, this.label + '.stderr.log')) });
    }
  }
}
export function assertNoFixtureInput(before, after) {
  const labels = ['correct_original_target', 'stale_original_target_refused', 'generated_held_target_refused'];
  assert(Number.isSafeInteger(before.observation_epoch) && before.observation_epoch >= 1 && before.observation_epoch <= 3);
  assert.equal(before.observation_label, labels[before.observation_epoch - 1]);
  assert.equal(after.observation_epoch, before.observation_epoch); assert.equal(after.observation_label, before.observation_label);
  assert.deepEqual(after.target, before.target); assert.equal(after.target_text, before.target_text);
  assert.deepEqual(after.alternate, before.alternate);
  assert.equal(after.alternate_edit_hwnd, before.alternate_edit_hwnd);
  assert.equal(after.alternate_text, before.alternate_text); assert.deepEqual(after.callback_errors, []);
  assert(before.focus.messages.length < 64 && after.focus.messages.length < 64, 'Fixture message ring overflow');
  assert.deepEqual(after.focus.messages.slice(0, before.focus.messages.length), before.focus.messages, 'Original message prefix changed');
  const extra = after.focus.messages.slice(before.focus.messages.length);
  assert(!extra.some(message => [0x100, 0x101, 0x104, 0x105, 0x302].includes(message.message)), 'Rejected paste inserted fixture input');
  assert(!extra.some(message => ['target', 'target-edit'].includes(message.role)
    && (message.message === 7 || message.message === 6 && (message.wparam & 0xffff) !== 0)), 'Rejected paste reactivated original target A');
  assert.equal(after.focus.foreground_hwnd, before.focus.foreground_hwnd, 'Rejected paste stole foreground');
  return { new_messages: extra, fixture_input_messages: 0 };
}
function validateRole(info, role, expected) {
  for (const field of ['component_version', 'source_revision', 'source_state', 'build_id', 'target', 'database_schema_version', 'protocol_version']) assert.deepEqual(info[field], expected[field]);
  assert.equal(info.component, role); assert.equal(info.metadata_version, 1);
  const names = ['dzc-core', 'dzc-platform', 'dzc-protocol', 'dzc-host', ...(role === 'service' ? ['dzc-service'] : [])];
  assert.deepEqual(info.linked_components.map(item => [item.component, item.version]).sort(), names.map(name => [name, expected.component_version]).sort());
}
export async function pollRead(label, read, milliseconds = 12000, now = () => performance.now(), sleep = delay, bound = within) {
  const deadline = now() + milliseconds;
  while (now() < deadline) {
    const remaining = deadline - now();
    if (remaining <= 0) break;
    const result = await bound(Promise.resolve().then(() => read(remaining)), remaining, label + ' read deadline');
    if (now() >= deadline) break;
    if (result) return result;
    await sleep(Math.min(30, deadline - now()));
  }
  throw new Error(label + ' timed out');
}
async function port() {
  const server = createServer(); await new Promise((resolve, reject) => { server.once('error', reject); server.listen(0, '127.0.0.1', resolve); });
  const value = server.address().port; await new Promise(resolve => server.close(resolve)); assert(value >= 1024); return value;
}
export function startupBudget(deadline, maximum = Infinity, now = () => performance.now()) {
  const remaining = deadline - now();
  assert(Number.isFinite(remaining) && remaining > 0, 'Service startup shared deadline expired');
  return Math.min(maximum, remaining);
}

export function startStartupChild(deadline, create, retain, now = () => performance.now()) {
  startupBudget(deadline, Infinity, now);
  const child = create();
  retain(child);
  startupBudget(deadline, Infinity, now);
  return child;
}

export async function reserveStartupPort(deadline, reserve = port, now = () => performance.now()) {
  const remaining = startupBudget(deadline, Infinity, now);
  const result = await within(reserve(), remaining, 'Private port allocation deadline');
  startupBudget(deadline, Infinity, now);
  return result;
}
export function exactHostUnavailable(error) {
  try {
    const details = JSON.parse(error.message);
    return details.exception?.type === 'string' && details.exception.value === 'ClipboardHostUnavailable';
  } catch { return false; }
}
export function clipboardProducerProof(original) {
  assert(Number.isSafeInteger(original.child.pid) && original.child.pid > 0);
  assert.equal(original.record.pid, original.child.pid, 'Clipboard producer original PID changed');
  assert.equal(original.record.process_exit?.observed, true, 'Original clipboard producer exit unconfirmed');
  assert.equal(original.record.stdio_close?.observed, true, 'Original clipboard producer stdio close unconfirmed');
  assert(original.record.closed_at, 'Original clipboard producer close unconfirmed');
  return { pid: original.child.pid, process_exit: { ...original.record.process_exit }, stdio_close: { ...original.record.stdio_close } };
}
export function validateServiceIntentHost(value, expected, allowStartupAdvance = false) {
  assert.equal(value?.mode, 'service', 'Desktop must never fall back to Embedded');
  assert.equal(value.capture_owner, false);
  assert.equal(typeof expected?.service_instance_id, 'string'); assert(expected.service_instance_id.length > 0);
  assert.equal(value.state?.service_instance_id, expected.service_instance_id, 'Original Service instance changed');
  const epoch = value.state?.privacy_epoch;
  assert(Number.isSafeInteger(epoch) && epoch >= 0, 'Invalid Service privacy epoch');
  assert(Number.isSafeInteger(expected.privacy_epoch) && expected.privacy_epoch >= 0, 'Invalid original Service privacy epoch');
  assert(allowStartupAdvance ? epoch >= expected.privacy_epoch : epoch === expected.privacy_epoch, 'Original Service epoch changed');
  assert.equal(value.privacy?.active, false, 'Private Service fixture unexpectedly entered privacy mode');
  assert.equal(value.privacy.privacy_epoch, epoch, 'Service privacy state disagrees with runtime state');
  return value;
}
export async function freezeStartupIntent(readHost, freeze, initial, deadline, observations, now = () => performance.now()) {
  const observe = async (stage, read) => {
    const item = { stage, started_monotonic_ms: now() }; observations.push(item);
    try { item.response = await read(startupBudget(deadline, 20000, now)); startupBudget(deadline, Infinity, now); return item.response; }
    catch (error) { item.error = String(error.stack ?? error); throw error; }
    finally { item.completed_monotonic_ms = now(); }
  };
  const before = validateServiceIntentHost(await observe('desktop-before-startup-baseline', readHost), initial, true);
  const frozen = await observe('freeze-startup-baseline', remaining => freeze(before.state, remaining));
  assert.equal(frozen.immutable, true); assert.equal(frozen.same_connection_capability_rechecked, true);
  validateServiceIntentHost(frozen.status, before.state);
  for (const state of [frozen.state, frozen.health]) {
    assert.equal(state?.service_instance_id, before.state.service_instance_id, 'Frozen Service instance mismatch');
    assert.equal(state?.privacy_epoch, before.state.privacy_epoch, 'Frozen Service epoch mismatch');
  }
  validateServiceIntentHost(await observe('desktop-after-startup-baseline', readHost), frozen.state);
  return Object.freeze({ service_instance_id: frozen.state.service_instance_id, privacy_epoch: frozen.state.privacy_epoch });
}
export async function qualifyServiceHost(read, expected, deadline, observations, now = () => performance.now(), sleep = delay, bound = within) {
  const result = await pollRead('Desktop Service Host readiness', async () => {
    const started = now(), budget = startupBudget(deadline, 20000, now);
    const item = { stage: 'desktop-service-host-readiness', started_monotonic_ms: started, remaining_ms: budget };
    let value;
    try { value = await read(budget); }
    catch (error) {
      item.error = String(error.message ?? error); item.completed_monotonic_ms = now(); observations.push(item);
      startupBudget(deadline, Infinity, now);
      if (exactHostUnavailable(error)) return null;
      throw error;
    }
    item.response = value; item.completed_monotonic_ms = now(); observations.push(item);
    startupBudget(deadline, Infinity, now);
    return validateServiceIntentHost(value, expected, true);
  }, startupBudget(deadline, Infinity, now), now, sleep, bound);
  startupBudget(deadline, Infinity, now); return result;
}
export class ServiceStartupBridge extends Bridge {
  async connect(port, observations, deadline, {
    now = () => performance.now(), request = fetch, openSocket = address => new WebSocket(address),
  } = {}) {
    const remaining = maximum => startupBudget(deadline, maximum, now);
    const readUntil = async (label, read) => {
      const value = await pollRead(label, read, remaining(), now);
      remaining();
      return value;
    };
    const target = await readUntil('Private main WebView', async () => {
      const item = { stage: 'service-CDP-discovery', started_monotonic_ms: now() };
      try {
        const response = await request(`http://127.0.0.1:${port}/json/list`, {
          signal: AbortSignal.timeout(Math.max(1, Math.floor(remaining(1500)))) });
        assert.equal(response.status, 200);
        const targets = await response.json(); remaining();
        item.targets = targets;
        const matching = mainWebviewTargets(targets); assert(matching.length <= 1, 'Multiple main WebViews');
        return matching[0] ?? null;
      } catch (error) {
        item.error = String(error.message ?? error); remaining();
        // Discovery has no product operation or Host decision to replay.
        if (error instanceof TypeError && error.message === 'fetch failed' || error.name === 'TimeoutError') return null;
        throw error;
      } finally { item.completed_monotonic_ms = now(); observations.push(item); }
    });
    const address = new URL(target.webSocketDebuggerUrl);
    assert.equal(address.protocol, 'ws:'); assert(['127.0.0.1', 'localhost', '[::1]'].includes(address.hostname));
    assert.equal(Number(address.port), port); remaining();
    this.pending = new Map(); this.sequence = 0;
    this.socket = openSocket(address);
    this.closed = new Promise(resolve => this.socket.addEventListener('close', resolve, { once: true }));
    this.socket.addEventListener('message', event => {
      try {
        const response = JSON.parse(event.data), pending = this.pending.get(response.id);
        if (pending) { this.pending.delete(response.id); clearTimeout(pending.timeout); response.error ? pending.reject(new Error(JSON.stringify(response.error))) : pending.resolve(response.result); }
      } catch (error) {
        this.startupError = error;
        for (const pending of this.pending.values()) { clearTimeout(pending.timeout); pending.reject(error); }
        this.pending.clear(); this.socket.close();
      }
    });
    this.socket.addEventListener('close', () => {
      for (const pending of this.pending.values()) { clearTimeout(pending.timeout); pending.reject(new Error('Service CDP closed')); }
      this.pending.clear();
    });
    const openBudget = remaining(10000);
    await within(new Promise((resolve, reject) => {
      this.socket.addEventListener('open', resolve, { once: true });
      this.socket.addEventListener('error', () => reject(new Error('Service CDP connection failed')), { once: true });
    }), openBudget, 'Service CDP connection deadline');
    let attempts = 0;
    await readUntil('Actual main Tauri IPC', async () => {
      assert(++attempts <= 384); if (this.startupError) throw this.startupError;
      const item = { stage: 'service-CDP-IPC-readiness', started_monotonic_ms: now() };
      try {
        const value = await this.command('Runtime.evaluate', {
          expression: '({href:location.href,ready_state:document.readyState,invoke_type:typeof window.__TAURI_INTERNALS__?.invoke})', returnByValue: true,
        }, remaining(2000));
        remaining(); assert(!value.exceptionDetails); item.snapshot = value.result?.value;
        return mainBridgeReady(item.snapshot) ? item.snapshot : null;
      } catch (error) { item.error = String(error.message ?? error); throw error; }
      finally { item.completed_monotonic_ms = now(); observations.push(item); }
    });
  }
}

export async function stopServiceNativeFixture({ native, calibration, clipboardProducerConfirmed, report, errors, readCleanup }) {
  if (!native) return;
  if (calibration && !clipboardProducerConfirmed) {
    try {
      report.clipboard_producer_early_cleanup = await finalizeManagedChild(calibration, 0);
      const proof = clipboardProducerProof(calibration);
      report.clipboard_producer_proof = await native.request('confirm-clipboard-producer-closed', proof, 5000);
    } catch (error) { errors.push('Clipboard producer must exit/close before bootstrap restore: ' + String(error)); }
  }
  // Native's retained-original cleanup covers both roots before bootstrap restoration.
  try {
    report.native_lifecycle = await stopManagedChild(native, () => native.request('stop'), 15000);
    assert(report.native_lifecycle.close_confirmed && !report.native_lifecycle.stop_error);
    assert.equal(native.record.exit_code, 0, 'Original native cleanup exited unsuccessfully');
    report.native_cleanup = readCleanup();
    assert(!report.native_cleanup.native_error && !report.native_cleanup.bootstrap_error);
    assert.deepEqual(report.native_cleanup.native.remaining_owned_processes, []);
    assert.deepEqual(report.native_cleanup.native.unvalidated_pids, []);
    assert(report.native_cleanup.native.target_closed && report.native_cleanup.native.alternate_target_closed);
  } catch (error) { errors.push('Original target cleanup: ' + String(error)); }
}

export async function runServicePaste(args, env = process.env) {
  validateCiContext(env, process.platform, env.GITHUB_SHA);
  const root = owned(args['output-root'], path.resolve(env.RUNNER_TEMP)); assert(!existsSync(root)); mkdirSync(root);
  mkdirSync(path.join(root, 'candidate')); mkdirSync(path.join(root, 'profile'));
  const report = { schema: 1, kind: 'windows_service_bound_paste_functional', source_revision: env.GITHUB_SHA,
    eligible_for_comparison: false, declared_cases: ['correct_original_target', 'stale_original_target_refused',
      'generated_held_target_refused', 'main_history_row_pastes_into_editor_selected_after_show'],
    cases: [], observations: [], started_at: new Date().toISOString(), status: 'running', inputs: [], limits: [
      'No performance, IME, GPU, heap root cause or Phase 6 acceptance claim.',
      'Foreground checks and SendInput are not OS-atomic; counts alone are not delivery.',
      'Stale-copy refusal does not separately read clipboard; generated refusal compares only its unique synthetic payload.',
      'Generated refusal may copy the clipboard before the final target check.'] };
  let native, service, desktop, client, bridge, calibration;
  let clipboardProducerConfirmed = false;
  let startupDeadline;
  const all = [];
  const managed = (claim, ...values) => startStartupChild(startupDeadline, () => new Managed(...values), child => {
    all.push(child);
    claim?.(child);
  });
  const startupRequest = async (operation, values = {}) => {
    const value = await native.request(operation, values, startupBudget(startupDeadline, 20000)); startupBudget(startupDeadline); return value;
  };
  const stage = async (name, observationEpoch, action) => {
    const item = { name, status: 'running', started_at: new Date().toISOString() }; report.cases.push(item);
    try {
      item.observation_epoch = await native.request('begin-observation-epoch', { label: name });
      assert.equal(item.observation_epoch.observation_label, name);
      assert.equal(item.observation_epoch.observation_epoch, observationEpoch);
      item.evidence = await action(); item.status = 'passed';
    } catch (error) { item.status = 'failed'; item.error = String(error.stack ?? error); throw error; }
  };
  try {
    const startupStarted = performance.now(); startupDeadline = startupStarted + 45000;
    report.startup = { started_monotonic_ms: startupStarted, deadline_monotonic_ms: startupDeadline, budget_ms: 45000 };
    const paths = {};
    for (const [key, name] of [['desktop', 'dezirclip.exe'], ['cli', 'dzc.exe'], ['service', 'dzc-service.exe'], ['client', 'service-paste-client.exe']]) {
      paths[key] = path.join(root, 'candidate', name); report.inputs.push(copy(path.resolve(args[key]), paths[key])); startupBudget(startupDeadline);
    }
    for (const name of ['native-windows-service-paste.mjs', 'native-windows-service-paste-target.py', 'native-windows-surface.mjs',
      'native-windows-surface-common.mjs', 'native-windows-surface-target.py', 'native-windows-lifecycle.mjs',
      'windows-performance/native-stream.mjs']) {
      const source = path.join(repository, 'scripts/tests', name); report.inputs.push({ source, ...regular(source) }); startupBudget(startupDeadline);
    }
    for (const name of ['crates/dzc-service/examples/windows_service_paste_acceptance.rs', 'scripts/tests/fixtures/windows-quick-panel.rs', '.github/workflows/ci.yml']) {
      const source = path.join(repository, name); report.inputs.push({ source, ...regular(source) }); startupBudget(startupDeadline);
    }
    const childEnv = environment(root), database = path.join(root, 'profile/clipboard.db');
    const seedText = 'Service paste synthetic ' + randomUUID().replaceAll('-', '') + ' complete ordinary text';
    const seed = managed(null, paths.client, ['--seed', database], root, 'service-seed', childEnv);
    seed.child.stdin.end(JSON.stringify({ first: seedText, second: 'Service paste synthetic newer independent row' }) + '\n');
    await completedCommand(seed, startupBudget(startupDeadline, 15000)); startupBudget(startupDeadline);
    const seeded = JSON.parse(seed.stdout.toString('utf8')); report.seed = seeded; startupBudget(startupDeadline);
    const expected = seeded.build; assert.equal(expected.source_revision, env.GITHUB_SHA); assert.equal(expected.source_state, 'verified_checkout');
    assert.equal(expected.target, 'x86_64-pc-windows-msvc');
    const identities = {};
    for (const [key, argv] of [['service', ['--build-info']], ['cli', ['build-info', '--json']]]) {
      const metadata = managed(null, paths[key], argv, root, key + '-build-info', childEnv); metadata.child.stdin.end();
      await completedCommand(metadata, startupBudget(startupDeadline, 10000)); startupBudget(startupDeadline);
      identities[key] = JSON.parse(metadata.stdout.toString('utf8')); validateRole(identities[key], key, expected); startupBudget(startupDeadline);
    }
    report.build_info = identities;
    const cdpPort = await reserveStartupPort(startupDeadline); report.cdp_port = cdpPort;
    managed(child => { native = child; }, args.python, ['-B', fileURLToPath(new URL('./native-windows-service-paste-target.py', import.meta.url)), '--root', root, '--source', env.GITHUB_SHA, '--port', String(cdpPort)], root, 'service-native-target', childEnv, true);
    const nativeReady = await within(native.ready, startupBudget(startupDeadline, 20000), 'Private target/bootstrap startup deadline'); startupBudget(startupDeadline);
    assert.equal(nativeReady.target_pid, native.child.pid);
    const marker = 'nativeupgradefixturemarker' + randomUUID().replaceAll('-', '') + '-native-a';
    await startupRequest('expect-clipboard-producer');
    managed(child => { calibration = child; }, args.python, ['-B', path.join(repository, 'scripts/tests/native-windows-clipboard.py')], root, 'service-clipboard-calibration', { ...childEnv, DEZIRCLIP_NATIVE_CAPTURE_TEXT: marker });
    calibration.child.stdin.end(); await completedCommand(calibration, startupBudget(startupDeadline, 15000)); startupBudget(startupDeadline);
    const producerProof = clipboardProducerProof(calibration);
    report.clipboard_producer_proof = await startupRequest('confirm-clipboard-producer-closed', producerProof);
    clipboardProducerConfirmed = true;
    report.target_calibration = await startupRequest('target-preflight', { expected_text: marker });
    assert.equal(report.target_calibration.actual_target_text, marker); assert.equal(report.target_calibration.paste_attempts, 1);
    await startupRequest('expect-service-original');
    managed(child => { service = child; }, paths.service, ['--database', database, '--no-capture'], root, 'service-original', childEnv);
    save(path.join(root, 'service-identity.json'), { pid: service.child.pid, sha256: regular(paths.service).sha256, build: identities.service });
    startupBudget(startupDeadline);
    report.service_original = await startupRequest('bind-service-original', { pid: service.child.pid });
    managed(child => { client = child; }, paths.client, ['--client', database, String(service.child.pid), String(native.child.pid)], root, 'service-client', childEnv, true);
    report.service_connection = await within(client.ready, startupBudget(startupDeadline, 25000), 'Authenticated Service readiness deadline'); startupBudget(startupDeadline);
    assert.equal(report.service_connection.peer_pid, service.child.pid); assert.equal(report.service_connection.status.mode, 'service');
    assert.equal(report.service_connection.status.capture_owner, false);
    const capability = report.service_connection.capabilities.platform.windows_bound_paste_target;
    assert.equal(capability.supported, true); assert.equal(capability.version, 1); validateRole(capability.build, 'service', expected);
    await startupRequest('expect-desktop-original');
    managed(child => { desktop = child; }, paths.desktop, [], root, 'service-desktop-original', { ...childEnv, WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS: '--remote-debugging-port=' + cdpPort, WEBVIEW2_USER_DATA_FOLDER: path.join(root, 'webview') });
    report.desktop_original = await startupRequest('bind', { pid: desktop.child.pid });
    bridge = new ServiceStartupBridge(); await bridge.connect(cdpPort, report.observations, startupDeadline); startupBudget(startupDeadline);
    report.build_info.desktop = await bridge.invoke('get_build_info', {}, startupBudget(startupDeadline, 20000)); startupBudget(startupDeadline);
    validateDesktopIdentity(report.build_info.desktop, expected); startupBudget(startupDeadline);
    const dataPath = await bridge.invoke('get_data_path', {}, startupBudget(startupDeadline, 20000)); startupBudget(startupDeadline);
    assert.equal(normalized(dataPath), normalized(path.join(root, 'profile')));
    report.desktop_host = await qualifyServiceHost(remaining => bridge.invoke('get_clipboard_host_status', {}, remaining),
      report.service_connection.status.state, startupDeadline, report.observations);
    await bridge.invoke('set_idle_destroy_enabled', { enabled: false }, startupBudget(startupDeadline, 20000)); startupBudget(startupDeadline);
    await bridge.invoke('save_setting', settingWriteArgs(report.desktop_host.state, 'app.paste_method', 'shift_insert'), startupBudget(startupDeadline, 20000));
    startupBudget(startupDeadline);
    const intent = await freezeStartupIntent(remaining => bridge.invoke('get_clipboard_host_status', {}, remaining),
      (state, remaining) => client.request('freeze-startup-baseline', { expected_state: state }, remaining),
      report.desktop_host.state, startupDeadline, report.observations);
    report.startup_intent = intent;
    const startupCompleted = performance.now(); startupBudget(startupDeadline, Infinity, () => startupCompleted);
    report.startup.completed_monotonic_ms = startupCompleted;
    await stage('correct_original_target', 1, async () => {
      await native.request('clear-target'); await native.request('activate-target');
      const before = await native.request('snapshot');
      await bridge.invoke('copy_to_clipboard', { content: seedText, contentType: 'text', paste: true, id: seeded.seeded_ids[0],
        deleteAfterUse: false, pasteWithFormat: false, moveToTop: false, pasteImageAsBase64: false,
        expectedPrivacyEpoch: intent.privacy_epoch, derivedFromId: null,
        expectedHostInstanceId: intent.service_instance_id });
      const after = await pollRead('Original native target full text', async remaining => {
        const value = await native.request('snapshot', {}, Math.max(1, remaining)); return value.target_text === seedText ? value : null;
      });
      assert.deepEqual(after.target, before.target); assert.equal(after.alternate_text, '');
      assert.equal(after.focus.foreground_hwnd, Number(after.target.hwnd));
      return { before, after, history: await client.request('snapshot'), actual_full_target_text: true };
    });
    await stage('stale_original_target_refused', 2, async () => {
      await native.request('clear-target'); await native.request('activate-target');
      const original = await native.request('snapshot'); const historyBefore = await client.request('snapshot');
      const activation = await native.request('activate-alternate'); const before = await native.request('snapshot');
      assert.equal(before.focus.foreground_hwnd, activation.hwnd); assert.equal(before.focus.own_thread_focus_hwnd, before.alternate_edit_hwnd);
      const result = await client.request('reject-copy', { target: original.target, entry_id: seeded.seeded_ids[0] });
      assert.equal(result.rejected, true);
      const after = await native.request('snapshot'), historyAfter = await client.request('snapshot');
      assert.deepEqual(historyAfter, historyBefore, 'Refused transaction consumed/deleted/reordered history');
      return { original, activation, before, after, result, input: assertNoFixtureInput(before, after), history_before: historyBefore, history_after: historyAfter };
    });
    await stage('generated_held_target_refused', 3, async () => {
      await native.request('activate-target'); const original = await native.request('snapshot');
      const historyBefore = await client.request('snapshot');
      const generatedText = 'Service paste synthetic generated ' + randomUUID().replaceAll('-', '');
      const clipboardBefore = await native.request('clipboard-matches-generated', { expected: generatedText });
      assert.equal(clipboardBefore.matches_expected, false);
      const prepared = await client.request('begin-generated', { target: original.target, text: generatedText });
      const activation = await native.request('activate-alternate'), before = await native.request('snapshot');
      assert.equal(before.focus.foreground_hwnd, activation.hwnd); assert.equal(before.focus.own_thread_focus_hwnd, before.alternate_edit_hwnd);
      const result = await client.request('reject-finish'); assert.equal(result.rejected, true);
      assert.equal(result.inside_conservative_ttl, true); assert.equal(result.same_connection_capability_rechecked, true);
      const clipboardAfter = await native.request('clipboard-matches-generated', { expected: generatedText });
      assert.equal(clipboardAfter.matches_expected, true, 'Generated copy must have succeeded before target refusal');
      const after = await native.request('snapshot'), historyAfter = await client.request('snapshot');
      assert.deepEqual(historyAfter, historyBefore, 'No-capture generated refusal changed history');
      return { original, prepared, activation, before, after, result, clipboard_before: clipboardBefore, clipboard_after: clipboardAfter,
        unique_synthetic_payload: generatedText, actual_unique_generated_clipboard_copy: true,
        input: assertNoFixtureInput(before, after), history_before: historyBefore, history_after: historyAfter };
    });
    const queueEpoch = await native.request('begin-observation-epoch', { label: 'queue_delivery' });
    assert.equal(queueEpoch.observation_epoch, 4); assert.equal(queueEpoch.observation_label, 'queue_delivery');
    await native.request('clear-target'); await native.request('activate-target');
    const queueTarget = await native.request('snapshot');
    await client.request('queue-prepare', { target: queueTarget.target, entry_id: seeded.seeded_ids[0] });
    await native.request('activate-alternate');
    const refused = await client.request('queue-step', { expect_refused: true });
    const untouched = await native.request('snapshot');
    assert.deepEqual(refused, { refused: true, remaining: 1 });
    assert.equal(untouched.target_text, ''); assert.equal(untouched.alternate_text, '');
    await native.request('activate-target');
    const delivered = await client.request('queue-step');
    const queueAfter = await pollRead('Service queue delivered complete target text', async remaining => {
      const snapshot = await native.request('snapshot', {}, Math.max(1, remaining));
      return snapshot.target_text === seedText ? snapshot : null;
    });
    assert.equal(queueAfter.alternate_text, '');
    assert.equal(delivered.id, seeded.seeded_ids[0]); assert.equal(delivered.remaining, 0);
    report.queue_acceptance = { refused, delivered, observation_epoch: queueEpoch, after: queueAfter, original_target_received_full_text: true };
    const quickEpoch = await native.request('begin-observation-epoch', { label: 'quick_panel_delivery' });
    assert.equal(quickEpoch.observation_epoch, 5); assert.equal(quickEpoch.observation_label, 'quick_panel_delivery');
    await native.request('clear-target'); await native.request('activate-target');
    const quickTarget = (await native.request('snapshot')).target;
    await client.request('quick-begin', { target: quickTarget });
    await native.request('activate-alternate');
    const quickRefusal = await client.request('quick-select', { entry_id: seeded.seeded_ids[0], expect_refused: true });
    assert.equal(quickRefusal.refused, true);
    const decoy = await native.request('snapshot');
    assert.equal(decoy.target_text, ''); assert.equal(decoy.alternate_text, '');
    await native.request('activate-target');
    await client.request('quick-begin', { target: quickTarget });
    const grant = await native.request('grant-quick-panel', { pid: client.child.pid });
    assert.equal(grant.granted_pid, client.child.pid);
    const panel = await client.request('quick-show');
    assert.equal(panel.own_panel_focused, true);
    let selection;
    try {
      selection = await client.request('quick-select', { entry_id: seeded.seeded_ids[0] });
    } catch (error) {
      // Preserve the synthetic target's Win32 input messages before fixture cleanup.
      try { report.quick_failure_observation = await native.request('snapshot', {}, 2000); }
      catch (snapshotError) { report.quick_failure_observation = { error: String(snapshotError) }; }
      throw error;
    }
    assert.equal(selection.pasted, true);
    const quickAfter = await pollRead('Independent panel restored original target and pasted complete text', async remaining => {
      const snapshot = await native.request('snapshot', {}, Math.max(1, remaining));
      return snapshot.target_text === seedText ? snapshot : null;
    });
    assert.equal(quickAfter.alternate_text, '');
    assert.equal(quickAfter.focus.foreground_hwnd, Number(quickTarget.hwnd));
    report.quick_acceptance = { observation_epoch: quickEpoch, after: quickAfter, unrelated_focus_refused: true, own_panel_focused: true, original_target_received_full_text: true };
    await stage('main_history_row_pastes_into_editor_selected_after_show', 6, async () => {
      await native.request('clear-target');
      await native.request('activate-target');
      const initial = await native.request('snapshot');
      assert.equal(initial.focus.foreground_hwnd, Number(initial.target.hwnd));
      await bridge.invoke('focus_clipboard_window');
      const rowId = 'clipboard-item-' + seeded.seeded_ids[0];
      const rowPoint = await pollRead('Opened Tauri main window renders the synthetic history row', async remaining => {
        if (!await bridge.invoke('plugin:window|is_visible', { label: 'main' }, Math.max(1, remaining))) return null;
        const expression = `(() => {
          const row = document.getElementById(${JSON.stringify(rowId)});
          if (!row?.hasAttribute('data-test-clipboard-item')) return null;
          const { left, top, width, height } = row.getBoundingClientRect();
          const x = left + width / 3, y = top + height / 2;
          const hit = document.elementFromPoint(x, y);
          return hit?.closest('[data-test-clipboard-item]') === row && !hit.closest('button, input, textarea')
            ? { x, y } : null;
        })()`;
        const evaluated = await bridge.command('Runtime.evaluate', { expression, returnByValue: true }, Math.max(1, remaining));
        return evaluated.result?.value;
      });
      await bridge.invoke('set_window_pinned', { pinned: true });
      const activation = await native.request('activate-alternate');
      const before = await native.request('snapshot');
      assert.equal(before.focus.foreground_hwnd, activation.hwnd);
      assert.equal(before.focus.own_thread_focus_hwnd, before.alternate_edit_hwnd);
      assert.equal(before.alternate_text, '');

      // Chromium delivers the real card click while the Win32 editor remains
      // foreground, as with a non-activating click on the pinned history.
      const click = { ...rowPoint, button: 'left', clickCount: 1 };
      await bridge.command('Input.dispatchMouseEvent', { ...click, type: 'mousePressed', buttons: 1 });
      await bridge.command('Input.dispatchMouseEvent', { ...click, type: 'mouseReleased', buttons: 0 });
      const after = await pollRead('The late foreground editor receives the full history text', async remaining => {
        const value = await native.request('snapshot', {}, Math.max(1, remaining));
        return value.alternate_text === seedText ? value : null;
      });
      assert.equal(after.target_text, '');
      assert.equal(after.focus.foreground_hwnd, activation.hwnd);
      assert.equal(after.focus.own_thread_focus_hwnd, before.alternate_edit_hwnd);
      return { initial, before, after, actual_history_row: rowId };
    });
    report.status = 'passed';
  } catch (error) { report.status = 'failed'; report.error = String(error.stack ?? error); }
  finally {
    const errors = []; report.cleanup_started_at = new Date().toISOString();
    if (bridge) { try { report.bridge_cleanup = await bridge.finalize(); if (!report.bridge_cleanup.close_confirmed) errors.push('CDP close unconfirmed'); } catch (error) { errors.push(String(error)); } }
    if (client && !client.record.process_exit.observed) client.child.stdin.end();
    await stopServiceNativeFixture({ native, calibration, clipboardProducerConfirmed, report, errors,
      readCleanup: () => json(path.join(root, 'service-native-cleanup.json')) });
    for (const process of all) {
      try {
        if (!process.record.closed_at) { const lifecycle = await finalizeManagedChild(process, 5000); if (!lifecycle.close_confirmed || lifecycle.kill_requested) errors.push(process.label + ': fallback termination/close failure'); }
        process.finish(); assert(!process.error && !process.overflow);
        if (process === client || process === native) assert.equal(process.record.exit_code, 0, process.label + ': unexpected exit');
        if (process === desktop || process === service) {
          const verdict = desktopExitVerdict(process.record, report.cleanup_started_at, report.native_cleanup?.native?.forced_cleanup_pids ?? []);
          report[process === desktop ? 'desktop_exit_verdict' : 'service_exit_verdict'] = verdict;
          assert(verdict.allowed, process.label + ': unexpected original exit ' + verdict.exit_code_hex);
        }
      } catch (error) { errors.push(process.label + ': ' + String(error)); }
    }
    for (const input of report.inputs) {
      try { assert.deepEqual(regular(input.source), { bytes: input.bytes, sha256: input.sha256 }); if (input.path) assert.deepEqual(regular(input.path), { bytes: input.bytes, sha256: input.sha256 }); }
      catch (error) { errors.push('Input integrity: ' + String(error)); }
    }
    report.cleanup_errors = errors; if (errors.length) report.status = 'failed';
    report.finished_at = new Date().toISOString();
    try { console.log(JSON.stringify(save(path.join(root, 'service-paste-report.json'), report))); }
    catch (error) {
      console.error(JSON.stringify({ original_failure: report.error ?? null, cleanup_errors: errors, report_seal_error: String(error) }));
      throw new Error((report.error ?? 'Service evidence sealing failed') + '; report sealing: ' + String(error));
    }
  }
  assert.equal(report.status, 'passed', report.error ?? report.cleanup_errors.join('; ')); return report;
}
if (process.argv[1] && import.meta.url === pathToFileURL(path.resolve(process.argv[1])).href) {
  const args = {};
  for (let index = 2; index < process.argv.length; index += 2) {
    const key = process.argv[index].slice(2); assert(['desktop', 'cli', 'service', 'client', 'python', 'output-root'].includes(key) && process.argv[index + 1] && !Object.hasOwn(args, key)); args[key] = process.argv[index + 1];
  }
  assert(['desktop', 'cli', 'service', 'client', 'python', 'output-root'].every(key => args[key]));
  runServicePaste(args).catch(error => exitFailedController(error));
}
