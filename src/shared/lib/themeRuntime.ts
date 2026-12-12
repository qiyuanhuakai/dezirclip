import { getCustomTheme, getCustomThemes, loadCachedCustomThemes, subscribeCustomThemes } from "./themeCatalog";
import {
  builtinSupportsCustomBackground, DEFAULT_BUILTIN_THEME, isBuiltinTheme, resolveThemeSelection,
  type BuiltinTheme, type ThemePackage,
} from "./themePackage";
import { applyImportedThemeCss } from "./themeStylesheet";
import { loadBuiltinTheme } from "@deziro/ui-react/themes";
import type { ThemeMode } from "@deziro/ui-react/theme-ids";
import { mediaSystemIsDark, normalizeColorMode, resolveThemeMode } from "./themePreference";
import "@deziro/ui-react/styles/theme-core/custom-theme-fonts.shared.css";

export type { ThemeMode } from "@deziro/ui-react/theme-ids";
export type { ThemeColorMode } from "./themePreference";
export { mediaSystemIsDark, normalizeColorMode, resolveThemeMode } from "./themePreference";

let currentTheme: string | null = null;
let useMainWindowAppearance = false;

export const resolveBuiltinTheme = (theme: string): BuiltinTheme =>
  resolveThemeSelection(theme, getCustomThemes()).base;

export const supportsCustomBackground = (theme: string): boolean =>
  builtinSupportsCustomBackground(resolveBuiltinTheme(theme));

export const ensureThemeCssLoaded = async (theme: string) => {
  if (useMainWindowAppearance && isBuiltinTheme(theme)) return;
  if (resolveThemeSelection(theme, getCustomThemes()).custom) return;
  return loadBuiltinTheme(resolveBuiltinTheme(theme));
};

const clearThemeClasses = (element: HTMLElement) => {
  Array.from(element.classList)
    .filter((className) => className.startsWith("theme-"))
    .forEach((className) => element.classList.remove(className));
};

function appliedColorMode(root: HTMLElement): ThemeMode {
  if (root.classList.contains("dark-mode")) return "dark";
  if (root.classList.contains("light-mode")) return "light";
  return mediaSystemIsDark() ? "dark" : "light";
}

function applyPortableShellPaint(body: HTMLElement, custom: ThemePackage | undefined, mode: ThemeMode) {
  const tokens = custom?.version === 2 ? custom.recipe.modes[mode].tokens : undefined;
  const properties = {
    "--main-window-fill": tokens?.background,
    "--main-window-border-color": tokens?.border,
    "--main-window-radius": tokens ? String(tokens.radius) + "px" : undefined,
  };
  for (const [key, value] of Object.entries(properties)) {
    if (body.style.getPropertyValue(key) === (value ?? "")) continue;
    if (value) body.style.setProperty(key, value);
    else body.style.removeProperty(key);
  }
}

export const applyThemeClass = (root: HTMLElement, body: HTMLElement, theme: string) => {
  currentTheme = theme;
  const { base, custom } = resolveThemeSelection(theme, getCustomThemes());
  const legacy = custom?.version === 1;
  const semanticPreset = useMainWindowAppearance && !custom ? base : undefined;
  if (root.dataset.deziroPresetSemantic !== semanticPreset) {
    if (semanticPreset) root.dataset.deziroPresetSemantic = semanticPreset;
    else delete root.dataset.deziroPresetSemantic;
  }
  if (root.dataset.deziroDesktopWidgets !== semanticPreset) {
    if (semanticPreset) root.dataset.deziroDesktopWidgets = semanticPreset;
    else delete root.dataset.deziroDesktopWidgets;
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
  if (useMainWindowAppearance) {
    const shell = isBuiltinTheme(theme) || custom?.version === 2 ? base : undefined;
    if (body.dataset.dezirclipShell !== shell) {
      if (shell) body.dataset.dezirclipShell = shell;
      else delete body.dataset.dezirclipShell;
    }
    applyPortableShellPaint(body, custom, appliedColorMode(root));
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
    if (useMainWindowAppearance && currentTheme !== null) {
      applyPortableShellPaint(body, getCustomTheme(currentTheme), mode);
    }
    window.dispatchEvent(new Event("dezirclip-color-mode-applied"));
  }
};

export const getAppliedColorMode = (): ThemeMode => appliedColorMode(document.documentElement);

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

/** Apply the saved appearance before the desktop view renders. */
export const applyBootAppearance = (useTauriMainShell = false) => {
  useMainWindowAppearance = useTauriMainShell;
  loadCachedCustomThemes();
  const theme = readBootTheme();
  const mode = resolveThemeMode(normalizeColorMode(readBootColorMode()), mediaSystemIsDark());
  const root = document.documentElement;
  const body = document.body;
  // main.tsx runs as a deferred module script, so the document is parsed and
  // both elements exist by the time this is called.
  applyThemeClass(root, body, theme);
  applyModeClass(root, body, mode);

  // Only compatibility documents and unresolved theme selections need the full stylesheet.
  void ensureThemeCssLoaded(theme).catch(console.error);
};
