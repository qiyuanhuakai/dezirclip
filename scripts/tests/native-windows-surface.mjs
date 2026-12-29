import assert from 'node:assert/strict';
import { randomUUID } from 'node:crypto';
import { closeSync, existsSync, fsyncSync, mkdirSync, openSync, realpathSync, renameSync, writeSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import { performance } from 'node:perf_hooks';
import { mainWebviewTargets } from '../release-windows-desktop.mjs';
import { collectOwnedCrashEvents, desktopExitVerdict } from './native-windows-crash-events.mjs';
import { within, finalizeManagedChild, stopManagedChild, exitFailedController } from './native-windows-lifecycle.mjs';
import {
  repository, json, delay, normalized, regular, owned, save, copy, canarySnapshot, environment,
  LoggedProcess, NativeChannel, availablePort, fixedSurfaceInputs, toolkitPatchId, poll, Bridge,
  validateCiContext, validateBuildProof, validateDesktopIdentity, verifyPresented, verifyNativePanel,
  verifyNativeTauriPanel, verifyMainDestroyed, pasteDiagnosticDue, pasteDiagnosticObservation, completedCommand, settingWriteArgs,
} from './native-windows-surface-common.mjs';
export { validateCiContext, validateBuildProof, validateDesktopIdentity, verifyPresented, verifyNativePanel, verifyNativeTauriPanel,
  verifyMainDestroyed, mainBridgeReady, pasteDiagnosticDue, pasteDiagnosticObservation, completedCommand, Bridge } from './native-windows-surface-common.mjs';

export async function runSurfaceAcceptance(args, env = process.env) {
  const expected = { component_version: json(path.join(repository, 'package.json')).version, source_revision: env.GITHUB_SHA,
    source_state: 'verified_checkout', build_id: json(path.join(repository, 'package.json')).version + '@' + env.GITHUB_SHA,
    target: process.arch === 'arm64' ? 'aarch64-pc-windows-msvc' : 'x86_64-pc-windows-msvc', toolkit_patch_id: toolkitPatchId };
  validateCiContext(env, process.platform, expected.source_revision);
  const root = owned(args['output-root'], realpathSync(env.RUNNER_TEMP));
  assert.match(path.basename(root), /^dezirclip-surface-[a-f0-9]{32}$/);
  assert(!existsSync(root), 'Preserve any previous native run'); mkdirSync(root);
  const report = { schema_version: 1, kind: 'phase6_windows_native_functional', status: 'running', source_revision: expected.source_revision,
    run_id: env.GITHUB_RUN_ID, run_attempt: env.GITHUB_RUN_ATTEMPT, started_at: new Date().toISOString(), checks: [], observations: [],
    performance_scope: 'Observed show-to-native-visible latency and whole Desktop descendant process counters only; not first interactive frame, p50/p95, PSS/USS or a default-renderer performance gate.',
    limits: ['Actual production Desktop/Host/Surface using a fresh synthetic profile; no product installation.', 'No IME, multi-monitor, Linux, physical pointer dragging, accessibility conformance or helper update lifecycle claim.', 'Desktop descendant processes are terminated through retained original handles during fixture cleanup; natural application shutdown is not tested.'] };
  let native, desktop, bridge, movedHelper = null, sourceInputs = [], canary = null;
  let settingsState;
  const saveSetting = (key, value) => bridge.invoke('save_setting', settingWriteArgs(settingsState, key, value));
  const stage = async (name, action) => { const started = new Date().toISOString(); const evidence = await action(); report.checks.push({ name, status: 'passed', started_at: started, finished_at: new Date().toISOString(), evidence }); return evidence; };
  try {
    const destination = path.join(root, 'candidate'); mkdirSync(destination); mkdirSync(path.join(root, 'profile'));
    const desktopPath = path.join(destination, 'dezirclip.exe'), helper = path.join(destination, 'dzc-surface.exe');
    report.input_bytes = [copy(path.resolve(args.desktop), desktopPath), copy(path.resolve(args.helper), helper), copy(path.resolve(args['helper-proof']), path.join(root, 'helper.proof.json'))];
    const proof = json(args['helper-proof']);
    assert.equal(normalized(proof.executable), normalized(path.resolve(args.helper)));
    // Reject an old or unpatched helper before even its metadata-only execution.
    validateBuildProof(proof, proof.build_info, expected, regular(helper).sha256);
    sourceInputs = proof.inputs.map(item => {
      assert.equal(typeof item.path, 'string');
      assert(/^(?:frontends\/dzc-surface\/|clients\/go\/|design\/|tools\/)/.test(item.path)
        || fixedSurfaceInputs.has(item.path), 'Unexpected Surface build input scope');
      const file = owned(path.resolve(repository, item.path), repository, true); assert.equal(regular(file).sha256, item.sha256); return { path: file, ...regular(file) };
    });
    const metadata = new LoggedProcess(helper, ['--build-info'], root, 'surface-build-info', environment(root));
    await completedCommand(metadata, 10000);
    const info = JSON.parse(metadata.stdout.toString('utf8').trim()); validateBuildProof(proof, info, expected, regular(helper).sha256);
    report.surface_build_info = info; report.helper_proof = { path: args['helper-proof'], ...regular(args['helper-proof']) };
    const canaryDirectory = path.join(destination, '.dzc-surface.old-' + randomUUID()); mkdirSync(canaryDirectory);
    const marker = Buffer.from('Phase6 owned startup canary. Preserve these complete bytes.\n');
    const markerFd = openSync(path.join(canaryDirectory, 'marker.txt'), 'wx');
    try { writeSync(markerFd, marker); fsyncSync(markerFd); } finally { closeSync(markerFd); }
    canary = canarySnapshot(canaryDirectory); report.startup_canary_before = canary;
    const port = await availablePort(); report.cdp_port = port;
    native = new NativeChannel(args.python, root, expected.source_revision, port);
    await within(native.ready, 20000, 'Owned bootstrap did not become ready');
    const seedText = 'nativeupgradefixturemarker' + randomUUID().replaceAll('-', '') + '-native-a';
    const clipboard = new LoggedProcess(args.python, ['-B', fileURLToPath(new URL('./native-windows-clipboard.py', import.meta.url))], root, 'synthetic-clipboard-seed',
      { ...environment(root, true), DEZIRCLIP_NATIVE_CAPTURE_TEXT: seedText });
    await completedCommand(clipboard, 15000);
    await stage('independent_native_target_paste_calibration', async () => {
      const calibration = await native.request('target-preflight', { expected_text: seedText });
      assert.equal(calibration.actual_target_text, seedText);
      assert.equal(calibration.paste_attempts, 1);
      assert.equal(calibration.input.sent, 4);
      assert.equal(calibration.focus_before_input.foreground_hwnd, calibration.focus_before_input.target_hwnd);
      assert.equal(calibration.focus_before_input.own_thread_focus_hwnd, calibration.focus_before_input.edit_hwnd);
      assert.equal((await native.request('target-text')).text, '');
      return calibration;
    });
    const desktopEnv = { ...environment(root), WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS: `--remote-debugging-port=${port}`,
      WEBVIEW2_USER_DATA_FOLDER: path.join(root, 'webview'), DEZIRCLIP_DB_PATH: path.join(root, 'profile/clipboard.db') };
    desktop = new LoggedProcess(desktopPath, [], root, 'desktop', desktopEnv);
    assert(Number.isSafeInteger(desktop.child.pid)); report.desktop_original = await native.request('bind', { pid: desktop.child.pid });
    bridge = new Bridge(); await bridge.connect(port, report.observations);
    const actualIdentity = await bridge.invoke('get_build_info');
    validateDesktopIdentity(actualIdentity, expected);
    const dataPath = await bridge.invoke('get_data_path'); assert.equal(normalized(dataPath), normalized(path.join(root, 'profile')));
    report.desktop_build_info_before = actualIdentity; report.actual_data_path_before = dataPath;
    await bridge.invoke('focus_clipboard_window');
    await bridge.invoke('set_idle_destroy_enabled', { enabled: false });
    await bridge.invoke('set_persistence', { enabled: true });
    await bridge.invoke('set_delete_after_paste', { enabled: false });
    settingsState = (await bridge.invoke('get_clipboard_host_status')).state;
    await saveSetting('app.quick_paste_hotkey', 'Ctrl+Alt+Shift+F10');
    await saveSetting('app.quick_paste_enabled', 'true');
    await saveSetting('app.language', 'en');
    const token = randomUUID().slice(0, 8).replace(/[0-9]/g, character => String.fromCharCode(97 + Number(character)));
    const query = 'alphaprobe' + token, body = `Native Surface ${query} complete synthetic payload`;
    const other = `Native Surface omegaprobe${token} other synthetic payload`;
    const id = await bridge.invoke('add_manual_item', { content: body, contentType: 'text', tags: [], expectedPrivacyEpoch: null, confirmPersistence: false });
    const otherId = await bridge.invoke('add_manual_item', { content: other, contentType: 'text', tags: [], expectedPrivacyEpoch: null, confirmPersistence: false });
    assert(Number.isSafeInteger(id) && id !== 0 && Number.isSafeInteger(otherId) && id !== otherId);
    report.synthetic_entries = [{ id, content: body }, { id: otherId, content: other }];
    await saveSetting('app.quick_paste_renderer', 'mygo');
    await stage('mygo_releases_unused_tauri_webview', async () => {
      return poll('Unused Tauri Quick Paste WebView released', async () => {
        const response = await fetch(`http://127.0.0.1:${port}/json/list`, { signal: AbortSignal.timeout(1500) });
        assert.equal(response.status, 200);
        const targets = await response.json(); assert(Array.isArray(targets));
        report.observations.push({ stage: 'CDP-unused-tauri-overlay', targets });
        assert.equal(mainWebviewTargets(targets).length, 1, 'The existing main WebView must remain alive');
        const quickPasteTargets = targets.filter(target => {
          try { return target.type === 'page' && new URL(target.url).searchParams.get('window') === 'quick-paste'; }
          catch { return false; }
        });
        return quickPasteTargets.length === 0 ? { targets, unused_quick_paste_webview_count: 0 } : null;
      });
    });
    let first;
    const activateAndShow = async (expectedPid = null) => {
      await native.request('activate-target'); const started = performance.now();
      await native.request('keys', { role: 'target', key: 'hotkey' });
      let attempts = 0;
      const evidence = await poll('Actual native Quick Paste', async () => {
        let status, observation;
        try {
          status = await bridge.invoke('get_quick_paste_surface_status'); observation = await native.request('observe');
          return { ...verifyPresented(status, observation, helper, expectedPid), status, observation };
        } catch (error) {
          assert(++attempts <= 128, 'Native show failure diagnostic bound exceeded');
          report.observations.push({ stage: 'native-show-pending', expected_pid: expectedPid, attempt: attempts,
            elapsed_ms: performance.now() - started, status, error: String(error.message ?? error).slice(0, 1024),
            helper_processes: observation?.processes.filter(item => normalized(item.image) === normalized(helper))
              .map(({ pid, running, exit_code, creation_time_100ns }) => ({ pid, running, exit_code, creation_time_100ns })),
            helper_windows: observation?.windows.filter(window => observation.processes.some(item => item.pid === window.pid
              && normalized(item.image) === normalized(helper))), foreground: observation?.foreground });
          return null;
        }
      });
      evidence.observed_hotkey_to_native_visible_ms = performance.now() - started;
      evidence.first_interactive_frame_measured = false; return evidence;
    };
    const focusSurfaceSearch = async panel => {
      await poll('Exact native search is exposed before pointer input', async () => {
        const result = await native.request('accessibility', { pid: panel.pid });
        return result.elements.some(item => item.name === 'Search…' && item.control_type === 'ControlType.Edit'
          && item.enabled && !item.offscreen);
      });
      const click = await native.request('click-surface-control', { pid: panel.pid, panel_hwnd: panel.hwnd, role: 'search' });
      const result = await poll('Explicit search click focuses the managed panel', async () => {
        const observed = await native.request('observe');
        return observed.foreground.hwnd === panel.hwnd && observed.foreground.pid === panel.pid ? observed : null;
      });
      return { click, observation: result };
    };
    first = await stage('actual_hotkey_cold_native_show', () => activateAndShow());
    await stage('actual_escape_restores_target', async () => {
      await focusSurfaceSearch(first);
      await native.request('keys', { role: 'surface', key: 'escape' });
      const observation = await poll('Escape hide and actual target foreground', async () => {
        const status = await bridge.invoke('get_quick_paste_surface_status'), observed = await native.request('observe');
        return !status.visible && !observed.windows.some(w => w.pid === first.pid && w.visible)
          && observed.foreground.hwnd === observed.target_hwnd ? observed : null;
      });
      assert.equal((await native.request('target-text')).text, ''); return observation;
    });
    for (let cycle = 0; cycle < 2; cycle++) await stage('warm_show_hide_reuse_' + (cycle + 1), async () => {
      const shown = await activateAndShow(first.pid); assert.equal(shown.hwnd, first.hwnd); assert.equal(shown.session_id, first.session_id);
      assert.equal(shown.creation_time_100ns, first.creation_time_100ns);
      await native.request('keys', { role: 'target', key: 'hotkey' });
      await poll('Actual hotkey hide', async () => !(await bridge.invoke('is_quick_paste_visible'))
        && !(await native.request('observe')).windows.some(w => w.pid === first.pid && w.visible));
      return shown;
    });
    await stage('external_blur_does_not_restore_previous_target', async () => {
      await focusSurfaceSearch(await activateAndShow(first.pid));
      const alternate = await native.request('click-alternate');
      const result = await poll('External blur hides without taking focus back', async () => {
        const status = await bridge.invoke('get_quick_paste_surface_status'), observation = await native.request('observe');
        return !status.visible && !observation.windows.some(w => w.pid === first.pid && w.visible)
          && observation.foreground.hwnd === alternate.hwnd ? { status, observation } : null;
      });
      await delay(250);
      const delayed = await native.request('observe'); assert.equal(delayed.foreground.hwnd, alternate.hwnd);
      return { ...result, delayed, external_focus_preserved: true };
    });
    await stage('native_search_selection_and_real_target_paste', async () => {
      await native.request('clear-target'); await focusSurfaceSearch(await activateAndShow(first.pid));
      await native.request('keys', { role: 'surface', key: 'select-all' }); await native.request('keys', { role: 'surface', text: query });
      const accessibility = await poll('Actual accessible matching result', async () => {
        const result = await native.request('accessibility', { pid: first.pid });
        return result.elements.some(item => item.name === body && item.enabled && !item.offscreen)
          && result.elements.some(item => item.value === query)
          && !result.elements.some(item => item.name === other && !item.offscreen) ? result : null;
      }, 15000);
      const selectedAt = performance.now(); await native.request('keys', { role: 'surface', key: 'enter' });
      const pasteDeadline = performance.now() + 12000;
      let pasteAttempt = 0, pasteDiagnostics = 0;
      await poll('Actual selected text pasted into the native target', async () => {
        // The exact original target text remains the only success predicate.
        if ((await native.request('target-text')).text === body) return true;
        const attempt = ++pasteAttempt;
        if (pasteDiagnosticDue(attempt, pasteDiagnostics) && performance.now() < pasteDeadline) {
          const budget = Math.max(1, Math.min(200, pasteDeadline - performance.now()));
          const [status, observed] = await Promise.allSettled([
            bridge.invoke('get_quick_paste_surface_status', {}, budget),
            native.request('observe', {}, budget),
          ]);
          report.observations.push(pasteDiagnosticObservation(attempt, status, observed, first.pid));
          pasteDiagnostics++;
        }
        return false;
      }, 12000, pasteDeadline);
      const after = await native.request('observe'); assert.equal(after.foreground.hwnd, after.target_hwnd);
      assert.equal(await bridge.invoke('is_quick_paste_visible'), false);
      const history = await bridge.invoke('get_clipboard_history', { limit: 150, offset: 0, contentType: null });
      assert(history.some(item => item.id === id), 'Successful paste must retain the selected fixture record');
      return { entry_id: id, actual_target_text: body, accessibility, observation_after: after,
        selection_to_target_text_ms: performance.now() - selectedAt, native_paste_attempts: 1, stored_record_retained: true };
    });
    await stage('passive_native_pointer_selection_into_original_editor', async () => {
      await native.request('clear-target');
      const panel = await activateAndShow(first.pid);
      await poll('Synthetic row is exposed for pointer selection', async () => {
        const visible = await native.request('accessibility', { pid: panel.pid });
        return visible.elements.some(item => item.name === body && item.control_type === 'ControlType.Button'
          && item.enabled && !item.offscreen);
      });
      const click = await native.request('click-surface-control', {
        pid: panel.pid, panel_hwnd: panel.hwnd, role: 'fixture-row', name: body,
      });
      const after = await poll('Pointer selection pastes exactly once into the original editor', async () => {
        const target = await native.request('target-text');
        if (target.text !== body || await bridge.invoke('is_quick_paste_visible')) return null;
        assert.equal(target.target_focus.foreground_hwnd, target.target_focus.target_hwnd);
        assert.equal(target.target_focus.own_thread_focus_hwnd, target.target_focus.edit_hwnd);
        return target;
      });
      assert(!after.target_focus.messages.some(message => message.message === 0x0008 && message.hwnd === after.target_focus.edit_hwnd
        && BigInt(message.observed_monotonic_ns) >= BigInt(click.input_monotonic_ns)),
      'Selecting a row by pointer must never take the editor keyboard focus');
      return { entry_id: id, click, after };
    });
    await stage('protected_content_is_unavailable_and_not_consumed', async () => {
      const previous = first;
      await bridge.invoke('focus_clipboard_window');
      // Opening main deliberately revokes the old Surface session. Warm reuse
      // applies inside a session, not across this explicit lifecycle boundary.
      const stopped = await poll('Main show revokes the original helper', async () => {
        const status = await bridge.invoke('get_quick_paste_surface_status');
        const observation = await native.request('observe');
        const process = observation.processes.find(item => item.pid === previous.pid);
        assert.equal(process?.creation_time_100ns, previous.creation_time_100ns);
        if (process.running || status.managed_pid !== null) return null;
        assert.equal(process.exit_code, 0);
        return { status, observation, original_process: process };
      });
      const protectedQuery = 'protectedprobe' + token;
      const protectedBody = `Synthetic protected Surface ${protectedQuery} payload`;
      const protectedId = await bridge.invoke('add_manual_item', { content: protectedBody, contentType: 'text', tags: ['sensitive'], expectedPrivacyEpoch: null, confirmPersistence: false });
      assert(Number.isSafeInteger(protectedId) && protectedId !== 0);
      const before = await bridge.invoke('get_clipboard_history', { limit: 150, offset: 0, contentType: null });
      assert(before.some(item => item.id === protectedId && item.tags?.includes('sensitive')));
      await native.request('clear-target'); first = await activateAndShow();
      assert.notEqual(first.session_id, previous.session_id, 'Main revocation must create a fresh Surface session');
      await focusSurfaceSearch(first);
      await native.request('keys', { role: 'surface', key: 'select-all' });
      await native.request('keys', { role: 'surface', text: protectedQuery });
      const accessibility = await poll('Actual restricted search has no protected result', async () => {
        const result = await native.request('accessibility', { pid: first.pid });
        assert(!result.elements.some(item => item.name.includes(protectedBody)), 'Protected body appeared in the native accessibility tree');
        return result.elements.some(item => item.value === protectedQuery)
          && result.elements.some(item => item.name === 'No results' && !item.offscreen)
          && !result.elements.some(item => [body, other].includes(item.name) && !item.offscreen) ? result : null;
      }, 15000);
      await native.request('keys', { role: 'surface', key: 'enter' });
      await delay(300);
      const status = await bridge.invoke('get_quick_paste_surface_status');
      assert.equal((await native.request('target-text')).text, '');
      const after = await bridge.invoke('get_clipboard_history', { limit: 150, offset: 0, contentType: null });
      assert(after.some(item => item.id === protectedId && item.tags?.includes('sensitive')));
      assert(after.some(item => item.id === id) && after.some(item => item.id === otherId));
      // Enter on an empty result deliberately leaves the panel open. End this
      // stage with a real Escape before the next stage sends a toggle hotkey.
      await native.request('keys', { role: 'surface', key: 'escape' });
      const dismissed = await poll('Restricted empty panel dismissed with Escape', async () => {
        const status = await bridge.invoke('get_quick_paste_surface_status');
        const observation = await native.request('observe');
        return !status.visible && !observation.windows.some(window => window.pid === first.pid && window.visible)
          && observation.foreground.hwnd === observation.target_hwnd ? { status, observation } : null;
      });
      return { entry_id: protectedId, actual_target_text: '', attempts: 1, status, accessibility,
        previous_session: previous, confirmed_previous_exit: stopped, new_session: first, dismissed,
        original_protected_record_retained: true, ordinary_fixture_records_retained: true,
        scope: 'Actual restricted UI search excludes the protected row and Enter cannot submit it. No forged protected-ID private frame or populated sequential queue is claimed.' };
    });
    await stage('real_privacy_epoch_revokes_native_display', async () => {
      await native.request('clear-target'); await activateAndShow(first.pid);
      const before = await bridge.invoke('get_clipboard_host_status');
      assert.equal(before.state.service_instance_id, settingsState.service_instance_id);
      assert.equal(before.state.privacy_epoch, settingsState.privacy_epoch);
      const originalScope = { expectedHostInstanceId: before.state.service_instance_id, expectedEpoch: before.state.privacy_epoch };
      await bridge.invoke('set_privacy_session_owned', { enabled: true, durationMs: null, ...originalScope });
      const after = await bridge.invoke('get_clipboard_host_status');
      assert.equal(before.state.service_instance_id, after.state.service_instance_id);
      assert(after.state.privacy_epoch > before.state.privacy_epoch);
      settingsState = after.state;
      const hidden = await poll('Native display revoked after actual epoch change', async () => {
        const status = await bridge.invoke('get_quick_paste_surface_status'), observation = await native.request('observe');
        return !status.visible && !observation.windows.some(w => w.pid === first.pid && w.visible) ? { status, observation } : null;
      });
      await native.request('activate-target'); await native.request('keys', { role: 'target', key: 'enter' }); await delay(300);
      assert.equal((await native.request('target-text')).text, '', 'Enter after revoked display must not paste the old selection');
      await assert.rejects(bridge.invoke('set_privacy_session_owned', { enabled: false, durationMs: null, ...originalScope }));
      await bridge.invoke('set_privacy_session_owned', { enabled: false, durationMs: null,
        expectedHostInstanceId: after.state.service_instance_id, expectedEpoch: after.state.privacy_epoch });
      const restored = await bridge.invoke('get_clipboard_host_status');
      assert.equal(restored.state.service_instance_id, after.state.service_instance_id);
      assert(restored.state.privacy_epoch > after.state.privacy_epoch);
      assert.equal(restored.privacy.active, false);
      settingsState = restored.state;
      return { before: before.state, after: after.state, hidden, stale_foreground_enter_pasted: false,
        boundary: 'Native user-observable revocation; not forged private-pipe stale-action injection.' };
    });
    await stage('switch_to_tauri_confirms_actual_helper_exit', async () => {
      const managedBeforeStop = await activateAndShow();
      await saveSetting('app.quick_paste_renderer', 'tauri');
      const observation = await poll('Original helper exited after renderer switch', async () => {
        const value = await native.request('observe'); return value.processes.filter(p => normalized(p.image) === normalized(helper)).every(p => !p.running) ? value : null;
      });
      assert.equal(observation.processes.find(p => p.pid === managedBeforeStop.pid)?.exit_code, 0,
        'The actual normally stopped managed process must exit successfully');
      assert.equal((await bridge.invoke('get_quick_paste_surface_status')).managed_pid, null);
      await native.request('activate-target'); await native.request('keys', { role: 'target', key: 'hotkey' });
      const tauri = await poll('Actual restored Tauri Quick Paste', async () => {
        const visible = await bridge.invoke('is_quick_paste_visible');
        const observed = await native.request('observe');
        if (!visible) return null;
        return { ...observed, panel: verifyNativeTauriPanel(observed, desktop.child.pid) };
      });
      await bridge.invoke('hide_quick_paste');
      const tauriHidden = await poll('Original Tauri panel is actually hidden before reuse', async () => {
        const observed = await native.request('observe');
        return !observed.windows.some(window => window.hwnd === tauri.panel.hwnd && window.visible) ? observed : null;
      });
      await native.request('activate-target'); await native.request('keys', { role: 'target', key: 'hotkey' });
      const tauriWarm = await poll('Reused Tauri panel is visible while the editor remains foreground', async () => {
        if (!await bridge.invoke('is_quick_paste_visible')) return null;
        const observed = await native.request('observe');
        const panel = verifyNativeTauriPanel(observed, desktop.child.pid);
        assert.equal(panel.hwnd, tauri.panel.hwnd, 'Warm Tauri show must reuse the original native window');
        assert.deepEqual(panel.rect, tauri.panel.rect);
        return { ...observed, panel };
      });
      await bridge.invoke('hide_quick_paste');
      assert.deepEqual(canarySnapshot(canary.directory), canary);
      return { managed_before_stop: managedBeforeStop, original_helper_exit: observation, actual_tauri_window: tauri,
        actual_tauri_hidden_before_reuse: tauriHidden, actual_tauri_warm_window: tauriWarm,
        startup_canary_preserved_after_actual_helper_run: true };
    });
    await stage('missing_owned_helper_falls_back_to_real_tauri', async () => {
      movedHelper = helper + '.qa-unavailable'; assert(!existsSync(movedHelper)); renameSync(helper, movedHelper);
      await saveSetting('app.quick_paste_renderer', 'mygo');
      await native.request('activate-target'); await native.request('keys', { role: 'target', key: 'hotkey' });
      const result = await poll('Actual Tauri fallback', async () => {
        const status = await bridge.invoke('get_quick_paste_surface_status');
        const tauriVisible = await bridge.invoke('is_quick_paste_visible');
        const observation = await native.request('observe');
        if (status.managed_pid !== null || status.last_error !== 'renderer_unavailable' || !tauriVisible) return null;
        return { status, observation, panel: verifyNativeTauriPanel(observation, desktop.child.pid), tauri_window_visible: true };
      });
      await bridge.invoke('hide_quick_paste'); await saveSetting('app.quick_paste_renderer', 'tauri');
      assert(!existsSync(helper)); renameSync(movedHelper, helper); movedHelper = null;
      assert.equal(regular(helper).sha256, proof.sha256); return result;
    });
    await stage('inactive_tauri_history_click_preserves_edit_and_search_takes_focus', async () => {
      await bridge.invoke('set_window_pinned', { pinned: true });
      await bridge.invoke('focus_clipboard_window');
      const marker = 'Rename probe ' + token;
      const item = await bridge.invoke('add_manual_item', { content: marker, contentType: 'text', tags: [],
        expectedPrivacyEpoch: settingsState.privacy_epoch, expectedHostInstanceId: settingsState.service_instance_id, confirmPersistence: false });
      assert(Number.isSafeInteger(item) && item !== 0);
      const main = await poll('Original visible main window', async () => (await native.request('observe')).windows.find(
        w => w.visible && w.pid === desktop.child.pid && w.title === 'DezirClip' && w.class_name === 'Tauri Window'));
      const read = async expression => {
        const result = await bridge.command('Runtime.evaluate', { expression, returnByValue: true });
        if (result.exceptionDetails) throw new Error(JSON.stringify(result.exceptionDetails));
        return result.result?.value;
      };
      const clickControl = async (selector, expected) => {
        const point = await poll('Visible unoccluded fixture control', () => read(`(() => {
          const el = document.querySelector(${JSON.stringify(selector)});
          if (!el || !el.textContent.includes(${JSON.stringify(expected)})) return null;
          const box = el.getBoundingClientRect(), x = box.left + box.width / 2, y = box.top + box.height / 2;
          const hit = document.elementFromPoint(x, y);
          if (!hit || !el.contains(hit) || hit.closest("button")) return null;
          return { x: x / innerWidth, y: y / innerHeight };
        })()`));
        return native.request('click-main-control', { main_hwnd: main.hwnd, ...point });
      };
      // focus_clipboard_window schedules activation after the WebView draws.
      // Finish that transition before giving the editor its one activation.
      await poll('Main window completed its initial activation', async () =>
        (await native.request('observe')).foreground?.hwnd === main.hwnd);
      await native.request('activate-target');
      await native.request('clear-target');
      const click = await clickControl('#clipboard-item-' + item + '[data-test-clipboard-item]', marker);
      const after = await poll('Main row pastes the exact marker in the still-active editor', async () => {
        const result = await native.request('target-text');
        return result.text === marker ? result : null;
      });
      assert.equal(after.target_focus.foreground_hwnd, after.target_focus.target_hwnd);
      assert.equal(after.target_focus.own_thread_focus_hwnd, after.target_focus.edit_hwnd);
      assert(!after.target_focus.messages.some(m => m.message === 0x0008 && m.hwnd === after.target_focus.edit_hwnd
        && BigInt(m.observed_monotonic_ns) >= BigInt(click.input_monotonic_ns)), 'The edit control cannot lose focus even briefly');
      const search = await clickControl('[data-clipboard-search] input', '');
      await poll('Explicit search receives both OS and DOM focus', async () =>
        (await native.request('observe')).foreground.hwnd === main.hwnd &&
        read('document.activeElement?.matches("[data-clipboard-search] input")'));
      await bridge.invoke('set_window_pinned', { pinned: false });
      return { click, after, search };
    });
    report.desktop_build_info_after = await bridge.invoke('get_build_info');
    assert.deepEqual(report.desktop_build_info_after, report.desktop_build_info_before);
    report.actual_data_path_after = await bridge.invoke('get_data_path'); assert.equal(normalized(report.actual_data_path_after), normalized(dataPath));
    report.managed_status_before_idle_destroy = await bridge.invoke('get_quick_paste_surface_status');
    assert.equal(report.managed_status_before_idle_destroy.managed_pid, null);
    await stage('main_idle_destroy_then_actual_native_cold_and_warm_show', async () => {
      await bridge.invoke('focus_clipboard_window');
      const before = await native.request('observe');
      const main = before.windows.filter(window => window.pid === desktop.child.pid && window.title === 'DezirClip');
      assert.equal(main.length, 1, 'Bind the actual original main HWND before idle destruction');
      await saveSetting('app.quick_paste_renderer', 'mygo');
      await bridge.invoke('set_idle_destroy_seconds', { seconds: 5 });
      await bridge.invoke('set_idle_destroy_enabled', { enabled: true });
      await bridge.invoke('hide_window_cmd');
      const destroyed = await poll('Actual idle destruction of the original main HWND', async () => {
        const observed = await native.request('observe');
        try { verifyMainDestroyed(observed, desktop.child.pid, main[0].hwnd); return observed; } catch { return null; }
      }, 30000);
      // The main bridge is now gone. Observe only original native processes,
      // windows and foreground; no fabricated supervisor status substitutes.
      bridge.close();
      const activateWithoutMain = async (expectedPid = null) => {
        await native.request('activate-target'); await native.request('keys', { role: 'target', key: 'hotkey' });
        return poll('Actual native Surface while main is destroyed', async () => {
          const observed = await native.request('observe');
          try {
            verifyMainDestroyed(observed, desktop.child.pid, main[0].hwnd);
            return { ...verifyNativePanel(observed, helper, expectedPid), observation: observed };
          } catch { return null; }
        });
      };
      const toggleWithoutMain = async pid => {
        await native.request('keys', { role: 'target', key: 'hotkey' });
        return poll('Native shortcut hides and preserves the target without main', async () => {
          const observed = await native.request('observe');
          verifyMainDestroyed(observed, desktop.child.pid, main[0].hwnd);
          return !observed.windows.some(window => window.pid === pid && window.visible)
            && observed.foreground.hwnd === observed.target_hwnd ? observed : null;
        });
      };
      const cold = await activateWithoutMain();
      const coldHidden = await toggleWithoutMain(cold.pid);
      const warm = await activateWithoutMain(cold.pid);
      assert.equal(warm.hwnd, cold.hwnd); assert.equal(warm.creation_time_100ns, cold.creation_time_100ns);
      const warmHidden = await toggleWithoutMain(warm.pid);
      assert.deepEqual(canarySnapshot(canary.directory), canary);
      return { original_main: main[0], destroyed, cold, coldHidden, warm, warmHidden,
        inspection: 'Independent actual Win32 process/window/foreground observations after the main CDP bridge was destroyed.' };
    });
    assert(sourceInputs.every(item => regular(item.path).sha256 === item.sha256));
    for (const input of report.input_bytes) assert.deepEqual(regular(input.source), { bytes: input.bytes, sha256: input.sha256 });
    for (const input of report.input_bytes) assert.deepEqual(regular(input.path), { bytes: input.bytes, sha256: input.sha256 });
    report.status = 'passed';
    report.remaining_native_acceptance = ['Forged protected-ID private-frame injection; uncertain paste or native-target refusal with a populated sequential queue.',
      'IME composition, DPI/multiple monitors and update-time helper exit.', 'Repeatable same-function Tauri/MyGo cold/warm first-interactive-frame and whole-process performance comparison.'];
  } catch (error) {
    report.status = 'failed'; report.error = String(error.stack ?? error);
  } finally {
    const cleanupStartedAt = new Date().toISOString();
    report.cleanup_started_at = cleanupStartedAt;
    report.desktop_before_cleanup = desktop ? { ...desktop.record } : null;
    const errors = [];
    if (bridge?.socket?.readyState === WebSocket.OPEN) {
      try {
        await bridge.invoke('hide_quick_paste');
        if (settingsState) await saveSetting('app.quick_paste_renderer', 'tauri');
      } catch (error) { errors.push(String(error)); }
    }
    if (bridge) {
      report.bridge_cleanup = await bridge.finalize();
      if (!report.bridge_cleanup.close_confirmed) errors.push('Actual CDP socket close was not confirmed');
    }
    if (native) {
      try {
        report.native_lifecycle = await stopManagedChild(native, () => native.request('stop'), 15000);
        report.native_process_exit = { ...native.record.process_exit };
        if (report.native_lifecycle.stop_error) errors.push(report.native_lifecycle.stop_error);
        if (report.native_lifecycle.input_error) errors.push(report.native_lifecycle.input_error);
        if (report.native_lifecycle.close_deadline_exceeded) errors.push('Original native cleanup close deadline expired');
        report.native_target_exit = native.record.closed_at ? await native.closed : null;
        if (existsSync(path.join(root, 'native-cleanup.json'))) report.cleanup = json(path.join(root, 'native-cleanup.json'));
        assert(report.native_lifecycle.close_confirmed, 'Owned cleanup did not finish; termination is unconfirmed');
        assert.equal(report.native_target_exit.exit_code, 0); assert(!native.overflow && !native.error);
        assert(report.cleanup && !report.cleanup.native_error && !report.cleanup.bootstrap_error);
        assert.deepEqual(report.cleanup.native.remaining_owned_processes, []); assert.equal(report.cleanup.native.target_closed, true);
        assert.equal(report.cleanup.native.alternate_target_closed, true);
      } catch (error) { errors.push(String(error)); }
      finally { try { native.finish(); } catch (error) { errors.push(String(error)); } }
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
    if (movedHelper) {
      try { const helper = path.join(root, 'candidate/dzc-surface.exe'); assert(!existsSync(helper)); renameSync(movedHelper, helper); report.unavailable_helper_bytes_restored = true; }
      catch (error) { errors.push(String(error)); }
    }
    try {
      const copies = (report.input_bytes ?? []).map(input => {
        assert.deepEqual(regular(input.source), { bytes: input.bytes, sha256: input.sha256 });
        assert.deepEqual(regular(input.path), { bytes: input.bytes, sha256: input.sha256 });
        return { source: input.source, path: input.path, sha256: input.sha256 };
      });
      assert(sourceInputs.every(input => regular(input.path).sha256 === input.sha256));
      report.input_integrity_after = { copied_originals: copies, helper_source_inputs_checked: sourceInputs.length, unchanged: true };
      if (canary) { report.startup_canary_after = canarySnapshot(canary.directory); assert.deepEqual(report.startup_canary_after, canary); }
    } catch (error) { errors.push('Input integrity: ' + String(error)); }
    report.cleanup_errors = errors; if (errors.length) report.status = 'failed';
    report.finished_at = new Date().toISOString();
    const reference = save(path.join(root, 'report.json'), report); console.log(JSON.stringify(reference));
  }
  assert.equal(report.status, 'passed', report.error ?? report.cleanup_errors.join('; '));
  return report;
}

if (process.argv[1] && import.meta.url === pathToFileURL(path.resolve(process.argv[1])).href) {
  const args = {};
  for (let index = 2; index < process.argv.length; index += 2) {
    const key = process.argv[index].slice(2); assert(['desktop', 'helper', 'helper-proof', 'python', 'output-root'].includes(key) && process.argv[index + 1]);
    assert(!Object.hasOwn(args, key)); args[key] = process.argv[index + 1];
  }
  assert(['desktop', 'helper', 'helper-proof', 'python', 'output-root'].every(key => args[key]));
  runSurfaceAcceptance(args).catch(error => exitFailedController(error));
}
