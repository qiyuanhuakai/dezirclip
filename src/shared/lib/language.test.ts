import { expect, it } from "vitest";
import { languagePreference, resolveLanguage } from "./language";

it("keeps the system preference distinct from the displayed language", () => {
  expect(languagePreference()).toBe("system");
  for (const [locale, expected] of Object.entries({
    "zh_CN.UTF-8": "zh", "zh-Hans-HK": "zh", "zh-TW": "tw", zh_HK: "tw", "zh-Hant": "tw",
    "zh-MO": "tw", "en-US": "en", "fr-FR": "en", C: "en", "": "en",
  })) {
    expect(resolveLanguage(undefined, locale)).toBe(expected);
    expect(resolveLanguage("system", locale)).toBe(expected);
    for (const saved of ["zh", "tw", "en"]) expect(resolveLanguage(saved, locale)).toBe(saved);
  }
});
