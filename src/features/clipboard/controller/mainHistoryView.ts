import type { ClipboardEntry } from "../../../shared/types";
import { applyHistoryUpdate } from "../../../shared/lib/historyInsert";
import { concealSensitiveEntry, isSensitiveEntry } from "../../../shared/lib/privacyRuntime";
import { mergeMainHistoryPage, type MainHistoryPage } from "./mainHistoryPage";
import { reconcileMainHistorySelection } from "./mainHistorySelection";
import { applyPinnedMove, describePinnedMove, type PinnedMove } from "./mainHistoryOrder";
import { sameIdOrder } from "../../../shared/lib/idOrder";
import type { HistoryEntryAccess } from "../../../shared/lib/historyIdentity";

type Update<T> = T | ((value: T) => T);
type SelectionInput = { rows: ClipboardEntry[]; search: string; kind: string | null; generation: number };
type PinnedReorderPorts = {
  write(move: PinnedMove): Promise<void>;
  failed(error: unknown): void;
};
export type PinnedReorder = {
  isCurrent(): boolean;
  finish(ids: readonly number[]): Promise<void>;
  cancel(): void;
};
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
  let pinDrag: symbol | null = null;
  let pinWrite: symbol | null = null;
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
      pinDrag = null;
      pinWrite = null;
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
    cancelPinnedReorder() { pinDrag = null; },
    beginPinnedReorder(id: number, access: HistoryEntryAccess, ports: PinnedReorderPorts): PinnedReorder | null {
      if (pinWrite || !selection || !access.isCurrent()) return null;
      const presentation = selection;
      const visible = () => selection?.rows.filter(row => row.is_pinned) ?? [];
      const ownsPins = (pins: ClipboardEntry[]) => pins.every(row => row.id > 0 && row.host_instance_id === access.hostInstanceId);
      const pinned = visible();
      const ids = pinned.map(row => row.id);
      if (ids.length < 2 || !ids.includes(id) || !ownsPins(pinned)) return null;
      const gesture = Symbol();
      pinDrag = gesture;
      const samePresentation = () => selection?.search === presentation.search && selection.kind === presentation.kind &&
        selection.generation === presentation.generation && access.isCurrent();
      const isCurrent = () => {
        if (pinDrag !== gesture || !samePresentation()) return false;
        const current = visible();
        return ownsPins(current) && sameIdOrder(current.map(row => row.id), ids);
      };
      return {
        isCurrent,
        cancel() { if (pinDrag === gesture) pinDrag = null; },
        async finish(final) {
          if (pinDrag !== gesture) return;
          const valid = isCurrent();
          pinDrag = null;
          if (!valid) return;
          const move = describePinnedMove(id, ids, final);
          if (!move) return;
          const previous = view.rows;
          const rows = applyPinnedMove(previous, move, access.hostInstanceId);
          if (rows === previous) return;
          pinWrite = gesture;
          publish({ rows });
          try {
            if (pinWrite !== gesture || !samePresentation()) {
              if (view.rows === rows) publish({ rows: previous });
              return;
            }
            await ports.write(move);
          } catch (error) {
            if (pinWrite === gesture && samePresentation()) {
              if (view.rows === rows) publish({ rows: previous });
              ports.failed(error);
            }
          } finally {
            if (pinWrite === gesture) pinWrite = null;
          }
        },
      };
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
