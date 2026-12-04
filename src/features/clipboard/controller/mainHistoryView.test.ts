/** @vitest-environment node */
import { describe, expect, it, vi } from "vitest";
import type { ClipboardEntry } from "../../../shared/types";
import { createMainHistoryView } from "./mainHistoryView";

const row = (id: number, pinned = false): ClipboardEntry => ({
  id, host_instance_id: "host", content: "body", content_type: "text", is_pinned: pinned,
  source_app: "", timestamp: id, preview: "summary", tags: [],
});

describe("main history presentation ownership", () => {
  it("commits pagination and selection together and clears them after list authorization is lost", () => {
    const view = createMainHistoryView();
    const first = [row(2), row(1)];
    view.acceptPage({ items: first, offset: 2, merge: "replace", hasMore: true }, "");
    view.presentRows({ rows: first, search: "", kind: null, generation: 1 });
    view.setSelectedIndex(1);
    view.updateEntry(row(3));
    const rows = view.getSnapshot().rows;
    view.presentRows({ rows, search: "", kind: null, generation: 1 });
    expect(view.getSnapshot().selectedIndex).toBe(2);
    expect(view.offset()).toBe(2);
    view.pageFailed(false);
    expect(view.canLoadMore("")).toBe(true);
    view.listRevoked();
    expect(view.getSnapshot()).toMatchObject({ rows: [], offset: 0, appliedSearch: null, selectedIndex: 0 });
    expect(view.canLoadMore("")).toBe(false);
  });

  it("coalesces deferred refresh across a hidden presentation", () => {
    const view = createMainHistoryView();
    view.acceptPage({ items: [row(1)], offset: 1, merge: "replace", hasMore: false }, "");
    expect(view.handleChange(true)).toBe(false);
    expect(view.handleChange(true)).toBe(false);
    expect(view.refreshOnPresentation(true, false, false, "")).toBe(false);
    expect(view.refreshOnPresentation(true, true, true, "")).toBe(false);
    expect(view.refreshOnPresentation(true, true, false, "")).toBe(true);
    expect(view.refreshOnPresentation(true, true, false, "")).toBe(false);
  });

  it("keeps a late failed pinned write from overwriting a newer optimistic order", async () => {
    const view = createMainHistoryView();
    view.updateRows([row(3, true), row(2, true), row(1, true), row(4)]);
    let reject!: (error: Error) => void;
    const write = vi.fn<() => Promise<void>>()
      .mockImplementationOnce(() => new Promise((_resolve, deny) => { reject = deny; }))
      .mockResolvedValue(undefined);
    const ports = { write, isCurrent: () => true, failed: vi.fn() };
    const old = view.reorderPinned([1, 2, 3], ports);
    await Promise.resolve();
    const newer = view.reorderPinned([3, 1, 2], ports);
    expect(view.getSnapshot().rows.map(entry => entry.id)).toEqual([3, 1, 2, 4]);
    reject(new Error("old write rejected"));
    await Promise.all([old, newer]);
    expect(ports.failed).not.toHaveBeenCalled();
    expect(write.mock.calls).toEqual([[[[1, 3], [2, 2], [3, 1]]], [[[3, 3], [1, 2], [2, 1]]]]);
  });
});
