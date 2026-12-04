import { useEffect, useRef } from "react";
import { invoke } from "../lib/desktopInvoke";
import { getCurrentWindow } from "../lib/desktopWindow";
import { hideCompactPreviewGlobal } from "../../features/clipboard/components/compactPreviewController";
import { historyContextMenuOpen, subscribeHistoryContextMenu } from "../../features/clipboard/components/historyContextMenuSession";

interface UseNavigationSyncOptions {
  showSettings: boolean;
  showTagManager: boolean;
  showEmojiPanel: boolean;
  searchTagPickerOpen: boolean;
  dialogOpen: boolean;
  isKeyboardMode: boolean;
}

export const useNavigationSync = ({
  showSettings,
  showTagManager,
  showEmojiPanel,
  searchTagPickerOpen,
  dialogOpen,
  isKeyboardMode,
}: UseNavigationSyncOptions) => {
  const keyboardMode = useRef(isKeyboardMode);
  keyboardMode.current = isKeyboardMode;
  const menuSuppressed = useRef(false);
  useEffect(() => {
    void hideCompactPreviewGlobal();
    // MyGo focuses the WebView; its DOM keyboard handler owns navigation.
    if (import.meta.env.MODE === "mygo") return;
    const shouldDisableNavigation = showSettings || showTagManager || showEmojiPanel || searchTagPickerOpen || dialogOpen;
    let revision = 0;
    const synchronize = async () => {
      const request = ++revision;
      const menuOpen = historyContextMenuOpen();
      if (menuOpen) menuSuppressed.current = true;
      const visible = (shouldDisableNavigation || menuOpen) ? false
        : await getCurrentWindow().isVisible().catch(() => false);
      if (request !== revision) return;
      await invoke("set_navigation_enabled", { enabled: visible });
      if (visible && request === revision && menuSuppressed.current) {
        menuSuppressed.current = false;
        await invoke("set_navigation_mode", { active: keyboardMode.current });
      }
    };
    const sync = () => { void synchronize().catch(console.error); };
    const unsubscribe = subscribeHistoryContextMenu(sync);
    sync();
    return () => { revision++; unsubscribe(); };
  }, [showSettings, showTagManager, showEmojiPanel, searchTagPickerOpen, dialogOpen]);
};
