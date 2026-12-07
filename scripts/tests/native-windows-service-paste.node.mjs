import test from 'node:test';
import assert from 'node:assert/strict';
import { ServiceStartupBridge, assertNoFixtureInput, pollRead, startupBudget, exactHostUnavailable,
  qualifyServiceHost, clipboardProducerProof, validateServiceIntentHost, freezeStartupIntent,
  startStartupChild, reserveStartupPort, stopServiceNativeFixture } from './native-windows-service-paste.mjs';

const snapshot = () => ({ target: { hwnd: '11', root_hwnd: '11', pid: 17, thread_id: 19, creation_time_100ns: '23' },
  observation_epoch: 2, observation_label: 'stale_original_target_refused',
  alternate: { hwnd: 29, pid: 17, thread_id: 19, root_hwnd: 29 }, alternate_edit_hwnd: 31,
  target_text: '', alternate_text: '', callback_errors: [], focus: { foreground_hwnd: 29, messages: [
    { role: 'alternate-edit', message: 7, observed_monotonic_ns: '31' }] } });
test('negative-case baseline is after activation and permits only later non-input observations', () => {
  const before = snapshot(), after = snapshot();
  after.focus.messages.push({ role: 'alternate', message: 6, observed_monotonic_ns: '37' });
  assert.equal(assertNoFixtureInput(before, after).fixture_input_messages, 0);
});
test('text, identity, callback, foreground and message loss cannot masquerade as refusal', () => {
  for (const change of [
    value => { value.target_text = 'unexpected'; }, value => { value.alternate_text = 'unexpected'; },
    value => { value.target.hwnd = '13'; }, value => { value.callback_errors.push('native callback error'); },
    value => { value.alternate.pid = 99; }, value => { value.alternate_edit_hwnd = 99; },
    value => { value.observation_epoch = 3; }, value => { value.observation_label = 'another-case'; },
    value => { value.focus.foreground_hwnd = 11; }, value => { value.focus.messages = []; },
    value => { value.focus.messages[0].observed_monotonic_ns = '33'; },
    value => { value.focus.messages = Array.from({ length: 64 }, () => value.focus.messages[0]); },
  ]) {
    const after = snapshot(); change(after); assert.throws(() => assertNoFixtureInput(snapshot(), after));
  }
});
test('a temporary observed activation/focus of A is refused even if final foreground is B', () => {
  for (const message of [{ role: 'target', message: 6, wparam: 1 }, { role: 'target-edit', message: 7, wparam: 0 }]) {
    const after = snapshot(); after.focus.messages.push(message); assert.throws(() => assertNoFixtureInput(snapshot(), after));
  }
});
test('a missing diagnostic epoch cannot qualify even if both snapshots omit it', () => {
  const before = snapshot(), after = snapshot(); delete before.observation_epoch; delete after.observation_epoch;
  assert.throws(() => assertNoFixtureInput(before, after));
});
test('every subscribed keyboard/paste input is rejected even with unchanged empty text', () => {
  for (const message of [0x100, 0x101, 0x104, 0x105, 0x302]) {
    const after = snapshot(); after.focus.messages.push({ message, observed_monotonic_ns: '37' });
    assert.throws(() => assertNoFixtureInput(snapshot(), after));
  }
});
test('read completion at or beyond the original deadline cannot qualify a late target', async () => {
  for (const completeAt of [12000, 15000]) {
    let clock = 0, calls = 0;
    await assert.rejects(pollRead('fixture', async () => { calls++; clock = completeAt; return true; },
      12000, () => clock, async () => { throw new Error('must stop before another observation'); }), /timed out/);
    assert.equal(calls, 1);
  }
});
test('each observation and sleep receives only the remaining budget; no input is retried', async () => {
  let clock = 0, calls = 0; const budgets = [], sleeps = [];
  const bound = async (promise, remaining) => { budgets.push(remaining); return promise; };
  const result = await pollRead('fixture', async remaining => { calls++; assert.equal(remaining, 12000 - clock); clock += 1; return calls === 2 ? 'ready' : null; },
    12000, () => clock, async wait => { sleeps.push(wait); clock += wait; }, bound);
  assert.equal(result, 'ready'); assert.equal(calls, 2); assert.deepEqual(budgets, [12000, 11969]); assert.deepEqual(sleeps, [30]);
});
const expectedHost = { service_instance_id: 'original-service', privacy_epoch: 0 };
const readyHost = (epoch = 0) => ({ mode: 'service', capture_owner: false,
  state: { ...expectedHost, privacy_epoch: epoch }, privacy: { active: false, privacy_epoch: epoch } });
const unavailable = value => new Error(JSON.stringify({ exception: { type: 'string', value } }));
test('only the exact structured temporary Host error may precede real Service qualification', async () => {
  let clock = 0, calls = 0; const observations = [];
  const result = await qualifyServiceHost(async () => { calls++; clock += 2; if (calls === 1) throw unavailable('ClipboardHostUnavailable'); return readyHost(); },
    expectedHost, 45000, observations, () => clock, async ms => { clock += ms; });
  assert.equal(result.mode, 'service'); assert.equal(calls, 2); assert.equal(observations.length, 2);
  assert.match(observations[0].error, /ClipboardHostUnavailable/); assert.deepEqual(observations[1].response, readyHost());
  assert(!exactHostUnavailable(new Error('ClipboardHostUnavailable')));
  assert(!exactHostUnavailable(unavailable('ClipboardHostPermissionDenied')));
});
test('wrong mode, capture, instance, invalid epoch and non-temporary errors fail without another read', async () => {
  for (const change of [value => { value.mode = 'embedded'; }, value => { value.capture_owner = true; },
    value => { value.state.service_instance_id = 'replacement'; }, value => { value.state.privacy_epoch = -1; },
    value => { value.privacy.active = true; }, value => { value.privacy.privacy_epoch = 1; }]) {
    let calls = 0; const value = readyHost(); change(value);
    await assert.rejects(qualifyServiceHost(async () => { calls++; return value; }, expectedHost, 45000, [], () => 0, async () => {}));
    assert.equal(calls, 1);
  }
  for (const error of [new Error('transport failed'), unavailable('ClipboardHostPermissionDenied'), new Error('ClipboardHostUnavailable')]) {
    let calls = 0;
    await assert.rejects(qualifyServiceHost(async () => { calls++; throw error; }, expectedHost, 45000, [], () => 0, async () => {}));
    assert.equal(calls, 1);
  }
});
test('startup can advance the epoch before intent exists; invalid or backward state still fails', async () => {
  const initial = { ...expectedHost }, observations = [];
  const result = await qualifyServiceHost(async () => readyHost(4), initial, 45000, observations, () => 0);
  assert.equal(result.state.privacy_epoch, 4); assert.equal(initial.privacy_epoch, 0);
  assert.equal(observations[0].response.state.privacy_epoch, 4);
  for (const epoch of [-1, 0.5, NaN, Infinity, Number.MAX_SAFE_INTEGER + 1, true, null]) {
    const bad = readyHost(); bad.state.privacy_epoch = epoch;
    assert.throws(() => validateServiceIntentHost(bad, initial, true));
  }
  assert.throws(() => validateServiceIntentHost(readyHost(3), { ...initial, privacy_epoch: 4 }, true));
  assert.throws(() => validateServiceIntentHost(readyHost(5), { ...initial, privacy_epoch: 4 }));
});
const frozenResponse = value => ({ immutable: true, same_connection_capability_rechecked: true,
  state: { ...value.state }, status: value, health: { ...value.state } });
test('intent freezes once after configuration against both peers, keeping initial ready immutable', async () => {
  const initial = { ...expectedHost }, observations = []; let reads = 0, freezes = 0;
  const result = await freezeStartupIntent(async () => { reads++; return readyHost(4); }, async state => {
    freezes++; assert.equal(state.privacy_epoch, 4); return frozenResponse(readyHost(4));
  }, initial, 45000, observations, () => 0);
  assert.equal(result.privacy_epoch, 4); assert.equal(initial.privacy_epoch, 0);
  assert(Object.isFrozen(result)); assert.equal(reads, 2); assert.equal(freezes, 1);
  assert.deepEqual(observations.map(item => item.stage), ['desktop-before-startup-baseline', 'freeze-startup-baseline', 'desktop-after-startup-baseline']);
});
test('baseline disagreement or later drift fails without a refresh or any case operation', async () => {
  for (const change of [value => { value.state.privacy_epoch = 0; }, value => { value.health.privacy_epoch = 5; },
    value => { value.status.capture_owner = true; }, value => { value.health.service_instance_id = 'replacement'; },
    value => { value.same_connection_capability_rechecked = false; }]) {
    let reads = 0, freezes = 0;
    await assert.rejects(freezeStartupIntent(async () => { reads++; return readyHost(4); }, async () => {
      freezes++; const response = frozenResponse(readyHost(4)); change(response); return response;
    }, expectedHost, 45000, [], () => 0));
    assert.equal(reads, 1); assert.equal(freezes, 1);
  }
  let reads = 0, freezes = 0;
  await assert.rejects(freezeStartupIntent(async () => readyHost(++reads === 1 ? 4 : 5), async () => {
    freezes++; return frozenResponse(readyHost(4));
  }, expectedHost, 45000, [], () => 0));
  assert.equal(reads, 2); assert.equal(freezes, 1);
});
test('freeze failure and a late baseline cannot restart qualification or exceed shared startup', async () => {
  for (const late of [false, true]) {
    let clock = 0, reads = 0, freezes = 0;
    await assert.rejects(freezeStartupIntent(async () => { reads++; return readyHost(4); }, async () => {
      freezes++; if (!late) throw unavailable('ClipboardHostUnavailable');
      clock = 45000; return frozenResponse(readyHost(4));
    }, expectedHost, 45000, [], () => clock));
    assert.equal(reads, 1); assert.equal(freezes, 1);
  }
});
test('persistent unavailability and late success cannot extend the shared startup deadline', async () => {
  let clock = 0, calls = 0; const observations = [];
  await assert.rejects(qualifyServiceHost(async () => { calls++; clock += 5; throw unavailable('ClipboardHostUnavailable'); },
    expectedHost, 50, observations, () => clock, async ms => { clock += ms; }), /timed out|deadline/);
  assert.equal(calls, 2); assert.equal(observations.length, 2);
  clock = 44990; calls = 0;
  await assert.rejects(qualifyServiceHost(async budget => { calls++; assert.equal(budget, 10); clock += 11; return readyHost(); },
    expectedHost, 45000, [], () => clock, async () => {}), /deadline/);
  assert.equal(calls, 1);
  clock = 45000; calls = 0;
  await assert.rejects(qualifyServiceHost(async () => { calls++; return readyHost(); }, expectedHost, 45000, [], () => clock), /deadline/);
  assert.equal(calls, 0); assert.equal(startupBudget(45000, 20000, () => 44990), 10);
});
test('a discovery or RPC crossing the shared deadline cannot create later sockets or commands', async () => {
  for (const phase of ['discovery', 'open-budget', 'RPC']) {
    let clock = 0, sockets = 0, sends = 0, openListeners = 0;
    class Socket {
      constructor() { sockets++; this.readyState = 0; this.handlers = new Map(); if (phase === 'open-budget') clock = 11; queueMicrotask(() => { this.readyState = 1; this.emit('open'); }); }
      addEventListener(name, callback) { if (name === 'open') openListeners++; const list = this.handlers.get(name) ?? []; list.push(callback); this.handlers.set(name, list); }
      emit(name, event = {}) { for (const callback of this.handlers.get(name) ?? []) callback(event); }
      send(raw) {
        sends++;
        const request = JSON.parse(raw);
        assert.equal(request.method, 'Runtime.evaluate');
        queueMicrotask(() => {
          clock = 11;
          const snapshot = { href: 'http://tauri.localhost/', ready_state: 'complete', invoke_type: 'function' };
          this.emit('message', { data: JSON.stringify({ id: request.id, result: { result: { value: snapshot } } }) });
        });
      }
      close() { this.readyState = 3; this.emit('error'); this.emit('close'); }
    }
    const bridge = new ServiceStartupBridge();
    const observations = [];
    await assert.rejects(bridge.connect(9222, observations, 10, {
      now: () => clock,
      request: async url => {
        assert.equal(url, 'http://127.0.0.1:9222/json/list');
        if (phase === 'discovery') clock = 11;
        return { status: 200, json: async () => [{ type: 'page', url: 'http://tauri.localhost/',
          webSocketDebuggerUrl: 'ws://127.0.0.1:9222/devtools/page/fixture' }] };
      },
      openSocket: address => {
        assert.equal(address.href, 'ws://127.0.0.1:9222/devtools/page/fixture');
        return new Socket();
      },
    }), /deadline/);
    assert.deepEqual(observations.map(item => item.stage), phase === 'RPC'
      ? ['service-CDP-discovery', 'service-CDP-IPC-readiness'] : ['service-CDP-discovery']);
    const finalized = await bridge.finalize(); assert.equal(finalized.close_confirmed, true);
    assert.equal(sockets, phase === 'discovery' ? 0 : 1); assert.equal(sends, phase === 'RPC' ? 1 : 0);
    assert.equal(openListeners, phase === 'RPC' ? 1 : 0, 'expired open budget must not create an unhandled opening promise');
    assert(!bridge.pending || bridge.pending.size === 0); clock = 100;
    await Promise.resolve(); assert.equal(sends, phase === 'RPC' ? 1 : 0);
  }
});
test('a spawn crossing startup deadline preserves its caller role before the postcheck', () => {
  let clock = 0, native;
  const child = { pid: 17 };
  const managed = [];
  const launch = () => startStartupChild(10, () => {
    clock = 11;
    return child;
  }, retained => {
    managed.push(retained);
    native = retained;
  }, () => clock);
  assert.throws(launch, /deadline/);
  assert.equal(native, child);
  assert.deepEqual(managed, [child]);
  assert.throws(launch, /deadline/);
  assert.deepEqual(managed, [child], 'An expired launch must create no additional child');
});
test('late port allocation cannot qualify or restart a startup', async () => {
  let clock = 0, calls = 0;
  const reserve = async () => { calls++; clock = 11; return 9222; };
  await assert.rejects(reserveStartupPort(10, reserve, () => clock), /deadline/);
  assert.equal(calls, 1);
  await assert.rejects(reserveStartupPort(10, reserve, () => clock), /deadline/);
  assert.equal(calls, 1);
});
test('native cleanup confirms the original clipboard producer before bootstrap restoration', async () => {
  for (const observed of [true, false]) {
    const report = {}, errors = [], calls = [];
    const calibration = { child: { pid: 19 }, record: { pid: 19, closed_at: 'closed',
      process_exit: { observed }, stdio_close: { observed: true } } };
    const native = { child: { pid: 23 }, record: { exit_code: 0, closed_at: 'closed',
      process_exit: { observed: true }, stdio_close: { observed: true } },
    async request(operation, payload) {
      calls.push(operation);
      if (operation === 'confirm-clipboard-producer-closed') assert.equal(payload.pid, calibration.child.pid);
      return { operation };
    } };
    await stopServiceNativeFixture({ native, calibration, report, errors, clipboardProducerConfirmed: false,
      readCleanup: () => ({ native: { remaining_owned_processes: [], unvalidated_pids: [],
        target_closed: true, alternate_target_closed: true } }) });
    assert.deepEqual(calls, observed ? ['confirm-clipboard-producer-closed', 'stop'] : ['stop']);
    assert.equal(report.native_lifecycle.close_confirmed, true);
    assert.equal(errors.length, observed ? 0 : 1);
    if (!observed) assert.match(errors[0], /Clipboard producer must exit\/close/);
  }
});
test('clipboard producer proof requires the same original object exit and stdio close', () => {
  const original = () => ({ child: { pid: 17 }, record: { pid: 17, closed_at: 'closed',
    process_exit: { observed: true, exit_code: 0 }, stdio_close: { observed: true } } });
  assert.equal(clipboardProducerProof(original()).pid, 17);
  for (const change of [value => { value.record.pid = 19; }, value => { value.record.process_exit.observed = false; },
    value => { value.record.stdio_close.observed = false; }, value => { value.record.closed_at = null; }]) {
    const value = original(); change(value); assert.throws(() => clipboardProducerProof(value));
  }
});
