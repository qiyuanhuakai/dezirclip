import assert from 'node:assert/strict';
import { spawn, spawnSync } from 'node:child_process';
import { randomUUID } from 'node:crypto';
import { existsSync, mkdirSync, realpathSync } from 'node:fs';
import path from 'node:path';
import { performance } from 'node:perf_hooks';
import {
  Bridge, LoggedProcess, NativeChannel, availablePort, copy, delay, environment,
  json, normalized, owned, regular, save, sha, validateCiContext, validateDesktopIdentity,
} from '../native-windows-surface-common.mjs';
import { exitFailedController, finalizeManagedChild, stopManagedChild, within } from '../native-windows-lifecycle.mjs';
import { desktopExitVerdict } from '../native-windows-crash-events.mjs';

const baseline = '02d378d1e397ce996bf544791ff2a05d9b1da912';
const candidate = '216a827117a41f1baa9a02e9e1a019b42696bf59';
const rows = 160, firstPage = 120;
const marker = number => 'R8Entry' + String(number).padStart(4, '0');
const corpus = Array.from({ length: rows }, (_, index) => marker(index + 1) + ' synthetic desktop performance record');
const queries = [9, 65, 14, 98, 21, 57, 33, 75, 3, 69, 18, 82];
const pollMs = 20;

function exec(exe, args, env = process.env) {
  const result = spawnSync(exe, args, { env, encoding: 'utf8', timeout: 12000, windowsHide: true });
  if (result.error) throw result.error;
  assert.equal(result.status, 0, result.stderr);
  return result.stdout;
}

function seed(directory, cli, python) {
  mkdirSync(directory);
  const db = path.join(directory, 'clipboard.db');
  const env = { ...environment(directory), DEZIRCLIP_DB_PATH: db };
  for (const line of corpus) exec(cli, ['add', line], env);
  const script = [
    'import sqlite3, sys',
    'from contextlib import closing',
    'with closing(sqlite3.connect(sys.argv[1])) as db:',
    '    with db:',
    '        db.executemany("INSERT OR REPLACE INTO settings(key,value) VALUES(?,?)", [',
    "            ('app.language', 'en'), ('app.compact_mode', 'false'), ('app.silent_start', 'false'),",
    "            ('app.idle_destroy_enabled', 'false'), ('app.show_search_box', 'true'),",
    "            ('app.disable_webview_gpu', 'true'), ('app.quick_paste_enabled', 'false'),",
    "            ('app.update_auto_check', 'false'), ('app.edge_docking', 'false'),",
    '        ])',
    '    db.execute("PRAGMA wal_checkpoint(TRUNCATE)").fetchone()',
  ].join('\n');
  exec(python, ['-I', '-B', '-c', script, db], env);
  return db;
}

function historyPresentation(select = false) {
  function visibleBox(element, limit) {
    const rect = element.getBoundingClientRect();
    const left = Math.max(rect.left, limit.left, 0), right = Math.min(rect.right, limit.right, innerWidth);
    const top = Math.max(rect.top, limit.top, 0), bottom = Math.min(rect.bottom, limit.bottom, innerHeight);
    if (right <= left || bottom <= top) return null;
    if (element.checkVisibility && !element.checkVisibility({ checkOpacity: true, checkVisibilityCSS: true })) return null;
    return { left, top, right, bottom };
  }
  const viewport = { left: 0, top: 0, right: innerWidth, bottom: innerHeight };
  const fields = [...document.querySelectorAll('input')].filter(input =>
    /search clipboard|搜索剪切板|搜尋剪貼簿/i.test(input.placeholder + ' ' + input.getAttribute('aria-label')) &&
    !input.disabled && !input.readOnly && visibleBox(input, viewport));
  const input = fields.length === 1 ? fields[0] : null;
  if (select && input) {
    input.focus();
    input.select();
  }
  const list = document.querySelector('.history-list-container');
  const scroller = list && [...list.querySelectorAll('div')].find(element =>
    element.scrollHeight > element.clientHeight && /auto|scroll/.test(getComputedStyle(element).overflowY)
    && visibleBox(element, viewport));
  const listBox = scroller ? visibleBox(scroller, viewport) : list && visibleBox(list, viewport);
  const records = listBox ? [...list.querySelectorAll('[id^="clipboard-item-"]')].flatMap(element => {
    const text = element.textContent.match(/R8Entry\d{4} synthetic desktop performance record/g) ?? [];
    return text.length === 1 && visibleBox(element, listBox) ? [text[0]] : [];
  }) : [];
  return {
    document_visible: document.visibilityState === 'visible',
    app_root_has_children: Boolean(document.getElementById('root')?.childElementCount),
    value: input?.value ?? null,
    focused: input !== null && document.activeElement === input,
    records,
    device_pixel_ratio: devicePixelRatio,
    viewport: { width: innerWidth, height: innerHeight },
    scroll: scroller && {
      x: (listBox.left + listBox.right) / 2, y: (listBox.top + listBox.bottom) / 2,
      height: scroller.scrollHeight, position: scroller.scrollTop,
    },
  };
}

async function observe(label, sample, accepts, timeout = 10000) {
  const until = performance.now() + timeout;
  let last;
  do {
    last = await sample();
    if (accepts(last)) return last;
    await delay(pollMs);
  } while (performance.now() < until);
  throw new Error(label + ' did not reach its expected presentation: ' + JSON.stringify(last));
}

const elapsed = start => Math.round((performance.now() - start) * 100) / 100;
const has = (view, number) => view.records.includes(corpus[number - 1]);
const ready = view => view.document_visible && view.value === '' && has(view, rows);

async function runArm(root, input, db, python, index) {
  mkdirSync(root);
  mkdirSync(path.join(root, 'candidate'));
  mkdirSync(path.join(root, 'profile'));
  const report = { kind: 'windows_tauri_main_history_arm', index, revision: input.revision, status: 'failed',
    native_ownership: null, searches: [], page_loads: [], warm_reopens: [], cdp_connect: [] };
  const desktopPath = path.join(root, 'candidate/dezirclip.exe'), dbPath = path.join(root, 'profile/clipboard.db');
  const errors = [];
  let native, desktop, bridge, failure;
  try {
    report.desktop_copy = copy(input.desktop, desktopPath);
    report.db_copy = copy(db, dbPath);
    const port = await availablePort();
    native = new NativeChannel(python, root, process.env.GITHUB_SHA, port, { performanceMode: true });
    await within(native.ready, 20000, 'Owned Windows bootstrap was not ready');
    const env = { ...environment(root), WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS: '--remote-debugging-port=' + port,
      WEBVIEW2_USER_DATA_FOLDER: path.join(root, 'webview'), DEZIRCLIP_DB_PATH: dbPath };
    const start = performance.now();
    desktop = new LoggedProcess(desktopPath, [], root, 'desktop', env, false, {
      launch: (exe, argv, options) => spawn(exe, argv, { ...options, windowsHide: false }),
    });
    report.native_ownership = await native.request('bind', { pid: desktop.child.pid });
    bridge = new Bridge();
    // A focus loss can suspend the first navigation before its document is ready.
    // The injected main-window IPC can already bring this owned window forward.
    await bridge.connect(port, report.cdp_connect, { allowDocumentLoading: true });
    const view = async (select = false) => {
      const reply = await bridge.command('Runtime.evaluate', {
        expression: '(' + historyPresentation.toString() + ')(' + select + ')', returnByValue: true,
      }, 3000);
      assert(!reply.exceptionDetails, JSON.stringify(reply.exceptionDetails));
      return reply.result.value;
    };
    const windows = () => native.request('observe');
    const visibleMain = snapshot => snapshot.windows.find(window => window.pid === desktop.child.pid
      && window.title === 'DezirClip' && window.visible);
    report.startup_before_explicit_show = report.cdp_connect.at(-1)?.snapshot;
    const show = performance.now();
    await bridge.invoke('focus_clipboard_window');
    await observe('editable history after the explicit main-window show', () => view(), ready, 20000);
    const main = visibleMain(await observe('first visible original main window', windows, visibleMain));
    const opened = await view(true);
    assert(ready(opened) && opened.focused, 'The real search field was not interactive after startup');
    report.initial = { spawn_to_observed_ready_ms: elapsed(start), show_to_observed_ready_ms: elapsed(show),
      presentation: opened, main };
    const info = await bridge.invoke('get_build_info');
    validateDesktopIdentity(info, { component_version: '0.3.0-alpha.6', source_revision: input.revision,
      source_state: 'verified_checkout', build_id: '0.3.0-alpha.6@' + input.revision, target: 'x86_64-pc-windows-msvc' });
    report.identity = info;
    assert.equal(normalized(await bridge.invoke('get_data_path')), normalized(path.dirname(dbPath)));
    assert.equal((await bridge.invoke('get_clipboard_history', { limit: 150, offset: 0, contentType: null }))
      .filter(item => corpus.includes(item.content)).length, 150);

    async function search(number) {
      assert((await view(true)).focused, 'The real search field did not accept focus');
      const start = performance.now(), expected = number === null ? '' : marker(number);
      if (number === null) {
        for (const type of ['keyDown', 'keyUp']) {
          await bridge.command('Input.dispatchKeyEvent', { type, key: 'Backspace', code: 'Backspace', windowsVirtualKeyCode: 8 });
        }
      } else {
        await bridge.command('Input.insertText', { text: expected });
      }
      const found = await observe('search ' + expected, () => view(),
        snapshot => snapshot.document_visible && snapshot.value === expected
          && (number === null ? has(snapshot, rows) : snapshot.records.length === 1 && has(snapshot, number)));
      return { query: expected, ms: elapsed(start), visible_records: found.records };
    }

    for (const number of queries) report.searches.push(await search(number));
    await search(null);
    const startingPage = await observe('initial page at the top', () => view(),
      value => ready(value) && value.scroll && value.scroll.position < 2);
    assert(!startingPage.records.some(line => corpus.indexOf(line) < rows - firstPage));
    const startedPage = performance.now();
    for (let issued = 1; issued <= 8; issued++) {
      const scroll = (await view()).scroll;
      assert(scroll, 'The main history scrolling surface disappeared');
      await bridge.command('Input.dispatchMouseEvent', { type: 'mouseWheel', x: scroll.x, y: scroll.y,
        deltaX: 0, deltaY: scroll.height });
      const last = performance.now() + 500;
      do {
        const snapshot = await view();
        if (snapshot.records.some(line => corpus.indexOf(line) < rows - firstPage)) {
          report.page_loads.push({ ms: elapsed(startedPage), wheel_events: issued, presentation: snapshot });
          break;
        }
        await delay(pollMs);
      } while (performance.now() < last);
      if (report.page_loads.length) break;
    }
    assert.equal(report.page_loads.length, 1, 'No visible first record beyond initial 120 entries after wheel input');
    await search(9);
    await search(null);
    await delay(1000);
    report.visible_resources = await windows();
    for (let repetition = 0; repetition < 3; repetition++) {
      await bridge.invoke('hide_window_cmd');
      await observe('main window hidden', windows,
        observation => !observation.windows.some(window => window.hwnd === main.hwnd && window.visible));
      if (repetition === 0) report.hidden_initial_resources = await windows();
      await delay(3000);
      if (repetition === 0) report.hidden_resources = await windows();
      const start = performance.now();
      await bridge.invoke('focus_clipboard_window');
      const shown = visibleMain(await observe('original main window reopened', windows, visibleMain));
      const recovered = await observe('reopened editable history', () => view(), ready);
      assert.equal(shown.hwnd, main.hwnd);
      report.warm_reopens.push({ ms: elapsed(start), presentation: recovered });
    }
    await delay(1000);
    report.reopened_resources = await windows();
  } catch (error) {
    failure = error;
    report.error = String(error.stack ?? error);
  } finally {
    const cleanAt = new Date().toISOString();
    if (bridge) {
      try {
        report.cdp_cleanup = await bridge.finalize();
        assert(report.cdp_cleanup.close_confirmed, 'CDP did not close');
      } catch (error) { errors.push(String(error)); }
    }
    if (native) {
      try {
        report.native_lifecycle = await stopManagedChild(native, () => native.request('stop'), 15000);
        assert(report.native_lifecycle.close_confirmed && !report.native_lifecycle.stop_error);
        assert.equal((await native.closed).exit_code, 0);
        report.cleanup = json(path.join(root, 'native-cleanup.json'));
        assert(!report.cleanup.native_error && !report.cleanup.bootstrap_error);
        assert.deepEqual(report.cleanup.native.remaining_owned_processes, []);
        assert(!native.overflow && !native.error);
      } catch (error) { errors.push(String(error)); }
      try { native.finish(); } catch (error) { errors.push(String(error)); }
    }
    if (desktop) {
      try {
        report.desktop_lifecycle = await finalizeManagedChild(desktop, 5000);
        assert(report.desktop_lifecycle.close_confirmed && !report.desktop_lifecycle.kill_requested);
        report.desktop_exit = await desktop.closed;
        report.desktop_exit_verdict = desktopExitVerdict({ ...desktop.record, ...report.desktop_exit },
          cleanAt, report.cleanup?.native?.forced_cleanup_pids ?? []);
        assert(report.desktop_exit_verdict.allowed, JSON.stringify(report.desktop_exit_verdict));
        assert(!desktop.overflow && !desktop.error);
      } catch (error) { errors.push(String(error)); }
      try { desktop.finish(); } catch (error) { errors.push(String(error)); }
    }
    if (report.desktop_copy) assert.equal(regular(input.desktop).sha256, report.desktop_copy.sha256);
    report.cleanup_errors = errors;
    if (!failure && !errors.length) report.status = 'passed';
    save(path.join(root, 'report.json'), report);
  }
  if (failure) throw failure;
  assert.equal(report.status, 'passed', errors.join('\n'));
  return report;
}

async function main() {
  const [inputRoot, outputRoot, python] = process.argv.slice(2);
  const env = process.env;
  validateCiContext(env, process.platform, env.GITHUB_SHA);
  assert.equal(env.GITHUB_EVENT_NAME, 'workflow_dispatch');
  assert.equal(env.RUNNER_ARCH, 'X64');
  assert.equal(env.DZC_WINDOWS_PERFORMANCE_ENABLED, 'true');
  const waves = Number(env.DZC_WINDOWS_MAIN_HISTORY_WAVES);
  assert(Number.isSafeInteger(waves) && waves >= 1 && waves <= 10);
  const temporary = realpathSync(env.RUNNER_TEMP);
  const inputs = owned(inputRoot, temporary, true), output = owned(outputRoot, temporary);
  assert(!existsSync(output));
  mkdirSync(output);
  const builds = Object.fromEntries([baseline, candidate].map(revision => [revision, {
    revision, desktop: path.join(inputs, revision, 'dezirclip.exe'), cli: path.join(inputs, revision, 'dzc.exe'),
  }]));
  for (const build of Object.values(builds)) {
    build.desktop_hash = regular(build.desktop).sha256;
    build.cli_hash = regular(build.cli).sha256;
    const receipt = json(path.join(inputs, build.revision, 'build.json'));
    assert.equal(receipt.workflow_sha, env.GITHUB_SHA);
    assert.equal(receipt.source_revision, build.revision);
    assert.equal(receipt.output_sha256['dezirclip.exe'], build.desktop_hash);
    assert.equal(receipt.output_sha256['dzc.exe'], build.cli_hash);
    build.cli_info = JSON.parse(exec(build.cli, ['build-info', '--json']));
    assert.equal(build.cli_info.source_revision, build.revision);
  }
  const database = seed(path.join(output, 'seed'), builds[baseline].cli, python);
  const manifest = { kind: 'windows_tauri_main_history_abba', source_revision: env.GITHUB_SHA,
    run_id: env.GITHUB_RUN_ID, run_attempt: env.GITHUB_RUN_ATTEMPT, builds, rows, firstPage,
    corpus_sha256: sha(corpus.join('\n')), seed_sha256: regular(database).sha256, pollMs, planned_waves: waves, arms: [] };
  const order = Array.from({ length: waves }, () => [baseline, candidate, candidate, baseline]).flat();
  try {
    for (const [index, revision] of order.entries()) {
      const result = await runArm(path.join(output, 'dezirclip-surface-' + randomUUID().replaceAll('-', '')),
        builds[revision], database, python, index);
      manifest.arms.push({ revision, index, report: path.relative(output, result.desktop_copy.path).split(path.sep)[0] + '/report.json' });
    }
    manifest.status = 'passed';
  } catch (error) {
    manifest.status = 'failed';
    manifest.failure = String(error.stack ?? error);
    throw error;
  } finally {
    save(path.join(output, 'comparison.json'), manifest);
  }
}

main().catch(error => exitFailedController(error));
