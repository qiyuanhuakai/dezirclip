import { lazy, useEffect, useState } from "react";
import Header, { type AppHeaderProps as HeaderProps } from "@deziro/ui-react/components/AppHeader";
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
  return <Header {...props}
    t={key => props.t(nativeWayland && key === "pin" ? (props.isWindowPinned ? "unpin" : "wayland_keep_window_visible") : key)}
    desktopInteractions={desktopInteractions || nativeWayland} pending={pending} failed={failed}
    dragAttributes={managedDrag ? managedDragAttributes : dragAttributes} onActivate={activate} onHide={hide}
    onPinChange={pinned => { void invoke("set_window_pinned", { pinned }).then(() => setIsWindowPinned(pinned)).catch(console.error); }}
    contentTypes={contentTypeIds.map(id => ({ id, label: getClipboardTypeName(id, props.t) }))}
    renderTagFilter={picker => <TagFilterPicker {...picker} tags={allTags} colors={tagColors} theme={theme} t={props.t} />} />;
}
