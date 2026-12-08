export type { ThemeMode } from "@deziro/ui-react/theme-ids";
import type { ThemeMode } from "@deziro/ui-react/theme-ids";

export type ThemeColorMode = "light" | "dark" | "system";

export const mediaSystemIsDark = (): boolean =>
  !!window.matchMedia?.("(prefers-color-scheme: dark)").matches;

export const normalizeColorMode = (raw: string): ThemeColorMode =>
  raw === "light" || raw === "dark" ? raw : "system";

export const resolveThemeMode = (colorMode: ThemeColorMode, systemIsDark: boolean): ThemeMode =>
  colorMode === "system" ? (systemIsDark ? "dark" : "light") : colorMode;
