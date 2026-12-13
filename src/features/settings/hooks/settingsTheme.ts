import { createContext } from "react";
import type { ResolvedTheme } from "@deziro/ui-react/theme";

export const SettingsTheme = createContext<string | undefined>(undefined);
export const SettingsPortableRecipe = createContext<ResolvedTheme | undefined>(undefined);
