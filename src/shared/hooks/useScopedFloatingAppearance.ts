import { useMemo, useState, type CSSProperties } from "react";
import { isBuiltinTheme, type BuiltinTheme } from "@deziro/ui-react/themes";
import { readWindowAppearance } from "../../features/settings/controller/windowAppearance";
import { desktopSettings } from "../desktop/settings";
import { quoteFamily, scopedInterfaceFont, scopedMonospaceFont } from "../lib/appearanceRuntime";
import { builtinThemeRecipe } from "../lib/builtinThemeRecipe";
import { mediaSystemIsDark, type ThemeMode } from "../lib/themePreference";
import { setRichTextSnapshotCacheLimit } from "../lib/richTextSnapshot";
import { useFloatingAppearance } from "./useFloatingAppearance";

export function useScopedFloatingAppearance() {
  const [theme, setTheme] = useState<BuiltinTheme>("mica");
  const [mode, setMode] = useState<ThemeMode>(() => mediaSystemIsDark() ? "dark" : "light");
  const [overrides, setOverrides] = useState(() => readWindowAppearance({}).overrides);
  const [ready, setReady] = useState(false);
  const [windows11, setWindows11] = useState(false);

  const adapter = useMemo<Parameters<typeof useFloatingAppearance>[0]>(() => ({
    platform: info => setWindows11(info.is_windows_11),
    applyOverrides(settings) {
      setRichTextSnapshotCacheLimit(settings.snapshotCacheLimit);
      setOverrides(settings);
    },
    async readSettings() {
      return { settings: await desktopSettings.read() ?? {} };
    },
    readFailed(error) {
      console.warn("[appearance] Failed to read scoped floating appearance", error);
      setReady(true);
    },
    async loadStyles() {},
    applyTheme(theme) {
      // An imported theme takes effect through the compatibility document on the next open.
      if (isBuiltinTheme(theme)) setTheme(theme);
      setReady(true);
    },
    applyMode: setMode,
  }), []);
  const setRingLayout = useFloatingAppearance(adapter);
  const recipe = useMemo(() => builtinThemeRecipe(theme, mode), [theme, mode]);
  const interfaceFont = overrides.fontMain.trim() ? quoteFamily(overrides.fontMain) : undefined;
  const style = {
    [scopedMonospaceFont]: overrides.fontMono.trim() ? quoteFamily(overrides.fontMono) : undefined,
    "--clipboard-item-font-size": overrides.clipboardItemSize + "px",
    "--clipboard-tag-font-size": overrides.clipboardTagSize + "px",
    "--floating-font-override": interfaceFont,
    [scopedInterfaceFont]: interfaceFont,
    "--surface-opacity": Math.min(100, Math.max(0, overrides.surfaceOpacity)) / 100,
  } as CSSProperties;
  return { recipe, style, overrides, windows11, ready, setRingLayout };
}
