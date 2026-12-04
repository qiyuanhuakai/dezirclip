import { useMemo } from "react";
import type { ClipboardEntry } from "../types";
import { planNeedsFuzzyIndex, planSearch } from "../lib/searchPlan";
import {
  filterMainHistory, indexMainHistory, orderMainHistory, projectMainHistory,
} from "../../features/clipboard/controller/mainHistorySearch";

interface UseFilteredHistoryOptions {
  history: ClipboardEntry[];
  debouncedSearch: string;
  search: string;
  typeFilter: string | null;
}

export const useFilteredHistory = ({ history, debouncedSearch, search, typeFilter }: UseFilteredHistoryOptions) => {
  const plan = useMemo(() => planSearch({ search, debouncedSearch }), [search, debouncedSearch]);
  const needsFuzzyIndex = planNeedsFuzzyIndex(plan);
  const index = useMemo(() => needsFuzzyIndex ? indexMainHistory(history) : null, [history, needsFuzzyIndex]);
  const matchingType = useMemo(() => filterMainHistory(history, typeFilter), [history, typeFilter]);
  const ordered = useMemo(() => orderMainHistory(matchingType), [matchingType]);
  return useMemo(() => projectMainHistory(plan, matchingType, ordered, index), [plan, matchingType, ordered, index]);
};
