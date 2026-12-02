import { desktopHistory } from "../../../shared/desktop/history";
import { useState, useEffect, useRef, useCallback, useMemo, forwardRef } from "react";
import { invoke } from "@tauri-apps/api/core";
import { listen } from "@tauri-apps/api/event";
import { getCurrentWindow } from "@tauri-apps/api/window";
import { useBackendAppearance } from "../../../shared/hooks/useBackendAppearance";
import { useAuxiliaryWindowReady } from "../../../shared/hooks/useAuxiliaryWindowReady";
import { applyHistoryUpdate } from "../../../shared/lib/historyInsert";
import { createSnapshotRefresh } from "../../../shared/lib/snapshotRefresh";
import { createCapturedEntryReader } from "../../../shared/lib/capturedEntryReader";
import {
  resolveActiveIndex,
  selectionAfterUpdate,
} from "../../../shared/lib/quickPasteSelection";
import type { ClipboardEntry, Locale } from "../../../shared/types";
import { usePrivacySession } from "../../../shared/hooks/usePrivacySession";
import { beginPrivacyAccess, invokePrivacyBound, privacyListGeneration, subscribePrivacyInvalidation } from "../../../shared/lib/privacySession";
import { entryInstanceArgs } from "../../../shared/lib/historyIdentity";
import { isSensitiveEntry } from "../../../shared/lib/privacyRuntime";
import { PrivacyStatusBanner } from "../../../shared/components/PrivacyStatusBanner";
import { translations } from "../../../locales";
import { QuickPastePanel, QuickPasteSearch, QuickPasteRow, QuickPasteRings, type QuickPasteDock } from "@deziro/ui-react";

const LIST_HISTORY_LIMIT = 10;
const RING_HISTORY_LIMIT = 50;
const RING_TYPES = [
  ["text", "type_text"], ["image", "type_image"], ["file", "type_file"], ["url", "tag_type_url"],
  ["code", "type_code"], ["video", "type_video"], ["rich_text", "type_rich_text"],
] as const;
const ringType = (type: string) => type === "files" ? "file" : type === "link" ? "url" : type;

const QuickPasteWindow = forwardRef<HTMLDivElement>(function QuickPasteWindow(
  _props,
  ref
) {
  const privacyState = usePrivacySession();
  const [locale, setLocale] = useState<Locale>("zh");
  const messages: Readonly<Record<string, string>> = translations[locale];
  const t = (key: string) => messages[key] ?? key;
  const [entries, setEntries] = useState<ClipboardEntry[]>([]);
  const [initialFetchSettled, setInitialFetchSettled] = useState(false);
  const [listenersReady, setListenersReady] = useState(false);
  // The selection is an entry id, not a position. Every mutation of this list
  // reorders it -- pinned first, then newest first -- so an index goes stale the
  // moment anything is copied while the panel is open, and the highlight silently
  // slides onto a different entry. Enter pastes whatever is highlighted, so a
  // stale index pastes the wrong thing. An id survives the reorder.
  const [activeId, setActiveId] = useState<number | null>(null);
  const [searchQuery, setSearchQuery] = useState("");
  const [ring, setRing] = useState(false);
  const [copyOnly, setCopyOnly] = useState(false);
  const [manualPaste, setManualPaste] = useState(false);
  const [dock, setDock] = useState<QuickPasteDock>("");
  const [tucked, setTucked] = useState(false);
  const [category, setCategory] = useState<string | null>(null);
  const [entrySlots, setEntrySlots] = useState(8);
  const ringDragging = useRef(false);
  const placementRevision = useRef<string | null>(null);
  const changingTuck = useRef<string | null>(null);
  const ringPointerOver = useRef(false);
  const ringLeaveTimer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const layerRevision = useRef<string | null>(null);
  const layerDrag = useRef<{ pointerId: number; x: number; y: number; revision: string } | null>(null);
  const inputRef = useRef<HTMLInputElement>(null);
  const listRef = useRef<HTMLDivElement | null>(null);
  const historyLimit = useRef(LIST_HISTORY_LIMIT);
  // A mirror of `entries` for the event listeners to read.
  //
  // The listeners are registered once and depend only on the stable
  // `fetchRecent`, so anything they close over is frozen at the first render:
  // reading `activeId` from there meant an update to an entry that was already
  // listed resolved the selection from that stale `null` and dropped the
  // highlight back to the top. The list has the same problem, and folding it
  // through a state updater hides it, because the updater sees the current
  // value. Reading the ref and writing both states from one snapshot fixes both,
  // and keeps `setActiveId` out of another setter's updater, where React is free
  // to call it more than once.
  const entriesRef = useRef<ClipboardEntry[]>([]);
  useBackendAppearance(ring);
  const defaultCategory = entries.map(entry => ringType(entry.content_type))
    .find(kind => RING_TYPES.some(([type]) => type === kind)) ?? RING_TYPES[0][0];
  const activeCategory = category ?? defaultCategory;
  const previewLabel = (entry: ClipboardEntry) => {
    const label = RING_TYPES.find(([kind]) => kind === ringType(entry.content_type))?.[1];
    return entry.preview?.trim() || (label ? t(label) : "—");
  };

  const filtered = useMemo(() => {
    if (ring) return entries.filter(entry => ringType(entry.content_type) === activeCategory).slice(0, entrySlots);
    const q = searchQuery.trim().toLowerCase();
    return !q ? entries : entries.filter(
      (e) =>
        e.preview.toLowerCase().includes(q) ||
        e.content.toLowerCase().includes(q)
    );
  }, [entries, searchQuery, ring, activeCategory, entrySlots]);

  // Derived, so there is no stored index that can disagree with the list. -1 only
  // when there is nothing to select; anything that drops the selected entry --
  // a removal, a search that filters it out, a refetch that no longer returns it
  // -- falls back to the top rather than leaving the highlight nowhere.
  const activeIndex = useMemo(
    () => resolveActiveIndex(filtered, activeId),
    [filtered, activeId]
  );

  const replaceEntries = useCallback((next: ClipboardEntry[]) => {
    entriesRef.current = next;
    setEntries(next);
  }, []);

  const listGeneration = privacyListGeneration();
  const refreshReader = useMemo(() => createSnapshotRefresh(
    () => desktopHistory.page(beginPrivacyAccess("list"), { limit: historyLimit.current, offset: 0, kind: null }),
    (data) => replaceEntries((data ?? []).filter(entry => !isSensitiveEntry(entry))),
    () => replaceEntries([]),
  ), [replaceEntries, listGeneration]);
  const fetchRecent = useCallback(() => {
    void refreshReader.refresh().finally(() => setInitialFetchSettled(true));
  }, [refreshReader]);

  // Entry updates are incremental; bulk changes need an authoritative snapshot.
  useEffect(() => {
    let disposed = false;
    const applyUpdated = (incoming: ClipboardEntry) => {
      if (disposed) return;
      if (isSensitiveEntry(incoming)) { fetchRecent(); return; }
      refreshReader.invalidate();
      const { entries: merged, wasPresent } = applyHistoryUpdate(
        entriesRef.current,
        incoming
      );
      replaceEntries(merged.slice(0, historyLimit.current));
      setActiveId((current) => selectionAfterUpdate(current, wasPresent, incoming));
    };
    const captured = createCapturedEntryReader(
      (id, hostInstanceId) => invokePrivacyBound<ClipboardEntry>("get_captured_entry_summary", { id, ...entryInstanceArgs(hostInstanceId) }),
      applyUpdated,
      fetchRecent,
    );
    const unlistenCaptured = listen<{ id: number; host_instance_id?: string }>("clipboard-captured", (event) => {
      if (disposed) return;
      refreshReader.invalidate();
      captured.capture(event.payload.id, event.payload.host_instance_id);
    });
    const unlistenUpdated = listen<{ id: number; host_instance_id?: string }>("clipboard-updated", (event) => {
      if (disposed) return;
      captured.capture(event.payload.id, event.payload.host_instance_id);
    });
    const unlistenRemoved = listen<number>("clipboard-removed", (event) => {
      if (disposed) return;
      const interrupted = captured.invalidate();
      refreshReader.invalidate();
      replaceEntries(
        entriesRef.current.filter((entry) => entry.id !== event.payload)
      );
      if (interrupted) fetchRecent();
    });
    const unlistenChanged = listen("clipboard-changed", () => {
      if (disposed) return;
      captured.invalidate();
      fetchRecent();
    });
    const unlistenShown = listen("quick-paste-shown", () => {
      if (disposed) return;
      captured.invalidate();
      fetchRecent();
    });
    const unlistenPlacement = listen<{ layout: string; dock: string | null; entry_slots: number | null; copy_only?: boolean; manual_paste?: boolean; locale?: string; revision?: string; layer_drag_revision?: string | null }>("quick-paste-placement", ({ payload }) => {
      clearTimeout(ringLeaveTimer.current);
      placementRevision.current = payload.revision ?? null;
      setTucked(false);
      if (disposed) return;
      const nextRing = payload.layout === "ring";
      const limit = nextRing ? RING_HISTORY_LIMIT : LIST_HISTORY_LIMIT;
      if (historyLimit.current !== limit) {
        refreshReader.invalidate();
        captured.invalidate();
        historyLimit.current = limit;
        if (!nextRing) replaceEntries(entriesRef.current.slice(0, limit));
        fetchRecent();
      }
      ringDragging.current = false;
      layerDrag.current = null;
      layerRevision.current = payload.layer_drag_revision ?? null;
      setRing(nextRing);
      setCopyOnly(payload.copy_only === true);
      setManualPaste(payload.manual_paste ?? (payload.copy_only === true));
      setLocale(payload.locale === "en" || payload.locale === "tw" ? payload.locale : "zh");
      const side = payload.dock === "left" || payload.dock === "right" || payload.dock === "top" ? payload.dock : "";
      setDock(side);
      const slots = payload.entry_slots;
      setEntrySlots(slots && Number.isInteger(slots) && slots >= 3 && slots <= (side ? 8 : 12) ? slots : side ? 5 : 8);
      setCategory(null);
      setSearchQuery("");
      setActiveId(null);
    });
    const stopPrivacy = subscribePrivacyInvalidation(scope => {
      if (scope === "reveal") return;
      captured.invalidate();
      refreshReader.invalidate();
      replaceEntries([]);
      setActiveId(null);
      setSearchQuery("");
    });
    void Promise.all([unlistenCaptured, unlistenUpdated, unlistenRemoved, unlistenChanged, unlistenShown, unlistenPlacement])
      .then(() => {
        if (!disposed) setListenersReady(true);
      })
      .catch((error) => console.error("Failed to register quick-paste listeners", error));
    return () => {
      disposed = true;
      stopPrivacy();
      captured.dispose();
      refreshReader.cancel();
      for (const unlisten of [unlistenCaptured, unlistenUpdated, unlistenRemoved, unlistenChanged, unlistenShown, unlistenPlacement]) {
        void unlisten.then((f) => f(), () => undefined);
      }
    };
  }, [fetchRecent, refreshReader, replaceEntries]);
  useEffect(() => {
    if (privacyState.phase === "ready") fetchRecent();
    else if (privacyState.phase === "unavailable") setInitialFetchSettled(true);
  }, [privacyState.phase, fetchRecent]);

  useEffect(() => {
    document.body.classList.add("quick-paste");
    if (!ring) inputRef.current?.focus();
  }, [ring]);

  const handlePaste = useCallback(async (entryId: number) => {
    try {
      const selected = entriesRef.current.find(entry => entry.id === entryId);
      if (!selected) return;
      await invoke("paste_quick_paste_selection", { entryId, ...entryInstanceArgs(selected.host_instance_id) });
    } catch {
      // paste failed — window stays open
    }
  }, []);

  const tuckRing = useCallback(async (next: boolean) => {
    clearTimeout(ringLeaveTimer.current);
    const revision = placementRevision.current;
    if (!dock || !revision || changingTuck.current === revision) return;
    changingTuck.current = revision;
    try {
      const changed = await invoke<boolean>("tuck_quick_paste_ring", { dock, revision, tucked: next });
      if (changed && placementRevision.current === revision) setTucked(next);
    } catch (error) {
      console.warn("Could not resize the docked quick paste ring", error);
    } finally {
      if (changingTuck.current === revision) changingTuck.current = null;
    }
  }, [dock]);

  const queueRingTuck = useCallback(() => {
    clearTimeout(ringLeaveTimer.current);
    if (!ring || !dock || tucked || ringPointerOver.current) return;
    ringLeaveTimer.current = setTimeout(() => {
      if (!ringPointerOver.current && !layerDrag.current && !ringDragging.current) void tuckRing(true);
    }, 300);
  }, [ring, dock, tucked, tuckRing]);

  useEffect(() => {
    queueRingTuck();
    const unlisten = listen<boolean>("quick-paste-pointer-inside", ({ payload }) => {
      ringPointerOver.current = payload;
      if (payload) clearTimeout(ringLeaveTimer.current);
      else queueRingTuck();
    });
    return () => {
      clearTimeout(ringLeaveTimer.current);
      void unlisten.then(remove => remove(), () => undefined);
    };
  }, [queueRingTuck]);

  // Merge forwarded ref with internal listRef
  const setListRef = useCallback(
    (node: HTMLDivElement | null) => {
      listRef.current = node;
      if (typeof ref === "function") {
        ref(node);
      } else if (ref) {
        (ref as React.MutableRefObject<HTMLDivElement | null>).current = node;
      }
    },
    [ref]
  );

  // Global keyboard handler
  useEffect(() => {
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.isComposing) return;
      if (tucked && e.key !== "Escape") return;
      if (ring && (e.key === "ArrowLeft" || e.key === "ArrowRight")) {
        e.preventDefault();
        const index = RING_TYPES.findIndex(([kind]) => kind === activeCategory);
        const next = (index + (e.key === "ArrowLeft" ? -1 : 1) + RING_TYPES.length) % RING_TYPES.length;
        setCategory(RING_TYPES[next][0]);
        setActiveId(null);
      } else if (e.key === "ArrowDown") {
        e.preventDefault();
        const next = Math.min(activeIndex + 1, filtered.length - 1);
        if (filtered[next]) setActiveId(filtered[next].id);
      } else if (e.key === "ArrowUp") {
        e.preventDefault();
        const next = Math.max(activeIndex - 1, 0);
        if (filtered[next]) setActiveId(filtered[next].id);
      } else if (e.key === "Enter") {
        if (ring && e.target instanceof HTMLButtonElement) return;
        e.preventDefault();
        const target = filtered[activeIndex];
        if (target) {
          handlePaste(target.id);
        }
      } else if (e.key === "Escape") {
        e.preventDefault();
        invoke("hide_quick_paste");
      }
    };
    window.addEventListener("keydown", handleKeyDown);
    return () => window.removeEventListener("keydown", handleKeyDown);
  }, [activeIndex, activeCategory, filtered, handlePaste, ring, tucked]);

  useEffect(() => {
    if (!ring || copyOnly) return;
    let stopped = false;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const moved = getCurrentWindow().onMoved(() => {
      if (!ringDragging.current || stopped) return;
      clearTimeout(timer);
      timer = setTimeout(() => {
        ringDragging.current = false;
        void invoke<[QuickPasteDock | null, number | null] | null>("dock_quick_paste_ring", { currentDock: dock || null })
          .then(placement => {
            if (!stopped && placement) {
              setDock(placement[0] ?? "");
              setEntrySlots(placement[1] ?? (placement[0] ? 5 : 8));
            }
          }, () => undefined);
      }, 180);
    });
    return () => {
      stopped = true;
      clearTimeout(timer);
      void moved.then(unlisten => unlisten(), () => undefined);
    };
  }, [copyOnly, dock, ring]);

  const hoverCategory = (kind: string) => {
    if (kind !== activeCategory) {
      setCategory(kind);
      setActiveId(null);
    }
  };

  // Scroll active item into view
  useEffect(() => {
    const node = listRef.current;
    if (!node) return;
    const activeItem = node.children[activeIndex] as HTMLElement | undefined;
    if (activeItem && typeof activeItem.scrollIntoView === "function") {
      activeItem.scrollIntoView({ block: "nearest" });
    }
  }, [activeIndex]);

  useAuxiliaryWindowReady(initialFetchSettled && listenersReady);

  return (
    <QuickPastePanel className={ring ? "quick-paste-window--rings" : undefined}
      onPointerEnter={event => {
        if (event.pointerType !== "mouse") return;
        ringPointerOver.current = true;
        clearTimeout(ringLeaveTimer.current);
      }}
      onPointerLeave={event => {
        if (event.pointerType !== "mouse") return;
        ringPointerOver.current = false;
        queueRingTuck();
      }}>
      {!ring && <>
      <PrivacyStatusBanner t={t} />
      {manualPaste && <div role="status" className="quick-paste-window__hint">{t("quick_paste_copy_only")}</div>}
      <QuickPasteSearch
        ref={inputRef}
        aria-label={t("search_placeholder")}
        value={searchQuery}
        onChange={(e) => setSearchQuery(e.target.value)}
        placeholder={t("search_placeholder")}
        data-testid="quick-paste-search"
      />
      </>}
      {ring && tucked ? (
        <button type="button" className="quick-paste-edge-toggle quick-paste-edge-toggle--tucked" data-dock={dock}
          aria-label={t("quick_paste_expand")} title={t("quick_paste_expand")}
          onPointerEnter={event => { if (event.pointerType === "mouse") void tuckRing(false); }}
          onClick={() => void tuckRing(false)}>
          <span aria-hidden="true" />
        </button>
      ) : ring ? <>
        <div className="quick-paste-ring-grip" data-dock={dock} role="img"
          aria-label={t("quick_paste_drag")} title={t("quick_paste_drag")}
          onPointerDown={event => {
            if (event.button !== 0) return;
            event.preventDefault();
            const revision = layerRevision.current;
            if (revision !== null) {
              event.currentTarget.setPointerCapture(event.pointerId);
              layerDrag.current = { pointerId: event.pointerId, x: event.clientX, y: event.clientY, revision };
              return;
            }
            ringDragging.current = true;
            void getCurrentWindow().startDragging().catch(() => { ringDragging.current = false; });
          }}
          onPointerUp={event => {
            const drag = layerDrag.current;
            if (!drag || event.pointerId !== drag.pointerId) return;
            layerDrag.current = null;
            const { clientX: x, clientY: y } = event;
            if (Math.hypot(x - drag.x, y - drag.y) < 4) return;
            void invoke<[QuickPasteDock | null, number | null] | null>("dock_quick_paste_ring", {
              dropPoint: { x, y, revision: drag.revision },
            }).then(placement => {
              if (placement && layerRevision.current === drag.revision) {
                setDock(placement[0] ?? "");
                setEntrySlots(placement[1] ?? (placement[0] ? 5 : 8));
              }
            }, () => undefined);
          }}
          onLostPointerCapture={() => { layerDrag.current = null; }}
        ><span /></div>
        {dock && <button type="button" className="quick-paste-edge-toggle" data-dock={dock}
          aria-label={t("quick_paste_tuck")} title={t("quick_paste_tuck")} onClick={() => void tuckRing(true)}>
          <span aria-hidden="true" />
        </button>}
        <QuickPasteRings dock={dock} entrySlots={entrySlots} categoryLabel={t("quick_paste_categories")} entryLabel={t(manualPaste ? "quick_paste_copy_entry" : "quick_paste_entries")}
        categories={RING_TYPES.map(([id, labelKey]) => ({ id, label: t(labelKey), compactLabel: id === "rich_text" ? t("quick_paste_rich_short") : t(labelKey), active: activeCategory === id,
          onHighlight: () => hoverCategory(id), onSelect: () => hoverCategory(id) }))}
        entries={filtered.map((entry, i) => ({ id: entry.id, label: previewLabel(entry),
          detail: entry.source_app, active: i === activeIndex,
          onHighlight: () => setActiveId(entry.id), onSelect: () => void handlePaste(entry.id) }))} />
      </>
      : <div
        ref={setListRef}
        className="quick-paste-window__list"
        data-testid="quick-paste-list"
      >
        {filtered.length === 0 ? (
          <div
            className="quick-paste-window__empty"
            data-testid="quick-paste-empty"
          >
            {t(searchQuery.trim() ? "no_records" : "quick_paste_empty")}
          </div>
        ) : (
          filtered.map((entry, i) => (
            <QuickPasteRow
              key={entry.id}
              role="button"
              aria-label={previewLabel(entry)}
              aria-description={entry.source_app}
              tabIndex={0}
              aria-current={i === activeIndex}
              onFocus={() => setActiveId(entry.id)}
              onKeyDown={event => {
                if (event.key !== " " || event.nativeEvent.isComposing) return;
                event.preventDefault();
                void handlePaste(entry.id);
              }}
              active={i === activeIndex}
              preview={previewLabel(entry)}
              source={entry.source_app}
              onMouseEnter={() => setActiveId(entry.id)}
              onClick={() => handlePaste(entry.id)}
              data-testid="quick-paste-item"
            />
          ))
        )}
      </div>}
    </QuickPastePanel>
  );
});

export default QuickPasteWindow;
