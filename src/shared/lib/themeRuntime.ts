import { getCustomThemes, loadCachedCustomThemes, subscribeCustomThemes } from "./themeCatalog";
import { builtinSupportsCustomBackground, DEFAULT_BUILTIN_THEME, resolveThemeSelection, type BuiltinTheme } from "./themePackage";
import { applyImportedThemeCss } from "./themeStylesheet";
import { loadBuiltinTheme } from "@deziro/ui-react/themes";
import type { ThemeMode } from "@deziro/ui-react/theme-ids";
import { mediaSystemIsDark, normalizeColorMode, resolveThemeMode } from "./themePreference";
import "@deziro/ui-react/styles/theme-core/custom-theme-fonts.shared.css";

export type { ThemeMode } from "@deziro/ui-react/theme-ids";
export type { ThemeColorMode } from "./themePreference";
export { mediaSystemIsDark, normalizeColorMode, resolveThemeMode } from "./themePreference";

let currentTheme: string | null = null;
let useSemanticPalette = false;

export const resolveBuiltinTheme = (theme: string): BuiltinTheme =>
  resolveThemeSelection(theme, getCustomThemes()).base;

export const supportsCustomBackground = (theme: string): boolean =>
  builtinSupportsCustomBackground(resolveBuiltinTheme(theme));

export const ensureThemeCssLoaded = async (theme: string) => {
  if (resolveThemeSelection(theme, getCustomThemes()).custom) return;
  return loadBuiltinTheme(resolveBuiltinTheme(theme));
};

const clearThemeClasses = (element: HTMLElement) => {
  Array.from(element.classList)
    .filter((className) => className.startsWith("theme-"))
    .forEach((className) => element.classList.remove(className));
};

export const applyThemeClass = (root: HTMLElement, body: HTMLElement, theme: string) => {
  currentTheme = theme;
  const { base, custom } = resolveThemeSelection(theme, getCustomThemes());
  const legacy = custom?.version === 1;
  const semanticPreset = useSemanticPalette && !custom ? base : undefined;
  if (root.dataset.deziroPresetSemantic !== semanticPreset) {
    if (semanticPreset) root.dataset.deziroPresetSemantic = semanticPreset;
    else delete root.dataset.deziroPresetSemantic;
  }
  applyImportedThemeCss(legacy ? custom.css : null);
  const wanted = [legacy ? "theme-custom" : custom?.version === 2 ? "theme-recipe" : `theme-${base}`];
  // Every classList write on <html>/<body> invalidates style for the whole
  // document, so converge only when the DOM is not already in the target state.
  for (const element of [root, body]) {
    if (legacy) {
      if (element.dataset.themeFontBase !== base) element.dataset.themeFontBase = base;
    } else if (element.dataset.themeFontBase !== undefined) delete element.dataset.themeFontBase;
    const present = Array.from(element.classList).filter(name => name.startsWith("theme-"));
    if (present.length === wanted.length && wanted.every(name => element.classList.contains(name))) continue;
    clearThemeClasses(element);
    element.classList.add(...wanted);
  }
  window.dispatchEvent(new Event("dezirclip-theme-applied"));
};

export const applyModeClass = (root: HTMLElement, body: HTMLElement, mode: ThemeMode) => {
  const next = mode === "dark" ? "dark-mode" : "light-mode";
  const other = next === "dark-mode" ? "light-mode" : "dark-mode";
  // This runs on every tick of the 2s system-theme poll, and each write on
  // <html>/<body> re-resolves every theme rule in the document. Skipping the
  // no-op case keeps a following-the-OS window from recalculating constantly.
  const settled = (element: HTMLElement) =>
    element.classList.contains(next) && !element.classList.contains(other);
  if (!settled(root) || !settled(body)) {
    root.classList.remove("light-mode", "dark-mode");
    body.classList.remove("light-mode", "dark-mode");
    root.classList.add(next);
    body.classList.add(next);
    window.dispatchEvent(new Event("dezirclip-color-mode-applied"));
  }
};

export const getAppliedColorMode = (): ThemeMode => {
  const classes = document.documentElement.classList;
  if (classes.contains("dark-mode")) return "dark";
  if (classes.contains("light-mode")) return "light";
  return mediaSystemIsDark() ? "dark" : "light";
};

export const subscribeAppliedColorMode = (listener: () => void) => {
  window.addEventListener("dezirclip-color-mode-applied", listener);
  return () => window.removeEventListener("dezirclip-color-mode-applied", listener);
};

const readBootTheme = (): string => {
  try {
    return localStorage.getItem("dezirclip_theme") || localStorage.getItem("tiez_theme") || DEFAULT_BUILTIN_THEME;
  } catch {
    return DEFAULT_BUILTIN_THEME;
  }
};

const readBootColorMode = (): string => {
  try {
    return localStorage.getItem("dezirclip_color_mode") || "";
  } catch {
    return "";
  }
};

subscribeCustomThemes(() => {
  if (currentTheme === null) return;
  applyThemeClass(document.documentElement, document.body, currentTheme);
  void ensureThemeCssLoaded(currentTheme).catch(console.error);
});

/**
 * Put the saved theme on screen before the app has rendered anything.
 *
 * The theme is already known this early -- localStorage is synchronous, and
 * `App.tsx` writes to it the moment the setting changes -- but nothing was
 * using it that early. The stylesheet was fetched and then dropped, and the
 * `theme-*` class that scopes every rule inside it only arrived much later:
 * after `App` had loaded, mounted, and round-tripped `get_settings`. Measured on
 * this machine the sheet was in hand ~46 ms into a boot while the class landed
 * at ~163 ms, so a recreated webview spent its first ~150 ms painted in the
 * base stylesheet instead of the user's theme.
 *
 * Writing the class here closes that gap, and writing only the class is what
 * matters: merging the stylesheet into the blocking one was measured too and
 * buys nothing, because the sheet was never the thing that arrived late.
 *
 * Both classes are written because the appearance is both of them. A stored
 * explicit light/dark needs no system read at all; only `system` falls back to
 * the media query, and `useSettingsApply` still corrects that afterwards if the
 * native read disagrees.
 */
export const applyBootAppearance = (useBuiltInSemanticPalette = false) => {
  useSemanticPalette = useBuiltInSemanticPalette;
  loadCachedCustomThemes();
  const theme = readBootTheme();
  const mode = resolveThemeMode(normalizeColorMode(readBootColorMode()), mediaSystemIsDark());
  const root = document.documentElement;
  const body = document.body;
  // main.tsx runs as a deferred module script, so the document is parsed and
  // both elements exist by the time this is called.
  applyThemeClass(root, body, theme);
  applyModeClass(root, body, mode);

  // Deliberately not awaited: the fetch starts now and has normally finished
  // before React commits. Blocking the first paint on 62 KB of theme CSS would
  // trade a cosmetic gap for a slower window, on the largest themes only.
  void ensureThemeCssLoaded(theme).catch(console.error);
};
