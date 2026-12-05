import { useEffect, useRef } from "react";
import { listen } from "@tauri-apps/api/event";
import { observeSettingsSnapshots } from "../../features/settings/controller/settingsSnapshots";
import { createWindowAppearance, readWindowAppearance } from "../../features/settings/controller/windowAppearance";
import { desktopSettings } from "../desktop/settings";
import { invoke } from "../lib/desktopInvoke";
import { getCurrentWindow } from "../lib/desktopWindow";
import { applyClipboardFontSizes, applyFontOverrides, applySurfaceOpacity } from "../lib/appearanceRuntime";
import { applyModeClass, applyThemeClass, ensureThemeCssLoaded } from "../lib/themeRuntime";
import { readSystemIsDark } from "../lib/systemTheme";
import { setRichTextSnapshotCacheLimit } from "../lib/richTextSnapshot";
import { getCustomThemes, loadCustomThemesFromSettings, replaceCustomThemes } from "../lib/themeCatalog";

type PlatformInfo = {
  is_windows_10: boolean;
  is_windows_11: boolean;
  is_linux: boolean;
};

type ThemeChangedPayload = { theme: string; color_mode: string };

export const useBackendAppearance = (quickPasteRing = false): void => {
  const appearance = useRef<ReturnType<typeof createWindowAppearance> | null>(null);

  useEffect(() => {
    let active = true;
    const { documentElement: root, body } = document;
    const currentWindow = getCurrentWindow();
    const label = currentWindow.label;
    const floating = label === "quick-paste" || label === "compact-preview" || label.startsWith("pinned-preview-");
    const platformReady = invoke<PlatformInfo | null>("get_platform_info").then(info => {
      if (!active || !info) return false;
      for (const element of [root, body]) {
        element.classList.toggle("windows-10", info.is_windows_10);
        element.classList.toggle("windows-11", info.is_windows_11);
        element.classList.toggle("linux", info.is_linux);
      }
      return floating && (info.is_windows_10 || info.is_windows_11);
    }).catch(error => {
      if (active) console.warn("[appearance] Failed to read platform info", error);
      return false;
    });

    const controller = createWindowAppearance({
      applyOverrides(settings) {
        applyFontOverrides(settings.fontMain, settings.fontMono);
        applySurfaceOpacity(settings.surfaceOpacity);
        applyClipboardFontSizes(settings.clipboardItemSize, settings.clipboardTagSize);
        setRichTextSnapshotCacheLimit(settings.snapshotCacheLimit);
        for (const element of [root, body]) {
          element.classList.toggle("hide-app-border", settings.hideBorder);
          element.classList.toggle("compact-mode", settings.compact);
        }
      },
      loadStyles: ensureThemeCssLoaded,
      applyTheme: theme => applyThemeClass(root, body, theme),
      applyMode: mode => applyModeClass(root, body, mode),
      readSystemIsDark,
      canApplyMaterial: platformReady,
      applyMaterial: ({ theme, colorMode }) => invoke("set_theme", { theme, colorMode, showAppBorder: false }),
      failed: error => console.warn("[appearance] Failed to apply floating window appearance", error),
    });
    appearance.current = controller;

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
            try { replaceCustomThemes(payload.themes); }
            catch (error) { console.warn("[appearance] Invalid theme update", error); }
          }).catch(failed),
        ]);
        return () => { stops.forEach(stop => stop?.()); };
      },
      async read() {
        const catalog = getCustomThemes();
        return { settings: await desktopSettings.read() ?? {}, catalog };
      },
      publish({ settings, catalog }) {
        if (catalog === getCustomThemes()) loadCustomThemesFromSettings(settings);
        controller.acceptSettings(readWindowAppearance(settings));
      },
      readFailed: error => console.warn("[appearance] Failed to read settings", error),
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
  }, []);

  useEffect(() => { appearance.current?.setRingLayout(quickPasteRing); }, [quickPasteRing]);
};
