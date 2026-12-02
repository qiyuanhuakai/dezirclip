import { useEffect } from "react";
import { invoke } from "../lib/desktopInvoke";
import { getCurrentWindow } from "../lib/desktopWindow";
import { hideCompactPreviewGlobal } from "../../features/clipboard/components/compactPreviewController";

interface UseNavigationSyncOptions {
  showSettings: boolean;
  showTagManager: boolean;
  showEmojiPanel: boolean;
  searchTagPickerOpen: boolean;
  dialogOpen: boolean;
}

export const useNavigationSync = ({
  showSettings,
  showTagManager,
  showEmojiPanel,
  searchTagPickerOpen,
  dialogOpen
}: UseNavigationSyncOptions) => {
  useEffect(() => {
    void hideCompactPreviewGlobal();
    // MyGo focuses the WebView; its DOM keyboard handler owns navigation.
    if (import.meta.env.MODE === "mygo") return;
    const shouldDisableNavigation = showSettings || showTagManager || showEmojiPanel || searchTagPickerOpen || dialogOpen;
    if (shouldDisableNavigation) {
      invoke("set_navigation_enabled", { enabled: false }).catch(console.error);
      return;
    }

    // Only enable global navigation when the window is actually visible.
    let disposed = false;
    getCurrentWindow()
      .isVisible()
      .then((visible) => {
        if (disposed) return;
        invoke("set_navigation_enabled", { enabled: visible }).catch(console.error);
      })
      .catch(() => {
        if (disposed) return;
        invoke("set_navigation_enabled", { enabled: false }).catch(console.error);
      });
    return () => { disposed = true; };
  }, [showSettings, showTagManager, showEmojiPanel, searchTagPickerOpen, dialogOpen]);
};
