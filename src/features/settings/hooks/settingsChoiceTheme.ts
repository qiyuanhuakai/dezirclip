import { createContext } from "react";

export const SettingsChoiceTheme = createContext<"scoped" | "legacy">("legacy");
