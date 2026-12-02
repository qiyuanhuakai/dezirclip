import { useCallback, useEffect, useRef, useState } from "react";
import { beginPrivacyAccess, getMainPageStamp, subscribePrivacyInvalidation } from "../lib/privacySession";
import { createResumePage, type PageStamp } from "../lib/resumePage";
import type { Dispatch, SetStateAction } from "react";
import type { ClipboardEntry } from "../types";
import { mergeMainHistoryPage, readMainHistoryPage } from "../../features/clipboard/controller/mainHistoryPage";
import { createHistoryRequestGate } from "../lib/historyRequestGate";
import { parseTagFilter } from "../lib/tagQuery";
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
  const loadingRef = useRef(false);
  const [requests] = useState(createHistoryRequestGate);
  const queryKey = JSON.stringify([debouncedSearch, typeFilter, pageSize]);
  const currentQueryKey = useRef(queryKey);
  currentQueryKey.current = queryKey;
  const lastRequestedOffsetRef = useRef<number | null>(null);
  const currentOffsetRef = useRef(currentOffset);
  const historyLengthRef = useRef(historyLength);
  const [appliedSearch, setAppliedSearch] = useState<string | null>(null);
  const [resumePage] = useState(createResumePage);
  useEffect(() => subscribePrivacyInvalidation((scope, hidden) => {
    if (scope === "reveal") return;
    if (!hidden) resumePage.clear();
    requests.invalidate();
    lastRequestedOffsetRef.current = null;
    setAppliedSearch(null);
  }), [resumePage, requests]);

  useEffect(() => {
    currentOffsetRef.current = currentOffset;
  }, [currentOffset]);

  useEffect(() => {
    historyLengthRef.current = historyLength;
  }, [historyLength]);
  const fetchHistory = useCallback(
    async (reset = false, resume?: PageStamp) => {
      if (queryKey !== currentQueryKey.current) return false;
      const request = requests.begin(queryKey, reset);
      if (!request) return false;
      let success = false;
      try {
        if (reset) {
          lastRequestedOffsetRef.current = null;
          if (!requests.hasApplied(queryKey)) setAppliedSearch(null);
        }

        const baseOffset = reset
          ? 0
          : Math.min(currentOffsetRef.current, historyLengthRef.current);

        const cache: { pending?: { stamp: PageStamp; key: string; rows: ClipboardEntry[] } } = {};
        const result = await readMainHistoryPage({
          search: debouncedSearch, kind: typeFilter || undefined, pageSize, offset: baseOffset, reset,
        }, {
          search: (query, limit) => desktopHistory.search(beginPrivacyAccess("list"), query, limit),
          tagPage: async query => {
            const access = beginPrivacyAccess("list");
            if (!access) throw new Error("PrivacyStateUnavailable");
            return query.tag ? desktopHistory.tagPage(access, { ...query, query: "", sortBy: "time" })
              : { items: [], has_more: false, next_offset: null };
          },
          page: async query => {
            const stamp = reset ? resume ?? getMainPageStamp() : null;
            const key = JSON.stringify([typeFilter, query.limit]);
            const cached = resume && stamp ? resumePage.read(stamp, key) : null;
            if (cached) return cached;
            const rows = await desktopHistory.page(beginPrivacyAccess("list"), query);
            if (stamp) cache.pending = { stamp, key, rows };
            return rows;
          },
        });
        if (!request.isCurrent(currentQueryKey.current)) return false;

        if (cache.pending) {
          const { stamp, key, rows } = cache.pending;
          resumePage.save(stamp, key, rows);
        }
        setHistory(previous => mergeMainHistoryPage(previous, result));
        if (result.merge === "history") setCurrentOffset(previous => previous + result.offset);
        else setCurrentOffset(result.offset);
        setHasMore(result.hasMore);
        setAppliedSearch(debouncedSearch);
        success = true;
        return true;
      } catch (err) {
        if (!request.isCurrent(currentQueryKey.current)) return false;
        console.error("无法获取历史记录", err);
        setHasMore(false);
        return false;
      } finally {
        request.finish(success, currentQueryKey.current);
      }
    },
    [
      debouncedSearch,
      typeFilter,
      pageSize,
      resumePage,
      requests,
      queryKey,
      setCurrentOffset,
      setHasMore,
      setHistory
    ]
  );

  const loadMoreHistory = useCallback(async () => {
    if (loadingRef.current || isLoadingMore || !hasMore || appliedSearch !== debouncedSearch || !requests.canAppend(queryKey)) return;
    if (debouncedSearch.trim() && parseTagFilter(debouncedSearch) === null) return;

    const effectiveOffset = Math.min(currentOffsetRef.current, historyLengthRef.current);
    if (lastRequestedOffsetRef.current === effectiveOffset) return;
    lastRequestedOffsetRef.current = effectiveOffset;

    loadingRef.current = true;
    setIsLoadingMore(true);
    try {
      await fetchHistory(false);
    } finally {
      loadingRef.current = false;
      setIsLoadingMore(false);
    }
  }, [appliedSearch, debouncedSearch, fetchHistory, hasMore, isLoadingMore, setIsLoadingMore, requests, queryKey]);

  return { fetchHistory, loadMoreHistory, appliedSearch };
};

