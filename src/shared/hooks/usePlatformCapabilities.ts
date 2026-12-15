import { createContext, useEffect, useState } from "react";
import { invoke } from "../lib/desktopInvoke";

// Data Control is probed once. The optional Shell listener can change while the view is open.
export const ClipboardMonitorContext = createContext(false);

export interface RuntimeCapability {
  availability: { status: "available" | "unsupported"; reason?: string };
  backend: string;
  probe: string;
  active: boolean;
}
export interface SessionCapabilities {
  operating_system?: string;
  native_wayland: boolean;
  quick_paste_edge_docking?: boolean;
  main_follow_mouse?: boolean;
  read: RuntimeCapability;
  write: RuntimeCapability;
  monitor: RuntimeCapability;
  auto_paste: RuntimeCapability;
  global_shortcut: RuntimeCapability;
  resolve_source: RuntimeCapability;
  read_privacy_hints: RuntimeCapability;
  window_interactions?: { screenshot: RuntimeCapability; screenshot_requestable?: boolean; edge_docking?: RuntimeCapability };
  wayland?: {
    experimental: boolean;
    connection?: { protocol: string; seat_name?: string; advertised_version: number; bound_version: number };
    failure?: string;
    portals: { interface: string; version?: number; status: string; permission: string; adapter_attached: boolean }[];
  };
}

export function waylandScreenshotHint(report: SessionCapabilities) {
  const screen = report.window_interactions;
  if (screen?.screenshot_requestable || screen?.screenshot?.availability.status === "available") return null;
  switch (screen?.screenshot?.availability.reason) {
    case "adapter_unavailable": return "wayland_screenshot_adapter_unavailable";
    case "extension_unavailable": return "wayland_screenshot_unavailable";
    default: return "platform_capabilities_unavailable";
  }
}

let request: Promise<SessionCapabilities> | null = null;
let cachedReport: SessionCapabilities | null = null;
export function loadPlatformCapabilities(): Promise<SessionCapabilities> {
  request ??= Promise.resolve(invoke<SessionCapabilities>("get_platform_capabilities")).then(report => {
    if (typeof report?.native_wayland !== "boolean" || !report.read?.availability || !report.write?.availability) {
      throw new Error("PlatformCapabilityProbeFailed");
    }
    cachedReport = report;
    return report;
  }).catch(error => {
    request = null;
    throw error;
  });
  return request;
}

/** One metadata probe per webview; no clipboard body or permission prompt. */
export function usePlatformCapabilities() {
  const [report, setReport] = useState(() => cachedReport);
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    if (report) return;
    let alive = true;
    loadPlatformCapabilities().then(value => { if (alive) setReport(value); })
      .catch(() => { if (alive) setFailed(true); });
    return () => { alive = false; };
  }, [report]);
  return { report, failed, pending: report === null && !failed,
    foregroundClipboard: report?.native_wayland === true && report.wayland?.failure === "data_control_unavailable",
    desktopInteractions: report !== null && !report.native_wayland,
    portalShortcuts: report?.wayland?.portals.some(portal =>
      portal.interface === "org.freedesktop.portal.GlobalShortcuts" && portal.status === "interface_present") ?? false };
}
