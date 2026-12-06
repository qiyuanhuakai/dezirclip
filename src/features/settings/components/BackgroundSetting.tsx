import type { ReactNode } from "react";
import { Trash2 } from "lucide-react";
import AppearanceActionButton from "./AppearanceActionButton";

interface BackgroundSettingProps {
  label: string;
  chooseLabel: string;
  clearLabel: string;
  filename?: string;
  disabled: boolean;
  onChoose: () => void;
  onClear: () => void;
  children?: ReactNode;
}

export default function BackgroundSetting({
  label, chooseLabel, clearLabel, filename, disabled, onChoose, onClear, children,
}: BackgroundSettingProps) {
  return <div className="setting-item column no-border settings-background">
    <div className="settings-background-controls">
      <span className="item-label">{label}</span>
      <AppearanceActionButton className="settings-action--compact settings-background-choose"
        disabled={disabled} onClick={onChoose}>{chooseLabel}</AppearanceActionButton>
      {filename && <AppearanceActionButton className="settings-remove-icon settings-background-clear" danger
        aria-label={clearLabel} title={clearLabel} disabled={disabled} onClick={onClear}>
        <Trash2 size={14} aria-hidden="true" />
      </AppearanceActionButton>}
    </div>
    {filename && <div className="settings-background-file">{filename}</div>}
    {children}
  </div>;
}
