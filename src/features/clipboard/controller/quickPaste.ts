import { createCapturedEntryReader } from "../../../shared/lib/capturedEntryReader";
import { applyHistoryUpdate } from "../../../shared/lib/historyInsert";
import { isSensitiveEntry } from "../../../shared/lib/privacyRuntime";
import { resolveActiveIndex, selectionAfterUpdate } from "../../../shared/lib/quickPasteSelection";
import { createSnapshotRefresh } from "../../../shared/lib/snapshotRefresh";
import type { ClipboardEntry } from "../../../shared/types";

const LIST_LIMIT = 10;
const RING_LIMIT = 50;
const FULL_RING_SLOTS = 8;
const HALF_RING_SLOTS = 5;

export const QUICK_PASTE_CATEGORIES = [
  ["text", "type_text"], ["image", "type_image"], ["file", "type_file"], ["url", "tag_type_url"],
  ["code", "type_code"], ["video", "type_video"], ["rich_text", "type_rich_text"],
] as const;

type Category = (typeof QUICK_PASTE_CATEGORIES)[number][0];
export type QuickPasteDock = "" | "left" | "right" | "top";

function ringSlots(dock: QuickPasteDock, requested: number | null) {
  const max = dock ? 8 : 12;
  return requested !== null && Number.isInteger(requested) && requested >= 3 && requested <= max
    ? requested : dock ? HALF_RING_SLOTS : FULL_RING_SLOTS;
}

export function quickPasteCategory(kind: string) {
  if (kind === "files") return "file";
  if (kind === "link") return "url";
  return kind;
}

interface ListAccess {
  readonly epoch: number;
  isCurrent(): boolean;
}

interface QuickPastePorts {
  readRecent(access: ListAccess, limit: number): Promise<ClipboardEntry[]>;
  readCaptured(id: number, hostInstanceId?: string): Promise<ClipboardEntry>;
  paste(entry: ClipboardEntry, presentationRevision: string | null): Promise<void>;
}

interface QuickPasteView {
  readonly presentation: symbol;
  readonly rows: readonly ClipboardEntry[];
  readonly activeIndex: number;
  readonly category: Category;
  readonly query: string;
  readonly ring: boolean;
  readonly slots: number;
  readonly initialFetchSettled: boolean;
}

export type QuickPasteController = ReturnType<typeof createQuickPasteController>;

export function createQuickPasteController(ports: QuickPastePorts) {
  const listeners = new Set<() => void>();
  let access: ListAccess | null = null;
  let entries: ClipboardEntry[] = [];
  let presentation = Symbol();
  let revision: string | null = null;
  let pending: object | null = null;
  let activeId: number | null = null;
  let category: Category | null = null;
  let query = "";
  let ring = false;
  let slots = FULL_RING_SLOTS;
  let initialFetchSettled = false;

  function derive(): QuickPasteView {
    const first = entries.find(entry => QUICK_PASTE_CATEGORIES.some(([candidate]) =>
      candidate === quickPasteCategory(entry.content_type)));
    const activeCategory = category ?? QUICK_PASTE_CATEGORIES.find(([kind]) =>
      first && kind === quickPasteCategory(first.content_type))?.[0] ?? QUICK_PASTE_CATEGORIES[0][0];
    const needle = query.trim().toLowerCase();
    const rows = ring
      ? entries.filter(entry => quickPasteCategory(entry.content_type) === activeCategory).slice(0, slots)
      : needle ? entries.filter(entry => entry.preview.toLowerCase().includes(needle) ||
        entry.content.toLowerCase().includes(needle)) : entries;
    return {
      presentation, rows, activeIndex: resolveActiveIndex(rows, activeId),
      category: activeCategory, query, ring, slots, initialFetchSettled,
    };
  }

  let view = derive();
  function publish() {
    view = derive();
    listeners.forEach(listener => listener());
  }

  const limit = () => ring ? RING_LIMIT : LIST_LIMIT;
  function createReaders(grant: ListAccess) {
    const refresh = createSnapshotRefresh(
      () => ports.readRecent(grant, limit()),
      rows => {
        if (!grant.isCurrent()) return;
        entries = rows.filter(entry => !isSensitiveEntry(entry)).slice(0, limit());
        initialFetchSettled = true;
        publish();
      },
      () => {
        if (!grant.isCurrent()) return;
        entries = [];
        initialFetchSettled = true;
        publish();
      },
    );
    const captured = createCapturedEntryReader(
      async (id, hostInstanceId) => {
        const row = await ports.readCaptured(id, hostInstanceId);
        if (hostInstanceId !== undefined && row.host_instance_id !== hostInstanceId) {
          throw new Error("Quick Paste capture belongs to a different Host");
        }
        return row;
      },
      entry => {
        if (!grant.isCurrent()) return;
        if (isSensitiveEntry(entry)) {
          entries = entries.filter(row => row.id !== entry.id);
          publish();
          void refresh.refresh();
          return;
        }
        refresh.invalidate();
        const merged = applyHistoryUpdate(entries, entry);
        entries = merged.entries.slice(0, limit());
        activeId = selectionAfterUpdate(activeId, merged.wasPresent, entry);
        publish();
      },
      () => { if (grant.isCurrent()) void refresh.refresh(); },
    );
    return { refresh, captured };
  }

  let readers: ReturnType<typeof createReaders> | null = null;
  function reset() {
    readers?.refresh.cancel();
    readers?.captured.dispose();
    readers = null;
    presentation = Symbol();
    entries = [];
    activeId = null;
    query = "";
    pending = null;
  }

  function refresh() {
    if (access?.isCurrent()) {
      readers?.captured.invalidate();
      return readers?.refresh.refresh();
    }
  }

  function select(frame: QuickPasteView, entry: ClipboardEntry) {
    return frame.presentation === presentation && frame.rows.includes(entry) && view.rows.includes(entry);
  }

  function highlight(frame: QuickPasteView, entry: ClipboardEntry) {
    if (!select(frame, entry) || entry.id === activeId) return;
    activeId = entry.id;
    publish();
  }

  function chooseCategory(frame: QuickPasteView, next: Category) {
    if (!ring || frame.presentation !== presentation || next === view.category) return;
    category = next;
    activeId = null;
    publish();
  }

  async function paste(frame: QuickPasteView, entry: ClipboardEntry) {
    if (pending || !access?.isCurrent() || !select(frame, entry)) return;
    const action = {};
    pending = action;
    try {
      await ports.paste(entry, revision);
    } catch {
      // An uncertain delivery is never retried automatically.
    } finally {
      if (pending === action) pending = null;
    }
  }

  return {
    getSnapshot: () => view,
    subscribe(listener: () => void) {
      listeners.add(listener);
      return () => { listeners.delete(listener); };
    },
    setAccess(next: ListAccess | null, unavailable = false) {
      if (access === next && (!unavailable || initialFetchSettled)) return;
      reset();
      access = next;
      if (next) readers = createReaders(next);
      if (unavailable) initialFetchSettled = true;
      publish();
      void refresh();
    },
    place(layout: { ring: boolean; dock: QuickPasteDock; slots: number | null; revision: string | null }) {
      reset();
      revision = layout.revision;
      ring = layout.ring;
      slots = ringSlots(layout.dock, layout.slots);
      category = null;
      if (access?.isCurrent()) readers = createReaders(access);
      publish();
    },
    shown: refresh,
    capture(id: number, hostInstanceId?: string) {
      if (!access?.isCurrent() || !readers) return;
      readers.refresh.invalidate();
      readers.captured.capture(id, hostInstanceId);
    },
    remove(id: number) {
      if (!access?.isCurrent() || !readers) return;
      const interrupted = readers.captured.invalidate();
      readers.refresh.invalidate();
      entries = entries.filter(entry => entry.id !== id);
      publish();
      if (interrupted) void refresh();
    },
    setQuery(next: string) {
      if (ring || query === next) return;
      query = next;
      publish();
    },
    setRingSlots(dock: QuickPasteDock, requested: number | null) {
      if (!ring) return;
      const next = ringSlots(dock, requested);
      if (slots === next) return;
      slots = next;
      publish();
    },
    chooseCategory,
    stepCategory(frame: QuickPasteView, direction: -1 | 1) {
      if (!ring || frame.presentation !== presentation) return;
      const index = QUICK_PASTE_CATEGORIES.findIndex(([kind]) => kind === view.category);
      const count = QUICK_PASTE_CATEGORIES.length;
      chooseCategory(frame, QUICK_PASTE_CATEGORIES[(index + direction + count) % count][0]);
    },
    highlight,
    move(frame: QuickPasteView, delta: number) {
      if (frame.presentation !== presentation || !view.rows.length) return;
      const index = Math.max(0, Math.min(view.activeIndex + delta, view.rows.length - 1));
      highlight(view, view.rows[index]);
    },
    paste,
    pasteActive(frame: QuickPasteView) {
      const entry = frame.rows[frame.activeIndex];
      if (entry) return paste(frame, entry);
    },
  };
}
