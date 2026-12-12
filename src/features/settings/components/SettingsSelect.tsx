import type { FocusEvent, PointerEvent } from "react";
import { Select, type SelectProps } from "@deziro/ui-react/controls";
import "@deziro/ui-react/styles/components/desktop-select.css";
import { requestMainEditorFocus } from "../../../shared/lib/focus";

function activateTrigger(event: FocusEvent<HTMLDivElement> | PointerEvent<HTMLDivElement>) {
  if (event.currentTarget.contains(event.target as Node)) {
    requestMainEditorFocus();
  }
}

export default function SettingsSelect({ width = "160px", ...props }: Omit<SelectProps, "appearance"> & { width?: string }) {
  return (
    <div className="settings-themed-select" style={{ width }} onPointerDownCapture={activateTrigger} onFocusCapture={activateTrigger}>
      <Select {...props} appearance="desktop" />
    </div>
  );
}
