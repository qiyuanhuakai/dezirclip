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

  it("moves one entry relative to a visible pin without permuting pins outside the filter", async () => {
    const view = createMainHistoryView();
    const all = [row(5, true), row(4, true), row(3, true), row(2, true), row(1), row(6)];
    view.updateRows(all);
    view.presentRows({ rows: [all[0], all[2]], search: "work", kind: null, generation: 1 });
    let complete!: () => void;
    const write = vi.fn(() => new Promise<void>(resolve => { complete = resolve; }));
    const failed = vi.fn();
    const access = { hostInstanceId: "host", epoch: 3, isCurrent: () => true };
    const drag = view.beginPinnedReorder(5, access, { write, failed });
    expect(drag).not.toBeNull();
    const saving = drag!.finish([3, 5]);
    expect(write).toHaveBeenCalledExactlyOnceWith({ id: 5, anchorId: 3, before: false });
    expect(view.getSnapshot().rows.map(entry => entry.id)).toEqual([4, 3, 5, 2, 1, 6]);
    expect(view.beginPinnedReorder(3, access, { write, failed })).toBeNull();
    await drag!.finish([3, 5]);
    expect(write).toHaveBeenCalledTimes(1);
    complete();
    await saving;
    expect(failed).not.toHaveBeenCalled();
  });

  it("cancels a drag if the Host, privacy authorization, query or visible pins change", async () => {
    const view = createMainHistoryView();
    const rows = [row(3, true), row(2, true), row(1, true)];
    view.updateRows(rows);
    const presentation = { rows, search: "old", kind: null, generation: 1 };
    let current = true;
    const access = { hostInstanceId: "host", epoch: 3, isCurrent: () => current };
    const ports = { write: vi.fn(async () => {}), failed: vi.fn() };
    const invalidate = [
      () => { current = false; },
      () => { view.listRevoked(); },
      () => { view.presentRows({ ...presentation, search: "new" }); },
      () => { view.presentRows({ ...presentation, rows: rows.slice(0, -1) }); },
      () => { view.cancelPinnedReorder(); },
    ];
    for (const change of invalidate) {
      current = true;
      view.updateRows(rows);
      view.presentRows(presentation);
      const drag = view.beginPinnedReorder(1, access, ports);
      expect(drag).not.toBeNull();
      change();
      expect(drag!.isCurrent()).toBe(false);
      await drag!.finish([1, 3, 2]);
    }
    expect(view.beginPinnedReorder(1, { ...access, hostInstanceId: "other" }, ports)).toBeNull();
    expect(ports.write).not.toHaveBeenCalled();
  });

  it("restores the original order on failure while the same rows are still presented", async () => {
    const view = createMainHistoryView();
    const rows = [row(3, true), row(2, true), row(1, true)];
    view.updateRows(rows);
    view.presentRows({ rows, search: "", kind: null, generation: 1 });
    const error = new Error("Host rejected the move");
    const ports = { write: vi.fn(async () => { throw error; }), failed: vi.fn() };
    const drag = view.beginPinnedReorder(1, { hostInstanceId: "host", epoch: 3, isCurrent: () => true }, ports);
    await drag!.finish([1, 3, 2]);
    expect(ports.write).toHaveBeenCalledExactlyOnceWith({ id: 1, anchorId: 3, before: true });
    expect(ports.failed).toHaveBeenCalledExactlyOnceWith(error);
    expect(view.getSnapshot().rows).toBe(rows);
  });

  it("discards a failed write returned after the list has been replaced", async () => {
    const view = createMainHistoryView();
    const rows = [row(2, true), row(1, true)];
    view.updateRows(rows);
    view.presentRows({ rows, search: "", kind: null, generation: 1 });
    let rejectWrite!: (error: Error) => void;
    const ports = {
      write: vi.fn(() => new Promise<void>((_, reject) => { rejectWrite = reject; })),
      failed: vi.fn(),
    };
    const drag = view.beginPinnedReorder(1, { hostInstanceId: "host", epoch: 3, isCurrent: () => true }, ports);
    const saving = drag!.finish([1, 2]);
    view.listRevoked();
    const replacement = rows.map(entry => ({ ...entry, host_instance_id: "replacement" }));
    view.updateRows(replacement);
    view.presentRows({ rows: replacement, search: "", kind: null, generation: 2 });
    rejectWrite(new Error("Previous Host disconnected"));
    await saving;
    expect(ports.failed).not.toHaveBeenCalled();
    expect(view.getSnapshot().rows).toBe(replacement);
  });
});
