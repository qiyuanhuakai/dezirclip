import { DisclosureView } from "@deziro/ui-react/controls";

interface ClipboardOcrResultProps {
  label: string;
  toggleLabel: string;
  text: string;
  expanded: boolean;
  protectedContent: boolean;
  onToggle: () => void;
}

export function ClipboardOcrResult({
  label, toggleLabel, text, expanded, protectedContent, onToggle,
}: ClipboardOcrResultProps) {
  return <DisclosureView label={label} open={expanded} onOpenChange={onToggle}
    className="ocr-text-section" data-testid="ocr-section"
    data-privacy-protected={protectedContent ? "true" : undefined}
    onDragStart={event => { if (protectedContent) event.preventDefault(); }}
    renderTrigger={({ children, onClick, ...button }) => <button {...button}
      className="btn-icon ocr-text-toggle" data-testid="ocr-toggle" title={toggleLabel} aria-label={toggleLabel}
      onClick={event => { event.stopPropagation(); onClick?.(event); }}>
      <span aria-hidden="true">{expanded ? "▼" : "▶"}</span>{children}
    </button>}>
    {expanded && <div className="ocr-text-content" data-testid="ocr-text" onClick={event => event.stopPropagation()}>
      {text}
    </div>}
  </DisclosureView>;
}
