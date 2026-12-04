import type { ClipboardEntry } from "../../../shared/types";
import { applyHistoryUpdate } from "../../../shared/lib/historyInsert";
import { concealSensitiveEntry, isSensitiveEntry } from "../../../shared/lib/privacyRuntime";
import { mergeMainHistoryPage, type MainHistoryPage } from "./mainHistoryPage";
import { reconcileMainHistorySelection } from "./mainHistorySelection";
import { proposePinnedOrder } from "./mainHistoryOrder";

type Update<T> = T | ((value: T) => T);
type SelectionInput = { rows: ClipboardEntry[]; search: string; kind: string | null; generation: number };
type View = {
  rows: ClipboardEntry[];
  offset: number;
  pageRevision: number;
  hasMore: boolean;
  appending: boolean;
  appliedSearch: string | null;
  selectedIndex: number;
};

export function createMainHistoryView() {
  let view: View = { rows: [], offset: 0, pageRevision: 0, hasMore: true, appending: false, appliedSearch: null, selectedIndex: 0 };
  let selection: SelectionInput | null = null;
  let deferredRefresh = false;
  let observedQuery: { search: string; kind: string | null } | null = null;
  let reorderVersion = 0;
  let reorderTail = Promise.resolve();
  const listeners = new Set<() => void>();

  function publish(values: Partial<View>) {
    if (Object.keys(values).every(key => Object.is(values[key as keyof View], view[key as keyof View]))) return;
    view = { ...view, ...values };
    listeners.forEach(listener => listener());
  }

  function updateRows(update: Update<ClipboardEntry[]>) {
    publish({ rows: typeof update === "function" ? update(view.rows) : update });
  }

  function remove(ids: readonly number[]) {
    const remaining = view.rows.filter(row => !ids.includes(row.id));
    if (remaining.length !== view.rows.length) publish({ rows: remaining });
  }

  return {
    getSnapshot: () => view,
    subscribe(listener: () => void) {
      listeners.add(listener);
      return () => { listeners.delete(listener); };
    },
    offset: () => Math.min(view.offset, view.rows.length),
    updateRows,
    updateEntry(entry: ClipboardEntry) { updateRows(rows => applyHistoryUpdate(rows, entry).entries); },
    remove,
    revealRevoked() {
      updateRows(rows => rows.some(isSensitiveEntry)
        ? rows.map(row => isSensitiveEntry(row) ? concealSensitiveEntry(row) : row)
        : rows);
    },
    listRevoked() {
      reorderVersion++;
      publish({ rows: [], offset: 0, appliedSearch: null, appending: false, selectedIndex: 0 });
    },
    acceptPage(page: MainHistoryPage, search: string) {
      publish({
        rows: mergeMainHistoryPage(view.rows, page),
        offset: page.merge === "history" ? view.offset + page.offset : page.offset,
        pageRevision: page.merge === "replace" ? view.pageRevision + 1 : view.pageRevision,
        hasMore: page.hasMore,
        appliedSearch: search,
      });
    },
    beginQuery() { publish({ appliedSearch: null, appending: false }); },
    pendingSearch() { publish({ appliedSearch: null }); },
    searchChanged(search: string, kind: string | null, isComposing: boolean) {
      if (isComposing) return false;
      const previous = observedQuery;
      observedQuery = { search, kind };
      // The presentation entry point requests the first page.
      return previous !== null && (previous.search !== search || previous.kind !== kind);
    },
    pageFailed(reset: boolean) { if (reset) publish({ hasMore: false }); },
    setAppending(appending: boolean) { publish({ appending }); },
    canLoadMore(search: string) { return !view.appending && view.hasMore && view.appliedSearch === search; },
    reorderPinned(ids: readonly number[], ports: {
      isCurrent(): boolean;
      write(orders: readonly [number, number][]): Promise<unknown>;
      failed(error: unknown): void;
    }) {
      if (!ports.isCurrent()) return Promise.resolve();
      const proposal = proposePinnedOrder(view.rows, ids);
      if (!proposal) return Promise.resolve();
      const version = ++reorderVersion;
      const current = () => ports.isCurrent() && version === reorderVersion;
      publish({ rows: proposal.rows });
      const next = reorderTail.then(async () => {
        if (!current()) return;
        try {
          await ports.write(proposal.orders);
        } catch (error) {
          if (current()) ports.failed(error);
        }
      });
      reorderTail = next.catch(() => {});
      return next;
    },
    setSelectedIndex(update: Update<number>) {
      publish({ selectedIndex: typeof update === "function" ? update(view.selectedIndex) : update });
    },
    presentRows(next: SelectionInput) {
      const previous = selection;
      selection = next;
      if (!previous) return;
      if (previous.search !== next.search || previous.kind !== next.kind || previous.generation !== next.generation) {
        publish({ selectedIndex: 0 });
      } else if (previous.rows !== next.rows) {
        publish({ selectedIndex: reconcileMainHistorySelection(previous.rows, next.rows, view.selectedIndex) });
      }
    },
    handleChange(resumePending: boolean) {
      if (!resumePending) return true;
      deferredRefresh = true;
      return false;
    },
    refreshOnPresentation(active: boolean, ready: boolean, resumePending: boolean, search: string) {
      if (!active || !ready || resumePending || (!deferredRefresh && view.appliedSearch === search)) return false;
      deferredRefresh = false;
      return true;
    },
  };
}
