import { afterEach, describe, expect, it, vi } from "vitest";
import { invoke } from "@tauri-apps/api/core";
import { desktopHistory } from "./history";
import { setPrivacyViewState } from "../lib/privacyViewState";

vi.mock("@tauri-apps/api/core", () => ({ invoke: vi.fn() }));

const access = { epoch: 12, isCurrent: () => true };
const query = { limit: 20, offset: 4, kind: "image" };
const tagQuery = { tag: "work", query: "input", sortBy: "time" as const, limit: 30, offset: 10 };

afterEach(() => {
  vi.resetAllMocks();
  vi.unstubAllEnvs();
  vi.unstubAllGlobals();
  setPrivacyViewState({ phase: "loading", snapshot: null, pending: false, generation: 0 });
});

describe("desktop history reads", () => {
  it("uses Tauri argument names and forwards the captured epoch for tagged reads", async () => {
    vi.stubEnv("MODE", "production");
    await desktopHistory.page(access, query);
    await desktopHistory.search(access, "fixture", 40);
    await desktopHistory.tagPage(access, tagQuery);
    await desktopHistory.tagCounts(access);
    expect(vi.mocked(invoke).mock.calls).toEqual([
      ["get_clipboard_history", { limit: 20, offset: 4, contentType: "image" }],
      ["search_clipboard_history", { searchTerm: "fixture", limit: 40 }],
      ["get_tag_items_page", { ...tagQuery, expectedEpoch: 12 }],
      ["get_all_tags_info"],
    ]);
  });

  it("uses MyGo's existing library bindings, epoch and hosted row identity", async () => {
    vi.stubEnv("MODE", "mygo");
    const rows = [{ id: -4, host_instance_id: "current-host" }];
    const call = vi.fn().mockResolvedValue(rows);
    vi.stubGlobal("mygo", { call });
    expect(await desktopHistory.page(access, query)).toBe(rows);
    await desktopHistory.search(access, "fixture", 40);
    await desktopHistory.tagPage(access, tagQuery);
    await desktopHistory.tagCounts(access);
    expect(call.mock.calls).toEqual([
      ["Library.Page", { limit: 20, offset: 4, kind: "image" }, 12],
      ["Library.Page", { limit: 40, offset: 0, query: "fixture" }, 12],
      ["Library.TagPage", { tag: "work", query: "input", limit: 30, offset: 10, sort_by: "time", expected_epoch: 12 }],
      ["Library.TagCounts", 12],
    ]);
    expect(invoke).not.toHaveBeenCalled();
  });

  it("refuses a missing or retired capability and rejects data arriving after revocation", async () => {
    vi.stubEnv("MODE", "mygo");
    let current = true;
    const call = vi.fn(async () => { current = false; return []; });
    vi.stubGlobal("mygo", { call });
    await expect(desktopHistory.page(null, query)).rejects.toThrow("PrivacyStateUnavailable");
    await expect(desktopHistory.tagCounts({ epoch: 11, isCurrent: () => false })).rejects.toThrow("PrivacyEpochChanged");
    expect(call).not.toHaveBeenCalled();
    await expect(desktopHistory.page({ epoch: 12, isCurrent: () => current }, query)).rejects.toThrow("PrivacyEpochChanged");
    expect(call).toHaveBeenCalledTimes(1);
  });
});

describe("desktop history row actions", () => {
  const selected = { id: 42, expectedHostInstanceId: "selected-host" };
  const authorized = { ...selected, expectedPrivacyEpoch: 12, confirmPersistence: false, allowSensitive: false };

  it("keeps Tauri selection and authorization arguments on the original commands", async () => {
    vi.stubEnv("MODE", "production");
    const content = { ...selected, content: "", contentType: "text" };
    await desktopHistory.open(content);
    await desktopHistory.remove(selected);
    await desktopHistory.pin({ ...authorized, isPinned: false });
    await desktopHistory.updateTags({ ...authorized, tags: ["work"] });
    await desktopHistory.edit({ ...authorized, newContent: "edited" });
    expect(vi.mocked(invoke).mock.calls).toEqual([
      ["open_content", content],
      ["delete_clipboard_entry", selected],
      ["toggle_clipboard_pin", { ...authorized, isPinned: false }],
      ["update_tags", { ...authorized, tags: ["work"] }],
      ["update_item_content", { ...authorized, newContent: "edited" }],
    ]);
  });

  it("forwards exact MyGo selection, reveal and persistence constraints", async () => {
    vi.stubEnv("MODE", "mygo");
    const call = vi.fn().mockResolvedValue(123);
    vi.stubGlobal("mygo", { call });
    setPrivacyViewState({
      phase: "ready", pending: false, generation: 1,
      snapshot: { privacy_epoch: 12, history_revision: 2, session: { active: true, expires_at_ms: null } },
    });
    const host = { service_instance_id: "selected-host", expected_epoch: 12 };
    await desktopHistory.open({ ...selected, content: "", contentType: "text", expectedPrivacyEpoch: 12 });
    await desktopHistory.remove({ ...selected, id: -4 });
    await desktopHistory.pin({ ...authorized, id: -4, isPinned: true, confirmPersistence: true });
    expect(await desktopHistory.updateTags({ ...authorized, tags: ["work"] })).toBe(123);
    await desktopHistory.edit({ ...authorized, newContent: "edited", allowSensitive: true });
    expect(call.mock.calls).toEqual([
      ["Library.OpenEntry", { ...host, id: 42, reveal: true }],
      ["Library.MutateEntry", { ...host, id: -4, action: "delete", reveal: false }],
      ["Library.MutateEntry", { ...host, id: -4, action: "pin", reveal: false, pinned: true, confirm_persistence: true }],
      ["Library.MutateEntry", { ...host, id: 42, action: "tags", tags: ["work"], reveal: false, confirm_persistence: false }],
      ["Library.MutateEntry", { ...host, id: 42, action: "edit", content: "edited", reveal: true, confirm_persistence: false }],
    ]);
    expect(invoke).not.toHaveBeenCalled();
  });

  it("rejects stale, unconfirmed or unavailable access before a MyGo call", async () => {
    vi.stubEnv("MODE", "mygo");
    const call = vi.fn();
    vi.stubGlobal("mygo", { call });
    const ready = {
      phase: "ready" as const, pending: false, generation: 1,
      snapshot: { privacy_epoch: 13, history_revision: 2, session: { active: true, expires_at_ms: null } },
    };
    setPrivacyViewState(ready);
    await expect(desktopHistory.edit({ ...authorized, newContent: "stale" })).rejects.toThrow("PrivacyEpochChanged");
    await expect(desktopHistory.pin({ ...selected, isPinned: true, confirmPersistence: true })).rejects.toThrow("PrivacyEpochRequired");
    await expect(desktopHistory.open({ ...selected, id: -4, content: "", contentType: "text" })).rejects.toThrow("SessionExternalOpenUnavailable");
    setPrivacyViewState({ ...ready, pending: true });
    await expect(desktopHistory.remove(selected)).rejects.toThrow("PrivacyStateUnavailable");
    expect(call).not.toHaveBeenCalled();
  });
});

describe("desktop tag operations", () => {
  const selected = { mode: "selected" as const, ids: [3, 8] };
  const query = { mode: "all" as const, query: "clip query", excludedIds: [4] };
  const batchAuthority = { expectedHostInstanceId: "original-host", expectedPrivacyEpoch: 0 };
  const manual = { content: "ordinary text", contentType: "text", tags: ["work"],
    ...batchAuthority, confirmPersistence: true };

  it("preserves Tauri command arguments and returns the deleted count", async () => {
    vi.stubEnv("MODE", "production");
    vi.mocked(invoke).mockResolvedValue({ deletedCount: 3 });
    await desktopHistory.createTag("first", batchAuthority);
    await desktopHistory.renameTag("first", "work", batchAuthority);
    await desktopHistory.removeTag("ordinary", batchAuthority);
    await desktopHistory.deleteTagWithContents("protected", batchAuthority);
    await desktopHistory.addManual(manual);
    expect(await desktopHistory.deleteTagEntries("work", query, batchAuthority)).toBe(3);
    await desktopHistory.tagColors();
    expect(vi.mocked(invoke).mock.calls).toEqual([
      ["create_new_tag", { tagName: "first", ...batchAuthority }],
      ["rename_tag_globally", { oldName: "first", newName: "work", ...batchAuthority }],
      ["remove_tag_from_all", { tagName: "ordinary", ...batchAuthority }],
      ["delete_sensitive_tag_with_contents", { tagName: "protected", ...batchAuthority }],
      ["add_manual_item", manual],
      ["delete_tag_entries", { tagName: "work", selection: query, ...batchAuthority }],
      ["get_tag_colors"],
    ]);
  });

  it("keeps the confirmed Host and privacy epoch for MyGo batch deletes", async () => {
    vi.stubEnv("MODE", "mygo");
    const call = vi.fn().mockResolvedValue(2);
    vi.stubGlobal("mygo", { call });
    setPrivacyViewState({ phase: "ready", pending: false, generation: 1,
      snapshot: { privacy_epoch: 0, history_revision: 1, session: { active: false, expires_at_ms: null } } });
    await desktopHistory.createTag("first", batchAuthority);
    await desktopHistory.renameTag("first", "work", batchAuthority);
    await desktopHistory.removeTag("ordinary", batchAuthority);
    await desktopHistory.deleteTagWithContents("protected", batchAuthority);
    await desktopHistory.addManual(manual);
    expect(await desktopHistory.deleteTagEntries("work", selected, batchAuthority)).toBe(2);
    expect(await desktopHistory.deleteTagEntries("work", query, batchAuthority)).toBe(2);
    await desktopHistory.tagColors();
    expect(call.mock.calls).toEqual([
      ["Library.EditTag", "create", "first", "", 0],
      ["Library.EditTag", "rename", "first", "work", 0],
      ["Library.EditTag", "remove", "ordinary", "", 0],
      ["Library.DeleteTagWithContents", "protected", 0],
      ["Library.AddManual", manual.content, { service_instance_id: "original-host", expected_epoch: 0, content_type: "text", tags: ["work"], confirm_persistence: true }],
      ["Library.DeleteTagEntries", { name: "work", service_instance_id: "original-host", expected_epoch: 0, scope: "selected", ids: [3, 8] }],
      ["Library.DeleteTagEntries", { name: "work", service_instance_id: "original-host", expected_epoch: 0, scope: "all", ids: [4], query: "clip query" }],
      ["Library.TagColors", 0],
    ]);
    await expect(desktopHistory.addManual({ ...manual, expectedPrivacyEpoch: 1 })).rejects.toThrow("PrivacyEpochChanged");
    await expect(desktopHistory.deleteTagEntries("work", query, { ...batchAuthority, expectedPrivacyEpoch: 1 }))
      .rejects.toThrow("PrivacyEpochChanged");
    setPrivacyViewState({ phase: "loading", pending: true, generation: 2, snapshot: null });
    await expect(desktopHistory.deleteTagEntries("work", query, batchAuthority)).rejects.toThrow("PrivacyStateUnavailable");
    expect(call).toHaveBeenCalledTimes(8);
    expect(invoke).not.toHaveBeenCalled();
  });
});
