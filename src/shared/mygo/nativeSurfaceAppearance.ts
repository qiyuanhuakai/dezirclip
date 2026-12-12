import type { ThemeMode } from "@deziro/ui-react/theme-ids";
import { selectedThemeRecipe } from "../lib/builtinThemeRecipe";

const bounded = (raw: string, fallback: number, low: number, high: number) => {
  const value = Number.parseFloat(raw);
  return Number.isFinite(value) ? Math.min(high, Math.max(low, value)) : fallback;
};

// The Go appearance contract accepts RGB. Opacity travels separately. Do not
// turn a transparent paint layer into a solid black native surface.
function rgb(value: string, fallback: string) {
  if (value.length === 9 && Number.parseInt(value.slice(7), 16) < 20) return fallback;
  return value.slice(0, 7);
}

// Only a saved CSS theme needs the browser to resolve arbitrary CSS colors.
function legacyColors(style: CSSStyleDeclaration) {
  const canvas = document.createElement("canvas");
  canvas.width = canvas.height = 1;
  const ctx = canvas.getContext("2d", { willReadFrequently: true });
  const color = (property: string, fallback: string) => {
    const raw = style.getPropertyValue(property).trim();
    const value = property === "--surface-shell-rgb" ? `rgb(${raw})` : raw;
    if (!ctx || !raw || !CSS.supports("color", value)) return fallback;
    ctx.clearRect(0, 0, 1, 1);
    ctx.fillStyle = value;
    ctx.fillRect(0, 0, 1, 1);
    const bytes = ctx.getImageData(0, 0, 1, 1).data;
    if (bytes[3] < 20) return fallback;
    return "#" + Array.from(bytes.slice(0, 3), byte => byte.toString(16).padStart(2, "0")).join("");
  };
  return color;
}

function firstFamily(family: string) {
  const first = family.trim().match(/^(?:"((?:\\.|[^"\\])*)"|'((?:\\.|[^'\\])*)'|([^,]*))/);
  return (first?.[1] ?? first?.[2] ?? first?.[3] ?? "").replace(/\\(["'\\])/g, "$1").trim();
}

// Preserve the target theme of a preview even when another window changed
// theme between the pointer event and the asynchronous host call.
export function nativeSurfaceAppearance(selection: string, mode: ThemeMode) {
  const root = document.documentElement;
  const tokens = selectedThemeRecipe(selection, mode)?.tokens;
  const style = tokens ? root.style : getComputedStyle(root);
  const dark = mode === "dark";
  const legacy = tokens ? undefined : legacyColors(style);
  const color = (paint: string | undefined, property: string, fallback: string) =>
    paint ? rgb(paint, fallback) : legacy?.(property, fallback) ?? fallback;
  const colors = {
    Background: color(tokens?.background, "--surface-shell-rgb", dark ? "#202124" : "#fcfcfc"),
    Panel: color(tokens?.surface, "--bg-input", dark ? "#292a2e" : "#ffffff"),
    Text: color(tokens?.text, "--text-primary", dark ? "#eeeeee" : "#373737"),
    Muted: color(tokens?.muted, "--text-secondary", dark ? "#aaaaaa" : "#707070"),
    Accent: color(tokens?.accent, "--accent-color", dark ? "#88afff" : "#487bdb"),
    Selected: color(tokens?.selected, "--bg-selected", dark ? "#344668" : "#e6edfb"),
    Border: color(tokens?.border, "--border-light", dark ? "#45464c" : "#d5d5d5"),
    Radius: Math.round(bounded(tokens ? String(tokens.radius) : style.getPropertyValue("--radius-md"), 8, 0, 32)),
  };
  const font = firstFamily(style.getPropertyValue("--font-main")) || tokens?.fontFamilies?.[0] || "Segoe UI";
  const size = style.getPropertyValue("--clipboard-item-font-size");
  const themeSize = typeof tokens?.fontSize === "number" ? tokens.fontSize : 13;
  const locale = root.lang;
  return {
    Mode: mode,
    Locale: /^[a-zA-Z0-9-]{1,32}$/.test(locale) ? locale : "zh-CN",
    Opacity: bounded(style.getPropertyValue("--surface-opacity"), 0.65, 0, 1),
    Tokens: {
      ...colors,
      FontSize: Math.round(bounded(size || String(themeSize), 13, 8, 32)),
      FontFamilies: [new TextEncoder().encode(font).length <= 256 ? font : "Segoe UI"],
      Padding: 12, Gap: 8, RowHeight: 52, SearchHeight: 36, TransitionMs: 120, RegularWeight: 400, EmphasisWeight: 600,
    },
  };
}
