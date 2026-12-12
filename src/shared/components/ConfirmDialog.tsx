import { useEffect, useId, useRef } from "react";
import { Button } from "@deziro/ui-react/controls";
import { DialogActions, DialogView } from "@deziro/ui-react/dialog";
import { ThemeRoot, type ResolvedTheme } from "@deziro/ui-react/theme";
import { isBuiltinTheme } from "@deziro/ui-react/theme-ids";
import { confirmationActionClasses } from "./confirmationActionClasses";
import { requestMainEditorFocus } from "../lib/focus";
import { resolveBuiltinTheme } from "../lib/themeRuntime";
import { LegacyModalStyles } from "./LegacyModalStyles";
import "@deziro/ui-react/styles/core.css";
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
  useEffect(requestMainEditorFocus, []);

  if (recipe && !isBuiltinTheme(theme)) {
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
  return <LegacyModalStyles>
    <DialogView className="modal-overlay confirm-dialog-overlay" onDismiss={onClose}
      dismissOnBackdrop initialFocus={cancel} aria-describedby={messageId}>
      {titleId => <div className={["confirm-dialog", themeClass].filter(Boolean).join(" ")}>
        <div className="confirm-dialog-title" id={titleId}>{title}</div>
        <div className="confirm-dialog-message" id={messageId}>{message}</div>
        <DialogActions onCancel={onClose} onConfirm={onConfirm} cancelLabel={cancelLabel} confirmLabel={confirmLabel}
          cancelRef={cancel} classes={confirmationActionClasses} />
      </div>}
    </DialogView>
  </LegacyModalStyles>;
}
