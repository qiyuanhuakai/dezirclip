import type { Locale } from "../types";

export type LanguagePreference = Locale | "system";

export function languagePreference(value?: string): LanguagePreference {
  return value === "zh" || value === "tw" || value === "en" ? value : "system";
}

export function systemLanguage(): string {
  // WebKitGTK may report its own language instead of the process message locale.
  const runtime = globalThis as typeof globalThis & { __DZC_SYSTEM_LANGUAGE__?: string };
  return runtime.__DZC_SYSTEM_LANGUAGE__ ?? globalThis.navigator?.language ?? "en";
}

export function resolveLanguage(saved?: string, system = systemLanguage()): Locale {
  const preference = languagePreference(saved);
  if (preference !== "system") return preference;
  const [language, ...parts] = system.trim().toLowerCase().split(/[.@]/)[0].split(/[-_]/);
  if (language !== "zh") return "en";
  if (parts.includes("hans")) return "zh";
  return parts.some(part => ["tw", "hk", "mo", "hant"].includes(part)) ? "tw" : "zh";
}

export function documentLanguage(locale: Locale) {
  return locale === "en" ? "en" : locale === "tw" ? "zh-Hant" : "zh-Hans";
}
