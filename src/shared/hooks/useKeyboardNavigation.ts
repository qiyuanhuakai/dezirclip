import { useEffect, useRef } from "react";
import { invoke } from "../lib/desktopInvoke";
import { nativeFileDragActive } from "../lib/nativeFileDrag";
import { listen } from "@tauri-apps/api/event";
import { getCurrentWindow } from "../lib/desktopWindow";
import type { RefObject } from "react";
import { matchesHotkey } from "./useHotkeyMatching";
import { useWindowVisibility } from "./useWindowVisibility";
import { arrowSelectionStep } from "../lib/arrowSelection";
import type { ArrowKey } from "../lib/arrowSelection";
import type { ClipboardEntry } from "../types";
import { historyContextMenuOpen } from "../../features/clipboard/components/historyContextMenuSession";

const historyActionSelector = [
  ".deziro-item-card-actions > .history-card-action",
  ".history-item .item-actions > button",
  ".history-ocr-trigger",
  ".history-item .ocr-text-toggle",
].join(", ");

interface UseKeyboardNavigationOptions {
  filteredHistory: ClipboardEntry[];
  selectedIndex: number;
  setSelectedIndex: (val: number | ((prev: number) => number)) => void;
  isKeyboardMode: boolean;
  setIsKeyboardMode: (val: boolean | ((prev: boolean) => boolean)) => void;
  showSettings: boolean;
  showTagManager: boolean;
  searchTagPickerOpen: boolean;
  searchResultsReady: boolean;
  isComposing: boolean;
  dialogOpen: boolean;
  editingTagsId: number | null;
  arrowKeySelection: boolean;
  richPasteHotkey: string;
  searchInputRef: RefObject<HTMLInputElement | null>;
  copyToClipboard: (item: ClipboardEntry, pasteWithFormat?: boolean) => Promise<void>;
  setSearch: (val: string) => void;
}

export const useKeyboardNavigation = ({
  filteredHistory,
  selectedIndex,
  setSelectedIndex,
  isKeyboardMode,
  setIsKeyboardMode,
  showSettings,
  showTagManager,
  searchTagPickerOpen,
  searchResultsReady,
  isComposing,
  dialogOpen,
  editingTagsId,
  arrowKeySelection,
  richPasteHotkey,
  searchInputRef,
  copyToClipboard,
  setSearch
}: UseKeyboardNavigationOptions) => {
  const filteredHistoryRef = useRef(filteredHistory);
  const selectedIndexRef = useRef(selectedIndex);
  const isKeyboardModeRef = useRef(isKeyboardMode);
  const isWindowVisibleRef = useWindowVisibility();
  const showSettingsRef = useRef(showSettings);
  const showTagManagerRef = useRef(showTagManager);
  const searchTagPickerOpenRef = useRef(searchTagPickerOpen);
  const searchResultsReadyRef = useRef(searchResultsReady);
  searchResultsReadyRef.current = searchResultsReady;
  const isComposingRef = useRef(isComposing);
  isComposingRef.current = isComposing;
  const dialogOpenRef = useRef(dialogOpen);
  const editingTagsIdRef = useRef(editingTagsId);
  const arrowKeySelectionRef = useRef(arrowKeySelection);
  const copyToClipboardRef = useRef(copyToClipboard);
  const richPasteHotkeyRef = useRef(richPasteHotkey);

  useEffect(() => { filteredHistoryRef.current = filteredHistory; }, [filteredHistory]);
  useEffect(() => { selectedIndexRef.current = selectedIndex; }, [selectedIndex]);
  useEffect(() => { isKeyboardModeRef.current = isKeyboardMode; }, [isKeyboardMode]);
  useEffect(() => { showSettingsRef.current = showSettings; }, [showSettings]);
  useEffect(() => { showTagManagerRef.current = showTagManager; }, [showTagManager]);
  useEffect(() => {
    searchTagPickerOpenRef.current = searchTagPickerOpen;
    if (searchTagPickerOpen) setIsKeyboardMode(false);
  }, [searchTagPickerOpen, setIsKeyboardMode]);
  useEffect(() => {
    if (!searchResultsReady) setIsKeyboardMode(false);
  }, [searchResultsReady, setIsKeyboardMode]);
  useEffect(() => { dialogOpenRef.current = dialogOpen; }, [dialogOpen]);
  useEffect(() => { editingTagsIdRef.current = editingTagsId; }, [editingTagsId]);
  useEffect(() => { arrowKeySelectionRef.current = arrowKeySelection; }, [arrowKeySelection]);
  useEffect(() => { copyToClipboardRef.current = copyToClipboard; }, [copyToClipboard]);
  useEffect(() => { richPasteHotkeyRef.current = richPasteHotkey; }, [richPasteHotkey]);
  useEffect(() => {
    if (import.meta.env.MODE === "mygo") return;
    invoke("set_navigation_mode", { active: isKeyboardMode }).catch(console.error);
  }, [isKeyboardMode]);

  useEffect(() => {
    let isPastingLocal = false;

    const handleKeyDown = async (e: KeyboardEvent) => {
      if (!isWindowVisibleRef.current || historyContextMenuOpen()) return;
      if (e.isComposing || e.keyCode === 229 || isComposingRef.current) return;
      if (e.target instanceof Element && e.target.closest("dialog[open]")) return;
      if (e.key !== "Escape" && e.target instanceof Element && e.target.closest('[role="tablist"], [role="tabpanel"]')) return;
      if (searchTagPickerOpenRef.current) return;
      if (e.key === "Enter" && e.target instanceof Element && e.target.matches(historyActionSelector) &&
          !matchesHotkey(e, richPasteHotkeyRef.current)) return;
      if (isPastingLocal) {
        e.preventDefault();
        e.stopPropagation();
        return;
      }

      if (
        showSettingsRef.current ||
        showTagManagerRef.current ||
        dialogOpenRef.current ||
        editingTagsIdRef.current !== null
      ) {
        return;
      }

      const target = e.target as HTMLElement;
      const tagName = target.tagName;
      const isSearchInput = target === searchInputRef.current;
      const isAnyInput = tagName === "INPUT" || tagName === "TEXTAREA";
      const isEditable = isAnyInput || target.isContentEditable === true;

      if (e.key === "Escape") {
          e.preventDefault();
          if (nativeFileDragActive()) {
              e.stopPropagation();
              return;
          }
          if (isEditable) {
              searchInputRef.current?.blur();
          } else {
              const isClipboardAtTop = !isKeyboardModeRef.current || selectedIndexRef.current <= 0;
              if (isClipboardAtTop) {
                invoke("hide_window_cmd");
              } else {
                setIsKeyboardMode(true);
                setSelectedIndex(0);
              }
          }
          return;
      }

      if (!searchResultsReadyRef.current) {
        if (["Enter", "ArrowDown", "ArrowUp"].includes(e.key) || matchesHotkey(e, richPasteHotkeyRef.current)) {
          e.preventDefault();
          e.stopPropagation();
        }
        return;
      }

      if (isEditable) {
          if (e.key === "Enter" && isSearchInput) {
              // Fall through
          } else {
              if (!arrowKeySelectionRef.current) return;
              if (!isSearchInput) return;
          }
      }

      if (arrowKeySelectionRef.current && (e.key === "ArrowDown" || e.key === "ArrowUp")) {
        e.preventDefault();
        e.stopPropagation();
        if (target.matches(historyActionSelector)) target.blur();
        const key: ArrowKey = e.key;

        // Both setters are called from the handler rather than from inside an
        // updater. An update dispatched while React is running an updater cannot
        // join the batch that is already in flight, so it commits as a second
        // pass over the whole tree -- and at key-repeat rate that doubled the
        // work of holding an arrow key down.
        if (!isKeyboardModeRef.current) {
          setIsKeyboardMode(true);
          setSelectedIndex(0);
          return;
        }

        const total = filteredHistoryRef.current.length;
        setSelectedIndex((s) => arrowSelectionStep(key, s, total));
        return;
      }

      const matchesRichHotkey = matchesHotkey(e, richPasteHotkeyRef.current);
      const shouldHandleEnter = e.key === "Enter" && isKeyboardModeRef.current;
      if (shouldHandleEnter || matchesRichHotkey) {
        const isRich = matchesRichHotkey;
        e.preventDefault();
        e.stopPropagation();

        const currentIndex = selectedIndexRef.current;
        const currentHistory = filteredHistoryRef.current;

        if (currentIndex >= 0 && currentIndex < currentHistory.length) {
          isPastingLocal = true;
          const item = currentHistory[currentIndex];

          setIsKeyboardMode(false);
          setSelectedIndex(0);

          if (copyToClipboardRef.current) {
            await copyToClipboardRef.current(item, isRich);
          }

          setTimeout(() => {
            isPastingLocal = false;
          }, 500);
        }
        return;
      }
    };

    const handleInteraction = () => {
      if (!historyContextMenuOpen()) setIsKeyboardMode(false);
    };
    const handleFocus = (event: FocusEvent) => {
      if (event.target instanceof Element && event.target.matches(historyActionSelector)) {
        isKeyboardModeRef.current = false;
        setIsKeyboardMode(false);
      }
    };

    window.addEventListener("keydown", handleKeyDown, true);
    window.addEventListener("mousedown", handleInteraction);
    window.addEventListener("focusin", handleFocus);

    return () => {
      window.removeEventListener("keydown", handleKeyDown, true);
      window.removeEventListener("mousedown", handleInteraction);
      window.removeEventListener("focusin", handleFocus);
    };
  }, [searchInputRef, setIsKeyboardMode, setSelectedIndex]);

  useEffect(() => {
    if (import.meta.env.MODE === "mygo") return;
    const unlisten = listen<string>("navigation-action", async (event) => {
      try {
        const isVisible = await getCurrentWindow().isVisible();
        if (!isVisible) return;
      } catch (err) {
        console.warn("Failed to check window visibility:", err);
      }

      if (isComposingRef.current || historyContextMenuOpen() || showSettings || showTagManager || searchTagPickerOpenRef.current || dialogOpen || editingTagsId !== null ||
          document.activeElement?.closest('dialog[open], [role="tablist"], [role="tabpanel"]')) return;

      const action = event.payload;
      if (action !== "escape" && !searchResultsReadyRef.current) return;
      const history = filteredHistoryRef.current;
      const currentIndex = selectedIndexRef.current;
      const isNavMode = isKeyboardModeRef.current;

      if ((action === "up" || action === "down") && !arrowKeySelection) {
        return;
      }
      const activeElement = document.activeElement;
      if (activeElement instanceof HTMLElement && activeElement.matches(historyActionSelector)) {
        if (action === "enter") return;
        if (action === "up" || action === "down") activeElement.blur();
      }

      if (action === "up") {
        if (!isNavMode) {
          setIsKeyboardMode(true);
          setSelectedIndex(0);
        } else {
          setSelectedIndex((prev) => arrowSelectionStep("ArrowUp", prev, history.length));
        }
      } else if (action === "down") {
        if (!isNavMode) {
          setIsKeyboardMode(true);
          setSelectedIndex(0);
        } else {
          setSelectedIndex((prev) => arrowSelectionStep("ArrowDown", prev, history.length));
        }
      } else if (action === "enter") {
        if (!isNavMode) return;
        if (currentIndex >= 0 && currentIndex < history.length) {
          const item = history[currentIndex];
          void copyToClipboardRef.current(item);
        }
      } else if (action === "escape") {
        setSearch("");
        setIsKeyboardMode(false);
      }
    });

    return () => { unlisten.then(f => f()); };
  }, [
    arrowKeySelection,
    dialogOpen,
    editingTagsId,
    setIsKeyboardMode,
    setSearch,
    setSelectedIndex,
    showSettings,
    showTagManager
  ]);
};


