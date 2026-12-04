import { isSuperShortcutModifier } from "./shared/lib/shortcutKeys";
import { lazy, Suspense, useEffect, useMemo, useRef, useCallback, useState } from "react";
import { invoke } from "./shared/lib/desktopInvoke";
import { listen } from "@tauri-apps/api/event";
import ToastContainer from "@deziro/ui-react/components/ToastContainer";
import ConfirmDialog from "./shared/components/ConfirmDialog";
import ProgressToast from "./features/shared/components/ProgressToast";
import { useProgress } from "./features/shared/hooks/useProgress";

import { translations } from "./locales";
import AppHeader from "./features/app/components/AppHeader";
import AppMainContent from "./features/app/components/AppMainContent";
import { WheelHotZone } from "@deziro/ui-react/components/WheelHotZone";
import { useAppState } from "./features/app/hooks/useAppState";
import { useNativeFileDrop, type FavoriteFileDrop } from "./features/app/hooks/useNativeFileDrop";
import { useSettingsPanelProps } from "./features/settings/hooks/useSettingsPanelProps";
import { useDebounce } from "./shared/hooks/useDebounce";
import { useHistoryFetch } from "./shared/hooks/useHistoryFetch";
import { HISTORY_PAGE_SIZE } from "./features/app/constants/pagination";
import { useHotkeyConfig } from "./shared/hooks/useHotkeyConfig";
import { useInputFocus } from "./shared/hooks/useInputFocus";
import { useSearchScroll } from "./shared/hooks/useSearchScroll";
import { useSettingsApply } from "./shared/hooks/useSettingsApply";
import { useSettingsInit } from "./shared/hooks/useSettingsInit";
import { useSettingsWrites } from "./shared/hooks/useSettingsWrites";
import { useMainWindowPaintSignal } from "./shared/hooks/useMainWindowPaintSignal";
import { useMainWindowResume } from "./shared/hooks/useMainWindowResume";
import { useSettingsPostInit } from "./shared/hooks/useSettingsPostInit";
import { useSettingsSync } from "./shared/hooks/useSettingsSync";
import { useTagColors } from "./shared/hooks/useTagColors";
import { useClipboardEvents } from "./shared/hooks/useClipboardEvents";
import { useClipboardActions } from "./shared/hooks/useClipboardActions";
import { useWindowPinnedListener } from "./shared/hooks/useWindowPinnedListener";
import { useCustomBackground } from "./shared/hooks/useCustomBackground";
import { useDragDegradation } from "./shared/hooks/useDragDegradation";
import { usePlatformCapabilities } from "./shared/hooks/usePlatformCapabilities";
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
import { useMainHistorySelection } from "./shared/hooks/useMainHistorySelection";
import { useSearchFetchTrigger } from "./shared/hooks/useSearchFetchTrigger";
import { useClipboardItemRenderer } from "./shared/hooks/useClipboardItemRenderer";
import { useOverlays } from "./shared/hooks/useOverlays";
import { applyHistoryUpdate } from "./shared/lib/historyInsert";
import type { EntryEditTarget } from "./features/clipboard/controller/entryEdit";
import { createForegroundClipboardImport, idleClipboardImport } from "./features/clipboard/controller/foregroundClipboardImport";
import type { QrTarget } from "./features/clipboard/controller/qrPreview";
import QrCodeDialog from "./features/clipboard/components/QrCodeDialog";
import { usePrivacySession } from "./shared/hooks/usePrivacySession";
import { PreviewOpacityContext, usePreviewPreferences } from "./shared/hooks/usePreviewPreferences";
import { beginPrivacyAccess, privacyListGeneration, privacyRevealEpoch, subscribePrivacyInvalidation } from "./shared/lib/privacySession";
import { concealSensitiveEntry, isSensitiveEntry } from "./shared/lib/privacyRuntime";
import { clearRichTextSnapshots } from "./shared/lib/richTextSnapshot";
import { PrivacyStatusBanner } from "./shared/components/PrivacyStatusBanner";
import type { ServiceStatus } from "./shared/protocol/wire";
import type { ClipboardEntry } from "./shared/types";
import type { VirtualClipboardListHandle } from "./features/clipboard/types";

// How far the list has to be scrolled before the scroll-to-top button appears.
const SCROLL_TOP_BUTTON_THRESHOLD_PX = 200;
const EntryEditDialog = lazy(() => import("./features/clipboard/components/EntryEditDialog"));

const App = () => {
  const privacyState = usePrivacySession();
  const { foregroundClipboard } = usePlatformCapabilities();
  const [clipboardImportAvailable, setClipboardImportAvailable] = useState(false);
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
    void invoke<ServiceStatus>("get_clipboard_host_status").then(status => {
      if (active) setClipboardImportAvailable(status.capture_unavailable_reason === "native_listener_unavailable");
    }).catch(() => { if (active) setClipboardImportAvailable(false); });
    return () => { active = false; };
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
    history,
    setHistory,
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
    deduplicate,
    setDeduplicate,
    persistent,
    setPersistent,
    persistentLimitEnabled,
    setPersistentLimitEnabled,
    persistentLimit,
    setPersistentLimit,
    appSettings,
    setAppSettings,
    setDefaultApps,
    setInstalledApps,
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
    setPrivacyProtection,
    setPrivacyProtectionKinds,
    captureFiles,
    setCaptureFiles,
    captureRichText,
    setCaptureRichText,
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
    setLanguage,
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
    setArrowKeySelection,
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
    selectedIndex,
    setSelectedIndex,
    isKeyboardMode,
    setIsKeyboardMode,
    isLoadingMore,
    setIsLoadingMore,
    hasMore,
    setHasMore,
    currentOffset,
    setCurrentOffset,
    setSoundEnabled,
    soundVolume,
    setSoundVolume,
    setPasteSoundEnabled,
    setPasteMethod,
    typeFilter,
    setTypeFilter
  } = appState;

  const effectiveShowEmojiPanel = showEmojiPanel && emojiPanelEnabled;
  const effectiveShowTagManager = showTagManager && tagManagerEnabled;

  const debouncedSearch = useDebounce(search, 300, !isComposing);
  const searchInputRef = useInputFocus<HTMLInputElement>();
  const tagColors = useTagColors();
  const { toasts: progressToasts, dismiss: dismissProgress } = useProgress();
  const virtualListRef = useRef<VirtualClipboardListHandle | null>(null);
  const [showScrollTop, setShowScrollTop] = useState(false);
  const showScrollTopRef = useRef(false);
  const [entryToEdit, setEntryToEdit] = useState<EntryEditTarget | null>(null);
  const closeEntryEditor = useCallback(() => setEntryToEdit(null), []);
  const [qrEntry, setQrEntry] = useState<QrTarget | null>(null);
  const closeQr = useCallback(() => setQrEntry(null), []);
  const PAGE_SIZE = HISTORY_PAGE_SIZE;
  const { fetchHistory, loadMoreHistory, appliedSearch, appendFailed } = useHistoryFetch({
    debouncedSearch,
    typeFilter,
    persistentLimitEnabled,
    persistentLimit,
    pageSize: PAGE_SIZE,
    currentOffset,
    historyLength: history.length,
    setHistory,
    setCurrentOffset,
    setHasMore,
    isLoadingMore,
    hasMore,
    setIsLoadingMore
  });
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
    if (virtualListRef.current?.scrollToTop) {
      virtualListRef.current.scrollToTop();
      return;
    }
    virtualListRef.current?.scrollToItem(0);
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
  useEffect(() => subscribePrivacyInvalidation((scope) => {
    setHistory(previous => scope === "all" ? [] : previous.map(item => isSensitiveEntry(item) ? concealSensitiveEntry(item) : item));
    setRevealedIds(new Set());
    setQrEntry(entry => scope === "all" || entry?.protected ? null : entry);
    if (scope === "all" || (editingTagsId !== null && history.some(item => item.id === editingTagsId && isSensitiveEntry(item)))) {
      setEditingTagsId(null);
      setTagInput("");
    }
    // HTML previews can originate from the separate tag view's reveal grant.
    clearRichTextSnapshots();
    if (scope === "all" || revealedIds.size > 0) closeConfirm();
  }), [setHistory, setRevealedIds, setEditingTagsId, setTagInput, closeConfirm, editingTagsId, history, revealedIds]);
  // Search changes have their own trigger; this refresh belongs to privacy/resume transitions.
  const initialPage = useRef({ fetchHistory, needed: true });
  const refreshAfterResume = useRef(false);
  initialPage.current = { fetchHistory, needed: appliedSearch !== debouncedSearch };
  const listGeneration = privacyListGeneration();


  useDragDegradation();


  const tagManagerSizeRef = useRef<{ width: number; height: number } | null>(null);

  const settings = useSettingsInit({
    setAppSettings,
    setHotkey,
    setTheme,
    setColorMode,
    setCompactMode,
    setLanguage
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
    setPersistent,
    setPersistentLimitEnabled,
    setPersistentLimit,
    setDeduplicate,
    setCaptureFiles,
    setCaptureRichText,
    setRichTextSnapshotPreview,
    setRichTextSnapshotCacheLimit,
    setPrivacyProtection,
    setPrivacyProtectionKinds,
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
    setArrowKeySelection,
    setRegistryWinVEnabled,
    setSequentialHotkey,
    setRichPasteHotkey,
    setSearchHotkey,
    setSequentialModeState,
    setSoundEnabled,
    setSoundVolume,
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

  useAppBootstrap({
    showSettings,
    setDataPath,
    setInstalledApps,
    setAutoStart,
    setDefaultApps
  });

  useWindowPinnedListener({
    onPinnedChange: setIsWindowPinned
  });

  useContextMenuBlock();

  useSettingsApply({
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
    if (historyViewActive && privacyState.phase === "ready" && mainResume.phase === "idle" && (initialPage.current.needed || refreshAfterResume.current)) {
      refreshAfterResume.current = false;
      void initialPage.current.fetchHistory(true);
    }
  }, [historyViewActive, privacyState.phase, listGeneration, mainResume.phase]);

  useClipboardEvents({
    onUpdated: (updatedItem) => {
      setHistory(prev => applyHistoryUpdate(prev, updatedItem).entries);
    },
    onRemoved: (id) => {
      setHistory(prev => prev.filter(item => item.id !== id));
    },
    onChanged: () => {
      if (mainResumePending) {
        refreshAfterResume.current = true;
        return;
      }
      fetchHistory(true);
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

  const { saveAppSetting, saveSetting, resetSettings } = useSettingsWrites({
    settings: appSettings, setSettings: setAppSettings, setCustomBackground, t, pushToast,
  });

  useSettingsSync({
    settingsLoaded,
    deduplicate,
    saveAppSetting,
    saveSetting,
    captureFiles,
    captureRichText,
    persistent,
    soundVolume,
    arrowKeySelection,
    setIsKeyboardMode,
    setSelectedIndex
  });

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
  useNavigationSync({ showSettings, showTagManager: effectiveShowTagManager, showEmojiPanel: effectiveShowEmojiPanel, searchTagPickerOpen, dialogOpen: !!entryToEdit || !!qrEntry });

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

  const effectiveHasMore = hasMore && filteredHistory.length >= PAGE_SIZE;

  const { pinnedItems, unpinnedItems, orderedHistory, handlePinnedReorder } = usePinnedSort({
    filteredHistory,
    history,
    setHistory
  });

  useMainHistorySelection({
    rows: orderedHistory, search: debouncedSearch, kind: typeFilter, generation: listGeneration, setSelectedIndex,
  });
  useSearchFetchTrigger({ debouncedSearch, isComposing, typeFilter, fetchHistory });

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
    dialogOpen: !!entryToEdit || !!qrEntry,
    searchTagPickerOpen,
    searchResultsReady,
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
    handleResetSettings,
    toggleGroup,
    state: appState
  });

  const appHeaderProps = {
    t,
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
    handlePinnedReorder,
    renderItemContent,
    loadMoreHistory,
    appendFailed,
    handleListScroll,
    handleListScrollFrame,
    hasMore: effectiveHasMore,
    isLoadingMore,
    showScrollTop: showScrollTopVisible,
    onScrollTop: handleScrollTop
  };

  return (
    <PreviewOpacityContext value={previewPreferences.opacity}>
    <div
      className="app-container"
    >
      <AppHeader {...appHeaderProps} />
      <PrivacyStatusBanner t={t} />
      {clipboardImportAvailable && historyViewActive && !mainResumePending && !privacyState.snapshot?.session.active && (
        <div className="clipboard-import-bar">
          <button type="button" className="btn-icon settings-action" disabled={clipboardImport.pending || privacyState.pending}
            onClick={importClipboard}>{t("wayland_import_clipboard")}</button>
          <span role="status">{clipboardImport.notice ? t(clipboardImport.notice) : ""}</span>
        </div>
      )}


      <WheelHotZone onWheel={handleMainWheel}>
        <main
          className="main-content"
          style={{ overflowY: (showSettings || effectiveShowTagManager) ? 'auto' : 'hidden' }}
        >
          <div className="main-resume-content" data-pending={mainResumePending} data-resume-mode={mainResume.mode}>
          {mainResumePending && (
            <div className="empty-state" role="status" aria-busy={mainResume.phase !== "failed" && privacyState.phase !== "unavailable"}>
              <p>{t(mainResume.phase === "failed" || privacyState.phase === "unavailable" ? "main_window_resume_failed" : "main_window_resume_pending")}</p>
              {mainResume.phase === "failed" && <button type="button" onClick={mainResume.retry}>{t("privacy_retry")}</button>}
            </div>
          )}
          <div className="main-resume-page" aria-hidden={mainResumePending} inert={mainResumePending}>
            <AppMainContent {...appMainContentProps} />
          </div>
          </div>
        </main>
      </WheelHotZone>

      <ToastContainer toasts={toasts} />

      <ProgressToast toasts={progressToasts} onDismiss={dismissProgress} />

      <ConfirmDialog
        open={confirmDialog.show}
        title={confirmDialog.title}
        message={confirmDialog.message}
        theme={theme}
        confirmLabel={t('confirm')}
        cancelLabel={t('cancel')}
        onClose={closeConfirm}
        onConfirm={confirmDialog.onConfirm}
      />

      {entryToEdit && <Suspense fallback={null}><EntryEditDialog target={entryToEdit} t={t} onClose={closeEntryEditor} /></Suspense>}

      {qrEntry && (
        <QrCodeDialog
          target={qrEntry}
          language={language}
          onClose={closeQr}
        />
      )}

    </div >
    </PreviewOpacityContext>
  );
}

export default App;
