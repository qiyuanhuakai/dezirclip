import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, useSyncExternalStore } from "react";
import { beginPrivacyAccess, getMainPageStamp, subscribePrivacyInvalidation } from "../lib/privacySession";
import type { PageStamp } from "../lib/resumePage";
import type { Dispatch, SetStateAction } from "react";
import type { ClipboardEntry } from "../types";
import { mergeMainHistoryPage, type MainHistoryPage, type HistoryReadPort } from "../../features/clipboard/controller/mainHistoryPage";
import { createMainHistoryRequests } from "../../features/clipboard/controller/mainHistoryRequests";
import { desktopHistory } from "../desktop/history";

interface UseHistoryFetchOptions {
  debouncedSearch: string;
  typeFilter: string | null;
  persistentLimitEnabled: boolean;
  persistentLimit: number;
  pageSize: number;
  currentOffset: number;
  historyLength: number;
  setHistory: Dispatch<SetStateAction<ClipboardEntry[]>>;
  setCurrentOffset: Dispatch<SetStateAction<number>>;
  setHasMore: Dispatch<SetStateAction<boolean>>;
  isLoadingMore: boolean;
  hasMore: boolean;
  setIsLoadingMore: Dispatch<SetStateAction<boolean>>;
}

export const useHistoryFetch = ({
  debouncedSearch,
  typeFilter,
  pageSize,
  currentOffset,
  historyLength,
  setHistory,
  setCurrentOffset,
  setHasMore,
  isLoadingMore,
  hasMore,
  setIsLoadingMore
}: UseHistoryFetchOptions) => {
  const [controller] = useState(createMainHistoryRequests);
  const appendFailed = useSyncExternalStore(controller.subscribe, controller.getAppendFailed);
  const query = useMemo(() => ({ search: debouncedSearch, kind: typeFilter || undefined, pageSize }),
    [debouncedSearch, typeFilter, pageSize]);
  const offset = useRef(Math.min(currentOffset, historyLength));
  const [appliedSearch, setAppliedSearch] = useState<string | null>(null);

  useLayoutEffect(() => {
    controller.select(query);
    setAppliedSearch(null);
    setIsLoadingMore(false);
  }, [controller, query, setIsLoadingMore]);
  useLayoutEffect(() => {
    offset.current = Math.min(currentOffset, historyLength);
  }, [currentOffset, historyLength]);
  useEffect(() => {
    const unsubscribe = subscribePrivacyInvalidation((scope, hidden) => {
      if (scope === "reveal") return;
      controller.invalidate(hidden);
      setAppliedSearch(null);
      setIsLoadingMore(false);
    });
    return () => {
      unsubscribe();
      controller.invalidate(false);
    };
  }, [controller, setIsLoadingMore]);

  const ports = useMemo(() => ({
    search: (search: string, limit: number) => desktopHistory.search(beginPrivacyAccess("list"), search, limit),
    tagPage: async (args: Parameters<HistoryReadPort["tagPage"]>[0]) => {
      const access = beginPrivacyAccess("list");
      if (!access) throw new Error("PrivacyStateUnavailable");
      return args.tag ? desktopHistory.tagPage(access, { ...args, query: "", sortBy: "time" })
        : { items: [], has_more: false, next_offset: null };
    },
    page: (args: Parameters<HistoryReadPort["page"]>[0]) => desktopHistory.page(beginPrivacyAccess("list"), args),
    stamp: getMainPageStamp,
    appending: setIsLoadingMore,
    pendingSearch: () => setAppliedSearch(null),
    accept: (result: MainHistoryPage, search: string) => {
      setHistory(previous => mergeMainHistoryPage(previous, result));
      if (result.merge === "history") setCurrentOffset(previous => previous + result.offset);
      else setCurrentOffset(result.offset);
      setHasMore(result.hasMore);
      setAppliedSearch(search);
    },
    failed: (error: unknown, reset: boolean) => {
      console.error("无法获取历史记录", error);
      if (reset) setHasMore(false);
    },
  }), [setCurrentOffset, setHasMore, setHistory, setIsLoadingMore]);

  const fetchHistory = useCallback((reset = false, resume?: PageStamp) =>
    controller.read(query, reset, offset.current, ports, resume), [controller, ports, query]);

  const loadMoreHistory = useCallback(async () => {
    if (isLoadingMore || !hasMore || appliedSearch !== debouncedSearch) return;
    await controller.loadMore(query, offset.current, ports);
  }, [appliedSearch, controller, debouncedSearch, hasMore, isLoadingMore, ports, query]);

  return { fetchHistory, loadMoreHistory, appliedSearch, appendFailed };
};
