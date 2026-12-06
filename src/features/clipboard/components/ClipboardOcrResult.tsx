import { Button, DisclosureView } from "@deziro/ui-react/controls";

interface ClipboardOcrResultProps {
  label: string;
  toggleLabel: string;
  text: string;
  expanded: boolean;
  protectedContent: boolean;
  onToggle: () => void;
  scoped?: boolean;
}

export function ClipboardOcrResult({
  label, toggleLabel, text, expanded, protectedContent, onToggle, scoped = false,
}: ClipboardOcrResultProps) {
  const Trigger = scoped ? Button : "button";
  return <DisclosureView label={label} open={expanded} onOpenChange={onToggle}
    className={scoped ? "history-ocr-disclosure" : "ocr-text-section"} data-testid="ocr-section"
    data-privacy-protected={protectedContent ? "true" : undefined}
    onDragStart={event => { if (protectedContent) event.preventDefault(); }}
    renderTrigger={({ children, onClick, ...button }) => <Trigger {...button}
      className={scoped ? "history-ocr-trigger" : "btn-icon ocr-text-toggle"} data-testid="ocr-toggle" title={toggleLabel} aria-label={toggleLabel}
      onClick={event => { event.stopPropagation(); onClick?.(event); }}>
      <span aria-hidden="true">{expanded ? "▼" : "▶"}</span>{children}
    </Trigger>}>
    {expanded && <div className={scoped ? "history-ocr-content" : "ocr-text-content"} data-testid="ocr-text" onClick={event => event.stopPropagation()}>
      {text}
    </div>}
  </DisclosureView>;
}
