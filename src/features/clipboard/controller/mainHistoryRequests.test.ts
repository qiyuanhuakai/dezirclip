// @vitest-environment node
import { describe, expect, it, vi } from "vitest";
import type { ClipboardEntry } from "../../../shared/types";
import { createMainHistoryRequests } from "./mainHistoryRequests";

const row = (id: number): ClipboardEntry => ({
  id, host_instance_id: "host", source_app: "", content: "", content_type: "text",
  timestamp: 42, preview: String(id), is_pinned: false, tags: [],
});
const query = (search = "") => ({ search, pageSize: 2 });
const missing = async () => { throw new Error("unexpected request"); };

function fixture() {
  return {
    search: vi.fn(missing),
    tagPage: vi.fn(missing),
    page: vi.fn(missing),
    stamp: () => ({ instanceId: "host", epoch: 7, revision: 10, sessionActive: false }),
    accept: vi.fn(),
    pendingSearch: vi.fn(),
    failed: vi.fn(),
    appending: vi.fn(),
  };
}

function pendingRows() {
  let finish!: (rows: ClipboardEntry[]) => void;
  const result = new Promise<ClipboardEntry[]>(resolve => { finish = resolve; });
  return { result, finish };
}

describe("main history requests", () => {
  it("retires an in-flight read when the query goes A to B to A", async () => {
    const controller = createMainHistoryRequests();
    const original = query("A");
    const ports = fixture();
    const slow = pendingRows();
    const search = vi.fn(() => slow.result);
    controller.select(original);
    const old = controller.read(original, true, 0, { ...ports, search });
    controller.select(query("B"));
    const revisit = query("A");
    controller.select(revisit);
    slow.finish([row(1)]);
    expect(await old).toBe(false);
    expect(ports.accept).not.toHaveBeenCalled();

    expect(await controller.read(revisit, true, 0, { ...ports, search: async () => [row(2)] })).toBe(true);
    expect(ports.accept).toHaveBeenCalledWith(expect.objectContaining({ items: [row(2)] }), "A");
  });

  it("releases a superseded append without allowing its late result to affect the refreshed queue", async () => {
    const controller = createMainHistoryRequests();
    const selected = query();
    const ports = fixture();
    controller.select(selected);
    expect(await controller.read(selected, true, 0, { ...ports, page: async () => [row(1), row(2), row(3)] })).toBe(true);
    const stalled = pendingRows();
    const old = controller.loadMore(selected, 2, { ...ports, page: () => stalled.result });
    expect(await controller.read(selected, true, 0, { ...ports, page: async () => [row(4), row(5), row(6)] })).toBe(true);
    const page = vi.fn(async () => [row(6)]);
    await controller.loadMore(selected, 2, { ...ports, page });
    stalled.finish([row(88)]);
    await old;
    expect(page).toHaveBeenCalledOnce();
    expect(ports.appending.mock.calls).toEqual([[true], [false], [true], [false]]);
    expect(ports.accept.mock.calls.map(([result]) => result.items)).toEqual([[row(1), row(2)], [row(4), row(5)], [row(6)]]);
  });

  it("retains the applied first page after append failure and retries the same offset", async () => {
    const controller = createMainHistoryRequests();
    const selected = query();
    const output = fixture();
    const error = new Error("read timed out");
    const page = vi.fn<() => Promise<ClipboardEntry[]>>()
      .mockResolvedValueOnce([row(1), row(2), row(3)])
      .mockRejectedValueOnce(error)
      .mockResolvedValueOnce([row(3)]);
    const ports = { ...output, page };
    controller.select(selected);
    expect(await controller.read(selected, true, 0, ports)).toBe(true);
    await controller.loadMore(selected, 2, ports);
    expect(controller.getAppendFailed()).toBe(true);
    expect(output.accept).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ hasMore: true }), "");
    expect(output.failed).toHaveBeenCalledExactlyOnceWith(error, false);
    await controller.loadMore(selected, 2, ports);
    expect(page).toHaveBeenCalledTimes(3);
    expect(page).toHaveBeenLastCalledWith(expect.objectContaining({ offset: 2 }));
    expect(controller.getAppendFailed()).toBe(false);
    expect(output.accept).toHaveBeenLastCalledWith(expect.objectContaining({ items: [row(3)], hasMore: false }), "");
  });

  it("reuses an authorized resume page and invalidates it when the view loses the grant", async () => {
    const controller = createMainHistoryRequests();
    const selected = query();
    const output = fixture();
    const page = vi.fn(async () => [row(1)]);
    const ports = { ...output, page };
    controller.select(selected);
    await controller.read(selected, true, 0, ports);
    controller.invalidate(true);
    expect(await controller.read(selected, true, 0, ports, ports.stamp())).toBe(true);
    expect(page).toHaveBeenCalledOnce();
    controller.invalidate(false);
    expect(await controller.read(selected, true, 0, ports, ports.stamp())).toBe(true);
    expect(page).toHaveBeenCalledTimes(2);
  });
});
