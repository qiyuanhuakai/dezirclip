import { createContext } from "react";
import type { BuiltinTheme } from "../../../shared/lib/themePackage";

export const SettingsTheme = createContext<BuiltinTheme | undefined>(undefined);
