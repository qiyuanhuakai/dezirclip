import type { ClipboardEntry } from "../../../shared/types";
import { parseTagFilter } from "../../../shared/lib/tagQuery";
import { reuseUnchangedEntries } from "../../../shared/lib/reuseUnchanged";
import { HISTORY_SEARCH_LIMIT } from "../../app/constants/pagination";

interface HistoryQuery {
  search: string;
  kind?: string;
  pageSize: number;
  offset: number;
  reset: boolean;
}

export interface HistoryReadPort {
  page(request: { limit: number; offset: number; kind?: string }): Promise<ClipboardEntry[]>;
  tagPage(request: { tag: string; limit: number; offset: number }): Promise<{
    items: ClipboardEntry[];
    has_more: boolean;
    next_offset: number | null;
  }>;
  search(query: string, limit: number): Promise<ClipboardEntry[]>;
}

export interface MainHistoryPage {
  items: ClipboardEntry[];
  merge: "replace" | "history" | "tag";
  offset: number;
  hasMore: boolean;
}

export async function readMainHistoryPage(query: HistoryQuery, source: HistoryReadPort): Promise<MainHistoryPage> {
  const { search, kind, pageSize, offset, reset } = query;
  const tag = parseTagFilter(search);
  if (tag !== null) {
    const tagPage = await source.tagPage({ tag, limit: Math.min(pageSize, 100), offset });
    return {
      items: tagPage.items,
      merge: reset ? "replace" : "tag",
      offset: tagPage.next_offset ?? offset + tagPage.items.length,
      hasMore: tagPage.has_more,
    };
  }
  if (search.trim()) {
    const items = await source.search(search, HISTORY_SEARCH_LIMIT);
    return { items, merge: "replace", offset: items.length, hasMore: false };
  }
  const rows = await source.page({ offset, kind, limit: pageSize + 1 });
  const hasMore = rows.length > pageSize;
  const items = hasMore ? rows.slice(0, pageSize) : rows;
  const persistentCount = items.reduce((count, item) => count + Number(item.id > 0), 0);
  return { items, merge: reset ? "replace" : "history", offset: persistentCount, hasMore };
}

export function mergeMainHistoryPage(previous: ClipboardEntry[], page: MainHistoryPage): ClipboardEntry[] {
  if (page.merge === "replace") return reuseUnchangedEntries(previous, page.items);
  if (page.items.length === 0) return previous;
  if (previous.length === 0) return page.items;

  let additions: ClipboardEntry[];
  if (page.merge === "tag") {
    const idsByHost = new Map<string | undefined, Set<number>>();
    for (const entry of page.items) {
      let ids = idsByHost.get(entry.host_instance_id);
      if (!ids) {
        ids = new Set();
        idsByHost.set(entry.host_instance_id, ids);
      }
      ids.add(entry.id);
    }
    for (const entry of previous) idsByHost.get(entry.host_instance_id)?.delete(entry.id);
    additions = page.items.filter(entry => idsByHost.get(entry.host_instance_id)?.has(entry.id));
  } else {
    const existingIds = new Set(previous.map(entry => entry.id));
    additions = page.items.filter(entry => entry.id === 0 || !existingIds.has(entry.id));
  }
  return additions.length > 0 ? [...previous, ...additions] : previous;
}
