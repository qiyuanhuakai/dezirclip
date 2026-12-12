import assert from 'node:assert/strict';
import { randomUUID } from 'node:crypto';
import { closeSync, existsSync, fsyncSync, mkdirSync, openSync, realpathSync, writeSync } from 'node:fs';
import path from 'node:path';
import { pathToFileURL } from 'node:url';
import { performance } from 'node:perf_hooks';
import {
  repository, sha, json, delay, normalized, regular, owned, save, copy, canarySnapshot,
  environment, LoggedProcess, NativeChannel, Bridge, completedCommand, availablePort,
  fixedSurfaceInputs, toolkitPatchId, validateCiContext, validateBuildProof,
  settingWriteArgs, validateDesktopIdentity, verifyNativePanel, verifyNativeTauriPanel,
} from '../native-windows-surface-common.mjs';
import { within, finalizeManagedChild, stopManagedChild, exitFailedController } from '../native-windows-lifecycle.mjs';
import { ProcessLedger, percentile, SAMPLE_INTERVAL_MS, SETTLE_MS, SAMPLE_MS } from './process-sampler.mjs';
import { collectOwnedCrashEvents, desktopExitVerdict } from '../native-windows-crash-events.mjs';
import { domQueryObservation, readTauriQuery } from './tauri-query.mjs';

export const ARMS = ['tauri', 'mygo', 'mygo', 'tauri'];
export const WARMUPS = 5;
export const MEASURED = 30;
export const LATENCY_POLL_MS = 10;
export const ARM_ACTIVE_MS = 1020000;
export const ARM_TOTAL_MS = 1080000;
export const QUERY_SETUP_MS = 700;

export function queryObservation(accessibility, panel, query, rows, selected = null) {
  const matchesPanel = accessibility?.pid === panel.pid && accessibility?.hwnd === panel.hwnd;
  const elements = Array.isArray(accessibility?.elements) ? accessibility.elements : [];
  const visible = elements.filter(item => item.enabled && !item.offscreen);
  const inputMatches = visible.some(item => item.control_type === 'ControlType.Edit' && item.value === query);
  const bodies = rows.filter(row => visible.some(item => item.name === row.content)).map(row => row.content);
  const resultsMatch = selected ? bodies.length === 1 && bodies[0] === selected.content : bodies.length >= 2;
  return { status: matchesPanel && inputMatches && resultsMatch ? 'verified' : 'unverified',
    query, input_value_verified: inputMatches, original_panel_verified: matchesPanel,
    visible_fixture_rows: bodies.length, visible_fixture_contents: bodies,
    minimum_visible_fixture_rows: selected ? 1 : 2,
    stored_rows: rows.length, expected_matching_rows: selected ? 1 : null,
    scope: 'Bounded UIA setup observation; not first-interactive-frame or search-ready latency.' };
}

export function dataset(token) {
  assert.match(token, /^[a-z]{8,24}$/);
  return Array.from({ length: 10 }, (_, index) => ({ query: `row${String.fromCharCode(97 + index)}${token}`,
    content: `Performance comparison row ${String.fromCharCode(97 + index)} row${String.fromCharCode(97 + index)}${token} complete ordinary text` }));
}

export function validateRows(history, rows, originalIds = null) {
  assert.equal(history.length, 10, 'Exactly ten ordinary fixture entries are required');
  assert.deepEqual(history.map(row => row.content).sort(), rows.map(row => row.content).sort());
  assert(history.every(row => Number.isSafeInteger(row.id) && row.id > 0 && row.content_type === 'text'
    && Array.isArray(row.tags) && row.tags.length === 0 && row.is_pinned === false));
  const ids = history.map(row => row.id).sort((a, b) => a - b);
  assert.equal(new Set(ids).size, 10);
  if (originalIds) assert.deepEqual(ids, originalIds, 'No fixture entry may be consumed or replaced');
  return ids;
}

function verifyOriginalDesktop(observation, desktop) {
  const original = observation.processes.find(item => item.pid === desktop.pid);
  assert(original?.running && original.original_handle_retained, 'The original Desktop handle must remain live');
  assert.equal(original.creation_time_100ns, desktop.creation_time_100ns);
  assert.equal(normalized(original.image), normalized(desktop.image));
  return original;
}

export function verifyHistoryReceipt(receipt, desktop, host, expected, rows, originalIds) {
  assert.equal(receipt.peer_pid, desktop.pid, 'History must come from the original Desktop process');
  assert.equal(receipt.core_version, expected.component_version);
  assertHost(receipt.status, host);
  assert.equal(receipt.status.state.privacy_epoch, host.state.privacy_epoch);
  assert(receipt.entries.every(row => row.privacy_visibility === 'ordinary'));
  return validateRows(receipt.entries.map(row => ({
    id: row.id, content: row.preview, content_type: row.kind, tags: row.tags, is_pinned: row.pinned,
  })), rows, originalIds);
}

export function verifyPanel(observation, renderer, desktop, helper, previous = null, focus = 'search') {
  assert(!observation.windows.some(window => window.pid === desktop.pid && window.title === 'DezirClip' && window.visible),
    'The retained main WebView must remain hidden during comparison');
  let panel;
  if (renderer === 'mygo') panel = verifyNativePanel(observation, helper, previous?.pid ?? null, focus);
  else {
    verifyOriginalDesktop(observation, desktop);
    const actual = verifyNativeTauriPanel(observation, desktop.pid, focus);
    panel = { pid: desktop.pid, creation_time_100ns: desktop.creation_time_100ns,
      hwnd: actual.hwnd, rect: actual.rect };
  }
  const observed = observation.windows.find(item => item.pid === panel.pid && item.hwnd === panel.hwnd);
  assert.deepEqual(observed?.client_size, { width: 480, height: 360 }, 'The original panel must have a 480x360 client area');
  if (previous) for (const field of ['pid', 'creation_time_100ns', 'hwnd']) assert.equal(panel[field], previous[field]);
  return { ...panel, client_size: observed.client_size };
}

export function latencyMs(input, observation) {
  const delta = BigInt(observation.observed_monotonic_ns) - BigInt(input.input_monotonic_ns);
  assert(delta >= 0n && delta <= 12000000000n, 'Native endpoint must be in the original input budget');
  return Number(delta) / 1e6;
}

export function remaining(deadline, limit, now = performance.now()) {
  const budget = Math.min(limit, deadline - now);
  assert(budget > 0, 'Original arm deadline expired');
  return Math.max(1, Math.floor(budget));
}

export function validateResourceState(value, panel, mainHwnd, visible) {
  assert.equal(value.panel.hwnd, panel.hwnd); assert.equal(value.panel.pid, panel.pid);
  assert.equal(value.panel.visible, visible); assert.equal(value.panel.foreground, visible);
  assert.equal(value.main.hwnd, mainHwnd); assert.equal(value.main.visible, false);
  if (!visible) assert.equal(value.foreground_target, true);
}

function assertHost(status, original = null) {
  assert.equal(status.mode, 'embedded'); assert.equal(status.capture_owner, true);
  assert.equal(status.privacy.active, false);
  if (original) assert.equal(status.state.service_instance_id, original.state.service_instance_id);
}

async function boundedPoll(label, action, armDeadline, budget = 12000, interval = 120) {
  const deadline = Math.min(armDeadline, performance.now() + budget);
  let last;
  do {
    assert(performance.now() < armDeadline, 'Original arm active deadline expired');
    try { const result = await action(remaining(deadline, 12000)); if (result) return result; } catch (error) { last = error; }
    await delay(Math.max(0, Math.min(interval, deadline - performance.now())));
  } while (performance.now() < deadline);
  throw new Error(label + ' timed out' + (last ? ': ' + last.message : ''));
}

async function runArm(args, expected, renderer, rows, cohortRoot, armIndex) {
  const started = performance.now(), activeDeadline = started + ARM_ACTIVE_MS;
  const root = owned(path.join(cohortRoot, 'dezirclip-surface-' + randomUUID().replaceAll('-', '')), realpathSync(process.env.RUNNER_TEMP));
  assert(!existsSync(root)); mkdirSync(root);
  const report = { schema_version: 1, kind: 'phase6_windows_comparison_arm_v1', source_revision: expected.source_revision,
    renderer, arm_index: armIndex, status: 'running', observations: [], trials: [], resources: {}, query_normalizations: [],
    query_method: 'same-query-v4',
    limits: ['Native visibility with the original editor still focused is an observed polling endpoint, not first interactive frame.',
      'First invocation follows Desktop startup/settings; Tauri may be prebuilt while MyGo may start a new helper. Neither is whole-application cold startup.',
      'Activation proxy percentiles cannot establish the first-interactive-frame improvement threshold.',
      'Query gets a fixed 700 ms setup settle; no search-ready latency is measured.',
      'Query qualification uses read-only CDP DOM for Tauri and UIA for MyGo; these different observers can affect resource caches. No accessibility flag is forced.',
      'Main WebView remains constructed and hidden, idle destruction disabled for both renderers.',
      'An independent read-only Host process validates complete fixture previews between trials, outside timing and resource samples.',
      'Owned process cleanup can be forced; natural application shutdown is not measured.'],
    latency_poll_delay_ms: LATENCY_POLL_MS,
    first_interactive_frame: null, search_ready: null, ime: null, dpi: null, multi_monitor: null };
  let native, desktop, bridge, canary, sourceInputs = [];
  const request = (operation, data = {}, limit = 15000) => native.request(operation, data, remaining(activeDeadline, limit));
  const invoke = (command, data = {}, limit = 20000) => bridge.invoke(command, data, remaining(activeDeadline, limit));
  try {
    const destination = path.join(root, 'candidate'); mkdirSync(destination); mkdirSync(path.join(root, 'profile'));
    const desktopPath = path.join(destination, 'dezirclip.exe'), helper = path.join(destination, 'dzc-surface.exe');
    const historyObserver = path.join(root, 'windows_performance_history.exe');
    report.input_bytes = [copy(path.resolve(args.desktop), desktopPath), copy(path.resolve(args.helper), helper),
      copy(path.resolve(args['helper-proof']), path.join(root, 'helper.proof.json')),
      copy(path.resolve(args['history-observer']), historyObserver)];
    const proof = json(args['helper-proof']);
    assert.equal(normalized(proof.executable), normalized(path.resolve(args.helper)));
    validateBuildProof(proof, proof.build_info, expected, regular(helper).sha256);
    sourceInputs = proof.inputs.map(item => {
      assert(/^(?:frontends\/dzc-surface\/|clients\/go\/|design\/)/.test(item.path) || fixedSurfaceInputs.has(item.path));
      const file = owned(path.resolve(repository, item.path), repository, true);
      assert.equal(regular(file).sha256, item.sha256); return { path: file, ...regular(file) };
    });
    const metadata = new LoggedProcess(helper, ['--build-info'], root, 'surface-build-info', environment(root));
    await completedCommand(metadata, 10000);
    const info = JSON.parse(metadata.stdout.toString('utf8').trim());
    validateBuildProof(proof, info, expected, regular(helper).sha256); report.surface_build_info = info;
    const canaryDirectory = path.join(destination, '.dzc-surface.old-' + randomUUID()); mkdirSync(canaryDirectory);
    const marker = openSync(path.join(canaryDirectory, 'marker.txt'), 'wx');
    try { writeSync(marker, Buffer.from('Phase6 comparison owned startup canary.\n')); fsyncSync(marker); } finally { closeSync(marker); }
    canary = canarySnapshot(canaryDirectory); report.startup_canary_before = canary;
    const port = await availablePort(); report.cdp_port = port;
    native = new NativeChannel(args.python, root, expected.source_revision, port, { performanceMode: true });
    await within(native.ready, 20000, 'Owned native target bootstrap timed out');
    const seedText = 'nativeupgradefixturemarker' + randomUUID().replaceAll('-', '') + '-native-a';
    const seed = new LoggedProcess(args.python, ['-B', path.join(repository, 'scripts/tests/native-windows-clipboard.py')], root,
      'synthetic-clipboard-seed', { ...environment(root, true), DEZIRCLIP_NATIVE_CAPTURE_TEXT: seedText });
    await completedCommand(seed, 15000);
    const calibration = await request('target-preflight', { expected_text: seedText });
    assert.equal(calibration.actual_target_text, seedText); assert.equal(calibration.paste_attempts, 1);
    assert.equal(calibration.input.sent, 4);
    assert.equal(calibration.focus_before_input.foreground_hwnd, calibration.focus_before_input.target_hwnd);
    assert.equal(calibration.focus_before_input.own_thread_focus_hwnd, calibration.focus_before_input.edit_hwnd);
    assert.equal((await request('target-text')).text, '');
    report.independent_target_calibration = calibration;
    desktop = new LoggedProcess(desktopPath, [], root, 'desktop', { ...environment(root),
      WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS: `--remote-debugging-port=${port}`,
      WEBVIEW2_USER_DATA_FOLDER: path.join(root, 'webview'), DEZIRCLIP_DB_PATH: path.join(root, 'profile/clipboard.db') });
    assert(Number.isSafeInteger(desktop.child.pid));
    report.desktop_original = await request('bind', { pid: desktop.child.pid });
    bridge = new Bridge(); await bridge.connect(port, report.observations);
    report.desktop_build_info_before = await invoke('get_build_info');
    validateDesktopIdentity(report.desktop_build_info_before, expected);
    assert.equal(normalized(await invoke('get_data_path')), normalized(path.join(root, 'profile')));
    report.host_before = await invoke('get_clipboard_host_status'); assertHost(report.host_before);
    await invoke('focus_clipboard_window');
    await invoke('set_idle_destroy_enabled', { enabled: false });
    await invoke('set_persistence', { enabled: true });
    await invoke('set_delete_after_paste', { enabled: false });
    for (const [key, value] of [['app.quick_paste_hotkey', 'Ctrl+Alt+Shift+F10'], ['app.quick_paste_enabled', 'true'],
      ['app.language', 'en'], ['app.quick_paste_renderer', renderer]]) {
      await invoke('save_setting', settingWriteArgs(report.host_before.state, key, value));
    }
    const { state } = await invoke('get_clipboard_host_status');
    await invoke('clear_clipboard_history', {
      expectedHostInstanceId: state.service_instance_id,
      expectedPrivacyEpoch: state.privacy_epoch,
    });
    for (const row of rows) await invoke('add_manual_item', { content: row.content, contentType: 'text', tags: [], expectedPrivacyEpoch: null, confirmPersistence: false });
    report.history_before = await invoke('get_clipboard_history', { limit: 150, offset: 0, contentType: null });
    const originalIds = validateRows(report.history_before, rows);
    const readHistory = async label => {
      const observer = new LoggedProcess(historyObserver, [path.join(root, 'profile/clipboard.db'),
        String(report.desktop_original.pid), report.host_before.state.service_instance_id], root, 'history-' + label, environment(root));
      await completedCommand(observer, remaining(activeDeadline, 10000));
      const receipt = JSON.parse(observer.stdout.toString('utf8'));
      verifyHistoryReceipt(receipt, report.desktop_original, report.host_before, expected, rows, originalIds);
      return receipt;
    };
    report.history_host_before = await readHistory('before');
    await invoke('hide_window_cmd');
    report.bridge_cleanup = await bridge.finalize();
    assert(report.bridge_cleanup.close_confirmed, 'Main WebView observer did not close after setup');
    bridge = null;
    report.before_first_show = await request('observe');
    report.initial_panel_state = {
      tauri_matching_windows: report.before_first_show.windows.filter(window => window.pid === report.desktop_original.pid
        && window.title === '' && window.class_name === 'Tauri Window'
        && window.client_size?.width === 480 && window.client_size?.height === 360),
      mygo_processes: report.before_first_show.processes.filter(item => normalized(item.image) === normalized(helper)),
      meaning: 'Actual state immediately before first invocation after setup, not whole-application cold startup.',
    };
    let first = null, showIndex = 0;
    const inputRole = panel => renderer === 'mygo' ? { role: 'surface' } : { role: 'tauri', panel_hwnd: panel.hwnd };
    const show = async (purpose = 'measured-show') => {
      const index = showIndex++; let previousSample = null;
      await request('activate-target');
      const input = await request('keys', { role: 'target', key: 'hotkey' });
      const result = await boundedPoll('Passive panel visible with original editor focused', async budget => {
        const observedAt = performance.now();
        const observation = await request('observe', {}, budget);
        report.observations.push({ stage: 'show', show_index: index, purpose, observation,
          observer_roundtrip_ms: performance.now() - observedAt,
          native_sample_interval_ms: previousSample === null ? null
            : Number(BigInt(observation.observed_monotonic_ns) - previousSample) / 1e6 });
        previousSample = BigInt(observation.observed_monotonic_ns);
        const panel = verifyPanel(observation, renderer, report.desktop_original, helper, first, 'editor');
        return { panel, observation };
      }, activeDeadline, 12000, LATENCY_POLL_MS);
      first ??= result.panel;
      const { panel } = result;
      const control = { pid: panel.pid, panel_hwnd: panel.hwnd, role: 'search' };
      if (renderer === 'tauri') {
        const center = await boundedPoll('Visible search input', async budget => {
          const { snapshot } = await readTauriQuery(port, panel, Math.min(budget, 8000));
          return snapshot.document_visible && snapshot.input?.visible && !snapshot.input.disabled
            ? snapshot.input.center : null;
        }, activeDeadline);
        Object.assign(control, center);
      }
      const click = await request('click-search', control, 10000);
      const focused = await boundedPoll('Explicit search click activates the same panel', async budget => {
        const observation = await request('observe', {}, budget);
        verifyPanel(observation, renderer, report.desktop_original, helper, panel);
        return observation;
      }, activeDeadline);
      return { ...result, native_visible_passive_ms: latencyMs(input, result.observation), input, purpose, click, focused };
    };
    const hidden = async panel => boundedPoll('Panel hidden and original target foreground', async budget => {
      const observation = await request('observe', {}, budget);
      return !observation.windows.some(window => window.hwnd === panel.hwnd && window.visible)
        && observation.foreground.hwnd === observation.target_hwnd ? observation : null;
    }, activeDeadline);
    const observeQuery = async (panel, query, selected = null) => {
      const before = await request('observe');
      verifyPanel(before, renderer, report.desktop_original, helper, panel);
      const actual = renderer === 'tauri'
        ? await readTauriQuery(port, panel, remaining(activeDeadline, 8000))
        : await request('accessibility', { pid: panel.pid, panel_hwnd: panel.hwnd }, 10000);
      const observation = await request('observe');
      verifyPanel(observation, renderer, report.desktop_original, helper, panel);
      const qualified = renderer === 'tauri' ? domQueryObservation(actual.snapshot, panel, query, rows, selected)
        : { ...queryObservation(actual, panel, query, rows, selected), observer: 'owned_mygo_uia' };
      return { ...qualified, actual, observation_before: before, observation_after: observation };
    };
    const normalizeQuery = async trial => {
      const began = performance.now();
      const setup = await show('query-normalization');
      report.first_invocation ??= { ...setup, meaning: 'Unmeasured normalization invocation; not an application-cold or formal trial sample.' };
      const select = await request('keys', { ...inputRole(setup.panel), key: 'select-all' });
      const clear = await request('keys', { ...inputRole(setup.panel), key: 'backspace' });
      await delay(QUERY_SETUP_MS);
      const observed = await observeQuery(setup.panel, '');
      const receipt = { trial, setup, select, clear, observed, setup_wait_ms: QUERY_SETUP_MS,
        elapsed_ms: performance.now() - began, timing_sample: false };
      report.query_normalizations.push(receipt);
      assert.equal(observed.status, 'verified', 'Blank search state was not observed; setup remains unverified');
      await request('keys', { ...inputRole(setup.panel), key: 'escape' });
      receipt.hidden = await hidden(setup.panel);
      receipt.elapsed_ms = performance.now() - began;
    };
    for (let trial = 0; trial < WARMUPS + MEASURED; trial++) {
      assert(performance.now() < activeDeadline);
      await request('clear-target');
      await normalizeQuery(trial);
      const shown = await show(), selected = rows[7];
      await request('keys', { ...inputRole(shown.panel), key: 'select-all' });
      await request('keys', { ...inputRole(shown.panel), text: selected.query });
      await delay(QUERY_SETUP_MS);
      const enter = await request('keys', { ...inputRole(shown.panel), key: 'enter' });
      const targetObservations = []; let previousTargetSample = null;
      const target = await boundedPoll('Single Enter pasted the complete selected text', async budget => {
        const observedAt = performance.now();
        const value = await request('target-text', {}, budget);
        targetObservations.push({ observed_monotonic_ns: value.observed_monotonic_ns,
          observer_roundtrip_ms: performance.now() - observedAt,
          native_sample_interval_ms: previousTargetSample === null ? null
            : Number(BigInt(value.observed_monotonic_ns) - previousTargetSample) / 1e6 });
        previousTargetSample = BigInt(value.observed_monotonic_ns);
        return value.text === selected.content ? value : null;
      }, activeDeadline, 12000, LATENCY_POLL_MS);
      await hidden(shown.panel);
      report.trials.push({ trial, warmup: trial < WARMUPS, native_visible_passive_ms: shown.native_visible_passive_ms,
        enter_to_exact_target_ms: latencyMs(enter, target), native_paste_attempts: 1,
        selected_content_sha256: sha(Buffer.from(selected.content)), shown, enter, target, target_observations: targetObservations });
      await readHistory(String(trial));
    }
    const sampleResources = async (name, panel, mainHwnd) => {
      assert(remaining(activeDeadline, ARM_ACTIVE_MS) > SETTLE_MS + SAMPLE_MS + 1000, 'Complete resource interval must fit the arm budget');
      await delay(SETTLE_MS);
      const ledger = new ProcessLedger(report.desktop_original);
      const output = path.join(root, 'resources-' + name + '.jsonl'), fd = openSync(output, 'wx');
      const begin = performance.now(); let next = begin, lastTick = begin;
      try {
        do {
          const now = performance.now();
          assert(now < activeDeadline && now - lastTick <= 1000, 'Resource sampling gap or arm deadline exceeded');
          const value = await request('observe-processes', { panel_hwnd: panel.hwnd, panel_pid: panel.pid, main_hwnd: mainHwnd }, 1000);
          validateResourceState(value, panel, mainHwnd, name === 'visible');
          const sample = ledger.observe(value); writeSync(fd, Buffer.from(JSON.stringify({ ...sample, raw: value }) + '\n'));
          if (ledger.elapsedMs >= SAMPLE_MS) break;
          lastTick = now; next += SAMPLE_INTERVAL_MS;
          await delay(Math.max(0, next - performance.now()));
        } while (true);
        fsyncSync(fd);
      } finally { closeSync(fd); }
      const observation = await request('observe');
      if (name === 'visible') verifyPanel(observation, renderer, report.desktop_original, helper, panel);
      else assert(!observation.windows.some(window => window.hwnd === panel.hwnd && window.visible));
      return { ...ledger.summarize(), raw: { path: output, ...regular(output) }, observation_after: observation };
    };
    const visible = await show('resource-setup');
    const resourceSetupStarted = performance.now();
    const resourceQuery = rows[7];
    const resourceSelect = await request('keys', { ...inputRole(visible.panel), key: 'select-all' });
    const resourceInput = await request('keys', { ...inputRole(visible.panel), text: resourceQuery.query });
    await delay(QUERY_SETUP_MS);
    const resourceObservation = await observeQuery(visible.panel, resourceQuery.query, resourceQuery);
    report.resource_query_setup = { query: resourceQuery.query, expected_content: resourceQuery.content,
      select: resourceSelect, input: resourceInput, observed: resourceObservation,
      setup_wait_ms: QUERY_SETUP_MS, elapsed_ms: performance.now() - resourceSetupStarted, timing_sample: false };
    assert.equal(resourceObservation.status, 'verified', 'Resource query/result workload was not observed; resource comparison remains unverified');
    const mainWindows = visible.observation.windows.filter(window => window.pid === report.desktop_original.pid && window.title === 'DezirClip');
    assert.equal(mainWindows.length, 1, 'The same retained main window is required for both renderers');
    const mainHwnd = mainWindows[0].hwnd;
    report.resources.visible = await sampleResources('visible', visible.panel, mainHwnd);
    await request('keys', { ...inputRole(visible.panel), key: 'escape' }); await hidden(visible.panel);
    report.resources.hidden = await sampleResources('hidden', visible.panel, mainHwnd);
    report.history_host_after = await readHistory('after');
    report.host_after = report.history_host_after.status;
    const finalObservation = await request('observe');
    report.desktop_after = verifyOriginalDesktop(finalObservation, report.desktop_original);
    assert(finalObservation.windows.some(window => window.hwnd === mainHwnd && window.pid === report.desktop_after.pid && !window.visible),
      'The original main window must stay hidden through final Host verification');
    const measured = report.trials.filter(trial => !trial.warmup);
    assert.equal(measured.length, MEASURED);
    report.timing = Object.fromEntries(['native_visible_passive_ms', 'enter_to_exact_target_ms'].map(field => [field,
      { p50: percentile(measured.map(trial => trial[field]), 0.5), p95: percentile(measured.map(trial => trial[field]), 0.95) }]));
    report.status = 'passed';
  } catch (error) { report.status = 'failed'; report.error = String(error.stack ?? error); }
  finally {
    const cleanupStartedAt = new Date().toISOString();
    report.cleanup_started_at = cleanupStartedAt;
    report.desktop_before_cleanup = desktop ? { ...desktop.record } : null;
    const errors = [];
    if (bridge) {
      report.bridge_cleanup = await bridge.finalize();
      if (!report.bridge_cleanup.close_confirmed) errors.push('Actual CDP socket close was not confirmed');
    }
    if (native) {
      try {
        report.native_lifecycle = await stopManagedChild(native, () => native.request('stop', {}, 5000), 5000);
        report.native_process_exit = { ...native.record.process_exit };
        if (report.native_lifecycle.stop_error) errors.push(report.native_lifecycle.stop_error);
        if (report.native_lifecycle.input_error) errors.push(report.native_lifecycle.input_error);
        if (report.native_lifecycle.close_deadline_exceeded) errors.push('Original native cleanup close deadline expired');
        report.native_target_exit = native.record.closed_at ? await native.closed : null;
        if (existsSync(path.join(root, 'native-cleanup.json'))) report.cleanup = json(path.join(root, 'native-cleanup.json'));
        assert(report.native_lifecycle.close_confirmed, 'Owned cleanup close was not confirmed');
        assert.equal(report.native_target_exit.exit_code, 0); assert(!native.overflow && !native.error);
        assert(report.cleanup && !report.cleanup.native_error && !report.cleanup.bootstrap_error);
        assert.deepEqual(report.cleanup.native.remaining_owned_processes, []);
        assert.equal(report.cleanup.native.target_closed, true); assert.equal(report.cleanup.native.alternate_target_closed, true);
      } catch (error) { errors.push(String(error)); }
      finally {
        try {
          native.finish(); report.native_stream = native.nativeLog?.result?.native_stream ?? null;
          assert.equal(report.native_stream?.complete, true, 'Native raw log persistence and framing were not complete');
        } catch (error) { errors.push(String(error)); }
      }
    }
    if (desktop) {
      try {
        report.desktop_lifecycle = await finalizeManagedChild(desktop, 5000);
        report.desktop_process_exit = { ...desktop.record.process_exit };
        report.desktop_exit = desktop.record.closed_at ? await desktop.closed : null;
        if (report.desktop_lifecycle.kill_requested) errors.push('Original Desktop required controller fallback termination');
        if (report.desktop_lifecycle.close_deadline_exceeded) errors.push('Original Desktop close deadline expired');
        assert(report.desktop_lifecycle.close_confirmed, 'Original Desktop close was not confirmed');
        desktop.finish(); assert(!desktop.overflow && !desktop.error);
        const exitRecord = { ...desktop.record, ...report.desktop_exit };
        const verdict = desktopExitVerdict(exitRecord, cleanupStartedAt, report.cleanup?.native?.forced_cleanup_pids ?? []);
        report.desktop_exit_verdict = verdict;
        if (!verdict.allowed) {
          errors.push('Unexpected original Desktop exit: ' + verdict.exit_code_hex);
          report.desktop_crash_events = await collectOwnedCrashEvents({ ...report.desktop_original,
            started_at: exitRecord.started_at, closed_at: exitRecord.closed_at }, exitRecord, cleanupStartedAt);
        }
      }
      catch (error) { errors.push(String(error)); }
      finally { try { desktop.finish(); } catch (error) { errors.push(String(error)); } }
    }
    try {
      for (const input of report.input_bytes ?? []) for (const file of [input.source, input.path]) assert.deepEqual(regular(file), { bytes: input.bytes, sha256: input.sha256 });
      assert(sourceInputs.every(input => regular(input.path).sha256 === input.sha256));
      if (canary) { report.startup_canary_after = canarySnapshot(canary.directory); assert.deepEqual(report.startup_canary_after, canary); }
      report.inputs_unchanged = true;
    } catch (error) { errors.push(String(error)); }
    report.elapsed_ms = performance.now() - started;
    if (report.elapsed_ms > ARM_TOTAL_MS) errors.push('Original 1080 second arm budget exceeded');
    report.cleanup_errors = errors; if (errors.length) report.status = 'failed';
    report.reference = { path: path.join(root, 'report.json') }; save(report.reference.path, report);
  }
  assert.equal(report.status, 'passed', report.error ?? report.cleanup_errors.join('; '));
  return report;
}

export function validateComparisonContext(env, platform = process.platform, arch = process.arch) {
  validateCiContext(env, platform, env.GITHUB_SHA);
  assert.equal(arch, 'x64'); assert.equal(env.GITHUB_EVENT_NAME, 'workflow_dispatch');
  assert.equal(env.DZC_WINDOWS_PERFORMANCE_ENABLED, 'true', 'Explicit manual comparison opt-in is required');
}

export async function runComparison(args, env = process.env) {
  validateComparisonContext(env);
  assert.equal(normalized(path.resolve(args.desktop)), normalized(path.join(repository, 'target/release/dezirclip.exe')),
    'This comparison is limited to the release Desktop built by its owning job');
  assert.equal(normalized(path.resolve(args['history-observer'])),
    normalized(path.join(repository, 'target/release/examples/windows_performance_history.exe')),
    'The history observer must be built in the same job as the release Desktop');
  const version = json(path.join(repository, 'package.json')).version;
  const expected = { component_version: version, source_revision: env.GITHUB_SHA, source_state: 'verified_checkout',
    build_id: version + '@' + env.GITHUB_SHA, target: 'x86_64-pc-windows-msvc', toolkit_patch_id: toolkitPatchId };
  const functional = json(args['functional-report']);
  assert.equal(functional.kind, 'phase6_windows_native_functional'); assert.equal(functional.status, 'passed');
  assert.equal(functional.source_revision, expected.source_revision);
  assert.equal(functional.run_id, env.GITHUB_RUN_ID); assert.equal(functional.run_attempt, env.GITHUB_RUN_ATTEMPT);
  validateDesktopIdentity(functional.desktop_build_info_before, expected);
  for (const [arg, name] of [['desktop', 'dezirclip.exe'], ['helper', 'dzc-surface.exe']]) {
    const bound = functional.input_bytes.find(input => path.basename(input.path) === name);
    assert(bound && bound.sha256 === regular(args[arg]).sha256, 'Functional gate must test these exact binaries');
  }
  const quiet = json(args['quiet-note']);
  assert.equal(quiet.source_revision, env.GITHUB_SHA); assert.equal(quiet.run_id, env.GITHUB_RUN_ID); assert.equal(quiet.run_attempt, env.GITHUB_RUN_ATTEMPT);
  assert.equal(quiet.builds_finished, true); assert.equal(quiet.other_owned_measurements_running, false);
  assert.equal(quiet.shared_host_quiet_verified, false, 'A shared runner cannot attest physical host quiet');
  const root = owned(args['output-root'], realpathSync(env.RUNNER_TEMP));
  assert.match(path.basename(root), /^dezirclip-performance-[a-f0-9]{32}$/); assert(!existsSync(root)); mkdirSync(root);
  const rows = dataset(randomUUID().replaceAll('-', '').slice(0, 12).replace(/[0-9]/g, character => String.fromCharCode(97 + Number(character))));
  const report = { schema_version: 1, kind: 'phase6_windows_native_comparison_v1', status: 'running', source_revision: expected.source_revision,
    fixture_id: 'phase6-windows-native-comparison-v1', desktop_build_profile: 'release',
    fixture_sources: ['controller.mjs', '../native-windows-surface.mjs', '../native-windows-surface-common.mjs',
      '../native-windows-surface-target.py', '../native-windows-lifecycle.mjs', '../native-windows-crash-events.mjs', '../native-windows-clipboard.py',
      'process-sampler.mjs', 'tauri-query.mjs', 'native-stream.mjs',
      '../../../crates/dzc-host/examples/windows_performance_history.rs'].map(name => ({ name,
      ...regular(new URL(name, import.meta.url)) })),
    run_id: env.GITHUB_RUN_ID, run_attempt: env.GITHUB_RUN_ATTEMPT, order: ARMS, rows, arms: [],
    functional_gate: { path: args['functional-report'], ...regular(args['functional-report']) },
    quiet_note: { ...quiet, path: args['quiet-note'], ...regular(args['quiet-note']) },
    first_interactive_frame: null, search_ready: null, gpu: null, wakeups: null, ime: null, dpi: null, multi_monitor: null };
  try {
    for (const [index, renderer] of ARMS.entries()) report.arms.push(await runArm(args, expected, renderer, rows, root, index));
    report.status = 'passed';
  } catch (error) { report.status = 'failed'; report.error = String(error.stack ?? error); }
  finally {
    try {
      for (const { name, ...expected } of report.fixture_sources) assert.deepEqual(regular(new URL(name, import.meta.url)), expected);
    } catch (error) {
      report.status = 'failed';
      report.source_integrity_error = String(error);
      report.error ??= report.source_integrity_error;
    }
    save(path.join(root, 'comparison.json'), report);
  }
  assert.equal(report.status, 'passed', report.error);
  return report;
}

if (process.argv[1] && import.meta.url === pathToFileURL(path.resolve(process.argv[1])).href) {
  const args = {}, names = ['desktop', 'helper', 'helper-proof', 'python', 'functional-report', 'quiet-note', 'output-root', 'history-observer'];
  for (let index = 2; index < process.argv.length; index += 2) {
    const key = process.argv[index].slice(2); assert(names.includes(key) && process.argv[index + 1] && !Object.hasOwn(args, key)); args[key] = process.argv[index + 1];
  }
  assert(names.every(key => args[key]));
  runComparison(args).catch(error => exitFailedController(error));
}
