import { useEffect, useId, useLayoutEffect, useRef } from "react";
import { Button } from "@deziro/ui-react/controls";
import { DialogActions, DialogView } from "@deziro/ui-react/dialog";
import { ThemeRoot, type ResolvedTheme } from "@deziro/ui-react/theme";
import { confirmationActionClasses } from "./confirmationActionClasses";
import { invoke } from "../lib/desktopInvoke";
import { resolveBuiltinTheme } from "../lib/themeRuntime";
import { restoreImportedThemeOrder } from "../lib/themeStylesheet";
import "@deziro/ui-react/styles/core.css";
import "../../styles/legacy-modal.css";
import "./confirmation-dialog.css";

interface Props {
  theme: string;
  recipe?: ResolvedTheme;
  title: string;
  message: string;
  confirmLabel: string;
  cancelLabel: string;
  onConfirm: () => void;
  onClose: () => void;
}

export default function ConfirmDialog({ theme, recipe, title, message, confirmLabel, cancelLabel, onConfirm, onClose }: Props) {
  const messageId = useId();
  const cancel = useRef<HTMLButtonElement>(null);
  useLayoutEffect(restoreImportedThemeOrder, []);
  useEffect(() => {
    if (!document.hasFocus()) void invoke("activate_window_focus").catch(console.error);
  }, []);

  if (recipe) {
    return <ThemeRoot theme={recipe} overrides={{ fontSize: undefined }}>
      <DialogView scoped className="main-confirmation" onDismiss={onClose}
        dismissOnBackdrop initialFocus={cancel} aria-describedby={messageId}>
        {titleId => <div className="deziro-dialog-content">
          <h2 id={titleId}>{title}</h2>
          <p id={messageId}>{message}</p>
          <div className="main-confirmation-actions">
            <Button ref={cancel} onClick={onClose}>{cancelLabel}</Button>
            <Button tone="primary" onClick={onConfirm}>{confirmLabel}</Button>
          </div>
        </div>}
      </DialogView>
    </ThemeRoot>;
  }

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
