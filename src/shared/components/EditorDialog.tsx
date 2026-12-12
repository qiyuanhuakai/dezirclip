import { useEffect, type ReactNode, type RefObject } from "react";
import { X } from "lucide-react";
import { DialogView } from "@deziro/ui-react/dialog";
import { Button } from "@deziro/ui-react/controls";
import { LegacyModalStyles } from "./LegacyModalStyles";
import { requestMainEditorFocus } from "../lib/focus";
import "./editor-dialog.css";

interface EditorDialogProps {
  title: string;
  closeLabel: string;
  busy: boolean;
  onClose: () => void;
  children: ReactNode;
  wide?: boolean;
  initialFocus?: RefObject<HTMLElement | null>;
  descriptionId?: string;
  scoped?: boolean;
}

export const scopedEditorActionClasses = {
  root: "tag-manager-dialog-actions",
  cancel: "deziro-button",
  confirm: "deziro-button tag-manager-dialog-confirm",
};

export function EditorDialog({ title, closeLabel, busy, onClose, children, wide, initialFocus, descriptionId,
  scoped = false }: EditorDialogProps) {
  useEffect(requestMainEditorFocus, []);
  const CloseButton = scoped ? Button : "button";
  const dialog = <DialogView scoped={scoped} className={`${scoped ? "" : "confirm-dialog "}tag-manager-dialog${wide ? " tag-manager-dialog--wide" : ""}`}
    busy={busy} onDismiss={onClose} initialFocus={initialFocus} aria-describedby={descriptionId}>
    {titleId => <>
      <div className="tag-manager-dialog-heading">
        <h2 className={scoped ? "editor-dialog-title" : "confirm-dialog-title"} id={titleId}>{title}</h2>
        <CloseButton type="button" className={scoped ? "editor-dialog-close" : "btn-icon"} onClick={onClose} disabled={busy}
          aria-label={closeLabel} title={closeLabel}><X size={18} /></CloseButton>
      </div>
      {children}
    </>}
  </DialogView>;
  return scoped ? dialog : <LegacyModalStyles>{dialog}</LegacyModalStyles>;
}
