import { ComboBox, type ComboBoxProps } from "@deziro/ui-react/controls";
import { invoke } from "../../../shared/lib/desktopInvoke";

const activate = () => { void invoke("activate_window_focus").catch(console.error); };

export default function SettingsComboBox(props: Omit<ComboBoxProps, "appearance" | "onActivate">) {
  return <ComboBox {...props} appearance="desktop" onActivate={activate} />;
}
