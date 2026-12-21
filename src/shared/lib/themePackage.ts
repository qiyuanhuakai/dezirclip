import { isBuiltinTheme, type BuiltinTheme } from "@deziro/ui-react/theme-ids";
import type { ResolvedTheme } from "@deziro/ui-react/theme";
import themeCatalog from "../../../design/themes.json";
import { nativeDocuments } from "./nativeThemeDocuments.generated";
export { isBuiltinTheme, type BuiltinTheme } from "@deziro/ui-react/theme-ids";
import { validateThemeCss } from "./themeCss";

type ThemeMetadata = {
  format: "dezirclip-theme";
  id: string;
  name: string;
  author?: string;
  description?: string;
  base: BuiltinTheme;
};

export type PortableThemePackage = ThemeMetadata & {
  css: "";
  recipe: { modes: Record<"light" | "dark", ResolvedTheme> };
} & ({ version: 2 } | { version: 3; native: Record<string, unknown> });
export type ThemePackage =
  | (ThemeMetadata & { version: 1; css: string })
  | PortableThemePackage;
export const MAX_CUSTOM_THEMES = 32;
export const MAX_THEME_BYTES = 256 * 1024;
export const DEFAULT_BUILTIN_THEME = themeCatalog.default as BuiltinTheme;
export const builtinSupportsCustomBackground = (theme: BuiltinTheme): boolean =>
  themeCatalog.themes.some(entry => entry.id === theme && entry.customBackground === true);
const ID_PATTERN = /^[a-z0-9]+(?:-[a-z0-9]+)*$/;

const object = (value: unknown): Record<string, unknown> => {
  if (typeof value !== "object" || value === null || Array.isArray(value)) throw new Error("Theme must be an object");
  return value as Record<string, unknown>;
};
const text = (value: unknown, max: number, required: boolean, label: string): string => {
  if (typeof value !== "string") throw new Error(`${label} must be text`);
  const result = value.trim();
  if (Array.from(result).length > max || (required && !result)) throw new Error(`Invalid ${label} length`);
  if (/[\u0000-\u001f\u007f-\u009f]/.test(result) || Array.from(result).some(character => {
    const point = character.codePointAt(0) ?? 0;
    return point >= 0xd800 && point <= 0xdfff;
  })) throw new Error(`Invalid ${label} character`);
  return result;
};
const optionalText = (value: unknown, max: number, label: string): string | undefined =>
  value === undefined || value === null ? undefined : text(value, max, false, label) || undefined;
export const resolveThemeSelection = (selection: string, catalog: readonly ThemePackage[]): { base: BuiltinTheme; custom?: ThemePackage } => {
  const custom = selection.startsWith("custom:") ? catalog.find(theme => theme.id === selection.slice(7)) : nativeTheme(selection);
  return { base: custom?.base ?? (isBuiltinTheme(selection) ? selection : DEFAULT_BUILTIN_THEME), ...(custom ? { custom } : {}) };
};

// V3 retains an Acrylic compatibility palette for older clients. The window
// and its matching popups use the authored material independently.
export const usesDiffuseSurface = (theme: ThemePackage | undefined): boolean =>
  theme?.version === 3 && theme.native.material === "blur";

export function diffuseSurfacePaint(theme: ThemePackage | undefined, mode: "light" | "dark") {
  const palette = theme?.version === 3 && usesDiffuseSurface(theme) ? theme.recipe.modes[mode] : undefined;
  const paint = palette?.recipes?.window?.default;
  const tokens = palette?.tokens;
  const length = (value: number | undefined, fallback: number | undefined) =>
    typeof value === "number" && value >= 0 && value <= 64 ? value : fallback;
  const saturation = paint?.backdropSaturation ?? tokens?.backdropSaturation ?? 1;
  const radius = length(paint?.radius, tokens?.radius);
  const blur = length(paint?.backdropBlur, tokens?.blur);
  const roleColor = (role: string | undefined) => {
    if (typeof role !== "string") return undefined;
    const value = palette?.colors?.[role];
    return typeof value === "string" ? value : undefined;
  };
  const tint = roleColor(paint?.fill) ?? tokens?.background;
  // Match MyGo's straight RGB mix. Both endpoints need the base alpha
  // so a brighter highlight never changes the transparency of the wash.
  const tintAlpha = (color: string | undefined) =>
    color && tint ? color.slice(0, 7) + tint.slice(7) : undefined;
  return {
    "--diffuse-tint": tint,
    "--diffuse-highlight": tintAlpha("#ffffff"),
    "--diffuse-accent": tintAlpha(tokens?.accent),
    "--diffuse-edge": roleColor(paint?.border) ?? tokens?.border,
    "--diffuse-paper": roleColor(paint?.opaqueFill) ?? tokens?.popupFallback ?? tokens?.surface,
    "--diffuse-light": palette ? (mode === "light" ? "32%" : "3.5%") : undefined,
    "--diffuse-radius": radius === undefined ? undefined : radius + "px",
    "--diffuse-blur": blur === undefined ? undefined : blur + "px",
    "--diffuse-saturation": palette && Number.isFinite(saturation) ? String(Math.min(3, Math.max(0, saturation))) : undefined,
  };
}

const color = /^#[0-9a-f]{6}(?:[0-9a-f]{2})?$/i;
const tokenColors = ["background", "surface", "popup", "text", "muted", "accent", "onAccent", "border", "focus", "selected", "success", "warning", "danger"];

function parsePortableRecipe(input: unknown): PortableThemePackage["recipe"] {
  const recipe = object(input);
  const modes = object(recipe.modes);
  if (recipe.format !== "deziro-compiled-theme" || recipe.schemaVersion !== 1 || typeof recipe.id !== "string" ||
      !ID_PATTERN.test(recipe.id) || Object.keys(modes).length !== 2) throw new Error("Unsupported portable theme recipe");
  // The native reader validates the full recipe. Guard the palette here too
  // because the app can read it from its local boot cache before IPC starts.
  for (const name of ["light", "dark"]) {
    const mode = object(modes[name]);
    const tokens = object(mode.tokens);
    const colors = object(mode.colors);
    const isLength = (value: unknown) => typeof value === "number" && Number.isFinite(value) && value >= 0 && value <= 64;
    const fontStacks = [tokens.fontFamilies, tokens.monospaceFontFamilies];
    if (!isLength(tokens.radius) || !isLength(tokens.blur) || !isLength(tokens.borderWidth) ||
        !fontStacks.every(stack => stack === undefined || (Array.isArray(stack) && stack.length >= 1 && stack.length <= 8 &&
          stack.every(name => typeof name === "string" && /^[\p{L}\p{N}][\p{L}\p{N} ._'-]{0,95}$/u.test(name))))) {
      throw new Error("Invalid portable theme dimensions or fonts");
    }
    if (mode.mode !== name || mode.id !== recipe.id ||
        !Object.values(colors).every(value => typeof value === "string" && color.test(value)) ||
        !tokenColors.every(key => typeof tokens[key] === "string" && tokens[key] === colors[key]) ||
        (tokens.popupFallback !== undefined && (typeof tokens.popupFallback !== "string" || !color.test(tokens.popupFallback)))) {
      throw new Error("Invalid portable theme palette");
    }
  }
  return input as PortableThemePackage["recipe"];
}

export const parseThemePackage = (input: unknown): ThemePackage => {
  const value = object(input);
  if (Object.keys(value).some(key => !["format", "version", "id", "name", "author", "description", "base", "css", "recipe", "native"].includes(key))) throw new Error("Unknown theme field");
  if (value.format !== "dezirclip-theme" || (value.version !== 1 && value.version !== 2 && value.version !== 3)) throw new Error("Unsupported theme format");
  if (typeof value.id !== "string" || value.id.length > 48 || value.id.trim() !== value.id || !ID_PATTERN.test(value.id)) throw new Error("Invalid theme ID");
  if (value.version !== 3 && value.native !== undefined) throw new Error("Native controls require v3");
  // The Rust reader validates native layers. WebView renders only the portable recipe.
  const native = value.version === 3 ? object(value.native) : undefined;
  let base = value.base;
  if (native) {
    const material = native.material;
    const shell = material === "opaque" ? "retro" : material === "blur" ? "acrylic" :
      material === "mica" || material === "liquid-glass" ? material : undefined;
    if (!shell || (base !== undefined && base !== shell)) throw new Error("Invalid native theme material");
    base = shell;
  }
  if (typeof base !== "string" || !isBuiltinTheme(base)) throw new Error("Unknown base theme");
  const author = optionalText(value.author, 80, "author");
  const description = optionalText(value.description, 240, "description");
  const metadata: ThemeMetadata = {
    format: "dezirclip-theme", id: value.id, name: text(value.name, 80, true, "name"), base,
    ...(author === undefined ? {} : { author }), ...(description === undefined ? {} : { description }),
  };
  let result: ThemePackage;
  if (value.version === 1) {
    if (value.recipe !== undefined || typeof value.css !== "string" ||
        new TextEncoder().encode(value.css).byteLength > MAX_THEME_BYTES) throw new Error("Invalid theme CSS");
    validateThemeCss(value.css);
    result = { ...metadata, version: 1, css: value.css };
  } else {
    if (value.css !== undefined && value.css !== "") throw new Error("Portable theme cannot contain CSS");
    const recipe = parsePortableRecipe(value.recipe);
    result = native ? { ...metadata, version: 3, css: "", recipe, native } : { ...metadata, version: 2, css: "", recipe };
  }
  if (new TextEncoder().encode(JSON.stringify(result)).byteLength > MAX_THEME_BYTES) throw new Error("Theme file is too large");
  return result;
};
const bundled = nativeDocuments.map(parseThemePackage);
export const nativeTheme = (selection: string) => bundled.find(entry => entry.id === selection);

export const parseThemeJson = (source: string): ThemePackage => {
  if (new TextEncoder().encode(source).byteLength > MAX_THEME_BYTES) throw new Error("Theme file is too large");
  return parseThemePackage(JSON.parse(source.replace(/^\uFEFF/, "")) as unknown);
};
export const parseThemeCatalog = (input: unknown): ThemePackage[] => {
  if (!Array.isArray(input) || input.length > MAX_CUSTOM_THEMES) throw new Error("Invalid theme catalog");
  const themes = input.map(parseThemePackage);
  if (new Set(themes.map(theme => theme.id)).size !== themes.length) throw new Error("Duplicate theme ID");
  return themes;
};
