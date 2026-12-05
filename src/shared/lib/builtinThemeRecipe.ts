import type { ResolvedTheme } from "@deziro/ui-react/theme";
import acrylic from "@deziro/ui-react/recipes/acrylic.json";
import flatWhite from "@deziro/ui-react/recipes/macos.json";
import liquidGlass from "@deziro/ui-react/recipes/liquid-glass.json";
import mica from "@deziro/ui-react/recipes/mica.json";
import retro from "@deziro/ui-react/recipes/retro.json";
import sciFi from "@deziro/ui-react/recipes/scifi.json";
import type { BuiltinTheme } from "./themePackage";
import type { ThemeMode } from "./themePreference";

const recipes = { acrylic, macos: flatWhite, "liquid-glass": liquidGlass, mica, retro, scifi: sciFi };

export function builtinThemeRecipe(id: BuiltinTheme, mode: ThemeMode): ResolvedTheme {
  return { ...recipes[id].modes[mode], mode };
}
