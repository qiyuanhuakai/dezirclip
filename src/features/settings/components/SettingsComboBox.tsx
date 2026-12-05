import { useContext } from "react";
import { ComboBox, type ComboBoxProps } from "@deziro/ui-react/controls";
import { invoke } from "../../../shared/lib/desktopInvoke";
import { SettingsChoiceTheme } from "../hooks/settingsChoiceTheme";

const activate = () => { void invoke("activate_window_focus").catch(console.error); };

export default function SettingsComboBox(props: Omit<ComboBoxProps, "appearance" | "onActivate">) {
  const theme = useContext(SettingsChoiceTheme);
  return <ComboBox {...props} appearance={theme === "scoped" ? "default" : "desktop"} onActivate={activate} />;
}
