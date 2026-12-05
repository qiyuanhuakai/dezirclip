/** @vitest-environment node */
import { expect, it, vi } from "vitest";
import { observeSettingsSnapshots } from "./settingsSnapshots";

function hold<T>() {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>(done => { resolve = done; });
  return { promise, resolve };
}

it("reads once after subscription and collapses a burst into the newest snapshot", async () => {
  const attached = hold<() => void>();
  const stale = hold<number>();
  const detach = vi.fn();
  let invalidate = () => {};
  const read = vi.fn().mockReturnValueOnce(stale.promise).mockResolvedValueOnce(2);
  const publish = vi.fn();
  const observation = observeSettingsSnapshots({
    subscribe: changed => { invalidate = changed; return attached.promise; },
    read, publish, readFailed: vi.fn(), subscriptionFailed: vi.fn(),
  });
  const opening = observation.reload();
  invalidate();
  expect(read).not.toHaveBeenCalled();
  attached.resolve(detach);
  await Promise.resolve();
  expect(read).toHaveBeenCalledTimes(1);
  invalidate();
  invalidate();
  invalidate();
  stale.resolve(1);
  await opening;
  expect(read).toHaveBeenCalledTimes(2);
  expect(publish.mock.calls).toEqual([[2]]);
  observation.stop();
  invalidate();
  expect(detach).toHaveBeenCalledTimes(1);
  expect(read).toHaveBeenCalledTimes(2);
});

it("detaches a late subscription without reading after the owner stops", async () => {
  const attached = hold<() => void>();
  const detach = vi.fn();
  const read = vi.fn(async () => true);
  const publish = vi.fn();
  const observation = observeSettingsSnapshots({
    subscribe: () => attached.promise, read, publish, readFailed: vi.fn(), subscriptionFailed: vi.fn(),
  });
  const opening = observation.reload();
  observation.stop();
  attached.resolve(detach);
  await opening;
  expect(detach).toHaveBeenCalledTimes(1);
  expect(read).not.toHaveBeenCalled();
  expect(publish).not.toHaveBeenCalled();
});

it("allows a read when event registration fails and rejects an obsolete read after teardown", async () => {
  const failure = new Error("Subscription unavailable");
  const pending = hold<number>();
  const publish = vi.fn();
  const read = vi.fn().mockReturnValueOnce(pending.promise).mockResolvedValueOnce(2);
  const subscriptionFailed = vi.fn();
  const observation = observeSettingsSnapshots({
    subscribe: async () => { throw failure; },
    read, publish, readFailed: vi.fn(), subscriptionFailed,
  });
  const opening = observation.reload();
  await Promise.resolve();
  expect(subscriptionFailed).toHaveBeenCalledExactlyOnceWith(failure);
  expect(read).toHaveBeenCalledTimes(1);
  observation.stop();
  pending.resolve(1);
  await opening;
  await observation.reload();
  expect(read).toHaveBeenCalledTimes(1);
  expect(publish).not.toHaveBeenCalled();
});
