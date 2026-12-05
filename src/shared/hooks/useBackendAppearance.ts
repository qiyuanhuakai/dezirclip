import { applyClipboardFontSizes, applyFontOverrides, applySurfaceOpacity } from "../lib/appearanceRuntime";
import { applyModeClass, applyThemeClass, ensureThemeCssLoaded } from "../lib/themeRuntime";
import { setRichTextSnapshotCacheLimit } from "../lib/richTextSnapshot";
import { getCustomThemes, loadCustomThemesFromSettings, replaceCustomThemes } from "../lib/themeCatalog";
import { desktopSettings } from "../desktop/settings";
import { useFloatingAppearance } from "./useFloatingAppearance";

const elements = () => [document.documentElement, document.body];

export function useBackendAppearance() {
  return useFloatingAppearance(legacyAppearance);
}

const legacyAppearance: Parameters<typeof useFloatingAppearance>[0] = {
  platform(info) {
    for (const element of elements()) {
      element.classList.toggle("windows-10", info.is_windows_10);
      element.classList.toggle("windows-11", info.is_windows_11);
      element.classList.toggle("linux", info.is_linux);
    }
  },
  applyOverrides(settings) {
    applyFontOverrides(settings.fontMain, settings.fontMono);
    applySurfaceOpacity(settings.surfaceOpacity);
    applyClipboardFontSizes(settings.clipboardItemSize, settings.clipboardTagSize);
    setRichTextSnapshotCacheLimit(settings.snapshotCacheLimit);
    for (const element of elements()) {
      element.classList.toggle("hide-app-border", settings.hideBorder);
      element.classList.toggle("compact-mode", settings.compact);
    }
  },
  async readSettings() {
    const catalog = getCustomThemes();
    const settings = await desktopSettings.read() ?? {};
    return {
      settings,
      beforePublish() {
        if (catalog === getCustomThemes()) loadCustomThemesFromSettings(settings);
      },
    };
  },
  customThemesChanged: replaceCustomThemes,
  loadStyles: ensureThemeCssLoaded,
  applyTheme: theme => applyThemeClass(document.documentElement, document.body, theme),
  applyMode: mode => applyModeClass(document.documentElement, document.body, mode),
};
