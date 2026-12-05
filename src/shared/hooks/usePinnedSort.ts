import { useCallback, useLayoutEffect, useMemo } from "react";
import { groupMainHistory } from "../../features/clipboard/controller/mainHistoryOrder";
import type { createMainHistoryView } from "../../features/clipboard/controller/mainHistoryView";
import { desktopHistory } from "../desktop/history";
import { captureHistoryEntryAccess } from "../lib/privacySession";
import type { ClipboardEntry } from "../types";

interface UsePinnedSortOptions {
  filteredHistory: ClipboardEntry[];
  view: ReturnType<typeof createMainHistoryView>;
  refresh: (reset: boolean) => Promise<boolean>;
  enabled: boolean;
}

export const usePinnedSort = ({ filteredHistory, view, refresh, enabled }: UsePinnedSortOptions) => {
  const grouped = useMemo(() => groupMainHistory(filteredHistory), [filteredHistory]);
  useLayoutEffect(() => () => view.cancelPinnedReorder(), [view, enabled]);
  const beginPinnedReorder = useCallback((entry: ClipboardEntry) => {
    if (!enabled) return null;
    const access = captureHistoryEntryAccess(entry.id, entry.host_instance_id);
    if (!access) return null;
    return view.beginPinnedReorder(entry.id, access, {
      write: move => desktopHistory.movePin(move, access),
      failed: error => {
        console.error(error);
        void refresh(true);
      },
    });
  }, [enabled, view, refresh]);
  return { ...grouped, beginPinnedReorder };
};

