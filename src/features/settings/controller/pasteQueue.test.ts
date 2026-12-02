import { describe, expect, it, vi } from "vitest";
import { createPasteQueueController, type QueueAuthority } from "./pasteQueue";

const first = { instanceId: "first", epoch: 5 };
const second = { instanceId: "second", epoch: 5 };
const before = { count: 3, revision: "56c4e037-eaeb-47cb-ac54-bb78ca3b1761" };
const after = { count: 4, revision: "4339b9c4-8fc7-4cb5-ad23-6cf4cef628b9" };

describe("paste queue controller", () => {
  it("retires a read overtaken by a change and coalesces events behind it", async () => {
    let resolve!: (value: typeof before) => void;
    const read = vi.fn<(_authority: QueueAuthority) => Promise<typeof before>>()
      .mockReturnValueOnce(new Promise(settle => { resolve = settle; }))
      .mockResolvedValue(after);
    const controller = createPasteQueueController({ read, clear: vi.fn() });
    controller.bind(first);
    controller.invalidate();
    controller.invalidate();
    expect(read).toHaveBeenCalledTimes(1);
    resolve(before);
    await vi.waitFor(() => expect(controller.getSnapshot()).toMatchObject({ count: 4, canClear: true }));
    expect(read).toHaveBeenCalledTimes(2);
  });

  it("rejects a stale clear without clearing a new queue or silently retrying", async () => {
    let reject!: (reason: unknown) => void;
    const read = vi.fn().mockResolvedValueOnce(before).mockResolvedValue(after);
    const clear = vi.fn().mockReturnValue(new Promise<void>((_resolve, fail) => { reject = fail; }));
    const controller = createPasteQueueController({ read, clear });
    controller.bind(first);
    await vi.waitFor(() => expect(controller.getSnapshot().canClear).toBe(true));
    const result = controller.clear();
    controller.invalidate();
    await controller.clear();
    expect(read).toHaveBeenCalledTimes(1);
    expect(clear).toHaveBeenCalledExactlyOnceWith(first, before.revision);
    reject(new Error("HistoryRevisionChanged"));
    await result;
    await vi.waitFor(() => expect(controller.getSnapshot()).toMatchObject({ count: 4, clearFailed: true, canClear: true }));
    expect(clear).toHaveBeenCalledTimes(1);
  });

  it("ignores an old clear receipt after a Host replacement at the same epoch and stops reads when hidden", async () => {
    let finish!: () => void;
    const clear = vi.fn().mockReturnValue(new Promise<void>(resolve => { finish = resolve; }));
    const read = vi.fn().mockResolvedValueOnce(before).mockResolvedValue(after);
    const controller = createPasteQueueController({ read, clear });
    controller.bind(first);
    await vi.waitFor(() => expect(controller.getSnapshot().canClear).toBe(true));
    const old = controller.clear();
    controller.bind(second);
    await vi.waitFor(() => expect(controller.getSnapshot()).toMatchObject({ count: 4, canClear: true }));
    finish();
    await old;
    expect(read.mock.calls).toEqual([[first], [second]]);
    controller.bind(null);
    controller.invalidate();
    expect(read).toHaveBeenCalledTimes(2);
    expect(controller.getSnapshot()).toMatchObject({ count: 0, canClear: false });
  });
});
