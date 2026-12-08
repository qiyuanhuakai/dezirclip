import { StrictMode, useEffect, useState, type CSSProperties } from "react";
import { createRoot } from "react-dom/client";
import { listen, type UnlistenFn } from "@tauri-apps/api/event";
import { ThemeRoot, type ResolvedTheme } from "@deziro/ui-react/theme";
import RegionSelectWindow from "./features/clipboard/components/RegionSelectWindow";
import { desktopSettings } from "./shared/desktop/settings";
import { quoteFamily } from "./shared/lib/appearanceRuntime";
import { getCurrentWindow } from "./shared/lib/desktopWindow";
import { installPrivacyNativeCopyGuard } from "./shared/lib/privacyNativeCopy";
import { readSystemIsDark } from "./shared/lib/systemTheme";
import {
  mediaSystemIsDark, normalizeColorMode, resolveThemeMode, type ThemeColorMode, type ThemeMode,
} from "./shared/lib/themePreference";
import { fontMainSetting, fontMonoSetting } from "./shared/protocol/settings";
import { builtinThemeRecipe, selectedThemeRecipe } from "./shared/lib/builtinThemeRecipe";
import { loadCustomThemesFromSettings, replaceCustomThemes } from "./shared/lib/themeCatalog";

type ThemeChange = { theme: string; color_mode: string };

function useRegionAppearance() {
  const [theme, setTheme] = useState<ResolvedTheme>(
    () => builtinThemeRecipe("mica", mediaSystemIsDark() ? "dark" : "light"),
  );
  const [fontMono, setFontMono] = useState<string>(fontMonoSetting.seedDefault);
  const [fontMain, setFontMain] = useState<string>(fontMainSetting.seedDefault);

  useEffect(() => {
    let active = true;
    let selected = "mica";
    let colorMode: ThemeColorMode = "system";
    let settingsVersion = 0;
    let themeVersion = 0;
    let modeVersion = 0;
    const cleanups: UnlistenFn[] = [];

    const setMode = (mode: ThemeMode) => setTheme(selectedThemeRecipe(selected, mode) ?? builtinThemeRecipe("mica", mode));
    const syncMode = () => {
      const version = ++modeVersion;
      setMode(resolveThemeMode(colorMode, mediaSystemIsDark()));
      if (colorMode === "system") {
        void readSystemIsDark().then(dark => {
          if (active && version === modeVersion) setMode(dark ? "dark" : "light");
        });
      }
    };
    const apply = (id: string, mode: string) => {
      // A legacy CSS theme is handled by the compatibility document on the next open.
      if (selectedThemeRecipe(id, "light")) selected = id;
      colorMode = normalizeColorMode(mode);
      syncMode();
    };
    const refresh = async () => {
      const version = ++settingsVersion;
      const observedThemeVersion = themeVersion;
      try {
        const settings = await desktopSettings.read();
        if (!active || version !== settingsVersion) return;
        loadCustomThemesFromSettings(settings);
        setFontMain(settings[fontMainSetting.key] ?? fontMainSetting.seedDefault);
        setFontMono(settings[fontMonoSetting.key] ?? fontMonoSetting.seedDefault);
        if (observedThemeVersion === themeVersion) {
          apply(settings["app.theme"] || "mica", settings["app.color_mode"] || "system");
        }
      } catch (error) {
        if (active) console.warn("[region-select] Failed to read appearance", error);
      }
    };
    const subscribe = (registration: Promise<UnlistenFn>) => {
      void registration.then(stop => {
        if (active) cleanups.push(stop);
        else stop();
      }).catch(error => {
        if (active) console.warn("[region-select] Failed to observe appearance", error);
      });
    };
    subscribe(listen<ThemeChange>("theme-changed", ({ payload }) => {
      if (!active) return;
      themeVersion++;
      apply(payload.theme, payload.color_mode);
    }));
    subscribe(listen<{ themes: unknown }>("custom-themes-changed", ({ payload }) => {
      if (!active) return;
      try { replaceCustomThemes(payload.themes); }
      catch (error) { console.warn("[region-select] Invalid theme update", error); }
    }));
    subscribe(listen("appearance-changed", () => { if (active) void refresh(); }));
    const onSystemChange = () => { if (active && colorMode === "system") syncMode(); };
    subscribe(getCurrentWindow().onThemeChanged(onSystemChange));
    const media = window.matchMedia("(prefers-color-scheme: dark)");
    media.addEventListener("change", onSystemChange);
    void refresh();
    return () => {
      active = false;
      media.removeEventListener("change", onSystemChange);
      cleanups.forEach(stop => stop());
    };
  }, []);

  return { theme, fontMain, fontMono };
}

function ScopedRegionSelectWindow() {
  const { theme, fontMain, fontMono } = useRegionAppearance();
  const font = fontMono.trim() ? { "--font-mono": quoteFamily(fontMono) } as CSSProperties : undefined;
  const themeOverrides = fontMain.trim() ? { fontFamilies: [fontMain.trim()] } : undefined;
  return (
    <ThemeRoot theme={theme} overrides={themeOverrides} className="region-selection-theme" material="opaque">
      <div style={font}><RegionSelectWindow /></div>
    </ThemeRoot>
  );
}

installPrivacyNativeCopyGuard();
createRoot(document.getElementById("root")!).render(
  <StrictMode><ScopedRegionSelectWindow /></StrictMode>,
);
