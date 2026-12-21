import { afterEach, describe, expect, it, vi } from "vitest";
import flatWhite from "@deziro/ui-react/recipes/macos.json";
import { applyClipboardFontSizes, applyFontOverrides, applySurfaceOpacity } from "../lib/appearanceRuntime";
import { replaceCustomThemes } from "../lib/themeCatalog";
import { resolveWindowMaterial } from "../lib/themeRuntime";
import { nativeSurfaceAppearance } from "./nativeSurfaceAppearance";

afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  replaceCustomThemes([]);
  document.documentElement.removeAttribute("style");
  document.body.removeAttribute("style");
});

describe("native preview palette", () => {
  it("reads all built-ins without sampling the document or allocating a canvas", () => {
    const getStyle = vi.spyOn(window, "getComputedStyle");
    const canvas = vi.spyOn(HTMLCanvasElement.prototype, "getContext");
    for (const theme of ["mica", "acrylic", "macos", "scifi", "retro", "liquid-glass", "cove", "folio"]) {
      for (const mode of ["light", "dark"] as const) {
        const { Tokens, Mode } = nativeSurfaceAppearance(theme, mode);
        expect(Mode).toBe(mode);
        for (const color of [Tokens.Background, Tokens.Panel, Tokens.Text, Tokens.Muted, Tokens.Accent, Tokens.Selected, Tokens.Border]) {
          expect(color).toMatch(/^#[0-9a-f]{6}$/i);
        }
      }
    }
    for (const missing of ["unknown", "custom:missing"]) {
      expect(nativeSurfaceAppearance(missing, "light")).toEqual(nativeSurfaceAppearance("mica", "light"));
    }
    expect(getStyle).not.toHaveBeenCalled();
    expect(canvas).not.toHaveBeenCalled();
  });

  it("passes Cove's own material and preview radius through the native bridge", () => {
    expect(resolveWindowMaterial("acrylic")).toBe("acrylic");
    expect(resolveWindowMaterial("cove")).toBe("cove");
    for (const mode of ["light", "dark"] as const) {
      expect(nativeSurfaceAppearance("cove", mode).Tokens.Radius).toBe(16);
    }
  });

  it("respects live overrides and keeps the requested preview mode", () => {
    applyFontOverrides("Notes, Book", "");
    applyClipboardFontSizes(60, 12);
    applySurfaceOpacity(0);
    const appearance = nativeSurfaceAppearance("macos", "dark");
    expect(appearance.Opacity).toBe(0);
    expect(appearance.Tokens.FontSize).toBe(32);
    expect(appearance.Tokens.FontFamilies).toEqual(["Notes, Book"]);
    expect(appearance.Tokens.Text).toBe(flatWhite.modes.dark.tokens.text.slice(0, 7));
  });

  it("uses the portable palette even when the base theme has a different accent", () => {
    const recipe = structuredClone(flatWhite);
    recipe.modes.dark.tokens.accent = recipe.modes.dark.colors.accent = "#fea111cc";
    replaceCustomThemes([{ format: "dezirclip-theme", version: 2, id: "ocean", name: "Ocean", base: "macos", recipe }]);
    expect(nativeSurfaceAppearance("custom:ocean", "dark").Tokens.Accent).toBe("#fea111");
  });

  it("still resolves imported document colors and clamps legacy dimensions", () => {
    replaceCustomThemes([{ format: "dezirclip-theme", version: 1, id: "legacy", name: "Legacy", base: "mica",
      css: ":root.theme-custom { --accent-color: rgb(44 77 88); }" }]);
    document.documentElement.style.setProperty("--accent-color", "rgb(44 77 88)");
    document.documentElement.style.setProperty("--radius-md", "90px");
    vi.stubGlobal("CSS", { supports: () => true });
    const ctx = { clearRect: vi.fn(), fillRect: vi.fn(), getImageData: () => ({ data: new Uint8ClampedArray([44, 77, 88, 255]) }) };
    vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue(ctx as unknown as CanvasRenderingContext2D);
    const appearance = nativeSurfaceAppearance("custom:legacy", "light");
    expect(appearance.Tokens.Accent).toBe("#2c4d58");
    expect(appearance.Tokens.Radius).toBe(32);
  });
});
