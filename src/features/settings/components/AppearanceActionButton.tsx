import { useContext, type ComponentPropsWithRef } from "react";
import { Button } from "@deziro/ui-react/controls";
import { SettingsTheme } from "../hooks/settingsTheme";

interface AppearanceActionButtonProps extends ComponentPropsWithRef<"button"> {
  danger?: boolean;
}

export default function AppearanceActionButton({ danger, className, ...props }: AppearanceActionButtonProps) {
  const scoped = useContext(SettingsTheme);
  if (scoped) {
    return <Button {...props} data-danger={danger || undefined}
      className={["appearance-action", className].filter(Boolean).join(" ")} />;
  }
  return <button type="button" {...props}
    className={["btn-icon settings-action", danger && "settings-remove", className].filter(Boolean).join(" ")} />;
}
