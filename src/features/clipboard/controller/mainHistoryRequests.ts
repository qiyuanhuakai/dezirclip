import { createHistoryRequestGate } from "../../../shared/lib/historyRequestGate";
import { createResumePage, type PageStamp } from "../../../shared/lib/resumePage";
import { parseTagFilter } from "../../../shared/lib/tagQuery";
import type { ClipboardEntry } from "../../../shared/types";
import { readMainHistoryPage, type HistoryReadPort, type MainHistoryPage } from "./mainHistoryPage";

export interface MainHistoryQuery {
  search: string;
  kind?: string;
  pageSize: number;
}

interface MainHistoryPorts extends HistoryReadPort {
  stamp(): PageStamp | null;
  accept(page: MainHistoryPage, search: string): void;
  pendingSearch(): void;
  failed(error: unknown, reset: boolean): void;
  appending(loading: boolean): void;
}

export function createMainHistoryRequests() {
  const requests = createHistoryRequestGate();
  const resumePage = createResumePage();
  let current: MainHistoryQuery | null = null;
  let queryKey = "";
  let lastAppendOffset: number | null = null;
  let appendOwner: object | null = null;
  let appendFailed = false;
  const listeners = new Set<() => void>();
  function setAppendFailed(value: boolean) {
    if (appendFailed === value) return;
    appendFailed = value;
    listeners.forEach(listener => listener());
  }

  function invalidate(keepResumePage: boolean) {
    if (!keepResumePage) resumePage.clear();
    requests.invalidate();
    lastAppendOffset = null;
    appendOwner = null;
    setAppendFailed(false);
  }

  async function read(
    query: MainHistoryQuery,
    reset: boolean,
    offset: number,
    ports: MainHistoryPorts,
    resume?: PageStamp,
  ) {
    if (query !== current) return false;
    const request = requests.begin(queryKey, reset);
    if (!request) return false;
    let success = false;
    const cache: { pending?: { stamp: PageStamp; key: string; rows: ClipboardEntry[] } } = {};
    try {
      if (reset) {
        lastAppendOffset = null;
        setAppendFailed(false);
        if (appendOwner) {
          appendOwner = null;
          ports.appending(false);
        }
        if (!requests.hasApplied(queryKey)) ports.pendingSearch();
      }
      const result = await readMainHistoryPage({ ...query, offset: reset ? 0 : offset, reset }, {
        search: ports.search,
        tagPage: ports.tagPage,
        page: async args => {
          const stamp = reset ? resume ?? ports.stamp() : null;
          const key = JSON.stringify([query.kind, args.limit]);
          const cached = resume && stamp ? resumePage.read(stamp, key) : null;
          if (cached) return cached;
          const rows = await ports.page(args);
          if (stamp) cache.pending = { stamp, key, rows };
          return rows;
        },
      });
      if (!request.isCurrent(queryKey)) return false;
      if (cache.pending) resumePage.save(cache.pending.stamp, cache.pending.key, cache.pending.rows);
      ports.accept(result, query.search);
      success = true;
      return true;
    } catch (error) {
      if (request.isCurrent(queryKey)) {
        if (!reset) setAppendFailed(true);
        ports.failed(error, reset);
      }
      return false;
    } finally {
      request.finish(success, queryKey);
    }
  }

  return {
    getAppendFailed: () => appendFailed,
    subscribe(listener: () => void) {
      listeners.add(listener);
      return () => { listeners.delete(listener); };
    },
    select(query: MainHistoryQuery) {
      if (query === current) return;
      invalidate(true);
      current = query;
      queryKey = JSON.stringify([query.search, query.kind, query.pageSize]);
    },
    invalidate,
    read,
    async loadMore(query: MainHistoryQuery, offset: number, ports: MainHistoryPorts) {
      if (query !== current || appendOwner || lastAppendOffset === offset || !requests.canAppend(queryKey)) return;
      if (query.search.trim() && parseTagFilter(query.search) === null) return;
      const owner = {};
      appendOwner = owner;
      setAppendFailed(false);
      ports.appending(true);
      try {
        if (await read(query, false, offset, ports) && appendOwner === owner) lastAppendOffset = offset;
      } finally {
        if (appendOwner === owner) {
          appendOwner = null;
          ports.appending(false);
        }
      }
    },
  };
}
