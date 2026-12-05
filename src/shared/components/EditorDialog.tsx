import { type ReactNode, type RefObject } from "react";
import { X } from "lucide-react";
import { DialogView } from "@deziro/ui-react/dialog";

interface EditorDialogProps {
  title: string;
  closeLabel: string;
  busy: boolean;
  onClose: () => void;
  children: ReactNode;
  wide?: boolean;
  initialFocus?: RefObject<HTMLElement | null>;
  descriptionId?: string;
}

export function EditorDialog({ title, closeLabel, busy, onClose, children, wide, initialFocus, descriptionId }: EditorDialogProps) {
  return <DialogView className={`confirm-dialog tag-manager-dialog${wide ? " tag-manager-dialog--wide" : ""}`}
    busy={busy} onDismiss={onClose} initialFocus={initialFocus} aria-describedby={descriptionId}>
    {titleId => <>
      <div className="tag-manager-dialog-heading">
        <h2 className="confirm-dialog-title" id={titleId}>{title}</h2>
        <button type="button" className="btn-icon" onClick={onClose} disabled={busy}
          aria-label={closeLabel} title={closeLabel}><X size={18} /></button>
      </div>
      {children}
    </>}
  </DialogView>;
}
