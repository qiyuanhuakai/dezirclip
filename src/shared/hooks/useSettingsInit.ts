import { useEffect, useState } from "react";
import { listen } from "@tauri-apps/api/event";
import { observeSettingsSnapshots } from "../../features/settings/controller/settingsSnapshots";
import { desktopSettings } from "../desktop/settings";
import type { Locale } from "../types";
import { getCustomThemes, loadCustomThemesFromSettings, replaceCustomThemes } from "../lib/themeCatalog";

interface UseSettingsInitOptions {
  setAppSettings: (settings: Record<string, string>) => void;
  setHotkey: (val: string) => void;
  setTheme: (val: string) => void;
  setColorMode: (val: string) => void;
  setCompactMode: (val: boolean) => void;
  setLanguage: (val: Locale) => void;
}

export const useSettingsInit = ({
  setAppSettings,
  setHotkey,
  setTheme,
  setColorMode,
  setCompactMode,
  setLanguage
}: UseSettingsInitOptions) => {
  const [settings, setSettings] = useState<Record<string, string> | null>(null);

  useEffect(() => {
    const observer = observeSettingsSnapshots({
      async subscribe(changed, isActive) {
        const stops = await Promise.all([
          listen("settings-changed", changed).catch(error => {
            if (isActive()) console.error(error);
          }),
          listen<{ themes: unknown }>("custom-themes-changed", event => {
            if (!isActive()) return;
            try { replaceCustomThemes(event.payload.themes); }
            catch (error) { console.warn("[theme] Invalid theme update", error); }
          }).catch(error => {
            if (isActive()) console.warn("[theme] Failed to subscribe to theme updates", error);
          }),
        ]);
        return () => { stops.forEach(stop => stop?.()); };
      },
      async read() {
        const catalog = getCustomThemes();
        return { result: await desktopSettings.read(), catalog };
      },
      publish({ result, catalog }) {
        if (catalog === getCustomThemes()) loadCustomThemesFromSettings(result);
        setAppSettings(result);
        if (result["app.hotkey"] !== undefined) setHotkey(result["app.hotkey"]);

        const theme = result["app.theme"] || "mica";
        const colorMode = result["app.color_mode"] || "system";
        const compact = result["app.compact_mode"] === "true";
        setTheme(theme);
        setColorMode(colorMode);
        setCompactMode(compact);

        try {
          localStorage.setItem("dezirclip_theme", theme);
          localStorage.setItem("dezirclip_color_mode", colorMode);
          localStorage.setItem("dezirclip_compact_mode", String(compact));
        } catch { /* The startup cache may be unavailable. */ }

        if (result["app.language"]) setLanguage(result["app.language"] as Locale);
        setSettings(result);
      },
      readFailed: error => console.error(error),
      subscriptionFailed: error => console.error(error),
    });
    return observer.stop;
  }, [setAppSettings, setHotkey, setTheme, setColorMode, setCompactMode, setLanguage]);

  return settings;
};
