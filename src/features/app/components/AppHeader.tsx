import { lazy, startTransition, useEffect, useRef, useState } from "react";
import { ClipboardSearch, type ClipboardSearchProps } from "@deziro/ui-react/components/ClipboardSearch";
import { Header } from "@deziro/ui-react/patterns";
import { AnimatePresence, motion } from "framer-motion";
import { ChevronLeft, Pin, PinOff, Settings as SettingsIcon, Smile, Tag, Trash2, X } from "lucide-react";
import { usePlatformCapabilities } from "../../../shared/hooks/usePlatformCapabilities";
import { invoke } from "../../../shared/lib/desktopInvoke";
import { getClipboardTypeName } from "../../../shared/lib/clipboardTypeName";
import { isDragHandleTarget } from "../../../shared/lib/dragDegradation";

const TagFilterPicker = lazy(() => import("../../tag/components/TagFilterPicker"));
const contentTypeIds = ["text", "image", "file", "url", "code", "video", "rich_text"];
const dragAttributes = { "data-tauri-drag-region": "deep" };
const managedDragAttributes = { "data-wayland-main-drag": true };
const activate = () => { void invoke("activate_window_focus").catch(console.error); };
const hide = () => { void invoke("hide_window_cmd").catch(console.error); };

type AppHeaderProps = Omit<ClipboardSearchProps, "onActivate" | "contentTypes" | "renderTagFilter"> & {
  showSettings: boolean;
  setShowSettings: (visible: boolean) => void;
  showTagManager: boolean;
  setShowTagManager: (visible: boolean) => void;
  tagManagerEnabled: boolean;
  showEmojiPanel: boolean;
  setShowEmojiPanel: (visible: boolean) => void;
  emojiPanelEnabled: boolean;
  isWindowPinned: boolean;
  setIsWindowPinned: (pinned: boolean) => void;
  clearHistory: () => void;
  showSearchBox: boolean;
  allTags: string[];
  tagColors?: Record<string, string>;
  theme: string;
};

export default function AppHeader({
  showSettings, setShowSettings, showTagManager, setShowTagManager, tagManagerEnabled,
  showEmojiPanel, setShowEmojiPanel, emojiPanelEnabled, isWindowPinned, setIsWindowPinned,
  clearHistory, showSearchBox, allTags, tagColors = {}, theme, ...searchProps
}: AppHeaderProps) {
  const { report, desktopInteractions, pending, failed } = usePlatformCapabilities();
  const nativeWayland = report?.native_wayland === true;
  const [managedDrag, setManagedDrag] = useState(false);
  useEffect(() => {
    if (!nativeWayland) return;
    let active = true;
    void invoke<boolean>("main_uses_layer_shell").then(value => {
      if (active) setManagedDrag(value);
    }, () => undefined);
    return () => { active = false; };
  }, [nativeWayland]);
  useEffect(() => {
    if (!managedDrag) return;
    let press: { id: number; x: number; y: number; ticket: Promise<number | null> } | undefined;
    const down = (event: PointerEvent) => {
      if (press || event.button !== 0 || !isDragHandleTarget(event.target)) return;
      const handle = event.target.closest("[data-wayland-main-drag]");
      if (!handle) return;
      event.preventDefault();
      handle.setPointerCapture(event.pointerId);
      const { pointerId: id, clientX: x, clientY: y } = event;
      const ticket = event.pointerType === "mouse"
        ? invoke<number | null>("start_wayland_main_drag", { x, y }).catch(() => null)
        : Promise.resolve(null);
      press = { id, x, y, ticket };
    };
    const complete = (point: { x: number; y: number } | null) => {
      const current = press;
      press = undefined;
      if (!current) return;
      void current.ticket.then(async ticket => {
        if (ticket !== null && await invoke<boolean>("finish_wayland_main_drag", { ticket, cancelled: !point })) return;
        if (!point) return;
        const dx = point.x - current.x;
        const dy = point.y - current.y;
        if (Math.hypot(dx, dy) >= 4) await invoke("move_wayland_main", { dx, dy });
      }).catch(console.error);
    };
    const stop = (event: PointerEvent) => {
      if (event.pointerId === press?.id) {
        complete(event.type === "pointerup" ? { x: event.clientX, y: event.clientY } : null);
      }
    };
    const cancel = () => complete(null);
    window.addEventListener("pointerdown", down, true);
    window.addEventListener("pointerup", stop, true);
    window.addEventListener("pointercancel", stop, true);
    window.addEventListener("lostpointercapture", stop, true);
    window.addEventListener("blur", cancel);
    return () => {
      window.removeEventListener("pointerdown", down, true);
      window.removeEventListener("pointerup", stop, true);
      window.removeEventListener("pointercancel", stop, true);
      window.removeEventListener("lostpointercapture", stop, true);
      window.removeEventListener("blur", cancel);
      cancel();
    };
  }, [managedDrag]);
  const { t, search, setIsComposing, setShowTagFilter, setSearchIsFocused } = searchProps;
  const dragRegion = managedDrag ? managedDragAttributes : dragAttributes;
  const canPin = desktopInteractions || nativeWayland;
  const pinLabel = nativeWayland
    ? (isWindowPinned ? "unpin" : "wayland_keep_window_visible")
    : "pin";
  const changePin = () => {
    const pinned = !isWindowPinned;
    void invoke("set_window_pinned", { pinned }).then(() => setIsWindowPinned(pinned)).catch(console.error);
  };
  const panelOnTop = showSettings || showTagManager || showEmojiPanel;
  const openPanel = (panel: "settings" | "tags" | "emoji") => startTransition(() => {
    setShowSettings(panel === "settings");
    setShowTagManager(panel === "tags");
    setShowEmojiPanel(panel === "emoji");
  });
  const closePanel = () => {
    if (showEmojiPanel) setShowEmojiPanel(false);
    else if (showTagManager) setShowTagManager(false);
    else setShowSettings(false);
  };
  useEffect(() => {
    if (panelOnTop) {
      setIsComposing(false);
      setShowTagFilter(false);
      setSearchIsFocused(false);
    }
  }, [panelOnTop, setIsComposing, setShowTagFilter, setSearchIsFocused]);
  const searchBoxVisible = showSearchBox || search.trim().length > 0;
  // Restoring search after a page closes should not replay its height animation.
  const visibleBeforePanel = useRef(searchBoxVisible);
  useEffect(() => {
    if (!panelOnTop) visibleBeforePanel.current = searchBoxVisible;
  }, [searchBoxVisible, panelOnTop]);
  const revealSearchBox = searchBoxVisible && !visibleBeforePanel.current;

  const heading = showEmojiPanel
    ? (t("emoji_panel") || "表情包")
    : showTagManager && tagManagerEnabled
      ? (t("tag_manager") || "标签管理")
      : showSettings ? t("settings") : t("app_name");
  const pinTitle = canPin ? pinLabel : pending ? "platform_capabilities_checking"
    : failed ? "platform_capabilities_unavailable" : "wayland_interaction_unavailable";

  return (
    <Header {...dragRegion} rowAttributes={dragRegion} heading={heading}
      leading={panelOnTop && (
        <button className="btn-icon" aria-label={t("common_close")} onClick={closePanel}>
          <ChevronLeft size={18} />
        </button>
      )}
      actions={<>
        <button
          className={`btn-icon btn-icon-scalable btn-icon-size-header ${isWindowPinned ? "active" : ""}`}
          disabled={!canPin}
          title={t(pinTitle)}
          onClick={changePin}
        >
          {isWindowPinned ? <PinOff size={16} /> : <Pin size={16} />}
        </button>
        {!panelOnTop && (
          <>
            <button className="btn-icon btn-icon-scalable btn-icon-size-header" title={t("clear_history")} onClick={clearHistory}>
              <Trash2 size={16} />
            </button>
            {tagManagerEnabled && (
              <button className="btn-icon btn-icon-scalable btn-icon-size-header" title={t("tag_manager") || "标签管理"}
                onClick={() => openPanel("tags")}>
                <Tag size={16} />
              </button>
            )}
            {emojiPanelEnabled && (
              <button className="btn-icon btn-icon-scalable btn-icon-size-header" title={t("emoji_panel") || "表情包"}
                onClick={() => openPanel("emoji")}>
                <Smile size={16} />
              </button>
            )}
            <button className="btn-icon btn-icon-scalable btn-icon-size-header" title={t("settings")}
              onClick={() => openPanel("settings")}>
              <SettingsIcon size={16} />
            </button>
          </>
        )}
        <button className="btn-icon btn-icon-scalable btn-icon-size-header" title={t("hide")} onClick={hide}>
          <X size={16} />
        </button>
      </>}>
      {!panelOnTop && (
        <AnimatePresence>
          {searchBoxVisible && (
            <motion.div
              initial={revealSearchBox ? { height: 0, opacity: 0, overflow: "hidden" } : false}
              animate={{ height: "auto", opacity: 1, transitionEnd: { overflow: "visible" } }}
              exit={{ height: 0, opacity: 0, overflow: "hidden" }}
              transition={{ duration: 0.2, ease: "circOut" }}
              style={{ flexShrink: 0 }}
            >
              <ClipboardSearch {...searchProps}
                onActivate={activate}
                contentTypes={contentTypeIds.map(id => ({ id, label: getClipboardTypeName(id, t) }))}
                renderTagFilter={picker => <TagFilterPicker {...picker} tags={allTags} colors={tagColors} theme={theme} t={t} />} />
            </motion.div>
          )}
        </AnimatePresence>
      )}
    </Header>
  );
}
