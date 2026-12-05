import { StrictMode, useEffect, useState, type CSSProperties } from "react";
import { createRoot } from "react-dom/client";
import { listen, type UnlistenFn } from "@tauri-apps/api/event";
import { ThemeRoot, type ResolvedTheme } from "@deziro/ui-react/theme";
import acrylic from "@deziro/ui-react/recipes/acrylic.json";
import flatWhite from "@deziro/ui-react/recipes/macos.json";
import liquidGlass from "@deziro/ui-react/recipes/liquid-glass.json";
import mica from "@deziro/ui-react/recipes/mica.json";
import retro from "@deziro/ui-react/recipes/retro.json";
import sciFi from "@deziro/ui-react/recipes/scifi.json";
import RegionSelectWindow from "./features/clipboard/components/RegionSelectWindow";
import { desktopSettings } from "./shared/desktop/settings";
import { quoteFamily } from "./shared/lib/appearanceRuntime";
import { getCurrentWindow } from "./shared/lib/desktopWindow";
import { installPrivacyNativeCopyGuard } from "./shared/lib/privacyNativeCopy";
import { readSystemIsDark } from "./shared/lib/systemTheme";
import {
  mediaSystemIsDark, normalizeColorMode, resolveThemeMode, type ThemeColorMode, type ThemeMode,
} from "./shared/lib/themePreference";
import { fontMonoSetting } from "./shared/protocol/settings";

const presets = { acrylic, macos: flatWhite, "liquid-glass": liquidGlass, mica, retro, scifi: sciFi };
const isBuiltin = (id: string): id is keyof typeof presets =>
  Object.prototype.hasOwnProperty.call(presets, id);
type ThemeChange = { theme: string; color_mode: string };

function useRegionAppearance() {
  const [theme, setTheme] = useState<ResolvedTheme>(
    () => mica.modes[mediaSystemIsDark() ? "dark" : "light"] as ResolvedTheme,
  );
  const [fontMono, setFontMono] = useState<string>(fontMonoSetting.seedDefault);

  useEffect(() => {
    let active = true;
    let selected: keyof typeof presets = "mica";
    let colorMode: ThemeColorMode = "system";
    let settingsVersion = 0;
    let themeVersion = 0;
    let modeVersion = 0;
    const cleanups: UnlistenFn[] = [];

    const setMode = (mode: ThemeMode) => setTheme(presets[selected].modes[mode] as ResolvedTheme);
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
      // Switch documents on the next open if a custom theme was just selected.
      if (isBuiltin(id)) selected = id;
      colorMode = normalizeColorMode(mode);
      syncMode();
    };
    const refresh = async () => {
      const version = ++settingsVersion;
      const observedThemeVersion = themeVersion;
      try {
        const settings = await desktopSettings.read();
        if (!active || version !== settingsVersion) return;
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

  return { theme, fontMono };
}

function ScopedRegionSelectWindow() {
  const { theme, fontMono } = useRegionAppearance();
  const font = fontMono.trim() ? { "--font-mono": quoteFamily(fontMono) } as CSSProperties : undefined;
  return (
    <ThemeRoot theme={theme} className="region-selection-theme" material="opaque">
      <div style={font}><RegionSelectWindow /></div>
    </ThemeRoot>
  );
}

installPrivacyNativeCopyGuard();
createRoot(document.getElementById("root")!).render(
  <StrictMode><ScopedRegionSelectWindow /></StrictMode>,
);
