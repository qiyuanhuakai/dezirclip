import { parseThemeCatalog, type ThemePackage } from "./themePackage";

const LEGACY_CACHE_KEY = "dezirclip_custom_themes_v1";
const RECIPE_CACHE_KEY = "dezirclip_portable_themes_v2";
let themes: ThemePackage[] = [];
const listeners = new Set<() => void>();

export const getCustomThemes = (): readonly ThemePackage[] => themes;
export const getCustomTheme = (theme: string): ThemePackage | undefined =>
  theme.startsWith("custom:") ? themes.find(item => item.id === theme.slice(7)) : undefined;

export const usesLegacyThemeDocument = (selection: string): boolean =>
  selection.startsWith("custom:") && getCustomTheme(selection)?.version !== 2;

export const replaceCustomThemes = (input: unknown): void => {
  const next = parseThemeCatalog(input);
  if (JSON.stringify(next) === JSON.stringify(themes)) return;
  themes = next;
  try {
    localStorage.setItem(LEGACY_CACHE_KEY, JSON.stringify(themes.filter(theme => theme.version === 1)));
    localStorage.setItem(RECIPE_CACHE_KEY, JSON.stringify(themes.filter(theme => theme.version === 2)));
  } catch { /* Storage may be unavailable. */ }
  for (const listener of listeners) listener();
};

function catalogs(legacy: string | null, portable: string | null): ThemePackage[] {
  const css: unknown = JSON.parse(legacy || "[]");
  const recipes: unknown = JSON.parse(portable || "[]");
  if (!Array.isArray(css) || !Array.isArray(recipes)) throw new Error("Invalid theme catalog");
  const combined = parseThemeCatalog([...css, ...recipes]);
  if (combined.some((theme, index) => theme.version !== (index < css.length ? 1 : 2))) {
    throw new Error("Theme is in the wrong catalog");
  }
  return combined;
}

export function themeCatalogFromSettings(settings: Record<string, string>): ThemePackage[] {
  return catalogs(settings["app.custom_themes"] ?? null, settings["app.portable_themes"] ?? null);
}

export const loadCustomThemesFromSettings = (settings: Record<string, string>): void => {
  try { replaceCustomThemes(themeCatalogFromSettings(settings)); }
  catch (error) {
    console.warn("[theme] Invalid stored theme catalog", error);
    replaceCustomThemes([]);
  }
};

export const loadCachedCustomThemes = (): void => {
  try { replaceCustomThemes(catalogs(localStorage.getItem(LEGACY_CACHE_KEY), localStorage.getItem(RECIPE_CACHE_KEY))); }
  catch {
    try {
      localStorage.removeItem(LEGACY_CACHE_KEY);
      localStorage.removeItem(RECIPE_CACHE_KEY);
    } catch { /* Storage may be unavailable. */ }
    replaceCustomThemes([]);
  }
};

export const subscribeCustomThemes = (listener: () => void): (() => void) => {
  listeners.add(listener);
  return () => { listeners.delete(listener); };
};
