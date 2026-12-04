import { useEffect } from "react";
import Dialog, { type ConfirmDialogProps } from "@deziro/ui-react/components/ConfirmDialog";
import { invoke } from "../lib/desktopInvoke";
import { resolveBuiltinTheme } from "../lib/themeRuntime";

type Props = Omit<ConfirmDialogProps, "themeClass"> & { theme: string };

export default function ConfirmDialog({ theme, open, ...props }: Props) {
  useEffect(() => {
    if (open && !document.hasFocus()) void invoke("activate_window_focus").catch(console.error);
  }, [open]);
  const themeClass = theme.startsWith("custom:") ? undefined : "theme-" + resolveBuiltinTheme(theme);
  return <Dialog {...props} open={open} themeClass={themeClass} />;
}
