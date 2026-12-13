import { SettingsVisibility } from "../../settings/hooks/settingsVisibility";
import { SettingsPortableRecipe, SettingsTheme } from "../../settings/hooks/settingsTheme";
import type { EmojiTab } from "../../emoji/types";
import { lazy, Suspense, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import type { ComponentProps, CSSProperties, RefObject, ReactNode } from "react";
import { Reorder, useDragControls } from "framer-motion";
import type { DragControls } from "framer-motion";
import { ArrowUp, Clipboard } from "lucide-react";
import { Button } from "@deziro/ui-react/controls";
import { OverlayHost } from "@deziro/ui-react/theme";
import { StatusActions } from "@deziro/ui-react/patterns";
import type { PinnedReorder } from "../../clipboard/controller/mainHistoryView";
import type { FavoriteFileDrop } from "../hooks/useNativeFileDrop";
import type { VirtualListHandle, VirtualListPage } from "@deziro/ui-react/patterns";
import { HistoryList } from "../../clipboard/components/HistoryList";
import { HistoryCardThemeScope } from "../../clipboard/components/historyCardThemeScope";
import { useLegacyHistoryStyles } from "../../clipboard/hooks/useLegacyHistoryStyles";
import type { ClipboardEntry, Locale } from "../../../shared/types";
import { getAppliedColorMode, resolveBuiltinTheme } from "../../../shared/lib/themeRuntime";
import type { ThemeMode } from "../../../shared/lib/themePreference";
import { quoteFamily } from "../../../shared/lib/appearanceRuntime";
import { builtinThemeRecipe, portableThemeRecipe, selectedThemeRecipe } from "../../../shared/lib/builtinThemeRecipe";
import { restoreImportedThemeOrder } from "../../../shared/lib/themeStylesheet";
import "../../../styles/main-history.css";
import "../../../styles/history-card-content.css";

const SettingsPanel = lazy(async () => {
  const panel = await import("../../settings/components/SettingsPanel");
  restoreImportedThemeOrder();
  return panel;
});
const TagManager = lazy(async () => {
  const panel = await import("../../tag/components/TagManager");
  restoreImportedThemeOrder();
  return panel;
});
const EmojiPanel = lazy(async () => {
  const panel = await import("../../emoji/components/EmojiPanel");
  restoreImportedThemeOrder();
  return panel;
});

type SettingsPanelProps = ComponentProps<
  typeof import("../../settings/components/SettingsPanel").default
>;
type RenderItem = (
  item: ClipboardEntry,
  index: number,
  dragControls?: DragControls,
  disableLayout?: boolean
) => ReactNode;

interface AppMainContentProps {
  t: (key: string) => string;
  theme: string;
  appearanceMode?: ThemeMode;
  language?: Locale;
  isWindowPinned?: boolean;
  privacyProtection?: boolean;
  tagColors?: Record<string, string>;
  richTextSnapshotPreview?: boolean;
  onCompactModeChange?: (value: boolean) => void;
  showSettings: boolean;
  showTagManager: boolean;
  tagManagerEnabled: boolean;
  showEmojiPanel: boolean;
  settingsPanelProps: SettingsPanelProps;
  emojiFavorites: string[];
  setEmojiFavorites: (val: string[] | ((prev: string[]) => string[])) => void;
  emojiPanelTab: EmojiTab;
  setEmojiPanelTab: (val: EmojiTab) => void;
  favoriteFileDrop: RefObject<FavoriteFileDrop | null>;
  saveSetting: (key: string, val: string) => void;
  filteredHistory: ClipboardEntry[];
  search: string;
  pinnedItems: ClipboardEntry[];
  unpinnedItems: ClipboardEntry[];
  compactMode: boolean;
  selectedIndex: number;
  isKeyboardMode: boolean;
  virtualListRef: RefObject<VirtualListHandle | null>;
  beginPinnedReorder: (item: ClipboardEntry) => PinnedReorder | null;
  renderItemContent: RenderItem;
  loadMoreHistory: () => void;
  historyPageKey?: string;
  appendFailed?: boolean;
  handleListScroll: (offset: number) => void;
  handleListScrollFrame: (offset: number) => void;
  hasMore: boolean;
  isLoadingMore: boolean;
  showScrollTop: boolean;
  onScrollTop: () => void;
}

const SortableItem = ({
  item,
  index,
  renderItem,
  isFirst,
  dragging,
  onDragStart,
  onDragEnd
}: {
  item: ClipboardEntry;
  index: number;
  renderItem: RenderItem;
  isFirst?: boolean;
  dragging: boolean;
  onDragStart?: (item: ClipboardEntry) => void;
  onDragEnd?: (event: MouseEvent | TouchEvent | PointerEvent) => void;
}) => {
  const controls = useDragControls();
  return (
    <Reorder.Item as="div"
      layout="position"
      transition={dragging ? undefined : { layout: { duration: 0 } }}
      value={item.id}
      dragListener={false}
      dragControls={controls}
      onDragStart={() => onDragStart?.(item)}
      onDragEnd={onDragEnd}
      className={isFirst ? "first-virtual-item" : undefined}
      style={{
        listStyle: "none",
        overflow: "visible",
        paddingTop: isFirst ? "4px" : undefined
      }}
    >
      {renderItem(item, index, controls, true)}
    </Reorder.Item>
  );
};

const AppMainContent = ({
  t,
  theme,
  appearanceMode,
  language = "zh",
  isWindowPinned = false,
  privacyProtection = true,
  tagColors = {},
  richTextSnapshotPreview = false,
  onCompactModeChange,
  showSettings,
  showTagManager,
  tagManagerEnabled,
  showEmojiPanel,
  settingsPanelProps,
  emojiFavorites,
  setEmojiFavorites,
  emojiPanelTab,
  setEmojiPanelTab,
  favoriteFileDrop,
  saveSetting,
  filteredHistory,
  search,
  pinnedItems,
  unpinnedItems,
  compactMode,
  selectedIndex,
  isKeyboardMode,
  virtualListRef,
  beginPinnedReorder,
  renderItemContent,
  loadMoreHistory,
  historyPageKey,
  appendFailed = false,
  handleListScroll,
  handleListScrollFrame,
  hasMore,
  isLoadingMore,
  showScrollTop,
  onScrollTop
}: AppMainContentProps) => {
  const [settingsMounted, setSettingsMounted] = useState(showSettings);
  const [pinnedOrderIds, setPinnedOrderIds] = useState<number[]>([]);
  const pinnedOrderRef = useRef<number[]>([]);
  const pinnedDrag = useRef<PinnedReorder | null>(null);
  const savedPinnedIds = useMemo(() => pinnedItems.map(item => item.id), [pinnedItems]);
  const [isDraggingPinned, setIsDraggingPinned] = useState(false);
  const page = useMemo<VirtualListPage | undefined>(() => {
    if (historyPageKey === undefined || (!hasMore && !isLoadingMore && !appendFailed)) return undefined;
    return { key: historyPageKey, phase: isLoadingMore ? "loading" : appendFailed ? "failed" : "ready",
      onRequest: loadMoreHistory };
  }, [appendFailed, hasMore, historyPageKey, isLoadingMore, loadMoreHistory]);

  useEffect(() => {
    if (showSettings) setSettingsMounted(true);
  }, [showSettings]);

  useLayoutEffect(() => {
    const drag = pinnedDrag.current;
    if (drag && (historyPageKey === undefined || !drag.isCurrent())) {
      drag.cancel();
      pinnedDrag.current = null;
      setIsDraggingPinned(false);
    }
  }, [historyPageKey, pinnedItems]);

  const orderedPinnedItems = useMemo(() => {
    if (!isDraggingPinned) return pinnedItems;
    const map = new Map<number, ClipboardEntry>();
    pinnedItems.forEach((item) => map.set(item.id, item));

    const ordered: ClipboardEntry[] = [];
    const seen = new Set<number>();

    pinnedOrderIds.forEach((id) => {
      const item = map.get(id);
      if (!item) return;
      ordered.push(item);
      seen.add(id);
    });

    pinnedItems.forEach((item) => {
      if (!seen.has(item.id)) {
        ordered.push(item);
      }
    });

    return ordered;
  }, [isDraggingPinned, pinnedItems, pinnedOrderIds]);

  const orderedPinnedIds = useMemo(
    () => orderedPinnedItems.map((item) => item.id),
    [orderedPinnedItems]
  );

  const rows = useMemo(() => isDraggingPinned ? [...orderedPinnedItems, ...unpinnedItems] : filteredHistory,
    [filteredHistory, isDraggingPinned, orderedPinnedItems, unpinnedItems]);
  const handlePinnedIdsReorder = useCallback((nextIds: number[]) => {
    if (!pinnedDrag.current) return;
    setPinnedOrderIds(nextIds);
    pinnedOrderRef.current = nextIds;
  }, []);

  const handlePinnedDragStart = useCallback((item: ClipboardEntry) => {
    pinnedDrag.current?.cancel();
    pinnedDrag.current = beginPinnedReorder(item);
    setIsDraggingPinned(Boolean(pinnedDrag.current));
    if (!pinnedDrag.current) return;
    setPinnedOrderIds(savedPinnedIds);
    pinnedOrderRef.current = savedPinnedIds;
  }, [beginPinnedReorder, savedPinnedIds]);

  const handlePinnedDragEnd = useCallback((event: MouseEvent | TouchEvent | PointerEvent) => {
    const drag = pinnedDrag.current;
    pinnedDrag.current = null;
    setIsDraggingPinned(false);
    if (event.type === "pointercancel" || event.type === "touchcancel") drag?.cancel();
    else void drag?.finish(pinnedOrderRef.current);
  }, []);

  const renderRow = useCallback((item: ClipboardEntry, index: number, isFirst?: boolean) => {
    if (item.is_pinned) {
      return <SortableItem item={item} index={index} renderItem={renderItemContent} isFirst={isFirst} dragging={isDraggingPinned}
        onDragStart={handlePinnedDragStart} onDragEnd={handlePinnedDragEnd} />;
    }
    const content = renderItemContent(item, index, undefined, true);
    return isFirst ? <div className="first-virtual-item" style={{ height: "100%", paddingTop: "4px" }}>{content}</div> : content;
  }, [handlePinnedDragEnd, handlePinnedDragStart, isDraggingPinned, renderItemContent]);

  // The tag manager and the emoji panel are shown instead of the list, but the
  // list is hidden rather than unmounted: closing either panel used to destroy
  // the whole history list and rebuild every visible row from nothing, which is
  // the most expensive interaction in the app. The settings panel already
  // worked this way. The two panels stay conditional so their chunks are still
  // fetched on first use rather than at startup.
  const tagManagerVisible = showTagManager && tagManagerEnabled;
  const emojiVisible = showEmojiPanel && !showSettings;
  const sidePanelVisible = tagManagerVisible || emojiVisible;
  const historyVisible = !showSettings && !sidePanelVisible;
  const themeMode = appearanceMode ?? getAppliedColorMode();
  const portable = portableThemeRecipe(theme, themeMode);
  const recipe = selectedThemeRecipe(theme, themeMode);
  const scopedTheme = appearanceMode !== undefined && recipe ? resolveBuiltinTheme(theme) : undefined;
  // The desktop settings surface owns its overlay host outside ThemeRoot.
  // Forward the same status roles to both OCR and CLI indicators.
  const settingsStyle = scopedTheme && recipe ? {
    "--deziro-status-positive-text": recipe.colors?.statusPositiveText ?? recipe.tokens.text,
    "--deziro-status-positive-background": recipe.colors?.statusPositiveBackground ?? recipe.tokens.popupFallback ?? recipe.tokens.background,
    "--deziro-status-positive-indicator": recipe.colors?.statusPositiveIndicator ?? recipe.tokens.success ?? recipe.tokens.accent,
    "--deziro-status-neutral-text": recipe.colors?.statusNeutralText ?? recipe.tokens.text,
    "--deziro-status-neutral-background": recipe.colors?.statusNeutralBackground ?? recipe.tokens.popupFallback ?? recipe.tokens.background,
    ...(portable ? {
      "--settings-ink": portable.tokens.text, "--settings-muted": portable.tokens.muted,
      "--settings-accent": portable.tokens.accent, "--settings-card-radius": `${portable.tokens.radius}px`,
    } : {}),
    "--settings-opacity": Math.min(100, Math.max(0, settingsPanelProps.surfaceOpacity)) / 100,
    "--settings-font-override": settingsPanelProps.fontMain.trim() ? quoteFamily(settingsPanelProps.fontMain) : undefined,
  } as CSSProperties : undefined;
  const legacyHistory = !recipe;
  const legacyHistoryReady = useLegacyHistoryStyles(legacyHistory);
  const scopedHistory = !legacyHistory || !legacyHistoryReady;
  const historyTheme = scopedHistory ? resolveBuiltinTheme(theme) : undefined;
  const historyRecipe = recipe ?? (historyTheme ? builtinThemeRecipe(historyTheme, themeMode) : undefined);
  const builtinHistory = scopedHistory && !portable;
  const historyMode = scopedHistory ? themeMode : undefined;
  const historyMono = historyRecipe
    ? historyRecipe.tokens.monospaceFontFamilies?.map(family => family === "monospace" ? family : quoteFamily(family)).join(", ")
    : undefined;
  const historyStyle = scopedHistory ? {
    ...(portable ? {
      "--history-ink": portable.tokens.text, "--history-muted": portable.tokens.muted,
      "--history-accent": portable.tokens.accent, "--history-card-fill": portable.tokens.surface,
      "--history-card-border": portable.tokens.border, "--history-card-radius": `${portable.tokens.radius}px`,
    } : {}),
    "--history-opacity": Math.min(100, Math.max(0, settingsPanelProps.surfaceOpacity)) / 100,
    "--history-font-override": settingsPanelProps.fontMain.trim() ? quoteFamily(settingsPanelProps.fontMain) : undefined,
    "--history-default-mono": historyMono,
    "--history-mono-override": settingsPanelProps.fontMono.trim() ? quoteFamily(settingsPanelProps.fontMono) : undefined,
    "--history-preview-size": `${settingsPanelProps.clipboardItemFontSize}px`,
    "--history-tag-size": `${settingsPanelProps.clipboardTagFontSize}px`,
  } as CSSProperties : undefined;
  const historyLayoutKey = JSON.stringify([theme, scopedHistory, compactMode, settingsPanelProps.colorMode,
    settingsPanelProps.clipboardItemFontSize, settingsPanelProps.clipboardTagFontSize,
    settingsPanelProps.fontMain, settingsPanelProps.fontMono]);
  const tagManager = tagManagerVisible ? <TagManager t={t} theme={portable ? theme : historyTheme ?? theme} language={language} compactMode={compactMode}
    isWindowPinned={isWindowPinned} privacyProtection={privacyProtection} recipe={historyRecipe}
    tagColors={tagColors} richTextSnapshotPreview={richTextSnapshotPreview} onCompactModeChange={onCompactModeChange} /> : null;

  return (
    <HistoryCardThemeScope.Provider value={scopedHistory}>
      <Suspense fallback={<div className="main-panel-view" />}>
        {tagManager && (
          <div className="main-panel-view history-theme" data-history-theme={historyTheme}
            data-history-builtin={builtinHistory || undefined}
            data-deziro-preset-menu={builtinHistory || undefined}
            data-history-mode={historyMode}
            data-action-theme={historyTheme} data-action-mode={historyMode}
            style={historyStyle}>
            {tagManager}
          </div>
        )}
      </Suspense>
      <Suspense fallback={<div className="main-panel-view" />}>
        {emojiVisible && (
          <div className="main-panel-view">
            <EmojiPanel
              t={t}
              theme={theme}
              surfaceOpacity={settingsPanelProps.surfaceOpacity}
              favorites={emojiFavorites}
              setFavorites={setEmojiFavorites}
              activeTab={emojiPanelTab}
              setActiveTab={setEmojiPanelTab}
              nativeFileDrop={favoriteFileDrop}
              saveSetting={saveSetting}
            />
          </div>
        )}
      </Suspense>
      <div
        className="settings-view"
        data-settings-theme={scopedTheme}
        data-settings-mode={scopedTheme ? appearanceMode : undefined}
        data-deziro-preset-select={scopedTheme}
        data-deziro-preset-settings={scopedTheme}
        data-mode={scopedTheme ? appearanceMode : undefined}
        data-action-theme={scopedTheme}
        data-action-mode={scopedTheme ? appearanceMode : undefined}
        style={{
          ...settingsStyle,
          display: showSettings ? "flex" : "none",
          flexDirection: "column",
          gap: "12px",
          flex: showSettings ? "1 1 0" : undefined,
          minHeight: 0
        }}
      >
        <Suspense fallback={<div style={{ minHeight: "240px" }} />}>
          {(showSettings || settingsMounted) && (
            <SettingsVisibility.Provider value={showSettings}>
              <SettingsTheme.Provider value={scopedTheme ? theme : undefined}>
                <SettingsPortableRecipe.Provider value={portable}>
                  <OverlayHost>
                    <SettingsPanel {...settingsPanelProps} />
                  </OverlayHost>
                </SettingsPortableRecipe.Provider>
              </SettingsTheme.Provider>
            </SettingsVisibility.Provider>
          )}
        </Suspense>
      </div>
      <div
        className="list-view history-theme"
        data-history-theme={historyTheme}
        data-history-builtin={builtinHistory || undefined}
        data-history-mode={historyMode}
        data-action-theme={historyTheme}
        data-action-mode={historyMode}
        style={{
          ...historyStyle,
          display: historyVisible ? "flex" : "none",
          flexDirection: "column",
          flex: showSettings ? undefined : "1 1 0",
          minHeight: 0
        }}
      >
        {filteredHistory.length === 0 ? (
          <div className={scopedHistory ? "history-empty" : "empty-state"}>
            <Clipboard size={40} opacity={0.2} style={{ marginBottom: "12px" }} />
            {search ? (
              <p role="status">{t("no_records")}</p>
            ) : (
              <>
                <p
                  style={{
                    fontSize: "15px",
                    fontWeight: "bold",
                    color: scopedHistory ? "var(--history-ink)" : "var(--text-primary)",
                    marginBottom: "4px"
                  }}
                >
                  {t("empty_title")}
                </p>
                <p style={{ fontSize: "12px", opacity: 0.6 }}>{t("empty_desc")}</p>
              </>
            )}
          </div>
        ) : (
          <div className="history-list-container">
            <OverlayHost>
              <HistoryList
                pinnedIds={orderedPinnedIds}
                onReorder={handlePinnedIdsReorder}
                draggingPinned={isDraggingPinned}
                listRef={virtualListRef}
                items={rows}
                compactMode={compactMode}
                visible={historyVisible}
                layoutKey={historyLayoutKey}
                selectedIndex={selectedIndex}
                isKeyboardMode={isKeyboardMode && !isDraggingPinned}
                renderItem={renderRow}
                page={page}
                onScroll={handleListScroll}
                onScrollFrame={handleListScrollFrame}
                footer={isLoadingMore ? t("common_loading") : hasMore && !appendFailed ? t("tag_load_more") : null}
              />
            </OverlayHost>
            {appendFailed && (scopedHistory ? (
              <StatusActions variant="message" className="history-pagination-error" status={t("history_append_failed")}>
                <Button className="history-list-action history-page-retry" onClick={loadMoreHistory}>{t("common_retry")}</Button>
              </StatusActions>
            ) : (
              <div className="history-pagination-error">
                <span role="status">{t("history_append_failed")}</span>
                <button type="button" className="btn-secondary" onClick={loadMoreHistory}>{t("common_retry")}</button>
              </div>
            ))}
            {showScrollTop && (
              <Button className={scopedHistory ? "history-list-action history-return-to-top" : "btn-icon scroll-top-button"} onClick={onScrollTop}
                aria-label={t("scroll_to_top")} title={t("scroll_to_top")}>
                <ArrowUp size={16} aria-hidden="true" />
              </Button>
            )}
          </div>
        )}
      </div>
    </HistoryCardThemeScope.Provider>
  );
};

export default AppMainContent;

