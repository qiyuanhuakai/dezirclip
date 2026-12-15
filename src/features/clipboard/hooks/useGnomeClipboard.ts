import { createContext, useCallback, useEffect, useRef, useState } from "react";
import { invoke } from "../../../shared/lib/desktopInvoke";
import type { useOverlays } from "../../../shared/hooks/useOverlays";

const messages = {
  install: "wayland_gnome_off",
  update: "wayland_gnome_changed",
  disabled: "wayland_gnome_off",
  enabled: "wayland_gnome_connecting",
  pending_login: "wayland_gnome_pending",
  globally_disabled: "wayland_gnome_blocked",
  unsupported: "wayland_gnome_unsupported",
  conflict: "wayland_gnome_conflict",
  failed: "wayland_gnome_failed",
} as const;

type State = keyof typeof messages | "unavailable";
type Action = "status" | "enable" | "disable";
type Setup = {
  label: string;
  hint: string;
  busy: boolean;
  change: () => void;
  shortcut: string;
  start: () => void;
};

export const GnomeClipboardContext = createContext<Setup | null>(null);

// The extension can be enabled before the Host connects. Only actual Host
// events should hide manual capture or report that recording has started.
export function useGnomeClipboard(
  monitor: "manual" | "automatic" | null,
  t: (key: string) => string,
  openConfirm: ReturnType<typeof useOverlays>["openConfirm"],
  closeConfirm: () => void,
  notify: (message: string, duration?: number) => void,
): Setup | null {
  const [state, setState] = useState<State>("unavailable");
  const [busy, setBusy] = useState(false);
  const generation = useRef(0);
  const writing = useRef(false);
  const request = useCallback(async (action: Action) => {
    if (writing.current) return;
    const id = ++generation.current;
    if (action !== "status") {
      writing.current = true;
      setBusy(true);
    }
    try {
      const result = await invoke<State>("gnome_clipboard_extension", { action });
      if (id !== generation.current) return;
      setState(Object.prototype.hasOwnProperty.call(messages, result) ? result : "unavailable");
      if (action !== "status" && result !== "unavailable" && result !== "disabled" && result !== "enabled") {
        notify(t(messages[result]), 6500);
      }
    } catch {
      if (id !== generation.current) return;
      setState(action === "status" ? "unavailable" : "failed");
      if (action !== "status") notify(t("wayland_gnome_failed"));
    } finally {
      if (action !== "status") {
        writing.current = false;
        setBusy(false);
      }
    }
  }, [notify, t]);

  useEffect(() => {
    if (monitor === "automatic") setState("enabled");
    else if (monitor === "manual" && !writing.current) void request("status");
    else if (monitor === "manual") setState("disabled");
    else setState("unavailable");
    return () => { if (!writing.current) generation.current++; };
  }, [monitor, request]);

  if (monitor === null || state === "unavailable") return null;
  const canEnable = state === "install" || state === "disabled" || state === "update";
  const pending = state === "pending_login";
  const enabled = monitor === "automatic" || state === "enabled";
  const hint = t(monitor === "automatic" ? "wayland_gnome_capture" : messages[state]);
  const label = t(pending ? "wayland_gnome_cancel" : enabled ? "wayland_gnome_disable"
    : state === "install" ? "wayland_gnome_enable" : state === "update" ? "wayland_gnome_update"
      : state === "disabled" ? "wayland_gnome_allow" : "common_retry");
  const change = () => {
    if (enabled || pending) void request("disable");
    else if (canEnable) openConfirm({
      title: t("wayland_gnome_title"), message: t("wayland_gnome_confirm"), confirmLabel: label,
      onConfirm: () => { closeConfirm(); void request("enable"); },
    });
    else void request("status");
  };
  return {
    label, hint, busy, change,
    shortcut: t(pending ? "wayland_gnome_login" : "wayland_gnome_auto"),
    start: canEnable ? change : () => { notify(hint, 6500); void request("status"); },
  };
}
