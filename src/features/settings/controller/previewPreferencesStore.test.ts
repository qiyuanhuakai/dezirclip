/** @vitest-environment node */
import { expect, it, vi } from "vitest";
import { createPreviewPreferencesStore } from "./previewPreferencesStore";

it("shares reads and one listener between consumers of the same window", async () => {
  let invalidate = () => {};
  const detach = vi.fn();
  const prefs = { opacity: 20, keyboardEnabled: true };
  const read = vi.fn(async () => ({ ...prefs }));
  const subscribe = vi.fn(async (refresh: () => void) => { invalidate = refresh; return detach; });
  const store = createPreviewPreferencesStore({ read, subscribe });
  const outputs = [vi.fn(), vi.fn(), vi.fn()];
  const close = outputs.map(listener => store.subscribe(listener));
  await store.reload();
  expect(subscribe).toHaveBeenCalledTimes(1);
  expect(read).toHaveBeenCalledTimes(1);
  expect(store.getSnapshot()).toEqual({ preferences: prefs, ready: true, error: false });
  expect(outputs.map(listener => listener.mock.calls.length)).toEqual([1, 1, 1]);
  close[0]();
  expect(detach).not.toHaveBeenCalled();
  prefs.opacity = 60;
  invalidate();
  await vi.waitFor(() => expect(store.getSnapshot().preferences.opacity).toBe(60));
  expect(read).toHaveBeenCalledTimes(2);
  expect(outputs.map(listener => listener.mock.calls.length)).toEqual([1, 2, 2]);
  close[1]();
  close[2]();
  expect(detach).toHaveBeenCalledTimes(1);
});

it("retires a suspended read before another panel subscribes", async () => {
  let release!: (value: { opacity: number; keyboardEnabled: boolean }) => void;
  const retired = new Promise<{ opacity: number; keyboardEnabled: boolean }>(done => { release = done; });
  const read = vi.fn().mockReturnValueOnce(retired).mockResolvedValueOnce({ opacity: 72, keyboardEnabled: true });
  const store = createPreviewPreferencesStore({ read, subscribe: async () => () => {} });
  const initial = store.subscribe(vi.fn());
  const old = store.reload();
  await Promise.resolve();
  expect(read).toHaveBeenCalledTimes(1);
  initial();
  const reopened = store.subscribe(vi.fn());
  await store.reload();
  release({ opacity: 11, keyboardEnabled: false });
  await old;
  expect(store.getSnapshot().preferences).toEqual({ opacity: 72, keyboardEnabled: true });
  reopened();
});
