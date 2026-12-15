import "./styles/main-window-layout.css";
import "./styles/desktop-action-paint.css";
import { isSuperShortcutModifier } from "./shared/lib/shortcutKeys";
import { lazy, Suspense, useEffect, useLayoutEffect, useMemo, useRef, useCallback, useState, type PointerEvent } from "react";
import { invoke } from "./shared/lib/desktopInvoke";
import { requestMainEditorFocus } from "./shared/lib/focus";
import { listen } from "@tauri-apps/api/event";
import { useProgress } from "./features/shared/hooks/useProgress";

import { translations } from "./locales";
import { documentLanguage } from "./shared/lib/language";
import AppHeader from "./features/app/components/AppHeader";
import AppMainContent from "./features/app/components/AppMainContent";
import MainNotifications, { useNotificationAppearance } from "./features/app/components/MainNotifications";
import MainStatusBars from "./features/app/components/MainStatusBars";
import { WheelHotZone } from "./features/app/components/WheelHotZone";
import { Button } from "@deziro/ui-react/controls";
import { ThemeRoot } from "@deziro/ui-react/theme";
import { useAppState } from "./features/app/hooks/useAppState";
import { useNativeFileDrop, type FavoriteFileDrop } from "./features/app/hooks/useNativeFileDrop";
import { useSettingsPanelProps } from "./features/settings/hooks/useSettingsPanelProps";
import { useDebounce } from "./shared/hooks/useDebounce";
import { useHistoryFetch } from "./shared/hooks/useHistoryFetch";
import { HISTORY_PAGE_SIZE } from "./features/app/constants/pagination";
import { useHotkeyConfig } from "./shared/hooks/useHotkeyConfig";
import { useSearchScroll } from "./shared/hooks/useSearchScroll";
import { useSettingsApply } from "./shared/hooks/useSettingsApply";
import { useSettingsInit } from "./shared/hooks/useSettingsInit";
import { useSettingsWrites } from "./shared/hooks/useSettingsWrites";
import { useMainWindowPaintSignal } from "./shared/hooks/useMainWindowPaintSignal";
import { useMainWindowResume } from "./shared/hooks/useMainWindowResume";
import { useSettingsPostInit } from "./shared/hooks/useSettingsPostInit";
import { useTagColors } from "./shared/hooks/useTagColors";
import { useClipboardEvents } from "./shared/hooks/useClipboardEvents";
import { useClipboardActions } from "./shared/hooks/useClipboardActions";
import { useWindowPinnedListener } from "./shared/hooks/useWindowPinnedListener";
import { useCustomBackground } from "./shared/hooks/useCustomBackground";
import { useDragDegradation } from "./shared/hooks/useDragDegradation";
import { ClipboardMonitorContext, usePlatformCapabilities } from "./shared/hooks/usePlatformCapabilities";
import { useToastListener } from "./shared/hooks/useToastListener";
import { usePasteQueueFeedback } from "./shared/hooks/usePasteQueueFeedback";
import { useAppBootstrap } from "./shared/hooks/useAppBootstrap";
import { useAppActions } from "./shared/hooks/useAppActions";
import { useNavigationSync } from "./shared/hooks/useNavigationSync";
import { useContextMenuBlock } from "./shared/hooks/useContextMenuBlock";
import { useSettingsPanelReset } from "./shared/hooks/useSettingsPanelReset";
import { useOpenSettingsPanelListener } from "./shared/hooks/useOpenSettingsPanelListener";
import { useTagManagerRefresh } from "./shared/hooks/useTagManagerRefresh";
import { matchesHotkey } from "./shared/hooks/useHotkeyMatching";
import { usePinnedSort } from "./shared/hooks/usePinnedSort";
import { useFilteredHistory } from "./shared/hooks/useFilteredHistory";
import { useKeyboardNavigation } from "./shared/hooks/useKeyboardNavigation";
import { useClipboardItemRenderer } from "./shared/hooks/useClipboardItemRenderer";
import { GnomeClipboardContext, useGnomeClipboard } from "./features/clipboard/hooks/useGnomeClipboard";
import { useOverlays } from "./shared/hooks/useOverlays";
import type { EntryEditTarget } from "./features/clipboard/controller/entryEdit";
import { createForegroundClipboardImport, idleClipboardImport } from "./features/clipboard/controller/foregroundClipboardImport";
import type { QrTarget } from "./features/clipboard/controller/qrPreview";
import { usePrivacySession } from "./shared/hooks/usePrivacySession";
import { PreviewOpacityContext, usePreviewPreferences } from "./shared/hooks/usePreviewPreferences";
import { beginPrivacyAccess, privacyListGeneration, privacyRevealEpoch, subscribePrivacyInvalidation } from "./shared/lib/privacySession";
import { isSensitiveEntry } from "./shared/lib/privacyRuntime";
import { clearRichTextSnapshots } from "./shared/lib/richTextSnapshot";
import { selectedThemeRecipe } from "./shared/lib/builtinThemeRecipe";
import { restoreImportedThemeOrder } from "./shared/lib/themeStylesheet";
import "./features/settings/styles/privacy.css";
import type { ServiceStatus } from "./shared/protocol/wire";
import type { ClipboardEntry } from "./shared/types";
import type { VirtualListHandle } from "@deziro/ui-react/patterns";

// How far the list has to be scrolled before the scroll-to-top button appears.
const SCROLL_TOP_BUTTON_THRESHOLD_PX = 200;
const ConfirmDialog = lazy(() => import("./shared/components/ConfirmDialog"));
const QrCodeDialog = lazy(() => import("./features/clipboard/components/QrCodeDialog"));
const EntryEditDialog = lazy(async () => {
  const editor = await import("./features/clipboard/components/EntryEditDialog");
  restoreImportedThemeOrder();
  return editor;
});

function activateEditableControl(event: PointerEvent<HTMLElement>) {
  if (event.button !== 0 || !(event.target instanceof Element)) return;
  if (event.target instanceof HTMLElement && event.target.isContentEditable) {
    requestMainEditorFocus();
    return;
  }
  const control = event.target.closest("input, textarea, select, [role=combobox]");
  if (!control || control.matches(":disabled, [readonly], [aria-disabled=true]")) return;
  if (control instanceof HTMLInputElement && ["button", "checkbox", "color", "file", "hidden", "radio", "range", "reset", "submit"].includes(control.type)) return;
  requestMainEditorFocus();
}

const App = () => {
  const privacyState = usePrivacySession();
  const { foregroundClipboard, report: platformReport } = usePlatformCapabilities();
  const [clipboardMonitor, setClipboardMonitor] = useState<"manual" | "automatic" | null>(null);
  const [clipboardImporter] = useState(createForegroundClipboardImport);
  const [clipboardImport, setClipboardImport] = useState(idleClipboardImport);
  useEffect(() => {
    const unsubscribe = subscribePrivacyInvalidation((_, hidden) => {
      if (hidden) {
        clipboardImporter.retire();
        setClipboardImport(idleClipboardImport);
      }
    });
    return () => {
      unsubscribe();
      clipboardImporter.retire();
    };
  }, [clipboardImporter]);
  useEffect(() => {
    if (import.meta.env.MODE === "mygo" || !foregroundClipboard || privacyState.phase !== "ready") return;
    let active = true;
    let revision = 0;
    const refresh = () => {
      const request = ++revision;
      void invoke<ServiceStatus>("get_clipboard_host_status").then(status => {
        if (active && request === revision) {
          setClipboardMonitor(status.capture_owner ? "automatic"
            : status.capture_unavailable_reason === "native_listener_unavailable" ? "manual" : null);
        }
      }).catch(() => { if (active && request === revision) setClipboardMonitor(null); });
    };
    const unlisten = listen("clipboard-monitor-changed", refresh).catch(() => undefined);
    void unlisten.then(() => { if (active) refresh(); });
    return () => {
      active = false;
      void unlisten.then(off => off?.());
    };
  }, [foregroundClipboard, privacyState.phase]);
  const { preferences: previewPreferences } = usePreviewPreferences();
  const appState = useAppState();
  const {
    showSettings,
    setShowSettings,
    showTagManager,
    setShowTagManager,
    tagManagerEnabled,
    setTagManagerEnabled,
    setCollapsedGroups,
    search,
    setSearch,
    isComposing,
    setIsComposing,
    searchIsFocused,
    setSearchIsFocused,
    showTagFilter,
    setShowTagFilter,
    tagInput,
    setTagInput,
    showEmojiPanel,
    setShowEmojiPanel,
    emojiFavorites,
    setEmojiFavorites,
    editingTagsId,
    setEditingTagsId,
    revealedIds,
    setRevealedIds,
    setAutoStart,
    persistentLimitEnabled,
    setPersistentLimitEnabled,
    persistentLimit,
    setPersistentLimit,
    appSettings,
    setAppSettings,
    setDataPath,
    hotkey,
    setHotkey,
    sequentialHotkey,
    setSequentialHotkey,
    richPasteHotkey,
    setRichPasteHotkey,
    searchHotkey,
    setSearchHotkey,
    sequentialMode,
    setSequentialModeState,
    isRecording,
    setIsRecording,
    isRecordingSequential,
    isRecordingRich,
    isRecordingSearch,
    deleteAfterPaste,
    setDeleteAfterPaste,
    setMoveToTopAfterPaste,
    privacyProtection,
    richTextSnapshotPreview,
    setRichTextSnapshotPreview,
    setRichTextSnapshotCacheLimit,
    setSilentStart,
    theme,
    setTheme,
    colorMode,
    setColorMode,
    showAppBorder,
    setShowAppBorder,
    compactMode,
    setCompactMode,
    clipboardItemFontSize,
    setClipboardItemFontSize,
    clipboardTagFontSize,
    setClipboardTagFontSize,
    fontMain,
    setFontMain,
    fontMono,
    setFontMono,
    emojiPanelEnabled,
    setEmojiPanelEnabled,
    emojiPanelTab,
    setEmojiPanelTab,
    language,
    settingsLoaded,
    setSettingsLoaded,
    isWindowPinned,
    setIsWindowPinned,
    setRegistryWinVEnabled,
    showSearchBox,
    setShowSearchBox,
    scrollTopButtonEnabled,
    setScrollTopButtonEnabled,
    arrowKeySelection,
    setHideTrayIcon,
    setEdgeDocking,
    setFollowMouse,
    setDisableWebviewGpu,
    setIdleDestroyEnabled,
    setIdleDestroySeconds,
    customBackground,
    setCustomBackground,
    customBackgroundOpacity,
    setCustomBackgroundOpacity,
    surfaceOpacity,
    setSurfaceOpacity,
    isKeyboardMode,
    setIsKeyboardMode,
    setSoundEnabled,
    setPasteSoundEnabled,
    setPasteMethod,
    typeFilter,
    setTypeFilter
  } = appState;

  const effectiveShowEmojiPanel = showEmojiPanel && emojiPanelEnabled;
  const effectiveShowTagManager = showTagManager && tagManagerEnabled;

  const debouncedSearch = useDebounce(search, 300, !isComposing);
  const searchInputRef = useRef<HTMLInputElement>(null);
  const tagColors = useTagColors();
  const { toasts: progressToasts, dismiss: dismissProgress } = useProgress();
  const virtualListRef = useRef<VirtualListHandle | null>(null);
  const [showScrollTop, setShowScrollTop] = useState(false);
  const showScrollTopRef = useRef(false);
  const [entryToEdit, setEntryToEdit] = useState<EntryEditTarget | null>(null);
  const closeEntryEditor = useCallback(() => setEntryToEdit(null), []);
  const [qrEntry, setQrEntry] = useState<QrTarget | null>(null);
  const closeQr = useCallback(() => setQrEntry(null), []);
  const PAGE_SIZE = HISTORY_PAGE_SIZE;
  const {
    view: mainHistory, history, setHistory, selectedIndex, setSelectedIndex,
    hasMore, isLoadingMore, fetchHistory, loadMoreHistory, appliedSearch, appendFailed, pageKey,
  } = useHistoryFetch({ debouncedSearch, typeFilter, pageSize: PAGE_SIZE });
  // Local matching must use the same settled query as the backend request.
  const filteredHistory = useFilteredHistory({ history, debouncedSearch, search: debouncedSearch, typeFilter });
  const searchResultsReady = !isComposing && search === debouncedSearch && search === appliedSearch;
  const historyViewActive = !showSettings && !effectiveShowTagManager && !effectiveShowEmojiPanel;
  useEffect(() => {
    if (!historyViewActive) {
      closeEntryEditor();
      closeQr();
    }
  }, [historyViewActive, closeEntryEditor, closeQr]);
  const [searchFocusRequested, setSearchFocusRequested] = useState(false);

  const t = useCallback((key: string) => {
    const k = key as keyof typeof translations['zh'];
    return translations[language][k] || translations['en'][k] || key;
  }, [language]);
  useEffect(() => { document.documentElement.lang = documentLanguage(language); }, [language]);

  const { handleListScroll: handleSearchScroll, handleMainWheel } = useSearchScroll({
    showSearchBox,
    setShowSearchBox,
    search,
    showSettings,
    showTagManager: effectiveShowTagManager,
    appSettings
  });

  const showScrollTopVisible = showScrollTop && scrollTopButtonEnabled;

  const handleListScroll = useCallback((offset: number) => {
    handleSearchScroll(offset);
  }, [handleSearchScroll]);

  // The scroll-to-top button only exists to be shown or hidden, so it is
  // settled from the per-frame offset and only when the answer actually flips.
  // Scrolling used to call this setter on every scroll event, which is thousands
  // of state dispatches per fling on the app's busiest surface.
  const handleListScrollFrame = useCallback((offset: number) => {
    const pastTop = offset > SCROLL_TOP_BUTTON_THRESHOLD_PX;
    if (pastTop === showScrollTopRef.current) return;
    showScrollTopRef.current = pastTop;
    setShowScrollTop(pastTop);
  }, []);

  const handleScrollTop = useCallback(() => {
    virtualListRef.current?.scrollTo({ top: 0, behavior: "auto" });
  }, []);

  const toggleGroup = useCallback((group: string) => {
    setCollapsedGroups(prev => ({
      ...prev,
      [group]: !prev[group],
    }));
  }, []);

  const mainHotkeys = useMemo(
    () =>
      hotkey
        .split(/[\r\n]+/g)
        .map((item) => item.trim())
        .filter((item) => !!item),
    [hotkey]
  );

  // Compute all tags when tag manager is open OR when search box is focused
  const allTags = useMemo(() => {
    if (!effectiveShowTagManager && !showTagFilter) return [];

    const set = new Set<string>();
    // Scan history for all unique tags  
    history.forEach(item => {
      (item.tags || []).forEach(tag => set.add(tag));
    });
    return Array.from(set).sort((a, b) => a.localeCompare(b));
  }, [history, effectiveShowTagManager, showTagFilter]);

  useEffect(() => {
    const handleKeydown = (event: KeyboardEvent) => {
      if (isRecording || isRecordingSequential || isRecordingRich || isRecordingSearch) return;
      if (mainHotkeys.length === 0) return;

      const activeEl = document.activeElement as HTMLElement | null;
      const isEditable = !!activeEl && (
        activeEl.tagName === 'INPUT' ||
        activeEl.tagName === 'TEXTAREA' ||
        activeEl.isContentEditable
      );

      for (const item of mainHotkeys) {
        if (matchesHotkey(event, item)) {
          event.preventDefault();
          invoke("toggle_window_cmd").catch(console.error);
          return;
        }

        if (!isEditable && item.split("+").slice(0, -1).some(isSuperShortcutModifier) && matchesHotkey(event, item, { ignoreWin: true })) {
          event.preventDefault();
          invoke("toggle_window_cmd").catch(console.error);
          return;
        }
      }
    };

    window.addEventListener('keydown', handleKeydown, true);
    return () => window.removeEventListener('keydown', handleKeydown, true);
  }, [isRecording, isRecordingSequential, isRecordingRich, isRecordingSearch, mainHotkeys]);


  const { toasts, pushToast, confirmDialog, openConfirm, closeConfirm } = useOverlays();
  const gnomeClipboard = useGnomeClipboard(clipboardMonitor, t, openConfirm, closeConfirm, pushToast);
  useEffect(() => subscribePrivacyInvalidation((scope) => {
    setRevealedIds(new Set());
    setQrEntry(entry => scope === "all" || entry?.protected ? null : entry);
    if (scope === "all" || (editingTagsId !== null && history.some(item => item.id === editingTagsId && isSensitiveEntry(item)))) {
      setEditingTagsId(null);
      setTagInput("");
    }
    // HTML previews can originate from the separate tag view's reveal grant.
    clearRichTextSnapshots();
    if (scope === "all" || revealedIds.size > 0) closeConfirm();
  }), [setRevealedIds, setEditingTagsId, setTagInput, closeConfirm, editingTagsId, history, revealedIds]);
  // Search changes have their own trigger; this refresh belongs to privacy/resume transitions.
  const initialPage = useRef({ fetchHistory, search: debouncedSearch });
  initialPage.current = { fetchHistory, search: debouncedSearch };
  const listGeneration = privacyListGeneration();


  useDragDegradation();


  const tagManagerSizeRef = useRef<{ width: number; height: number } | null>(null);

  const { saveAppSetting, saveSetting, savePrivacyProtection, savePrivacyDetectionKind, resetSettings, acceptSnapshot } = useSettingsWrites({
    settings: appSettings, setSettings: setAppSettings, setCustomBackground, t, pushToast,
  });

  const settings = useSettingsInit({
    setAppSettings: acceptSnapshot,
    setHotkey,
    setTheme,
    setColorMode,
    setCompactMode,
  });

  useSettingsPostInit({
    settings,
    tagManagerSizeRef,
    setCustomBackground,
    setCustomBackgroundOpacity,
    setSurfaceOpacity,
    setClipboardItemFontSize,
    setClipboardTagFontSize,
    setFontMain,
    setFontMono,
    setEmojiPanelEnabled,
    setTagManagerEnabled,
    setEmojiPanelTab,
    setEmojiFavorites,
    setPersistentLimitEnabled,
    setPersistentLimit,
    setRichTextSnapshotPreview,
    setRichTextSnapshotCacheLimit,
    setSilentStart,
    setFollowMouse,
    setShowAppBorder,
    setDeleteAfterPaste,
    setMoveToTopAfterPaste,
    setHideTrayIcon,
    setEdgeDocking,
    setDisableWebviewGpu,
    setIdleDestroyEnabled,
    setIdleDestroySeconds,
    setShowSearchBox,
    setScrollTopButtonEnabled,
    setRegistryWinVEnabled,
    setSequentialHotkey,
    setRichPasteHotkey,
    setSearchHotkey,
    setSequentialModeState,
    setSoundEnabled,
    setPasteSoundEnabled,
    setPasteMethod,
    setIsWindowPinned,
    setSettingsLoaded
  });

  useEffect(() => {
    if (!settingsLoaded) return;
    let active = true;
    void import("./features/settings/utils/updaterClient").then(client => {
      if (active) void client.updater.initialize(appSettings);
    });
    return () => { active = false; };
  }, [settingsLoaded, appSettings]);

  useEffect(() => {
    if (!settingsLoaded) return;
    let disposed = false;
    const focusSearch = () => {
      if (disposed) return;
      setShowSettings(false);
      setShowTagManager(false);
      setShowEmojiPanel(false);
      setShowSearchBox(true);
      setSearchIsFocused(true);
      setSearchFocusRequested(true);
    };
    const takeSearch = () => {
      void invoke<boolean>("take_main_search_request").then(pending => {
        if (pending) focusSearch();
      }).catch(console.error);
    };
    const mygo = import.meta.env.MODE === "mygo";
    const unlisten = listen("focus-search-input", mygo ? focusSearch : takeSearch).then(off => {
      if (!disposed && !mygo) takeSearch();
      return off;
    }).catch(error => {
      if (!disposed) console.error(error);
      return undefined;
    });

    return () => {
      disposed = true;
      void unlisten.then(off => off?.());
    };
  }, [
    settingsLoaded,
    setShowSettings,
    setShowTagManager,
    setShowEmojiPanel,
    setShowSearchBox,
    setSearchIsFocused
  ]);

  useEffect(() => {
    if (!emojiPanelEnabled && showEmojiPanel) {
      setShowEmojiPanel(false);
    }
  }, [emojiPanelEnabled, showEmojiPanel, setShowEmojiPanel]);

  useEffect(() => {
    if (!tagManagerEnabled && showTagManager) {
      setShowTagManager(false);
    }
  }, [tagManagerEnabled, showTagManager, setShowTagManager]);

  useAppBootstrap({ setDataPath, setAutoStart });

  useWindowPinnedListener({
    onPinnedChange: setIsWindowPinned
  });

  useContextMenuBlock();

  const resolvedThemeMode = useSettingsApply({
    theme,
    colorMode,
    showAppBorder,
    compactMode,
    settingsLoaded,
    clipboardItemFontSize,
    clipboardTagFontSize,
    surfaceOpacity,
    fontMain,
    fontMono
  });

  const customBackgroundReady = useCustomBackground({ customBackground, customBackgroundOpacity, theme,
    privacyGeneration: import.meta.env.MODE === "mygo"
      ? privacyState.phase === "ready" && privacyState.snapshot && !privacyState.pending ? listGeneration : null
      : undefined,
    onError: () => pushToast(t("custom_background_load_failed")) });

  useMainWindowPaintSignal(settingsLoaded && customBackgroundReady);
  const mainResume = useMainWindowResume(settingsLoaded, fetchHistory, historyViewActive, customBackgroundReady);
  const mainResumePending = mainResume.phase !== "idle" || privacyState.phase !== "ready";
  const favoriteFileDrop = useRef<FavoriteFileDrop>(null);
  const fileDropPage = showSettings ? "settings" : effectiveShowEmojiPanel ? "favorites" : effectiveShowTagManager ? "tags" : "history";
  useNativeFileDrop(
    mainResumePending ? null : fileDropPage,
    favoriteFileDrop,
    error => pushToast(t("common_error") + " · " + String(error)),
    () => setClipboardImport(view => ({ ...view, notice: "native_drop_saved" })),
  );
  useEffect(() => {
    if (historyViewActive) return;
    clipboardImporter.retire();
    setClipboardImport(view => view.pending ? idleClipboardImport : view);
  }, [clipboardImporter, historyViewActive]);
  const importClipboard = () => {
    if (privacyState.pending || privacyState.snapshot?.session.active) return;
    const access = beginPrivacyAccess();
    if (access) void clipboardImporter.save(access, expectedPrivacyEpoch =>
      invoke<boolean>("import_foreground_clipboard", { expectedPrivacyEpoch }), setClipboardImport);
  };
  useEffect(() => {
    if (!searchFocusRequested || mainResumePending || !historyViewActive || !showSearchBox) return;
    const frame = requestAnimationFrame(() => {
      searchInputRef.current?.focus();
      setSearchFocusRequested(false);
    });
    return () => cancelAnimationFrame(frame);
  }, [searchFocusRequested, mainResumePending, historyViewActive, showSearchBox, searchInputRef]);
  useEffect(() => {
    const { fetchHistory: refresh, search: query } = initialPage.current;
    if (mainHistory.refreshOnPresentation(historyViewActive, privacyState.phase === "ready", mainResume.phase !== "idle", query)) {
      void refresh(true);
    }
  }, [historyViewActive, privacyState.phase, listGeneration, mainResume.phase, mainHistory]);

  useClipboardEvents({
    onUpdated: mainHistory.updateEntry,
    onRemoved: mainHistory.remove,
    onChanged: () => {
      if (mainHistory.handleChange(mainResumePending)) void fetchHistory(true);
    }
  });

  useEffect(() => {
    // A fresh MyGo window loads its first page during the guarded visible restore.
    if (import.meta.env.MODE !== "mygo") fetchHistory();
  }, []);

  useToastListener({ pushToast, t });

  useOpenSettingsPanelListener({
    setShowSettings,
    setShowTagManager,
    setShowEmojiPanel
  });

  useSettingsPanelReset({ showSettings, setCollapsedGroups });

  useTagManagerRefresh({
    showTagManager: effectiveShowTagManager,
    settingsLoaded,
    persistentLimitEnabled,
    persistentLimit,
    fetchHistory
  });

  useEffect(() => {
    if (!settingsLoaded || arrowKeySelection) return;
    setIsKeyboardMode(false);
    setSelectedIndex(0);
  }, [arrowKeySelection, settingsLoaded, setIsKeyboardMode, setSelectedIndex]);

  const {
    checkHotkeyConflict,
    updateHotkey,
    addMainHotkey,
    removeMainHotkey,
    updateSequentialHotkey,
    updateRichPasteHotkey,
    updateSearchHotkey
  } =
    useHotkeyConfig({
      hotkey,
      setHotkey,
      sequentialHotkey,
      setSequentialHotkey,
      richPasteHotkey,
      setRichPasteHotkey,
      searchHotkey,
      setSearchHotkey,
      sequentialMode,
      setIsRecording,
      saveAppSetting,
      t,
      pushToast
    });

  const searchTagPickerOpen = showTagFilter && searchIsFocused;
  const dialogOpen = !!entryToEdit || !!qrEntry || confirmDialog.show;
  useNavigationSync({ showSettings, showTagManager: effectiveShowTagManager, showEmojiPanel: effectiveShowEmojiPanel, searchTagPickerOpen, dialogOpen, isKeyboardMode });

  const { copyToClipboard, openContent, deleteEntry, togglePin, handleUpdateTags } =
    useClipboardActions({
      t,
      isWindowPinned,
      pushToast,
      deleteAfterPaste,
      search,
      typeFilter,
      historyViewActive,
      setSearch,
      setHistory
    });

  const { clearHistory, handleResetSettings } = useAppActions({
    t,
    openConfirm,
    closeConfirm,
    pushToast,
    fetchHistory,
    resetSettings,
  });


  const { pinnedItems, unpinnedItems, orderedHistory, beginPinnedReorder } = usePinnedSort({
    filteredHistory, view: mainHistory, refresh: fetchHistory,
    enabled: historyViewActive && searchResultsReady && !mainResumePending,
  });

  useLayoutEffect(() => {
    mainHistory.presentRows({ rows: orderedHistory, search: debouncedSearch, kind: typeFilter, generation: listGeneration });
  }, [mainHistory, orderedHistory, debouncedSearch, typeFilter, listGeneration]);
  useEffect(() => {
    if (mainHistory.searchChanged(debouncedSearch, typeFilter, isComposing)) void fetchHistory(true);
  }, [mainHistory, debouncedSearch, typeFilter, isComposing, fetchHistory]);

  const copyFromKeyboard = useCallback((entry: ClipboardEntry, pasteWithFormat = false) => {
    if (!searchResultsReady || !orderedHistory.includes(entry)) return Promise.resolve();
    const access = beginPrivacyAccess();
    const sensitive = isSensitiveEntry(entry);
    const epoch = sensitive ? privacyRevealEpoch(entry) : undefined;
    if (!access || (sensitive && (!revealedIds.has(entry.id) || epoch === null))) {
      pushToast(t("privacy_reveal_first"));
      return Promise.resolve();
    }
    return copyToClipboard(entry.id, entry.content, entry.content_type, pasteWithFormat, false, epoch ?? undefined, undefined, entry.host_instance_id);
  }, [searchResultsReady, orderedHistory, revealedIds, copyToClipboard, pushToast, t]);

  useKeyboardNavigation({
    filteredHistory: orderedHistory,
    selectedIndex,
    setSelectedIndex,
    isKeyboardMode,
    setIsKeyboardMode,
    showSettings,
    showTagManager: effectiveShowTagManager || effectiveShowEmojiPanel,
    dialogOpen,
    searchTagPickerOpen,
    searchResultsReady,
    isComposing,
    editingTagsId,
    arrowKeySelection,
    richPasteHotkey,
    searchInputRef,
    copyToClipboard: copyFromKeyboard,
    setSearch
  });


  const handleTransformError = useCallback((_item: ClipboardEntry, kind: string, message: string) => {
    const msg = message || "unknown error";
    pushToast(kind.startsWith("privacy_") ? msg : t("transform_failed").replace("{message}", msg));
  }, [t, pushToast]);

  const handleTransformSuccess = useCallback((_item: ClipboardEntry, kind: string) => {
    pushToast(t(kind === "privacy_feedback" ? "privacy_feedback_done" : "transform_applied"));
  }, [t, pushToast]);

  const { renderItemContent } = useClipboardItemRenderer({
    privacyProtection,
    revealedIds,
    isKeyboardMode,
    previewKeyboardEnabled: previewPreferences.keyboardEnabled && !showSettings && !effectiveShowTagManager
      && !effectiveShowEmojiPanel && !entryToEdit && !searchTagPickerOpen && searchResultsReady,
    selectedIndex,
    isWindowPinned,
    editingTagsId,
    tagInput,
    tagColors,
    theme,
    language,
    t,
    compactMode,
    richTextSnapshotPreview,
    copyToClipboard,
    setSelectedIndex,
    setRevealedIds,
    openContent,
    togglePin,
    deleteEntry,
    setEditingTagsId,
    setTagInput,
    handleUpdateTags,
    onEditEntry: setEntryToEdit,
    onQRCode: setQrEntry,
    onTransformError: handleTransformError,
    onTransformSuccess: handleTransformSuccess
  });

  // Subscribes to the sequential-paste queue so the settings row can show how
  // many items are waiting and empty it. Called here rather than inside the
  // settings panel because the empty-queue signal has to reach the user even
  // when the settings page is closed.
  usePasteQueueFeedback(t, pushToast);

  const settingsPanelProps = useSettingsPanelProps({
    t,
    theme,
    language,
    colorMode,
    mainHotkeys,
    checkHotkeyConflict,
    updateHotkey,
    addMainHotkey,    removeMainHotkey,
    updateSequentialHotkey,
    updateRichPasteHotkey,
    updateSearchHotkey,
    saveAppSetting,
    saveSetting,
    savePrivacyProtection,
    savePrivacyDetectionKind,
    handleResetSettings,
    toggleGroup,
    state: appState
  });

  const appHeaderProps = {
    t,
    appearance: settingsLoaded
      ? { mode: resolvedThemeMode, surfaceOpacity, fontMain, compactMode } : undefined,
    showSettings,
    setShowSettings,
    showTagManager: effectiveShowTagManager,
    setShowTagManager,
    tagManagerEnabled,
    showEmojiPanel: effectiveShowEmojiPanel,
    setShowEmojiPanel,
    emojiPanelEnabled,
    isWindowPinned,
    setIsWindowPinned,
    clearHistory,
    showSearchBox,
    search,
    setSearch,
    isComposing,
    setIsComposing,
    searchInputRef,
    showTagFilter,
    setShowTagFilter,
    allTags,
    tagColors,
    searchIsFocused,
    setSearchIsFocused,
    setEditingTagsId,
    theme,
    typeFilter,
    setTypeFilter
  };

  const appMainContentProps = {
    t,
    theme,
    appearanceMode: appHeaderProps.appearance?.mode,
    language,
    isWindowPinned,
    privacyProtection,
    tagColors,
    richTextSnapshotPreview,
    onCompactModeChange: (value: boolean) => {
      setCompactMode(value);
      saveAppSetting("compact_mode", String(value));
    },
    showSettings,
    showTagManager: effectiveShowTagManager,
    tagManagerEnabled,
    showEmojiPanel: effectiveShowEmojiPanel,
    settingsPanelProps,
    emojiFavorites,
    setEmojiFavorites,
    emojiPanelTab,
    setEmojiPanelTab,
    favoriteFileDrop,
    saveSetting,
    filteredHistory: orderedHistory,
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
    historyPageKey: historyViewActive && searchResultsReady ? pageKey : undefined,
    appendFailed,
    handleListScroll,
    handleListScrollFrame,
    hasMore,
    isLoadingMore,
    showScrollTop: showScrollTopVisible,
    onScrollTop: handleScrollTop
  };

  const dialogMode = appHeaderProps.appearance?.mode;
  const dialogRecipe = dialogMode ? selectedThemeRecipe(theme, dialogMode) : undefined;
  const resumeFailed = mainResume.phase === "failed";
  const resumeUnavailable = resumeFailed || privacyState.phase === "unavailable";
  const ResumeRetry = dialogRecipe ? Button : "button";
  const resumeStatus = mainResumePending && <>
    <p role="status" aria-busy={!resumeUnavailable}>
      {t(resumeUnavailable ? "main_window_resume_failed" : "main_window_resume_pending")}
    </p>
    {resumeFailed && <ResumeRetry type="button" onClick={mainResume.retry}>{t("privacy_retry")}</ResumeRetry>}
  </>;
  const notices = useNotificationAppearance({ theme, mode: dialogMode, surfaceOpacity, fontMain, fontMono },
    toasts.length > 0 || progressToasts.length > 0);

  return (
    <PreviewOpacityContext value={previewPreferences.opacity}>
    <div className="app-container" {...notices.container} onPointerDownCapture={activateEditableControl}>
      <AppHeader {...appHeaderProps} />
      <MainStatusBars t={t} theme={theme} mode={appHeaderProps.appearance?.mode} fontMain={fontMain} surfaceOpacity={surfaceOpacity}
        sourcePaused={platformReport?.native_wayland === true && historyViewActive && !privacyState.snapshot?.session.active
          && Boolean(appSettings["app.excluded_source_apps"]?.trim())}
        clipboardImport={clipboardMonitor === "manual" && historyViewActive && !mainResumePending && !privacyState.snapshot?.session.active
          ? { notice: clipboardImport.notice ? t(clipboardImport.notice) : "",
            disabled: clipboardImport.pending || privacyState.pending, onSave: importClipboard, gnomeClipboard }
          : undefined} />


      <WheelHotZone onWheel={handleMainWheel}>
        <main
          className="main-content"
          style={{ overflowY: (showSettings || effectiveShowTagManager) ? 'auto' : 'hidden' }}
        >
          <div className="main-resume-content" data-pending={mainResumePending} data-resume-mode={mainResume.mode}>
            {resumeStatus && (dialogRecipe
              ? <ThemeRoot className="main-resume-status" theme={dialogRecipe}>{resumeStatus}</ThemeRoot>
              : <div className="main-resume-status empty-state">{resumeStatus}</div>)}
            <div className="main-resume-page" aria-hidden={mainResumePending} inert={mainResumePending}>
              <GnomeClipboardContext value={gnomeClipboard}>
                <ClipboardMonitorContext value={clipboardMonitor === "automatic"}>
                  <AppMainContent {...appMainContentProps} />
                </ClipboardMonitorContext>
              </GnomeClipboardContext>
            </div>
          </div>
        </main>
      </WheelHotZone>

      <MainNotifications appearance={notices.appearance} toasts={toasts} progress={progressToasts}
        onDismiss={dismissProgress} dismissLabel={t("common_close")} />

      {confirmDialog.show && <Suspense fallback={null}>
        <ConfirmDialog title={confirmDialog.title} message={confirmDialog.message}
          theme={theme} recipe={dialogRecipe} confirmLabel={confirmDialog.confirmLabel ?? t("confirm")} cancelLabel={t("cancel")}
          onClose={closeConfirm} onConfirm={confirmDialog.onConfirm} />
      </Suspense>}

      {entryToEdit && <Suspense fallback={null}>
        <EntryEditDialog target={entryToEdit} t={t} onClose={closeEntryEditor} recipe={dialogRecipe} />
      </Suspense>}

      {qrEntry && <Suspense fallback={null}>
        <QrCodeDialog target={qrEntry} language={language} theme={appHeaderProps.appearance ? theme : undefined} onClose={closeQr} />
      </Suspense>}

    </div >
    </PreviewOpacityContext>
  );
}

export default App;
