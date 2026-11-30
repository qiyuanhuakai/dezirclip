import { lazy, useEffect, useState } from "react";
import Header, { type AppHeaderProps as HeaderProps } from "@deziro/ui-react/components/AppHeader";
import { usePlatformCapabilities } from "../../../shared/hooks/usePlatformCapabilities";
import { invoke } from "../../../shared/lib/desktopInvoke";
import { getClipboardTypeName } from "../../../shared/lib/clipboardTypeName";

const TagFilterPicker = lazy(() => import("../../tag/components/TagFilterPicker"));
const contentTypeIds = ["text", "image", "file", "url", "code", "video", "rich_text"];
const dragAttributes = { "data-tauri-drag-region": true };
const managedDragAttributes = { "data-wayland-main-drag": true };
const activate = () => { void invoke("activate_window_focus").catch(console.error); };
const hide = () => { void invoke("hide_window_cmd").catch(console.error); };

type AppHeaderProps = Omit<HeaderProps, "desktopInteractions" | "pending" | "failed" | "onPinChange" |
  "onActivate" | "onHide" | "contentTypes" | "renderTagFilter" | "dragAttributes"> & {
  setIsWindowPinned: (pinned: boolean) => void;
  allTags: string[];
  tagColors?: Record<string, string>;
  theme: string;
};

export default function AppHeader({ setIsWindowPinned, allTags, tagColors = {}, theme, ...props }: AppHeaderProps) {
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
    let press: { id: number; x: number; y: number } | undefined;
    const down = (event: PointerEvent) => {
      if (event.button !== 0 || !(event.target instanceof Element)) return;
      const handle = event.target.closest("[data-wayland-main-drag]");
      if (!handle || event.target.closest("button,input,textarea,select,a,[contenteditable=true]")) return;
      event.preventDefault();
      handle.setPointerCapture(event.pointerId);
      press = { id: event.pointerId, x: event.clientX, y: event.clientY };
    };
    const stop = (event: PointerEvent) => {
      if (!press || event.pointerId !== press.id) return;
      const dx = event.clientX - press.x;
      const dy = event.clientY - press.y;
      press = undefined;
      if (event.type === "pointerup" && Math.hypot(dx, dy) >= 4) {
        void invoke("move_wayland_main", { dx, dy }).catch(console.error);
      }
    };
    window.addEventListener("pointerdown", down, true);
    window.addEventListener("pointerup", stop, true);
    window.addEventListener("pointercancel", stop, true);
    return () => {
      window.removeEventListener("pointerdown", down, true);
      window.removeEventListener("pointerup", stop, true);
      window.removeEventListener("pointercancel", stop, true);
    };
  }, [managedDrag]);
  return <Header {...props}
    t={key => props.t(nativeWayland && key === "pin" ? (props.isWindowPinned ? "unpin" : "wayland_keep_window_visible") : key)}
    desktopInteractions={desktopInteractions || nativeWayland} pending={pending} failed={failed}
    dragAttributes={managedDrag ? managedDragAttributes : dragAttributes} onActivate={activate} onHide={hide}
    onPinChange={pinned => { void invoke("set_window_pinned", { pinned }).then(() => setIsWindowPinned(pinned)).catch(console.error); }}
    contentTypes={contentTypeIds.map(id => ({ id, label: getClipboardTypeName(id, props.t) }))}
    renderTagFilter={picker => <TagFilterPicker {...picker} tags={allTags} colors={tagColors} theme={theme} t={props.t} />} />;
}
