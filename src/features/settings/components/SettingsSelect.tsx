import type { FocusEvent, PointerEvent } from "react";
import { Select, type SelectProps } from "@deziro/ui-react/controls";
import "@deziro/ui-react/styles/components/desktop-select.css";
import { invoke } from "../../../shared/lib/desktopInvoke";

function activateTrigger(event: FocusEvent<HTMLDivElement> | PointerEvent<HTMLDivElement>) {
  if (event.currentTarget.contains(event.target as Node)) {
    void invoke("activate_window_focus").catch(console.error);
  }
}

export default function SettingsSelect({ width = "160px", ...props }: Omit<SelectProps, "appearance"> & { width?: string }) {
  return (
    <div className="settings-themed-select" style={{ width }} onPointerDownCapture={activateTrigger} onFocusCapture={activateTrigger}>
      <Select {...props} appearance="desktop" />
    </div>
  );
}
