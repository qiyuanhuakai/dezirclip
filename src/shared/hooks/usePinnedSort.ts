import { useCallback, useMemo } from "react";
import { groupMainHistory } from "../../features/clipboard/controller/mainHistoryOrder";
import type { createMainHistoryView } from "../../features/clipboard/controller/mainHistoryView";
import { invoke } from "../lib/desktopInvoke";
import { beginPrivacyAccess } from "../lib/privacySession";
import type { ClipboardEntry } from "../types";

interface UsePinnedSortOptions {
  filteredHistory: ClipboardEntry[];
  view: ReturnType<typeof createMainHistoryView>;
  refresh: (reset: boolean) => Promise<boolean>;
}

export const usePinnedSort = ({ filteredHistory, view, refresh }: UsePinnedSortOptions) => {
  const grouped = useMemo(() => groupMainHistory(filteredHistory), [filteredHistory]);
  const handlePinnedReorder = useCallback((ids: number[]) => {
    const access = beginPrivacyAccess("list");
    if (!access) return;
    void view.reorderPinned(ids, {
      isCurrent: access.isCurrent,
      write: orders => invoke("update_pinned_order", { orders }),
      failed: error => {
        console.error(error);
        void refresh(true);
      },
    });
  }, [view, refresh]);
  return { ...grouped, handlePinnedReorder };
};

