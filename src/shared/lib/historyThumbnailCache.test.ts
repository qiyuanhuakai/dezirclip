import { expect, it, vi } from "vitest";
import { createHistoryThumbnailCache } from "./historyThumbnailCache";

function deferredThumbnail() {
  let resolve!: (value: string) => void;
  const promise = new Promise<string>(done => { resolve = done; });
  return { promise, resolve };
}

it("reuses the same row's thumbnail and evicts the least recently used bytes", async () => {
  const cache = createHistoryThumbnailCache(3, 4);
  const [first, second, third] = [{}, {}, {}];
  const read = vi.fn().mockResolvedValue("aa");
  await cache.read(first, read).result;
  await cache.read(second, read).result;
  await cache.read(first, read).result;
  expect(read).toHaveBeenCalledTimes(2);
  await cache.read(third, read).result;
  expect(cache.peek(first)).toBe("aa");
  expect(cache.peek(second)).toBeUndefined();
  expect(cache.peek(third)).toBe("aa");
  expect(cache.peek({})).toBeUndefined();
});

it("joins an already dispatched read after a row remounts", async () => {
  const cache = createHistoryThumbnailCache(3, 12);
  const key = {};
  const response = deferredThumbnail();
  const read = vi.fn(() => response.promise);
  const first = cache.read(key, read);
  await Promise.resolve();
  expect(read).toHaveBeenCalledTimes(1);
  first.release();
  const remount = cache.read(key, read);
  response.resolve("answer");
  await expect(remount.result).resolves.toBe("answer");
  expect(cache.peek(key)).toBe("answer");
  expect(read).toHaveBeenCalledTimes(1);
});

it("cancels queued work and rejects a running result when list access expires", async () => {
  const cache = createHistoryThumbnailCache(3, 12);
  const key = {};
  const response = deferredThumbnail();
  const active = cache.read(key, () => response.promise);
  const other = cache.read({}, () => response.promise);
  const read = vi.fn();
  const queued = cache.read({}, read);
  await Promise.resolve();
  queued.release();
  await expect(queued.result).rejects.toThrow();
  cache.clear();
  response.resolve("old");
  await expect(active.result).rejects.toThrow();
  await expect(other.result).rejects.toThrow();
  expect(read).not.toHaveBeenCalled();
  expect(cache.peek(key)).toBeUndefined();
  await expect(cache.read(key, async () => "current").result).resolves.toBe("current");
});
