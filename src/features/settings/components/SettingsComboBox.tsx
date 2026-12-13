import { useContext } from "react";
import { ComboBox, type ComboBoxProps } from "@deziro/ui-react/controls";
import { ThemeRoot } from "@deziro/ui-react/theme";
import { requestMainEditorFocus } from "../../../shared/lib/focus";
import { SettingsPortableRecipe } from "../hooks/settingsTheme";

export default function SettingsComboBox(props: Omit<ComboBoxProps, "appearance" | "onActivate">) {
  const recipe = useContext(SettingsPortableRecipe);
  // Built-in presets and saved CSS both supply desktop select variables.
  if (!recipe) return <ComboBox {...props} appearance="desktop" onActivate={requestMainEditorFocus} />;
  return (
    <ThemeRoot theme={recipe} className="settings-combo-scope">
      <ComboBox {...props} onActivate={requestMainEditorFocus} />
    </ThemeRoot>
  );
}
