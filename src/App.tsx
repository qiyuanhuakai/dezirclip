import { isSuperShortcutModifier } from "./shared/lib/shortcutKeys";
import { useEffect, useMemo, useRef, useCallback, useState } from "react";
import { invoke } from "./shared/lib/desktopInvoke";
import { desktopSettings, captureSettingsAccess } from "./shared/desktop/settings";
import { emit, listen } from "@tauri-apps/api/event";
import ToastContainer from "@deziro/ui-react/components/ToastContainer";
import ConfirmDialog from "./shared/components/ConfirmDialog";
import ProgressToast from "./features/shared/components/ProgressToast";
import { useProgress } from "./features/shared/hooks/useProgress";

import { translations } from "./locales";
import AppHeader from "./features/app/components/AppHeader";
import AppMainContent from "./features/app/components/AppMainContent";
import { WheelHotZone } from "@deziro/ui-react/components/WheelHotZone";
import { useAppState } from "./features/app/hooks/useAppState";
import { useSettingsPanelProps } from "./features/settings/hooks/useSettingsPanelProps";
import { useDebounce } from "./shared/hooks/useDebounce";
import { useHistoryFetch } from "./shared/hooks/useHistoryFetch";
import { HISTORY_PAGE_SIZE } from "./features/app/constants/pagination";
import { useHotkeyConfig } from "./shared/hooks/useHotkeyConfig";
import { useInputFocus } from "./shared/hooks/useInputFocus";
import { useSearchScroll } from "./shared/hooks/useSearchScroll";
import { useSettingsApply } from "./shared/hooks/useSettingsApply";
import { useSettingsInit } from "./shared/hooks/useSettingsInit";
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
import { useNativeFileDrop } from "./shared/hooks/useNativeFileDrop";
import { usePlatformCapabilities } from "./shared/hooks/usePlatformCapabilities";
import { useToastListener } from "./shared/hooks/useToastListener";
import { usePasteQueue } from "./shared/hooks/usePasteQueue";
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
import { useListSelectionReset } from "./shared/hooks/useListSelectionReset";
import { useSearchFetchTrigger } from "./shared/hooks/useSearchFetchTrigger";
import { useScrollToSelection } from "./shared/hooks/useScrollToSelection";
import { useClipboardItemRenderer } from "./shared/hooks/useClipboardItemRenderer";
import { useOverlays } from "./shared/hooks/useOverlays";
import { applyHistoryUpdate } from "./shared/lib/historyInsert";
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

const App = () => {
  const privacyState = usePrivacySession();
  const { foregroundClipboard } = usePlatformCapabilities();
  const [clipboardImportAvailable, setClipboardImportAvailable] = useState(false);
  const [importingClipboard, setImportingClipboard] = useState(false);
  const [clipboardImportNotice, setClipboardImportNotice] = useState<string | null>(null);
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
    setPrivacyProtectionCustomRules,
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
  const [qrEntry, setQrEntry] = useState<ClipboardEntry | null>(null);
  const PAGE_SIZE = HISTORY_PAGE_SIZE;
  const { fetchHistory, loadMoreHistory, appliedSearch } = useHistoryFetch({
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
  const importClipboard = async () => {
    const snapshot = privacyState.snapshot;
    if (!snapshot || snapshot.session.active || importingClipboard) return;
    setImportingClipboard(true);
    setClipboardImportNotice(null);
    try {
      const stored = await invoke<boolean>("import_foreground_clipboard", { expectedPrivacyEpoch: snapshot.privacy_epoch });
      setClipboardImportNotice(stored ? "wayland_import_clipboard_saved" : "wayland_import_clipboard_empty");
    } catch (error) {
      setClipboardImportNotice(String(error) === "SensitiveAccessDenied" ? "wayland_import_clipboard_protected" : "wayland_import_clipboard_failed");
    } finally {
      setImportingClipboard(false);
    }
  };
  useEffect(() => subscribePrivacyInvalidation((scope) => {
    setHistory(previous => scope === "all" ? [] : previous.map(item => isSensitiveEntry(item) ? concealSensitiveEntry(item) : item));
    setRevealedIds(new Set());
    setQrEntry(entry => scope === "all" || (entry && isSensitiveEntry(entry)) ? null : entry);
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
  useNativeFileDrop(
    error => pushToast(t("common_error") + " · " + String(error)),
    () => setClipboardImportNotice("native_drop_saved"),
  );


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
    setPrivacyProtectionCustomRules,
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
      if (active) void client.initializeUpdates(appSettings);
    });
    return () => { active = false; };
  }, [settingsLoaded, appSettings]);

  useEffect(() => {
    if (import.meta.env.MODE === "mygo" && !settingsLoaded) return;
    const unlisten = listen("focus-search-input", () => {
      setShowSettings(false);
      setShowTagManager(false);
      setShowEmojiPanel(false);
      setShowSearchBox(true);
      setSearchIsFocused(true);
      setSearchFocusRequested(true);
    });

    return () => {
      unlisten.then((off) => off());
    };
  }, [
    settingsLoaded,
    setShowSettings,
    setShowTagManager,
    setShowEmojiPanel,
    setShowSearchBox,
    setSearchIsFocused,
    searchInputRef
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

  // Writing a setting that already holds that value is a no-op on disk, but it
  // used to cost a round trip every time. The six effects in useSettingsSync
  // write every value they just read the moment settings finish loading, so a
  // cold start paid that several times over. The map is read through a ref so
  // these two callbacks keep their identity: both are listed in the dependency
  // arrays of the search and tag-manager triggers, and a callback that moved
  // whenever a setting changed would re-run those instead.
  const appSettingsRef = useRef(appSettings);
  appSettingsRef.current = appSettings;
  const backgroundSaveQueue = useRef<Promise<void>>(Promise.resolve());
  const backgroundSaveGeneration = useRef(0);
  const sourceExclusionsSaveQueue = useRef<Promise<boolean>>(Promise.resolve(true));

  const saveAppSetting = useCallback(async (type: string, path: string) => {
    const key = `app.${type}`;
    const writeAccess = captureSettingsAccess();
    if (type === "excluded_source_apps") {
      const request = sourceExclusionsSaveQueue.current.then(async () => {
        try {
          await desktopSettings.save({ key, value: path }, writeAccess);
          setAppSettings(prev => ({ ...prev, [key]: path }));
          return true;
        } catch {
          pushToast(t("privacy_action_failed"));
          return false;
        }
      });
      sourceExclusionsSaveQueue.current = request;
      return request;
    }
    if (appSettingsRef.current[key] === path) return;
    if (["quick_paste_enabled", "quick_paste_layout", "quick_paste_full_sectors", "quick_paste_half_sectors", "screenshot_enabled", "quick_paste_hotkey", "screenshot_hotkey",
      "screenshot_full_hotkey", "delete_after_paste", "move_to_top_after_paste"].includes(type)) {
      try {
        await desktopSettings.save({ key, value: path }, writeAccess);
        setAppSettings(prev => ({ ...prev, [key]: path }));
        return true;
      } catch (error) {
        pushToast(t("common_error") + " · " + String(error));
        return false;
      }
    }
    if (["text", "rich_text", "image", "video", "code", "url"].includes(type)) {
      try {
        await desktopSettings.save({ key, value: path }, writeAccess);
        setAppSettings(prev => ({ ...prev, [key]: path }));
      } catch (error) {
        pushToast(t("common_error") + " · " + String(error));
      }
      return;
    }
    const backgroundGeneration = type === "custom_background" ? ++backgroundSaveGeneration.current : 0;
    if (type === "custom_background") {
      appSettingsRef.current = { ...appSettingsRef.current, [key]: path };
    }
    setAppSettings(prev => ({ ...prev, [key]: path }));

    // Sync theme-related settings to localStorage for instant startup (prevents flash)
    try {
      if (type === 'theme') localStorage.setItem('dezirclip_theme', path);
      if (type === 'color_mode') localStorage.setItem('dezirclip_color_mode', path);
      if (type === 'compact_mode') localStorage.setItem('dezirclip_compact_mode', path);
    } catch (e) {
      // Ignore localStorage errors
    }

    try {
      if (type === "custom_background") {
        const request = backgroundSaveQueue.current.then(() => desktopSettings.save({ key, value: path }, writeAccess));
        backgroundSaveQueue.current = request.catch(() => undefined);
        await request;
        if (import.meta.env.MODE === "mygo") await emit("custom-background-changed", path);
      } else {
        await desktopSettings.save({ key, value: path }, writeAccess);
      }
    } catch (err) {
      console.error("保存设置失败", err);
      if (type === "custom_background") {
        pushToast(t("custom_background_save_failed"));
        if (backgroundGeneration !== backgroundSaveGeneration.current) return;
        let persisted = "";
        try {
          const settings = await desktopSettings.read();
          persisted = settings[key] || "";
        } catch (readError) { console.error("Failed to reload saved background", readError); }
        if (backgroundGeneration !== backgroundSaveGeneration.current) return;
        appSettingsRef.current = { ...appSettingsRef.current, [key]: persisted };
        setAppSettings(prev => ({ ...prev, [key]: persisted }));
        setCustomBackground(persisted);
      }
    }
  }, [setAppSettings, setCustomBackground, pushToast, t]);

  const saveSetting = useCallback((key: string, val: string) => {
    if (appSettingsRef.current[key] === val) return;
    desktopSettings.save({ key, value: val }, captureSettingsAccess()).catch(console.error);
  }, []);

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
  useNavigationSync({ showSettings, showTagManager: effectiveShowTagManager, showEmojiPanel: effectiveShowEmojiPanel, searchTagPickerOpen });

  const { copyToClipboard, openContent, deleteEntry, togglePin, handleUpdateTags } =
    useClipboardActions({
      t,
      isWindowPinned,
      pushToast,
      deleteAfterPaste,
      setSearch,
      setHistory,
      virtualListRef
    });

  const { clearHistory, handleResetSettings } = useAppActions({
    t,
    openConfirm,
    closeConfirm,
    pushToast,
    fetchHistory
  });

  const effectiveHasMore = hasMore && filteredHistory.length >= PAGE_SIZE;

  const { pinnedItems, unpinnedItems, handlePinnedReorder } = usePinnedSort({
    filteredHistory,
    history,
    setHistory
  });

  useListSelectionReset({ filteredHistory, setSelectedIndex });

  useSearchFetchTrigger({ debouncedSearch, isComposing, typeFilter, fetchHistory });

  useScrollToSelection({
    filteredHistory,
    selectedIndex,
    isKeyboardMode,
    virtualListRef
  });

  const copyFromKeyboard = useCallback((id: number, content: string, contentType: string,
    pasteWithFormat = false, pasteImageAsBase64 = false) => {
    if (!searchResultsReady) return Promise.resolve();
    const entry = filteredHistory.find(item => item.id === id);
    const access = beginPrivacyAccess();
    const epoch = entry && isSensitiveEntry(entry) ? privacyRevealEpoch(entry) : undefined;
    if (!entry || !access || (isSensitiveEntry(entry) && (!revealedIds.has(id) || epoch === null))) {
      pushToast(t("privacy_reveal_first"));
      return Promise.resolve();
    }
    return copyToClipboard(id, content, contentType, pasteWithFormat, pasteImageAsBase64, epoch ?? undefined, undefined, entry.host_instance_id);
  }, [searchResultsReady, filteredHistory, revealedIds, copyToClipboard, pushToast, t]);

  useKeyboardNavigation({
    filteredHistory,
    selectedIndex,
    setSelectedIndex,
    isKeyboardMode,
    setIsKeyboardMode,
    showSettings,
    showTagManager: effectiveShowTagManager,
    chatMode: false,
    searchTagPickerOpen,
    searchResultsReady,
    editingTagsId,
    arrowKeySelection,
    richPasteHotkey,
    searchInputRef,
    copyToClipboard: copyFromKeyboard,
    setSearch
  });


  const handleQRCode = useCallback((item: ClipboardEntry) => {
    setQrEntry(item);
  }, []);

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
      && !effectiveShowEmojiPanel && !searchTagPickerOpen && searchResultsReady,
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
    onQRCode: handleQRCode,
    onTransformError: handleTransformError,
    onTransformSuccess: handleTransformSuccess
  });

  // Subscribes to the sequential-paste queue so the settings row can show how
  // many items are waiting and empty it. Called here rather than inside the
  // settings panel because the empty-queue signal has to reach the user even
  // when the settings page is closed.
  const { pasteQueueCount, clearPasteQueue } = usePasteQueue({ t, pushToast });

  const settingsPanelProps = useSettingsPanelProps({
    t,
    theme,
    language,
    colorMode,
    pasteQueueCount,
    clearPasteQueue,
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
    saveSetting,
    filteredHistory,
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
          <button type="button" className="btn-icon settings-action" disabled={importingClipboard || privacyState.pending}
            onClick={() => void importClipboard()}>{t("wayland_import_clipboard")}</button>
          <span role="status">{clipboardImportNotice ? t(clipboardImportNotice) : ""}</span>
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

      {qrEntry && (
        <QrCodeDialog
          entry={qrEntry}
          onClose={() => setQrEntry(null)}
        />
      )}

    </div >
    </PreviewOpacityContext>
  );
}

export default App;
