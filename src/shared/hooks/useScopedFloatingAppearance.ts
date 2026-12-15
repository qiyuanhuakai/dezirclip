import { useMemo, useState, type CSSProperties } from "react";
import { readWindowAppearance } from "../../features/settings/controller/windowAppearance";
import { desktopSettings } from "../desktop/settings";
import { quoteFamily, scopedInterfaceFont, scopedMonospaceFont } from "../lib/appearanceRuntime";
import { builtinThemeRecipe, selectedThemeRecipe } from "../lib/builtinThemeRecipe";
import { loadCustomThemesFromSettings, replaceCustomThemes } from "../lib/themeCatalog";
import { mediaSystemIsDark, type ThemeMode } from "../lib/themePreference";
import { setRichTextSnapshotCacheLimit } from "../lib/richTextSnapshot";
import { useFloatingAppearance, type PlatformInfo } from "./useFloatingAppearance";

export function useScopedFloatingAppearance() {
  const [theme, setTheme] = useState("mica");
  const [mode, setMode] = useState<ThemeMode>(() => mediaSystemIsDark() ? "dark" : "light");
  const [overrides, setOverrides] = useState(() => readWindowAppearance({}).overrides);
  const [ready, setReady] = useState(false);
  const [platform, setPlatform] = useState<PlatformInfo | null>(null);

  const adapter = useMemo<Parameters<typeof useFloatingAppearance>[0]>(() => ({
    platform: setPlatform,
    applyOverrides(settings) {
      setRichTextSnapshotCacheLimit(settings.snapshotCacheLimit);
      setOverrides(settings);
    },
    async readSettings() {
      const settings = await desktopSettings.read() ?? {};
      return { settings, beforePublish: () => loadCustomThemesFromSettings(settings) };
    },
    customThemesChanged: replaceCustomThemes,
    readFailed(error) {
      console.warn("[appearance] Failed to read scoped floating appearance", error);
      setReady(true);
    },
    applyTheme(theme) {
      // A legacy CSS theme changes documents the next time the window opens.
      if (selectedThemeRecipe(theme, "light")) setTheme(theme);
      setReady(true);
    },
    applyMode: setMode,
  }), []);
  const setRingLayout = useFloatingAppearance(adapter);
  const recipe = selectedThemeRecipe(theme, mode) ?? builtinThemeRecipe("mica", mode);
  const interfaceFont = overrides.fontMain.trim() ? quoteFamily(overrides.fontMain) : undefined;
  const style = {
    [scopedMonospaceFont]: overrides.fontMono.trim() ? quoteFamily(overrides.fontMono) : undefined,
    "--clipboard-item-font-size": overrides.clipboardItemSize + "px",
    "--clipboard-tag-font-size": overrides.clipboardTagSize + "px",
    "--floating-font-override": interfaceFont,
    [scopedInterfaceFont]: interfaceFont,
    "--surface-opacity": Math.min(100, Math.max(0, overrides.surfaceOpacity)) / 100,
  } as CSSProperties;
  return { recipe, style, overrides, windows11: platform?.is_windows_11, wayland: platform?.native_wayland, ready, setRingLayout };
}
