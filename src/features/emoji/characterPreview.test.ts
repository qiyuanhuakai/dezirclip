import { describe, expect, it } from "vitest";
import catalogData from "../../../assets/catalogs/emoji.json";
import { createCharacterSearch } from "./characterCatalog";
import { emojiPreview, hasSymbolPreview, symbolPreview } from "./characterPreview";

const searchCharacters = createCharacterSearch(catalogData);

describe("character previews", () => {
  it("has offline artwork for every flag in the catalog", () => {
    const flags = searchCharacters("emoji", "").find(group => group.id === "flags")!.entries;
    expect(flags.length).toBeGreaterThan(250);
    for (const { value } of flags) expect(emojiPreview(value)?.type).toBe("sprite");
  });

  it("has glyphs for Greek letters, music and math", () => {
    for (const glyph of ["π", "𝄞", "⩽"]) {
      expect(hasSymbolPreview(glyph)).toBe(true);
      expect(symbolPreview(glyph).type).toBe("font");
    }
  });

  it("has offline previews for every catalog symbol, including search results", () => {
    const value = "\u{1CC00}";
    const symbols = catalogData.symbols.flatMap(group => group.entries.map(entry => entry.value));
    expect(symbols.filter(symbol => !hasSymbolPreview(symbol))).toEqual([]);
    for (const glyph of ["「", "」", value]) expect(symbolPreview(glyph).type).toBe("font");
    const matches = searchCharacters("symbols", "U+1CC00").flatMap(group => group.entries);
    expect(matches.some(entry => entry.value === value)).toBe(true);
  });
});
