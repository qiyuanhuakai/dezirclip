import { invoke as tauriInvoke } from "@tauri-apps/api/core";
import type { DesktopMutationParams, DesktopPageParams, DesktopTagPageParams, ExternalOpenParams } from "../protocol/wire";
import { requirePrivacyViewEpoch } from "../lib/privacyViewState";
import type { ClipboardEntry } from "../types";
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
  fields: Pick<DesktopMutationParams, "pinned" | "tags" | "content"> = {},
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
  async remove(request: EntryIdentity): Promise<void> {
    if (import.meta.env.MODE === "mygo") await mutateMyGoEntry(request, "delete");
    else await tauriInvoke("delete_clipboard_entry", request);
  },
  async pin(request: AuthorizedMutation & { isPinned: boolean }): Promise<void> {
    if (import.meta.env.MODE === "mygo") await mutateMyGoEntry(request, "pin", { pinned: request.isPinned });
    else await tauriInvoke("toggle_clipboard_pin", request);
  },
  updateTags(request: AuthorizedMutation & { tags: string[] }): Promise<number> {
    return import.meta.env.MODE === "mygo"
      ? mutateMyGoEntry(request, "tags", { tags: request.tags })
      : tauriInvoke("update_tags", request);
  },
  async edit(request: AuthorizedMutation & { newContent: string }): Promise<void> {
    if (import.meta.env.MODE === "mygo") await mutateMyGoEntry(request, "edit", { content: request.newContent });
    else await tauriInvoke("update_item_content", request);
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
