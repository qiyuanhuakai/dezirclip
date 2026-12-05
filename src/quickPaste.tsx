import { StrictMode, useMemo, useState, type CSSProperties } from "react";
import { createRoot } from "react-dom/client";
import { ThemeRoot } from "@deziro/ui-react/theme";
import { isBuiltinTheme, type BuiltinTheme } from "@deziro/ui-react/themes";
import QuickPasteWindow from "./features/clipboard/components/QuickPasteWindow";
import { readWindowAppearance } from "./features/settings/controller/windowAppearance";
import { desktopSettings } from "./shared/desktop/settings";
import { useFloatingAppearance } from "./shared/hooks/useFloatingAppearance";
import { quoteFamily } from "./shared/lib/appearanceRuntime";
import { builtinThemeRecipe } from "./shared/lib/builtinThemeRecipe";
import { installPrivacyNativeCopyGuard } from "./shared/lib/privacyNativeCopy";
import { mediaSystemIsDark, type ThemeMode } from "./shared/lib/themePreference";
import "@deziro/ui-react/styles/components/privacy-native-copy.css";
import "./features/clipboard/components/quick-paste-scoped.css";

function ScopedQuickPaste() {
  const [theme, setTheme] = useState<BuiltinTheme>("mica");
  const [mode, setMode] = useState<ThemeMode>(() => mediaSystemIsDark() ? "dark" : "light");
  const [overrides, setOverrides] = useState(() => readWindowAppearance({}).overrides);
  const [ready, setReady] = useState(false);
  const [windows11, setWindows11] = useState(false);

  const adapter = useMemo<Parameters<typeof useFloatingAppearance>[0]>(() => ({
    platform: info => setWindows11(info.is_windows_11),
    applyOverrides: setOverrides,
    async readSettings() {
      return { settings: await desktopSettings.read() ?? {} };
    },
    readFailed(error) {
      console.warn("[quick-paste] Failed to read appearance", error);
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
  const style = {
    "--quick-paste-font-override": overrides.fontMain.trim() ? quoteFamily(overrides.fontMain) : undefined,
    "--surface-opacity": Math.min(100, Math.max(0, overrides.surfaceOpacity)) / 100,
  } as CSSProperties;
  return (
    <div className="quick-paste-document" data-windows11={windows11 || undefined} style={style}>
      <ThemeRoot theme={recipe} className="quick-paste-theme"
        density={overrides.compact ? "compact" : "comfortable"} surfaceOpacity={overrides.surfaceOpacity}>
        <QuickPasteWindow appearanceReady={ready} setRingLayout={setRingLayout} />
      </ThemeRoot>
    </div>
  );
}

installPrivacyNativeCopyGuard();
createRoot(document.getElementById("root")!).render(<StrictMode><ScopedQuickPaste /></StrictMode>);
