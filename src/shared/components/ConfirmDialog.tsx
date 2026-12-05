import { useEffect, useId, useRef } from "react";
import { DialogActions, DialogView } from "@deziro/ui-react/dialog";
import { invoke } from "../lib/desktopInvoke";
import { resolveBuiltinTheme } from "../lib/themeRuntime";

interface Props {
  open: boolean;
  theme: string;
  title: string;
  message: string;
  confirmLabel: string;
  cancelLabel: string;
  onConfirm: () => void;
  onClose: () => void;
}

export const confirmationActionClasses = {
  root: "confirm-dialog-buttons",
  cancel: "confirm-dialog-button",
  confirm: "confirm-dialog-button primary",
};

export default function ConfirmDialog({ theme, open, title, message, confirmLabel, cancelLabel, onConfirm, onClose }: Props) {
  const messageId = useId();
  const cancel = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    if (open && !document.hasFocus()) void invoke("activate_window_focus").catch(console.error);
  }, [open]);
  if (!open) return null;

  const themeClass = theme.startsWith("custom:") ? undefined : "theme-" + resolveBuiltinTheme(theme);
  return <DialogView className="modal-overlay confirm-dialog-overlay" onDismiss={onClose}
    dismissOnBackdrop initialFocus={cancel} aria-describedby={messageId}>
    {titleId => <div className={["confirm-dialog", themeClass].filter(Boolean).join(" ")}>
      <div className="confirm-dialog-title" id={titleId}>{title}</div>
      <div className="confirm-dialog-message" id={messageId}>{message}</div>
      <DialogActions onCancel={onClose} onConfirm={onConfirm} cancelLabel={cancelLabel} confirmLabel={confirmLabel}
        cancelRef={cancel} classes={confirmationActionClasses} />
    </div>}
  </DialogView>;
}
