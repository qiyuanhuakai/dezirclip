import { invoke as tauriInvoke } from "@tauri-apps/api/core";
import type {
  DesktopMutationParams, DesktopPageParams, DesktopTagPageParams, ExternalOpenParams, LibraryTagBatchParams, ManualEntryParams,
} from "../protocol/wire";
import { requirePrivacyViewEpoch } from "../lib/privacyViewState";
import type { ClipboardEntry } from "../types";
import type { PinnedMove } from "../../features/clipboard/controller/mainHistoryOrder";
import type { HistoryEntryAccess } from "../lib/historyIdentity";
import type {} from "../mygo/bridge";

type ListAccess = { readonly epoch: number; isCurrent(): boolean };

type PageRequest = Pick<DesktopPageParams, "limit" | "offset"> & { kind?: string | null };
type TagPageRequest = Pick<DesktopTagPageParams, "tag" | "query" | "limit" | "offset"> & {
  sortBy: DesktopTagPageParams["sort_by"];
};

type EntryIdentity = { id: number; expectedHostInstanceId?: string };
type AuthorizedMutation = EntryIdentity & {
  expectedPrivacyEpoch?: number;
  confirmPersistence?: boolean;
  allowSensitive?: boolean;
};
type OpenEntryRequest = EntryIdentity & {
  content: string;
  contentType: string;
  expectedPrivacyEpoch?: number;
};

export type TagBatchAuthority = {
  readonly expectedHostInstanceId: string;
  readonly expectedPrivacyEpoch: number;
};

export type TagBatchSelection =
  | { mode: "selected"; ids: number[] }
  | { mode: "all"; query: string; excludedIds: number[] };

type ManualHistoryEntry = {
  content: string;
  contentType: string;
  tags: string[];
  expectedHostInstanceId?: string;
  expectedPrivacyEpoch?: number;
  confirmPersistence?: boolean;
};

export interface TagItemsPage {
  items: ClipboardEntry[];
  total: number;
  has_more: boolean;
  next_offset: number | null;
}

async function readList<T>(access: ListAccess | null, load: (epoch: number) => Promise<T>): Promise<T> {
  if (!access) throw new Error("PrivacyStateUnavailable");
  if (!access.isCurrent()) throw new Error("PrivacyEpochChanged");
  const result = await load(access.epoch);
  if (!access.isCurrent()) throw new Error("PrivacyEpochChanged");
  return result;
}

function resolveMyGoEpoch(expected?: number): number {
  const epoch = requirePrivacyViewEpoch();
  if (expected !== undefined && expected !== epoch) throw new Error("PrivacyEpochChanged");
  return epoch;
}

async function mutateMyGoEntry(
  request: AuthorizedMutation,
  action: DesktopMutationParams["action"],
  fields: Pick<DesktopMutationParams, "pinned" | "tags" | "content" | "expected_entry_sha256"> = {},
): Promise<number> {
  const epoch = resolveMyGoEpoch(request.expectedPrivacyEpoch);
  if ((request.allowSensitive || request.confirmPersistence) && request.expectedPrivacyEpoch === undefined) {
    throw new Error("PrivacyEpochRequired");
  }
  return window.mygo.call<number>("Library.MutateEntry", {
    action,
    id: request.id,
    service_instance_id: request.expectedHostInstanceId,
    expected_epoch: epoch,
    reveal: request.allowSensitive ?? false,
    confirm_persistence: request.confirmPersistence,
    ...fields,
  } satisfies Omit<DesktopMutationParams, "service_instance_id"> & { service_instance_id?: string });
}

export const desktopHistory = {
  async open(request: OpenEntryRequest): Promise<void> {
    if (import.meta.env.MODE !== "mygo") return tauriInvoke("open_content", request);
    const epoch = resolveMyGoEpoch(request.expectedPrivacyEpoch);
    if (request.id < 0) throw new Error("SessionExternalOpenUnavailable");
    return window.mygo.call("Library.OpenEntry", {
      id: request.id,
      service_instance_id: request.expectedHostInstanceId,
      expected_epoch: epoch,
      reveal: request.expectedPrivacyEpoch !== undefined,
    } satisfies Omit<ExternalOpenParams, "service_instance_id"> & { service_instance_id?: string });
  },
  async remove(request: EntryIdentity & { expectedPrivacyEpoch?: number }): Promise<void> {
    if (import.meta.env.MODE === "mygo") await mutateMyGoEntry(request, "delete");
    else await tauriInvoke("delete_clipboard_entry", request);
  },
  async pin(request: AuthorizedMutation & { isPinned: boolean }): Promise<void> {
    if (import.meta.env.MODE === "mygo") await mutateMyGoEntry(request, "pin", { pinned: request.isPinned });
    else await tauriInvoke("toggle_clipboard_pin", request);
  },
  async movePin(move: PinnedMove, access: HistoryEntryAccess): Promise<void> {
    if (!access.isCurrent()) throw new Error("PrivacyEpochChanged");
    if (import.meta.env.MODE === "mygo") {
      await window.mygo.call("Library.MovePin", {
        service_instance_id: access.hostInstanceId, expected_epoch: access.epoch,
      }, { id: move.id, anchor_id: move.anchorId, before: move.before });
    } else {
      await tauriInvoke("move_pinned_entry", {
        ...move, expectedHostInstanceId: access.hostInstanceId, expectedPrivacyEpoch: access.epoch,
      });
    }
  },
  updateTags(request: AuthorizedMutation & { tags: string[] }): Promise<number> {
    return import.meta.env.MODE === "mygo"
      ? mutateMyGoEntry(request, "tags", { tags: request.tags })
      : tauriInvoke("update_tags", request);
  },
  async edit(request: AuthorizedMutation & { newContent: string; expectedEntrySha256?: string }): Promise<void> {
    if (import.meta.env.MODE === "mygo") await mutateMyGoEntry(request, "edit", { content: request.newContent, expected_entry_sha256: request.expectedEntrySha256 });
    else await tauriInvoke("update_item_content", request);
  },
  async addManual(request: ManualHistoryEntry): Promise<number> {
    if (import.meta.env.MODE !== "mygo") return tauriInvoke("add_manual_item", request);
    const epoch = requirePrivacyViewEpoch();
    if (request.expectedPrivacyEpoch !== epoch) throw new Error("PrivacyEpochChanged");
    return window.mygo.call("Library.AddManual", request.content, {
      ...(request.expectedHostInstanceId ? { service_instance_id: request.expectedHostInstanceId } : {}),
      expected_epoch: epoch, content_type: request.contentType, tags: request.tags,
      confirm_persistence: request.confirmPersistence ?? false,
    } satisfies Omit<ManualEntryParams, "service_instance_id"> & { service_instance_id?: string });
  },
  async createTag(tagName: string, authority: TagBatchAuthority): Promise<void> {
    if (import.meta.env.MODE === "mygo") await window.mygo.call("Library.EditTag", "create", tagName, "", resolveMyGoEpoch(authority.expectedPrivacyEpoch));
    else await tauriInvoke("create_new_tag", { tagName, ...authority });
  },
  async renameTag(oldName: string, newName: string, authority: TagBatchAuthority): Promise<void> {
    if (import.meta.env.MODE === "mygo") await window.mygo.call("Library.EditTag", "rename", oldName, newName, resolveMyGoEpoch(authority.expectedPrivacyEpoch));
    else await tauriInvoke("rename_tag_globally", { oldName, newName, ...authority });
  },
  async removeTag(tagName: string, authority: TagBatchAuthority): Promise<void> {
    if (import.meta.env.MODE === "mygo") await window.mygo.call("Library.EditTag", "remove", tagName, "", resolveMyGoEpoch(authority.expectedPrivacyEpoch));
    else await tauriInvoke("remove_tag_from_all", { tagName, ...authority });
  },
  async deleteTagWithContents(tagName: string, authority: TagBatchAuthority): Promise<void> {
    if (import.meta.env.MODE === "mygo") await window.mygo.call("Library.DeleteTagWithContents", tagName, resolveMyGoEpoch(authority.expectedPrivacyEpoch));
    else await tauriInvoke("delete_sensitive_tag_with_contents", { tagName, ...authority });
  },
  async deleteTagEntries(tagName: string, selection: TagBatchSelection, authority: TagBatchAuthority): Promise<number> {
    if (import.meta.env.MODE !== "mygo") {
      return (await tauriInvoke<{ deletedCount: number }>("delete_tag_entries", { tagName, selection, ...authority })).deletedCount;
    }
    if (selection.mode !== "selected" && selection.mode !== "all") throw new Error("InvalidSelection");
    return window.mygo.call("Library.DeleteTagEntries", {
      name: tagName, expected_epoch: resolveMyGoEpoch(authority.expectedPrivacyEpoch),
      service_instance_id: authority.expectedHostInstanceId,
      scope: selection.mode, ids: selection.mode === "selected" ? selection.ids : selection.excludedIds,
      query: selection.mode === "all" ? selection.query : undefined,
    } satisfies LibraryTagBatchParams);
  },
  async tagColors(): Promise<Record<string, string>> {
    return import.meta.env.MODE === "mygo"
      ? window.mygo.call("Library.TagColors", requirePrivacyViewEpoch())
      : tauriInvoke("get_tag_colors");
  },
  page(access: ListAccess | null, { limit, offset, kind }: PageRequest) {
    return readList(access, epoch => import.meta.env.MODE === "mygo"
      ? window.mygo.call<ClipboardEntry[]>("Library.Page", { limit, offset, kind: kind ?? undefined } satisfies DesktopPageParams, epoch)
      : tauriInvoke<ClipboardEntry[]>("get_clipboard_history", { limit, offset, contentType: kind }));
  },
  search(access: ListAccess | null, term: string, limit: number) {
    return readList(access, epoch => import.meta.env.MODE === "mygo"
      ? window.mygo.call<ClipboardEntry[]>("Library.Page", { limit, offset: 0, query: term } satisfies DesktopPageParams, epoch)
      : tauriInvoke<ClipboardEntry[]>("search_clipboard_history", { searchTerm: term, limit }));
  },
  tagPage(access: ListAccess | null, { tag, query, sortBy, limit, offset }: TagPageRequest) {
    return readList(access, epoch => import.meta.env.MODE === "mygo"
      ? window.mygo.call<TagItemsPage>("Library.TagPage", {
        tag, query, sort_by: sortBy, limit, offset, expected_epoch: epoch,
      } satisfies Omit<DesktopTagPageParams, "service_instance_id">)
      : tauriInvoke<TagItemsPage>("get_tag_items_page", { tag, query, sortBy, limit, offset, expectedEpoch: epoch }));
  },
  tagCounts(access: ListAccess | null) {
    return readList(access, epoch => import.meta.env.MODE === "mygo"
      ? window.mygo.call<Record<string, number>>("Library.TagCounts", epoch)
      : tauriInvoke<Record<string, number>>("get_all_tags_info"));
  },
};
