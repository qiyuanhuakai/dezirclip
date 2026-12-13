import { useState, useEffect, useRef, useCallback, type MouseEvent, type PointerEvent } from "react";
import { invoke } from "@tauri-apps/api/core";
import { listen } from "@tauri-apps/api/event";
import { getCurrentWindow } from "@tauri-apps/api/window";
import { useAuxiliaryWindowReady } from "../../../shared/hooks/useAuxiliaryWindowReady";
import { QUICK_PASTE_CATEGORIES, quickPasteCategory } from "../controller/quickPaste";
import { useQuickPasteController, type QuickPastePlacement } from "../hooks/useQuickPasteController";
import type { ClipboardEntry, Locale } from "../../../shared/types";
import { PrivacyStatusBanner } from "../../../shared/components/PrivacyStatusBanner";
import { documentLanguage, resolveLanguage } from "../../../shared/lib/language";
import { translations } from "../../../locales";
import { RadialMenu, SearchablePicker, type RadialDock } from "@deziro/ui-react/patterns";
import "./quick-paste.css";

export default function QuickPasteWindow({ appearanceReady = true, scoped = false, setRingLayout }: {
  appearanceReady?: boolean;
  scoped?: boolean;
  setRingLayout: (ring: boolean) => void;
}) {
  const [locale, setLocale] = useState<Locale>(() => resolveLanguage());
  const messages: Readonly<Record<string, string>> = translations[locale];
  const t = (key: string) => messages[key] ?? key;
  const [copyOnly, setCopyOnly] = useState(false);
  const [manualPaste, setManualPaste] = useState(false);
  const [dock, setDock] = useState<RadialDock>("");
  const [tucked, setTucked] = useState(false);
  const ringDragging = useRef(false);
  const placementRevision = useRef<string | null>(null);
  const changingTuck = useRef<string | null>(null);
  const ringPointerOver = useRef(false);
  const ringLeaveTimer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const layerRevision = useRef<string | null>(null);
  const layerDrag = useRef<{ pointerId: number; x: number; y: number; revision: string } | null>(null);
  const applyPlacement = useCallback((placement: QuickPastePlacement) => {
    clearTimeout(ringLeaveTimer.current);
    const focused = document.activeElement;
    if (focused instanceof HTMLInputElement && focused.classList.contains("quick-paste-window__search-input")) {
      focused.blur();
    }
    placementRevision.current = placement.revision;
    ringDragging.current = false;
    layerDrag.current = null;
    layerRevision.current = placement.layerDragRevision;
    setCopyOnly(placement.copyOnly);
    setManualPaste(placement.manualPaste);
    setTucked(false);
    document.documentElement.lang = documentLanguage(placement.locale);
    setLocale(placement.locale);
    setDock(placement.dock);
  }, []);
  const { controller, view, ready } = useQuickPasteController(applyPlacement);
  const { ring, rows: filtered, activeIndex, category: activeCategory, query: searchQuery, slots: entrySlots } = view;
  const applyDock = useCallback(([nextDock, slots]: [RadialDock | null, number | null]) => {
    setDock(nextDock ?? "");
    controller.setRingSlots(nextDock ?? "", slots);
  }, [controller]);

  const focusSearch = (event: MouseEvent<HTMLInputElement>) => {
    const revision = placementRevision.current;
    if (!event.nativeEvent.isTrusted || event.button !== 0 || revision === null) return;
    const input = event.currentTarget;
    void invoke("focus_quick_paste_search", { revision }).then(() => {
      if (placementRevision.current === revision && input.isConnected) input.focus({ preventScroll: true });
    }, error => console.warn("Could not focus quick paste search", error));
  };

  useEffect(() => { setRingLayout(ring); }, [ring, setRingLayout]);
  const previewLabel = (entry: ClipboardEntry) => {
    const label = QUICK_PASTE_CATEGORIES.find(([kind]) => kind === quickPasteCategory(entry.content_type))?.[1];
    return entry.preview?.trim() || (label ? t(label) : "—");
  };

  // Resizing can place an item under a stationary pointer on the edge tab.
  // Only motion over a sector changes the highlighted item.
  const canHighlight = (event: PointerEvent<HTMLButtonElement>) =>
    !tucked && !layerDrag.current && !ringDragging.current && event.pointerType === "mouse";

  useEffect(() => {
    document.body.classList.add("quick-paste");
    return () => document.body.classList.remove("quick-paste");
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

  // Global keyboard handler
  useEffect(() => {
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.isComposing || e.defaultPrevented) return;
      if (e.key === "Escape") {
        e.preventDefault();
        void invoke("hide_quick_paste");
        return;
      }
      if (tucked) return;
      if (ring && (e.key === "ArrowLeft" || e.key === "ArrowRight")) {
        e.preventDefault();
        controller.stepCategory(view, e.key === "ArrowLeft" ? -1 : 1);
      } else if (e.key === "ArrowDown") {
        e.preventDefault();
        controller.move(view, 1);
      } else if (e.key === "ArrowUp") {
        e.preventDefault();
        controller.move(view, -1);
      } else if (e.key === "Enter") {
        if (e.repeat || e.target instanceof HTMLButtonElement) return;
        e.preventDefault();
        void controller.pasteActive(view);
      }
    };
    window.addEventListener("keydown", handleKeyDown);
    return () => window.removeEventListener("keydown", handleKeyDown);
  }, [controller, ring, tucked, view]);

  useEffect(() => {
    if (!ring || copyOnly) return;
    let stopped = false;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const moved = getCurrentWindow().onMoved(() => {
      if (!ringDragging.current || stopped) return;
      clearTimeout(timer);
      const revision = placementRevision.current;
      timer = setTimeout(() => {
        if (placementRevision.current !== revision) return;
        ringDragging.current = false;
        void invoke<[RadialDock | null, number | null] | null>("dock_quick_paste_ring", { currentDock: dock || null })
          .then(placement => {
            if (!stopped && placement && placementRevision.current === revision) {
              applyDock(placement);
            }
          }, () => undefined);
      }, 180);
    });
    return () => {
      stopped = true;
      clearTimeout(timer);
      void moved.then(unlisten => unlisten(), () => undefined);
    };
  }, [applyDock, copyOnly, dock, ring]);

  useAuxiliaryWindowReady(ready && appearanceReady);

  return (
    <div className={ring ? "quick-paste-window quick-paste-window--rings" : "quick-paste-window"}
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
            void invoke<[RadialDock | null, number | null] | null>("dock_quick_paste_ring", {
              dropPoint: { x, y, revision: drag.revision },
            }).then(placement => {
              if (placement && layerRevision.current === drag.revision) {
                applyDock(placement);
              }
            }, () => undefined);
          }}
          onLostPointerCapture={() => { layerDrag.current = null; }}
        ><span /></div>
        {dock && <button type="button" className="quick-paste-edge-toggle" data-dock={dock}
          aria-label={t("quick_paste_tuck")} title={t("quick_paste_tuck")} onClick={() => void tuckRing(true)}>
          <span aria-hidden="true" />
        </button>}
        <RadialMenu dock={dock}
          inner={{
            label: t("quick_paste_categories"),
            items: QUICK_PASTE_CATEGORIES.map(([id, labelKey]) => ({
              id, label: t(labelKey), compactLabel: id === "rich_text" ? t("quick_paste_rich_short") : t(labelKey),
              active: activeCategory === id,
              onSelect: () => controller.chooseCategory(view, id),
              onPointerMove: event => { if (canHighlight(event)) controller.chooseCategory(view, id); },
            })),
          }}
          outer={{
            label: t(manualPaste ? "quick_paste_copy_entry" : "quick_paste_entries"),
            slots: entrySlots,
            items: filtered.map((entry, i) => ({
              id: entry.id, label: previewLabel(entry), detail: entry.source_app, active: i === activeIndex,
              onSelect: () => void controller.paste(view, entry),
              onPointerMove: event => { if (canHighlight(event)) controller.highlight(view, entry); },
            })),
          }}
          classNames={{
            root: "quick-paste-ring" + (dock ? " quick-paste-ring--" + dock : ""),
            inner: "quick-paste-ring__category",
            outer: "quick-paste-ring__entry",
            label: "quick-paste-ring__label",
            empty: "quick-paste-ring__empty-sector",
          }} />
      </>
      : <SearchablePicker
          label={t("search_placeholder")}
          query={searchQuery}
          items={filtered.map(entry => ({
            id: entry.id, label: previewLabel(entry), detail: entry.source_app, entry,
          }))}
          activeIndex={activeIndex}
          beforeQuery={<>
            <PrivacyStatusBanner t={t} scoped={scoped} />
            {manualPaste && <div role="status" className="quick-paste-window__hint">{t("quick_paste_copy_only")}</div>}
          </>}
          empty={t(searchQuery.trim() ? "no_records" : "quick_paste_empty")}
          onQueryChange={query => controller.setQuery(query)}
          onMove={delta => controller.move(view, delta)}
          onHighlight={item => controller.highlight(view, item.entry)}
          onActivate={item => { void controller.paste(view, item.entry); }}
          classNames={{
            root: "quick-paste-window__picker",
            input: "quick-paste-window__search-input",
            list: "quick-paste-window__list",
            row: "quick-paste-window__item",
            active: "quick-paste-window__item--active",
            label: "quick-paste-window__item-preview",
            detail: "quick-paste-window__item-meta",
            empty: "quick-paste-window__empty",
          }}
          inputAttributes={{ "data-testid": "quick-paste-search", onClick: focusSearch }}
          listAttributes={{ "data-testid": "quick-paste-list" }}
          rowAttributes={{ "data-testid": "quick-paste-item" }}
          emptyAttributes={{ "data-testid": "quick-paste-empty" }}
        />}
    </div>
  );
}
