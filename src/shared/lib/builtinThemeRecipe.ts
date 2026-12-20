import type { ResolvedTheme } from "@deziro/ui-react/theme";
import acrylic from "@deziro/ui-react/recipes/acrylic.json";
import flatWhite from "@deziro/ui-react/recipes/macos.json";
import liquidGlass from "@deziro/ui-react/recipes/liquid-glass.json";
import mica from "@deziro/ui-react/recipes/mica.json";
import retro from "@deziro/ui-react/recipes/retro.json";
import sciFi from "@deziro/ui-react/recipes/scifi.json";
import { DEFAULT_BUILTIN_THEME, isBuiltinTheme, type BuiltinTheme } from "./themePackage";
import { getThemePackage } from "./themeCatalog";
import type { ThemeMode } from "./themePreference";

const recipes = { acrylic, macos: flatWhite, "liquid-glass": liquidGlass, mica, retro, scifi: sciFi };

export function builtinThemeRecipe(id: BuiltinTheme, mode: ThemeMode): ResolvedTheme {
  return { ...recipes[id].modes[mode], mode };
}

export function portableThemeRecipe(selection: string, mode: ThemeMode): ResolvedTheme | undefined {
  const custom = getThemePackage(selection);
  return custom && custom.version !== 1 ? custom.recipe.modes[mode] : undefined;
}

export function selectedThemeRecipe(selection: string, mode: ThemeMode): ResolvedTheme | undefined {
  if (isBuiltinTheme(selection)) return builtinThemeRecipe(selection, mode);
  const custom = getThemePackage(selection);
  // Keep the saved ID while the catalog is loading. Only confirmed CSS
  // documents need the compatibility renderer.
  if (!custom) return builtinThemeRecipe(DEFAULT_BUILTIN_THEME, mode);
  return custom && custom.version !== 1 ? custom.recipe.modes[mode] : undefined;
}
