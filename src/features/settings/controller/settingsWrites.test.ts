/** @vitest-environment node */
import { expect, it } from "vitest";
import { createSettingsWrites, type SettingChange } from "./settingsWrites";

function held() {
  let resolve!: () => void;
  let reject!: (err: Error) => void;
  const done = new Promise<void>((accept, fail) => { resolve = accept; reject = fail; });
  return { done, resolve, reject };
}

function fixture() {
  let active = true;
  const results: string[] = [];
  const calls: SettingChange[] = [];
  const requests: ReturnType<typeof held>[] = [];
  const port = {
    isCurrent: () => active,
    write: (change: SettingChange) => {
      calls.push(change);
      const pending = held();
      requests.push(pending);
      return pending.done;
    },
    read: async () => ({ "app.quick_paste_layout": "ring" }),
    publish: (key: string, value: string | undefined, phase: string) => { results.push(`${phase}:${key}:${value}`); },
    failed: (error: unknown) => { results.push(String(error)); },
  };
  return { port, results, calls, requests, retire: () => { active = false; } };
}

const change = (value: string) => ({ key: "app.quick_paste_layout", value });

it("preserves a change back to the old value while the first write is pending", async () => {
  const coordinator = createSettingsWrites();
  const f = fixture();
  const first = coordinator.save(change("ring"), "list", false, f.port);
  const second = coordinator.save(change("list"), "list", false, f.port);
  expect(coordinator.save(change("list"), "list", false, f.port)).toBe(second);
  await Promise.resolve();
  expect(f.calls).toEqual([change("ring")]);
  f.requests[0].resolve();
  await expect(first).resolves.toBe(false);
  expect(f.calls).toEqual([change("ring"), change("list")]);
  f.requests[1].resolve();
  await expect(second).resolves.toBe(true);
  expect(f.results).toEqual(["saved:app.quick_paste_layout:list"]);
});

it("checks the setting after a lost acknowledgement and restores the actual value", async () => {
  const coordinator = createSettingsWrites();
  const f = fixture();
  const done = coordinator.save(change("list"), "ring", true, f.port);
  await Promise.resolve();
  f.requests[0].reject(new Error("LostAcknowledgement"));
  await expect(done).resolves.toBe(false);
  expect(f.results).toEqual([
    "draft:app.quick_paste_layout:list", "Error: LostAcknowledgement", "restored:app.quick_paste_layout:ring",
  ]);
});

it("does not deliver queued writes or publish old acknowledgements after the profile changes", async () => {
  const coordinator = createSettingsWrites();
  const previous = fixture();
  const next = fixture();
  const first = coordinator.save(change("ring"), "list", false, previous.port);
  await Promise.resolve();
  const oldQueued = coordinator.save(change("list"), "list", false, previous.port);
  previous.retire();
  const fresh = coordinator.save(change("list"), "ring", false, next.port);
  previous.requests[0].resolve();
  await expect(oldQueued).resolves.toBe(false);
  await expect(first).resolves.toBe(false);
  expect(previous.calls).toEqual([change("ring")]);
  expect(previous.results).toEqual([]);
  expect(next.calls).toEqual([change("list")]);
  next.requests[0].resolve();
  await expect(fresh).resolves.toBe(true);
  expect(next.results).toEqual(["saved:app.quick_paste_layout:list"]);
});

it("drains existing changes before reset and refuses changes during it", async () => {
  const coordinator = createSettingsWrites();
  const f = fixture();
  const writing = coordinator.save(change("ring"), "list", false, f.port);
  let restored = false;
  const reset = coordinator.reset(() => true, async () => { restored = true; });
  expect(restored).toBe(false);
  await expect(coordinator.save(change("list"), "ring", false, f.port)).resolves.toBe(false);
  f.requests[0].resolve();
  await writing;
  await reset;
  expect(restored).toBe(true);
  expect(f.calls).toEqual([change("ring")]);
});

it("preserves only current optimistic writes when the Host refreshes its settings", async () => {
  const coordinator = createSettingsWrites();
  const f = fixture();
  const saved = Object.freeze({ "app.sound_volume": "70", "app.persistent": "true" });
  const volume = coordinator.save({ key: "app.sound_volume", value: "50" }, "70", true, f.port);
  const confirmed = coordinator.save({ key: "app.persistent", value: "false" }, "true", false, f.port);
  await Promise.resolve();
  expect(coordinator.projectSnapshot(saved)).toEqual({ "app.sound_volume": "50", "app.persistent": "true" });
  f.retire();
  expect(coordinator.projectSnapshot(saved)).toBe(saved);
  f.requests.forEach(request => request.resolve());
  await expect(volume).resolves.toBe(false);
  await expect(confirmed).resolves.toBe(false);
});
