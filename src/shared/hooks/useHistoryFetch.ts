import { useCallback, useEffect, useLayoutEffect, useMemo, useState, useSyncExternalStore } from "react";
import { beginPrivacyAccess, getMainPageStamp, subscribePrivacyInvalidation } from "../lib/privacySession";
import type { PageStamp } from "../lib/resumePage";
import type { HistoryReadPort } from "../../features/clipboard/controller/mainHistoryPage";
import { createMainHistoryRequests } from "../../features/clipboard/controller/mainHistoryRequests";
import { createMainHistoryView } from "../../features/clipboard/controller/mainHistoryView";
import { desktopHistory } from "../desktop/history";

interface UseHistoryFetchOptions {
  debouncedSearch: string;
  typeFilter: string | null;
  pageSize: number;
}

export const useHistoryFetch = ({ debouncedSearch, typeFilter, pageSize }: UseHistoryFetchOptions) => {
  const [controller] = useState(createMainHistoryRequests);
  const [view] = useState(createMainHistoryView);
  const snapshot = useSyncExternalStore(view.subscribe, view.getSnapshot);
  const appendFailed = useSyncExternalStore(controller.subscribe, controller.getAppendFailed);
  const query = useMemo(() => ({ search: debouncedSearch, kind: typeFilter || undefined, pageSize }),
    [debouncedSearch, typeFilter, pageSize]);

  useLayoutEffect(() => {
    controller.select(query);
    view.beginQuery();
  }, [controller, query, view]);
  useEffect(() => {
    const unsubscribe = subscribePrivacyInvalidation((scope, hidden) => {
      if (scope === "reveal") {
        view.revealRevoked();
        return;
      }
      controller.invalidate(hidden);
      view.listRevoked();
    });
    return () => {
      unsubscribe();
      controller.invalidate(false);
    };
  }, [controller, view]);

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
    appending: view.setAppending,
    pendingSearch: view.pendingSearch,
    accept: view.acceptPage,
    failed: (error: unknown, reset: boolean) => {
      console.error("无法获取历史记录", error);
      view.pageFailed(reset);
    },
  }), [view]);

  const fetchHistory = useCallback((reset = false, resume?: PageStamp) =>
    controller.read(query, reset, view.offset(), ports, resume), [controller, ports, query, view]);

  const loadMoreHistory = useCallback(async () => {
    if (!view.canLoadMore(query.search)) return;
    await controller.loadMore(query, view.offset(), ports);
  }, [controller, ports, query, view]);

  return {
    view, history: snapshot.rows, setHistory: view.updateRows, appliedSearch: snapshot.appliedSearch,
    hasMore: snapshot.hasMore, isLoadingMore: snapshot.appending, selectedIndex: snapshot.selectedIndex,
    setSelectedIndex: view.setSelectedIndex, fetchHistory, loadMoreHistory, appendFailed,
    pageKey: `${snapshot.pageRevision}:${view.offset()}`,
  };
};
