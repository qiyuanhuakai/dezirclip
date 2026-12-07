import { describe, expect, it, vi } from "vitest";
import type { ClipboardEntry } from "../../../shared/types";
import { createQuickPasteController } from "./quickPaste";

function row(id: number, text: string, host = "host", extra: Partial<ClipboardEntry> = {}): ClipboardEntry {
  return {
    id, host_instance_id: host, preview: text, content: text, content_type: "text",
    source_app: "", is_pinned: false, timestamp: id, tags: [], ...extra,
  };
}

function deferred<T>() {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>(done => { resolve = done; });
  return { promise, resolve };
}

function fixture(rows: ClipboardEntry[]) {
  const readRecent = vi.fn(async () => rows);
  const readCaptured = vi.fn(async () => rows[0]);
  const paste = vi.fn(async () => {});
  return {
    readRecent, readCaptured, paste,
    controller: createQuickPasteController({ readRecent, readCaptured, paste }),
    access: { epoch: 4, isCurrent: () => true },
  };
}

describe("Tauri Quick Paste controller", () => {
  it("retires the old in-flight page on placement and keeps the captured layout limit", async () => {
    const { controller, access, readRecent } = fixture([]);
    const old = deferred<ClipboardEntry[]>();
    const current = row(2, "current");
    readRecent.mockReturnValueOnce(old.promise).mockResolvedValueOnce([current]);
    controller.setAccess(access);
    controller.place({ ring: true, dock: "", slots: 3, revision: "72" });
    await controller.shown();
    expect(readRecent.mock.calls).toEqual([[access, 10], [access, 50]]);
    old.resolve([row(1, "retired page")]);
    await old.promise;
    expect(controller.getSnapshot().rows).toEqual([current]);
  });

  it("rejects a previous display and an entry replaced at the same id", async () => {
    const old = row(4, "previous content", "first");
    const fresh = row(4, "current content", "second");
    const { controller, access, readRecent, readCaptured, paste } = fixture([old]);
    controller.setAccess(access);
    await vi.waitFor(() => expect(controller.getSnapshot().rows).toEqual([old]));
    const oldDisplay = controller.getSnapshot();
    controller.place({ ring: false, dock: "", slots: 8, revision: "75" });
    readRecent.mockResolvedValueOnce([fresh]);
    await controller.shown();
    const oldRow = controller.getSnapshot();
    const updated = { ...fresh, preview: "edited" };
    readCaptured.mockResolvedValueOnce(updated);
    controller.capture(fresh.id, "second");
    await vi.waitFor(() => expect(controller.getSnapshot().rows).toEqual([updated]));

    await controller.paste(oldDisplay, old);
    await controller.paste(oldRow, fresh);
    await controller.paste(oldRow, updated);
    expect(paste).not.toHaveBeenCalled();
    await controller.paste(controller.getSnapshot(), updated);
    expect(paste).toHaveBeenCalledExactlyOnceWith(updated, "75");
  });

  it("serializes duplicate submissions and rejects revoked privacy access", async () => {
    const entry = row(1, "authorized");
    const { controller, paste } = fixture([entry]);
    let current = true;
    controller.setAccess({ epoch: 4, isCurrent: () => current });
    await vi.waitFor(() => expect(controller.getSnapshot().rows).toEqual([entry]));
    const frame = controller.getSnapshot();
    const delivery = deferred<void>();
    paste.mockReturnValueOnce(delivery.promise);
    const pending = controller.paste(frame, entry);
    await controller.pasteActive(frame);
    expect(paste).toHaveBeenCalledTimes(1);
    current = false;
    delivery.resolve();
    await pending;
    await controller.paste(frame, entry);
    expect(paste).toHaveBeenCalledTimes(1);
  });

  it("filters recent content, preserves id selection on edits, and keeps sensitive rows out", async () => {
    const pin = row(2, "pinned", "host", { is_pinned: true });
    const selected = row(3, "ordinary", "host", { content: "needle" });
    const { controller, access, readCaptured } = fixture([pin, selected, row(1, "secret", "host", { tags: ["sensitive"] })]);
    controller.setAccess(access);
    await vi.waitFor(() => expect(controller.getSnapshot().rows).toEqual([pin, selected]));
    controller.setQuery("needle");
    expect(controller.getSnapshot().rows).toEqual([selected]);
    controller.setQuery("");
    controller.move(controller.getSnapshot(), 1);
    const edited = { ...pin, preview: "edited pin" };
    readCaptured.mockResolvedValueOnce(edited);
    controller.capture(pin.id, "host");
    await vi.waitFor(() => expect(controller.getSnapshot().rows).toEqual([edited, selected]));
    const view = controller.getSnapshot();
    expect(view.rows[view.activeIndex]).toBe(selected);
  });

  it("applies the same full and half ring slot limits when shown and when redocked", () => {
    const { controller } = fixture([]);
    controller.place({ ring: true, dock: "top", slots: 11, revision: "80" });
    expect(controller.getSnapshot().slots).toBe(5);
    controller.setRingSlots("", 11);
    expect(controller.getSnapshot().slots).toBe(11);
    controller.setRingSlots("right", 8);
    expect(controller.getSnapshot().slots).toBe(8);
    controller.setRingSlots("left", 3.5);
    expect(controller.getSnapshot().slots).toBe(5);
    controller.setRingSlots("", null);
    expect(controller.getSnapshot().slots).toBe(8);
  });

  it("cycles from the current category and ignores input from a retired display", () => {
    const { controller } = fixture([]);
    controller.place({ ring: true, dock: "", slots: 8, revision: "80" });
    const frame = controller.getSnapshot();
    controller.stepCategory(frame, -1);
    expect(controller.getSnapshot().category).toBe("rich_text");
    controller.stepCategory(frame, -1);
    expect(controller.getSnapshot().category).toBe("video");
    controller.place({ ring: true, dock: "", slots: 8, revision: "81" });
    controller.stepCategory(frame, 1);
    expect(controller.getSnapshot().category).toBe("text");
  });
});
