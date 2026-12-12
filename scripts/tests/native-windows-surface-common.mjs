import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { createHash } from 'node:crypto';
import { closeSync, existsSync, fsyncSync, lstatSync, mkdirSync, openSync, readFileSync, readdirSync, realpathSync, writeSync } from 'node:fs';
import { createServer } from 'node:net';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { performance } from 'node:perf_hooks';
import { verifySurfaceIdentity } from '../build-surface.mjs';
import { MYGO_PATCH_ID as toolkitPatchId, MYGO_TOOLKIT } from '../mygo-surface-patch.mjs';
import { mainWebviewTargets } from '../release-windows-desktop.mjs';
import { NativeJsonLines, NativeStreamLog } from './windows-performance/native-stream.mjs';
import { trackManagedChild, within, finalizeManagedChild } from './native-windows-lifecycle.mjs';

const repository = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../..');
const sha = bytes => createHash('sha256').update(bytes).digest('hex');
const json = file => JSON.parse(readFileSync(file, 'utf8').replace(/^\uFEFF/, ''));
const delay = ms => new Promise(resolve => setTimeout(resolve, ms));
const normalized = value => path.resolve(value.replace(/^\\\\\?\\/, '')).toLowerCase();
const nativeSource = fileURLToPath(new URL('./native-windows-surface-target.py', import.meta.url));
const maximumLog = 16 * 1024 * 1024;
const fixedSurfaceInputs = new Set(['package.json', 'Cargo.toml', 'Cargo.lock', 'src-tauri/tauri.conf.json',
  'scripts/set-release-version.mjs', 'scripts/release-semver.mjs', 'scripts/build-surface.mjs',
  'scripts/mygo-surface-patch.mjs', 'scripts/generate-surface-tokens.mjs']);

export function validateCiContext(env, platform, source) {
  assert.equal(platform, 'win32', 'Surface native QA only runs on Windows');
  assert.equal(env.GITHUB_ACTIONS, 'true');
  assert.equal(env.RUNNER_ENVIRONMENT, 'github-hosted');
  assert.equal(env.GITHUB_REPOSITORY, 'qiyuanhuakai/dezirclip');
  assert.match(source, /^[a-f0-9]{40}$/);
  assert.equal(env.GITHUB_SHA, source, 'Native QA must use the actual workflow checkout');
  for (const field of ['GITHUB_RUN_ID', 'GITHUB_RUN_ATTEMPT']) assert.match(env[field] ?? '', /^[1-9][0-9]*$/);
  assert(['push', 'pull_request', 'workflow_dispatch'].includes(env.GITHUB_EVENT_NAME));
  assert.equal(typeof env.RUNNER_TEMP, 'string');
}

export function validateBuildProof(proof, info, expected, binaryHash) {
  assert.equal(proof.schema_version, 1);
  assert.equal(proof.kind, 'surface-build');
  assert.equal(proof.identity_verification, 'executed_native_build_info');
  assert.equal(proof.sha256, binaryHash);
  assert.deepEqual(proof.expected, expected);
  verifySurfaceIdentity(info, expected);
  for (const [field, value] of Object.entries(MYGO_TOOLKIT)) {
    assert.deepEqual(proof.toolkit_patch?.[field], value, `Surface toolkit patch differs: ${field}`);
  }
  assert.deepEqual(proof.build_info, info);
  assert(Array.isArray(proof.inputs) && proof.inputs.length > 0, 'Actual Surface source inputs are required');
}

export function validateDesktopIdentity(info, expected) {
  for (const field of ['component_version', 'source_revision', 'source_state', 'build_id', 'target']) assert.equal(info[field], expected[field]);
  assert.equal(info.component, 'desktop'); assert.equal(info.metadata_version, 1); assert.equal(info.database_schema_version, 24);
  assert(['explicit_checkout', 'local_git'].includes(info.revision_origin));
  assert.deepEqual(info.protocol_version, { major: 1, minor: 0 });
  assert.deepEqual(info.linked_components.map(item => [item.component, item.version]).sort(),
    ['dzc-core', 'dzc-platform', 'dzc-protocol', 'dzc-host'].map(name => [name, expected.component_version]).sort());
}

export function settingWriteArgs(state, key, value) {
  assert(typeof state?.service_instance_id === 'string' && state.service_instance_id.length > 0,
    'A settings write requires the observed Host identity');
  assert(Number.isSafeInteger(state.privacy_epoch) && state.privacy_epoch >= 0,
    'A settings write requires the observed privacy epoch');
  return { key, value, expectedHostInstanceId: state.service_instance_id, expectedPrivacyEpoch: state.privacy_epoch };
}

export function verifyPresented(status, observation, helper, expectedPid = null) {
  assert.equal(status.renderer, 'mygo');
  assert.equal(status.visible, true);
  assert(Number.isSafeInteger(status.managed_pid) && status.managed_pid > 0);
  assert.equal(typeof status.session_id, 'string');
  assert(status.session_id.length > 0);
  if (expectedPid !== null) assert.equal(status.managed_pid, expectedPid, 'Warm show must reuse the actual process');
  return { ...verifyNativePanel(observation, helper, status.managed_pid), session_id: status.session_id };
}

export function verifyNativePanel(observation, helper, expectedPid = null, focus = 'editor') {
  const process = observation.processes.filter(item => item.running && normalized(item.image) === normalized(helper));
  assert.equal(process.length, 1);
  if (expectedPid !== null) assert.equal(process[0].pid, expectedPid, 'Warm show must reuse the actual process');
  const visible = observation.windows.filter(item => item.pid === process[0].pid && item.visible);
  assert.equal(visible.length, 1, 'Exactly one actual native Surface window must be visible');
  verifyPanelFocus(observation, visible[0], focus);
  assert(visible[0].rect?.width > 0 && visible[0].rect?.height > 0);
  return { pid: process[0].pid, creation_time_100ns: process[0].creation_time_100ns,
    hwnd: visible[0].hwnd, rect: visible[0].rect };
}

function verifyPanelFocus(observation, panel, focus) {
  if (focus === 'search') {
    assert.equal(observation.foreground?.pid, panel.pid);
    assert.equal(observation.foreground?.hwnd, panel.hwnd, 'Search requires the original panel in front');
    return;
  }
  assert.equal(focus, 'editor');
  assert(Number.isSafeInteger(observation.target_hwnd) && observation.target_hwnd > 0);
  assert(Number.isSafeInteger(observation.edit_hwnd) && observation.edit_hwnd > 0);
  assert.equal(observation.foreground?.hwnd, observation.target_hwnd, 'The original target must retain foreground');
  assert.equal(observation.target_focus?.foreground_hwnd, observation.target_hwnd, 'Foreground must agree with the input focus sample');
  assert.equal(observation.target_focus?.own_thread_focus_hwnd, observation.edit_hwnd, 'The original editor must retain keyboard input');
}

export function verifyNativeTauriPanel(observation, desktopPid, focus = 'editor') {
  assert(observation.processes.some(item => item.pid === desktopPid && item.running), 'Original Desktop must remain alive');
  const visible = observation.windows.filter(item => item.pid === desktopPid && item.visible && item.class_name === 'Tauri Window');
  assert.equal(visible.length, 1, 'Exactly one actual Tauri panel must be visible');
  const panel = visible[0];
  assert.equal(panel.title, '');
  assert.equal(panel.class_name, 'Tauri Window');
  assert(panel.rect?.width > 0 && panel.rect?.height > 0);
  verifyPanelFocus(observation, visible[0], focus);
  return panel;
}

export function verifyMainDestroyed(observation, desktopPid, originalHwnd) {
  assert(observation.processes.some(item => item.pid === desktopPid && item.running), 'Original Desktop must remain alive');
  assert(!observation.windows.some(item => item.pid === desktopPid && (item.hwnd === originalHwnd || item.title === 'DezirClip')),
    'The original main HWND must be destroyed and no replacement main may exist');
}

export function mainBridgeReady(snapshot) {
  return snapshot?.invoke_type === 'function' && ['interactive', 'complete'].includes(snapshot.ready_state)
    && typeof snapshot.href === 'string' && mainWebviewTargets([
      { type: 'page', url: snapshot.href, webSocketDebuggerUrl: 'observed-main-context' },
    ]).length === 1;
}

export function pasteDiagnosticDue(attempt, recorded) {
  assert(Number.isSafeInteger(attempt) && attempt > 0 && Number.isSafeInteger(recorded) && recorded >= 0);
  return recorded < 16 && (attempt === 1 || attempt % 8 === 0);
}

export function pasteDiagnosticObservation(attempt, statusResult, nativeResult, expectedPid) {
  const result = { stage: 'post-enter-paste-pending', attempt, expected_pid: expectedPid };
  if (statusResult.status === 'fulfilled') result.status = statusResult.value;
  else result.status_error = String(statusResult.reason?.message ?? statusResult.reason).slice(0, 2048);
  if (nativeResult.status === 'fulfilled') {
    const observed = nativeResult.value;
    const pids = new Set([expectedPid, result.status?.managed_pid].filter(pid => Number.isSafeInteger(pid) && pid > 0));
    result.foreground = observed.foreground;
    result.target_hwnd = observed.target_hwnd;
    result.edit_hwnd = observed.edit_hwnd;
    result.helper_windows = observed.windows.filter(window => pids.has(window.pid)).slice(0, 32);
    result.helper_processes = observed.processes.filter(process => pids.has(process.pid)).slice(0, 8);
  } else result.native_error = String(nativeResult.reason?.message ?? nativeResult.reason).slice(0, 2048);
  return result;
}

function regular(file) {
  const stat = lstatSync(file);
  assert(stat.isFile() && !stat.isSymbolicLink(), 'A regular source file is required');
  return { bytes: stat.size, sha256: sha(readFileSync(file)) };
}

function owned(value, boundary, existing = false) {
  const result = path.resolve(value);
  const relative = path.relative(boundary, result);
  assert(relative && relative !== '..' && !relative.startsWith('..' + path.sep) && !path.isAbsolute(relative), 'Path must stay inside its owned fixture');
  for (let current = result; ; current = path.dirname(current)) {
    if (existsSync(current)) {
      assert(!lstatSync(current).isSymbolicLink(), 'A fixture cannot cross a link or junction');
      assert.equal(normalized(realpathSync(current)), normalized(current), 'A fixture path must resolve without redirection');
    }
    if (normalized(current) === normalized(boundary)) break;
  }
  if (existing) assert(existsSync(result));
  return result;
}

function save(file, value) {
  const data = Buffer.from(JSON.stringify(value, null, 2) + '\n');
  const fd = openSync(file, 'wx');
  try { writeSync(fd, data); fsyncSync(fd); } finally { closeSync(fd); }
  assert(readFileSync(file).equals(data));
  return { path: file, bytes: data.length, sha256: sha(data) };
}

function copy(source, destination) {
  const expected = regular(source);
  const fd = openSync(destination, 'wx');
  try { writeSync(fd, readFileSync(source)); fsyncSync(fd); } finally { closeSync(fd); }
  assert.deepEqual(regular(destination), expected);
  assert.deepEqual(regular(source), expected);
  return { source, path: destination, ...expected };
}

function canarySnapshot(directory) {
  const stat = lstatSync(directory, { bigint: true });
  assert(stat.isDirectory() && !stat.isSymbolicLink(), 'Owned startup canary directory changed');
  assert.deepEqual(readdirSync(directory), ['marker.txt'], 'Owned startup canary entries changed');
  const file = path.join(directory, 'marker.txt'), marker = lstatSync(file);
  assert(marker.isFile() && !marker.isSymbolicLink() && marker.size <= 256, 'Owned startup canary marker changed');
  const data = readFileSync(file);
  return { directory, device: stat.dev.toString(), inode: stat.ino.toString(), marker_bytes: data.length,
    marker_sha256: sha(data), marker_utf8: data.toString('utf8') };
}

function environment(root, metadata = false) {
  const blocked = /^(?:GH_|GITHUB_|ACTIONS_|GIT_|TAURI_SIGNING_|SIGNING_|DZC_|DEZIRCLIP_|WEBVIEW2_|RUST|CARGO_|PYTHON)/i;
  const env = Object.fromEntries(Object.entries(process.env).filter(([key]) => !blocked.test(key)));
  const profile = path.join(root, 'environment');
  for (const directory of ['AppData/Roaming', 'AppData/Local', 'temp']) mkdirSync(path.join(profile, directory), { recursive: true });
  Object.assign(env, { HOME: profile, USERPROFILE: profile, APPDATA: path.join(profile, 'AppData/Roaming'),
    LOCALAPPDATA: path.join(profile, 'AppData/Local'), TEMP: path.join(profile, 'temp'), TMP: path.join(profile, 'temp'),
    PYTHONNOUSERSITE: '1', PYTHONDONTWRITEBYTECODE: '1' });
  if (metadata) for (const key of ['GITHUB_ACTIONS', 'RUNNER_ENVIRONMENT', 'GITHUB_REPOSITORY', 'GITHUB_SHA',
    'GITHUB_RUN_ID', 'GITHUB_RUN_ATTEMPT', 'GITHUB_EVENT_NAME', 'RUNNER_TEMP']) env[key] = process.env[key];
  return env;
}

class LoggedProcess {
  constructor(executable, argv, root, label, env, pipeInput = false, { streamNative = false, launch = spawn } = {}) {
    this.root = root; this.label = label;
    this.stdout = Buffer.alloc(0); this.stderr = Buffer.alloc(0); this.overflow = false;
    this.files = ['stdout', 'stderr'].map(stream => openSync(path.join(root, label + '.' + stream + '.log'), 'wx'));
    this.nativeLog = streamNative ? new NativeStreamLog(this.files, root, label, error => {
      this.overflow = true; this.error ??= String(error);
      this.cancelPending?.(error, true);
    }) : null;
    this.child = launch(executable, argv, { env, cwd: repository, windowsHide: true, stdio: [pipeInput ? 'pipe' : 'ignore', 'pipe', 'pipe'] });
    this.record = { executable, argv, pid: this.child.pid ?? null, started_at: new Date().toISOString() };
    this.closed = trackManagedChild(this.child, this.record, () => {
      if (this.finishRequested) {
        try { this.finish(); } catch (error) { this.error = String(error); this.record.log_finalization_error = this.error; }
      }
    }, undefined, error => {
      this.nativeLog?.fail('pipe', 'stdio', error);
      this.error = String(error);
      this.cancelPending?.(error, Boolean(this.nativeLog));
    });
    this.error = null;
    this.child.once('error', error => { this.error = String(error); this.record.error = this.error; });
    for (const [index, stream] of ['stdout', 'stderr'].entries()) this.child[stream].on('data', chunk => {
      if (this.nativeLog) { this.nativeLog.receive(index, chunk); return; }
      if (this[stream].length + chunk.length > maximumLog) { this.overflow = true; return; }
      this[stream] = Buffer.concat([this[stream], chunk]); writeSync(this.files[index], chunk);
    });
  }
  finish() {
    if (!this.record.closed_at && !this.record.teardown?.stdio_detached) { this.finishRequested = true; return; }
    if (!this.logsClosed) {
      this.logsClosed = true;
      const nativeLogs = this.nativeLog?.finish(this.record.stdio_close?.observed);
      if (!this.nativeLog) for (const fd of this.files) { fsyncSync(fd); closeSync(fd); }
      save(path.join(this.root, this.label + '.process.json'), { ...this.record, log_overflow: this.overflow,
        ...(nativeLogs ?? { stdout: regular(path.join(this.root, this.label + '.stdout.log')),
          stderr: regular(path.join(this.root, this.label + '.stderr.log')) }) });
    }
  }
}

export async function completedCommand(process, milliseconds, timers = globalThis) {
  let firstError;
  try {
    const result = await within(process.closed, milliseconds, 'Original metadata command exceeded its deadline', timers);
    assert(!process.error && !process.overflow);
    assert.equal(result.exit_code, 0);
    return result;
  } catch (error) {
    firstError = error;
    try { await finalizeManagedChild(process, 0, timers); }
    catch (cleanupError) { process.record.finalization_error = String(cleanupError); }
    throw error;
  } finally {
    try { process.finish(); }
    catch (error) { if (!firstError) throw error; process.record.log_finalization_error = String(error); }
  }
}

function nativeReplyResult(value) {
  if (Object.hasOwn(value, 'error')) {
    throw new Error(typeof value.error === 'string' && value.error.length ? value.error : 'Native target reported an empty or invalid error');
  }
  assert(Object.hasOwn(value, 'value'), 'Native target reply is missing its value field');
  return value.value;
}

class NativeChannel extends LoggedProcess {
  constructor(python, root, source, port, { performanceMode = false, launch } = {}) {
    const argv = ['-B', nativeSource, '--root', root, '--source', source, '--port', String(port)];
    const env = environment(root, true);
    if (performanceMode) {
      argv.push('--performance');
      env.RUNNER_ARCH = process.env.RUNNER_ARCH;
      env.DZC_WINDOWS_PERFORMANCE_ENABLED = process.env.DZC_WINDOWS_PERFORMANCE_ENABLED;
    }
    super(python, argv, root, 'native-target', env, true, { streamNative: performanceMode, launch });
    this.sequence = 0; this.pending = new Map();
    this.ready = new Promise((resolve, reject) => { this.onReady = resolve; this.readyError = reject; });
    if (this.nativeLog) {
      this.ready.catch(() => {});
      const parser = new NativeJsonLines(this.nativeLog, value => this.receive(value));
      this.child.stdout.on('data', chunk => parser.push(chunk));
      this.child.stdout.once('end', () => parser.end());
    } else {
      this.line = '';
      this.child.stdout.on('data', chunk => {
        this.line += chunk.toString('utf8');
        while (this.line.includes('\n')) {
          const index = this.line.indexOf('\n'), raw = this.line.slice(0, index); this.line = this.line.slice(index + 1);
          let value;
          try { value = JSON.parse(raw); } catch (error) { this.readyError(error); continue; }
          this.receive(value);
        }
      });
    }
    this.closed.then(result => {
      this.readyError(new Error('Native target exited: ' + JSON.stringify(result)));
      for (const pending of this.pending.values()) { clearTimeout(pending.timeout); pending.reject(new Error('Native target exited')); }
      this.pending.clear();
    });
  }
  receive(value) {
    if (value.event === 'ready' && !this.nativeLog?.failure) this.onReady(value);
    const pending = this.pending.get(value.id);
    if (pending && (!this.nativeLog?.failure || pending.operation === 'stop')) {
      this.pending.delete(value.id); clearTimeout(pending.timeout);
      try { pending.resolve(nativeReplyResult(value)); } catch (error) { pending.reject(error); }
    }
  }
  request(operation, args = {}, milliseconds = 15000) {
    if (this.nativeLog?.failure && operation !== 'stop') throw this.nativeLog.failure;
    assert(!this.overflow || operation === 'stop', 'Native raw observation log exceeded bound');
    if (this.record.process_exit?.observed || this.record.closed_at) return Promise.reject(new Error('Original native target has already exited'));
    const id = ++this.sequence;
    return new Promise((resolve, reject) => {
      const timeout = setTimeout(() => { this.pending.delete(id); reject(new Error('Native operation timed out: ' + operation)); }, milliseconds);
      this.pending.set(id, { resolve, reject, timeout, operation });
      this.child.stdin.write(JSON.stringify({ id, operation, ...args }) + '\n');
    });
  }
  cancelPending(error, preserveStop = false) {
    this.readyError(error);
    for (const [id, pending] of this.pending) {
      if (preserveStop && pending.operation === 'stop') continue;
      clearTimeout(pending.timeout); pending.reject(error); this.pending.delete(id);
    }
  }
}

export class Bridge {
  async connect(port, observations) {
    const started = performance.now(), deadline = started + 45000;
    const target = await poll('Actual main WebView', async () => {
      const response = await fetch(`http://127.0.0.1:${port}/json/list`, { signal: AbortSignal.timeout(1500) });
      assert.equal(response.status, 200);
      const value = await response.json(), targets = mainWebviewTargets(value);
      observations.push({ stage: 'CDP-discovery', targets: value });
      assert(targets.length <= 1, 'More than one main WebView');
      return targets[0];
    }, Math.max(1, deadline - performance.now()));
    const url = new URL(target.webSocketDebuggerUrl);
    assert.equal(url.protocol, 'ws:'); assert(['127.0.0.1', 'localhost', '[::1]'].includes(url.hostname));
    assert.equal(Number(url.port), port);
    this.socket = new WebSocket(url);
    this.pending = new Map(); this.sequence = 0;
    this.closed = new Promise(resolve => this.socket.addEventListener('close', resolve, { once: true }));
    await new Promise((resolve, reject) => {
      const timeout = setTimeout(() => reject(new Error('Actual CDP connection timed out')), Math.max(1, Math.min(10000, deadline - performance.now())));
      this.socket.addEventListener('open', () => { clearTimeout(timeout); resolve(); }, { once: true });
      this.socket.addEventListener('error', () => { clearTimeout(timeout); reject(new Error('Actual CDP connection failed')); }, { once: true });
    });
    this.socket.addEventListener('message', event => {
      const response = JSON.parse(event.data), pending = this.pending.get(response.id);
      if (pending) { this.pending.delete(response.id); clearTimeout(pending.timeout); response.error ? pending.reject(new Error(JSON.stringify(response.error))) : pending.resolve(response.result); }
    });
    this.socket.addEventListener('close', () => { for (const pending of this.pending.values()) { clearTimeout(pending.timeout); pending.reject(new Error('Actual CDP connection closed')); } this.pending.clear(); });
    let readinessCount = 0;
    await poll('Actual main Tauri IPC readiness', async () => {
      assert(++readinessCount <= 384, 'Actual main readiness observation bound exceeded');
      const observation = { stage: 'CDP-main-readiness', elapsed_ms_since_connect: performance.now() - started };
      try {
        const remaining = deadline - performance.now();
        assert(remaining > 0, 'Actual main readiness deadline exceeded');
        const result = await this.command('Runtime.evaluate', {
          expression: '({href:location.href,ready_state:document.readyState,invoke_type:typeof window.__TAURI_INTERNALS__?.invoke})',
          returnByValue: true,
        }, Math.max(1, Math.min(2000, remaining)));
        if (result.exceptionDetails) throw new Error(JSON.stringify(result.exceptionDetails));
        const snapshot = result.result?.value;
        observation.snapshot = snapshot;
        observations.push(observation);
        return mainBridgeReady(snapshot) ? snapshot : null;
      } catch (error) {
        observation.error = String(error.message ?? error).slice(0, 2048);
        observations.push(observation);
        return null;
      }
    }, Math.max(1, deadline - performance.now()));
  }
  command(method, params, milliseconds = 20000) {
    const id = ++this.sequence;
    return new Promise((resolve, reject) => {
      const timeout = setTimeout(() => { this.pending.delete(id); reject(new Error('Actual CDP operation timed out')); }, milliseconds);
      this.pending.set(id, { resolve, reject, timeout }); this.socket.send(JSON.stringify({ id, method, params }));
    });
  }
  async invoke(name, args = {}, milliseconds = 20000) {
    const result = await this.command('Runtime.evaluate', { expression: `window.__TAURI_INTERNALS__.invoke(${JSON.stringify(name)},${JSON.stringify(args)})`, awaitPromise: true, returnByValue: true }, milliseconds);
    if (result.exceptionDetails) throw new Error(JSON.stringify(result.exceptionDetails));
    return result.result?.value;
  }
  close() { this.socket?.close(); }
  async finalize(milliseconds = 2000, timers = globalThis) {
    if (!this.socket) return { close_confirmed: true, not_created: true };
    let error;
    try {
      if (this.socket.readyState !== WebSocket.CLOSED) {
        this.close();
        await within(this.closed, milliseconds, 'Actual CDP socket close was not confirmed', timers);
      }
    } catch (caught) { error = String(caught); }
    for (const pending of this.pending.values()) { timers.clearTimeout(pending.timeout); pending.reject(new Error('Actual CDP finalization')); }
    this.pending.clear();
    return { close_confirmed: this.socket.readyState === WebSocket.CLOSED, ...(error ? { error } : {}) };
  }
}

async function poll(label, action, milliseconds = 12000, absoluteDeadline = null) {
  const deadline = absoluteDeadline ?? performance.now() + milliseconds;
  let last;
  do { try { const value = await action(); if (value) return value; } catch (error) { last = error; } await delay(120); } while (performance.now() < deadline);
  throw new Error(label + ' timed out' + (last ? ': ' + last.message : ''));
}

async function availablePort() {
  const server = createServer();
  await new Promise((resolve, reject) => { server.once('error', reject); server.listen(0, '127.0.0.1', resolve); });
  const port = server.address().port;
  await new Promise(resolve => server.close(resolve));
  assert(port >= 1024); return port;
}

export { repository, sha, json, delay, normalized, regular, owned, save, copy,
  canarySnapshot, environment, LoggedProcess, NativeChannel, availablePort, fixedSurfaceInputs, toolkitPatchId, poll };
