import { useContext } from "react";
import { ComboBox, type ComboBoxProps } from "@deziro/ui-react/controls";
import { requestMainEditorFocus } from "../../../shared/lib/focus";
import { SettingsTheme } from "../hooks/settingsTheme";

export default function SettingsComboBox(props: Omit<ComboBoxProps, "appearance" | "onActivate">) {
  const theme = useContext(SettingsTheme);
  return <ComboBox {...props} appearance={theme ? "default" : "desktop"} onActivate={requestMainEditorFocus} />;
}
