import { useCallback, useEffect, useRef } from "react";
import { listen } from "@tauri-apps/api/event";
import { observeSettingsSnapshots } from "../../features/settings/controller/settingsSnapshots";
import { createWindowAppearance, readWindowAppearance, type WindowAppearancePorts } from "../../features/settings/controller/windowAppearance";
import { invoke } from "../lib/desktopInvoke";
import { getCurrentWindow } from "../lib/desktopWindow";
import { readSystemIsDark } from "../lib/systemTheme";

export type PlatformInfo = {
  is_windows_10: boolean;
  is_windows_11: boolean;
  is_linux: boolean;
};

type ThemeChangedPayload = { theme: string; color_mode: string };

type FloatingAppearance = Pick<WindowAppearancePorts, "applyOverrides" | "loadStyles" | "applyTheme" | "applyMode"> & {
  platform?(info: PlatformInfo): void;
  readSettings: () => Promise<{ settings: Record<string, string>; beforePublish?: () => void }>;
  customThemesChanged?(themes: unknown): void;
  readFailed?(error: unknown): void;
};

export function useFloatingAppearance(adapter: FloatingAppearance) {
  const ringLayout = useRef(false);
  const appearance = useRef<ReturnType<typeof createWindowAppearance> | null>(null);

  useEffect(() => {
    let active = true;
    const currentWindow = getCurrentWindow();
    const label = currentWindow.label;
    const floating = label === "quick-paste" || label === "compact-preview" || label.startsWith("pinned-preview-");
    const platformReady = invoke<PlatformInfo | null>("get_platform_info").then(info => {
      if (!active || !info) return false;
      adapter.platform?.(info);
      return floating && (info.is_windows_10 || info.is_windows_11);
    }).catch(error => {
      if (active) console.warn("[appearance] Failed to read platform info", error);
      return false;
    });

    const controller = createWindowAppearance({
      applyOverrides: adapter.applyOverrides,
      loadStyles: adapter.loadStyles,
      applyTheme: adapter.applyTheme,
      applyMode: adapter.applyMode,
      readSystemIsDark,
      canApplyMaterial: platformReady,
      applyMaterial: ({ theme, colorMode }) => invoke("set_theme", { theme, colorMode, showAppBorder: false }),
      failed: error => console.warn("[appearance] Failed to apply floating window appearance", error),
    });
    appearance.current = controller;
    controller.setRingLayout(ringLayout.current);

    const observer = observeSettingsSnapshots({
      async subscribe(changed, isActive) {
        const failed = (error: unknown) => {
          if (isActive()) console.warn("[appearance] Failed to subscribe to appearance events", error);
        };
        const stops = await Promise.all([
          listen("appearance-changed", changed).catch(failed),
          listen("settings-changed", changed).catch(failed),
          listen<ThemeChangedPayload>("theme-changed", ({ payload }) => {
            if (isActive()) controller.acceptTheme(payload.theme, payload.color_mode);
          }).catch(failed),
          listen<{ themes: unknown }>("custom-themes-changed", ({ payload }) => {
            if (!isActive()) return;
            try { adapter.customThemesChanged?.(payload.themes); }
            catch (error) { console.warn("[appearance] Invalid theme update", error); }
          }).catch(failed),
        ]);
        return () => { stops.forEach(stop => stop?.()); };
      },
      read: adapter.readSettings,
      publish({ settings, beforePublish }) {
        beforePublish?.();
        controller.acceptSettings(readWindowAppearance(settings));
      },
      readFailed: error => {
        if (adapter.readFailed) adapter.readFailed(error);
        else console.warn("[appearance] Failed to read settings", error);
      },
      subscriptionFailed: error => console.warn("[appearance] Failed to subscribe to settings", error),
    });

    let stopSystemTheme: (() => void) | undefined;
    void currentWindow.onThemeChanged(controller.systemChanged).then(stop => {
      if (active) stopSystemTheme = stop;
      else stop();
    }).catch(error => {
      if (active) console.warn("[appearance] Failed to observe OS theme changes", error);
    });
    const media = window.matchMedia?.("(prefers-color-scheme: dark)");
    media?.addEventListener?.("change", controller.systemChanged);

    return () => {
      active = false;
      controller.stop();
      appearance.current = null;
      observer.stop();
      stopSystemTheme?.();
      media?.removeEventListener?.("change", controller.systemChanged);
    };
  }, [adapter]);

  return useCallback((ring: boolean) => {
    ringLayout.current = ring;
    appearance.current?.setRingLayout(ring);
  }, []);
}
