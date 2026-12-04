/** @vitest-environment node */
import { describe, expect, it, vi } from "vitest";
import { createMainHistoryActions, createMainHistoryActionOwner } from "./mainHistoryActions";
import type { ClipboardEntry } from "../../../shared/types";
import type { PrivacyViewState } from "../../../shared/lib/privacyViewState";

const entry = (id: number, host_instance_id = "host"): ClipboardEntry => ({
  id, host_instance_id, content: "sample", content_type: "text", is_pinned: false,
  tags: [], timestamp: id, source_app: "Editor", preview: "sample",
});

function fixture(initial: ClipboardEntry[] = [entry(1)], wayland = false) {
  let rows = initial;
  let generation = 0;
  let state: PrivacyViewState = {
    phase: "ready", pending: false, generation: 0,
    snapshot: { privacy_epoch: 41, history_revision: 2, session: { active: true, expires_at_ms: null } },
  };
  const beginAccess = vi.fn(() => {
    const captured = generation;
    return { epoch: state.snapshot!.privacy_epoch, isCurrent: () => generation === captured };
  });
  const ports = {
    beginAccess,
    privacy: () => state,
    confirmPersistence: vi.fn(async () => true),
    refreshPrivacy: vi.fn<() => Promise<void>>().mockResolvedValue(undefined),
    copy: vi.fn<() => Promise<"completed" | "copied">>().mockResolvedValue("completed"),
    transferWayland: vi.fn<() => Promise<"completed" | "copied" | "superseded">>().mockResolvedValue("copied"),
    open: vi.fn<() => Promise<void>>().mockResolvedValue(undefined),
    remove: vi.fn<() => Promise<void>>().mockResolvedValue(undefined),
    pin: vi.fn<() => Promise<void>>().mockResolvedValue(undefined),
    updateTags: vi.fn<() => Promise<number>>().mockResolvedValue(9),
  };
  const effects = {
    releaseInput: vi.fn(), clearSearch: vi.fn(), afterPaste: vi.fn(async () => {}),
    notify: vi.fn(),
    updateRows: vi.fn((update: (values: ClipboardEntry[]) => ClipboardEntry[]) => { rows = update(rows); }),
  };
  const owner = createMainHistoryActionOwner();
  const bind = () => createMainHistoryActions(ports, effects, {
    deleteAfterPaste: true, canWrite: true, canWriteForeground: wayland, useWayland: wayland, capabilitiesPending: false,
  }, owner);

  return { actions: bind(), bind, owner, ports, effects, rows: () => rows, revoke: () => {
    generation++;
    state = { ...state, snapshot: { ...state.snapshot!, privacy_epoch: 42 } };
  } };
}

describe("main history actions", () => {
  it("keeps deletion bound to its original Host and epoch and ignores a late receipt", async () => {
    const fx = fixture([entry(1), entry(1, "replacement-host")]);
    fx.ports.remove.mockImplementationOnce(async () => { fx.revoke(); });
    await fx.actions.deleteEntry(1, "host");
    expect(fx.ports.remove).toHaveBeenCalledExactlyOnceWith({
      id: 1, expectedHostInstanceId: "host", expectedPrivacyEpoch: 41,
    });
    expect(fx.effects.updateRows).not.toHaveBeenCalled();
    expect(fx.rows()).toHaveLength(2);
    await fx.actions.deleteEntry(1, "host");
    expect(fx.rows()).toEqual([entry(1, "replacement-host")]);
  });

  it("rejects a queued row projection if the renderer applies it after privacy changes", async () => {
    const fx = fixture();
    await fx.actions.deleteEntry(1, "host");
    const projection = fx.effects.updateRows.mock.calls[0][0];
    const reopened = [entry(1)];
    fx.revoke();
    expect(projection(reopened)).toBe(reopened);
  });

  it("drops an authorized persistence request when the epoch changes at confirmation", async () => {
    const fx = fixture([entry(-1)]);
    fx.ports.confirmPersistence.mockImplementationOnce(async () => { fx.revoke(); return true; });
    await fx.actions.togglePin(-1, false, "host", { epoch: 41, sessionActive: true });
    expect(fx.ports.refreshPrivacy).toHaveBeenCalledWith(41);
    expect(fx.ports.pin).not.toHaveBeenCalled();
    expect(fx.rows()[0].is_pinned).toBe(false);
  });

  it("updates only the selected entry and preserves the row array after an equivalent event", async () => {
    const fx = fixture([entry(2), entry(1)]);
    const untouched = fx.rows()[0];
    await fx.actions.togglePin(1, false, "host");
    expect(fx.rows()[0]).toMatchObject({ id: 1, is_pinned: true });
    expect(fx.rows()[1]).toBe(untouched);
    const projected = fx.rows();
    await fx.actions.togglePin(1, false, "host");
    expect(fx.rows()).toBe(projected);
    await fx.actions.handleUpdateTags(1, ["work"], "host");
    expect(fx.rows()[0]).toMatchObject({ id: 9, tags: ["work"] });
    expect(fx.rows()[1]).toBe(untouched);
  });

  it("reports Wayland's copy-only result without native deletion or a second write", async () => {
    const fx = fixture(undefined, true);
    await fx.actions.copyToClipboard(1, "sample", "text", false, false, undefined, undefined, "host");
    expect(fx.ports.transferWayland).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({
      paste: false, deleteAfterUse: false, id: 1, expectedHostInstanceId: "host",
    }), expect.objectContaining({ epoch: 41 }));
    expect(fx.ports.copy).not.toHaveBeenCalled();
    expect(fx.effects.afterPaste).not.toHaveBeenCalled();
    expect(fx.effects.clearSearch).not.toHaveBeenCalled();
    expect(fx.effects.notify).toHaveBeenCalledWith("wayland_manual_copy_done");
  });

  it("keeps one native copy in flight across adapter changes and ignores its obsolete receipt", async () => {
    const fx = fixture();
    let complete!: (outcome: "completed") => void;
    fx.ports.copy.mockImplementationOnce(() => new Promise(resolve => { complete = resolve; }));
    const first = fx.actions.copyToClipboard(1, "first", "text");
    fx.revoke();
    fx.owner.invalidate();
    await fx.bind().copyToClipboard(2, "second", "text");
    expect(fx.ports.copy).toHaveBeenCalledTimes(1);
    expect(fx.ports.beginAccess).toHaveBeenCalledExactlyOnceWith("list");
    complete("completed");
    await first;
    expect(fx.effects.clearSearch).not.toHaveBeenCalled();
    expect(fx.effects.afterPaste).not.toHaveBeenCalled();
    expect(fx.effects.notify).not.toHaveBeenCalled();
    await fx.bind().copyToClipboard(2, "second", "text");
    expect(fx.ports.copy).toHaveBeenCalledTimes(2);
    expect(fx.effects.clearSearch).toHaveBeenCalledOnce();
    expect(fx.effects.afterPaste).toHaveBeenCalledOnce();
  });

  it("ignores a late Wayland result after the query changes even with the same privacy epoch", async () => {
    const fx = fixture(undefined, true);
    fx.ports.transferWayland.mockImplementationOnce(async () => {
      fx.owner.invalidate();
      return "copied";
    });
    await fx.actions.copyToClipboard(1, "sample", "text");
    expect(fx.effects.notify).not.toHaveBeenCalled();
  });

  it("reports an unconfirmed delivery without retrying it", async () => {
    const fx = fixture();
    const error = new Error("UnknownDeliveryOutcome");
    fx.ports.copy.mockRejectedValueOnce(error);
    await fx.actions.copyToClipboard(1, "sample", "text");
    expect(fx.ports.copy).toHaveBeenCalledTimes(1);
    expect(fx.effects.clearSearch).not.toHaveBeenCalled();
    expect(fx.effects.notify).toHaveBeenCalledWith("copy_failed", error);
  });
});
