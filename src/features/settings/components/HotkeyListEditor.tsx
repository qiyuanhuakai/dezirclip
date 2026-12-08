import { X } from "lucide-react";
import { ShortcutKeys, ShortcutRemove } from "@deziro/ui-react/patterns";
import { useContext, useEffect, useState, useSyncExternalStore } from "react";
import { captureSettingsAccess } from "../../../shared/desktop/settings";
import { getMainSettingsInstance } from "../../../shared/lib/privacySession";
import { createHotkeyBindings } from "../controller/hotkeyBindings";
import { SettingsTheme } from "../hooks/settingsTheme";
import { shortcutDisplayKeys } from "../utils/hotkeyChord";
import HotkeyRecorder from "./HotkeyRecorder";

export default function HotkeyListEditor({ t, labelKey, hotkeys, recording, setRecording, onAdd, onRemove, canRemove, disabled = false, allowMiddleMouse = true }: {
  readonly t: (key: string) => string;
  readonly labelKey: string;
  readonly hotkeys: readonly string[];
  readonly recording: boolean;
  readonly setRecording: (value: boolean) => void;
  readonly onAdd: (hotkey: string, options?: { readonly skipAvailabilityCheck?: boolean }) => Promise<boolean>;
  readonly onRemove: (hotkey: string) => Promise<boolean>;
  readonly canRemove?: (hotkey: string) => boolean;
  readonly disabled?: boolean;
  readonly allowMiddleMouse?: boolean;
}) {
  const scoped = useContext(SettingsTheme);
  const [bindings] = useState(createHotkeyBindings);
  const { saving, failure } = useSyncExternalStore(bindings.subscribe, bindings.getSnapshot);
  const error = failure?.kind === "unavailable" ? t("hotkey_unavailable")
    : failure?.kind === "error" ? t("hotkey_register_failed") + failure.detail : null;
  useEffect(() => () => bindings.retire(), [bindings]);
  const changeBinding = (kind: "add" | "remove", value: string) => {
    if (disabled) return;
    const host = getMainSettingsInstance();
    const access = captureSettingsAccess();
    void bindings.change({ kind, value }, {
      isCurrent: () => getMainSettingsInstance() === host && (!access || access.isCurrent()),
      add: onAdd,
      remove: onRemove,
    });
  };
  const appearance = scoped ? "scoped" : "desktop";
  return <div className="setting-item no-border column hotkey-list-editor">
    <HotkeyRecorder t={t} labelKey={labelKey} hotkey="" placeholder={`+ ${t(labelKey)}`}
      recording={recording} setRecording={setRecording} disabled={disabled || saving} allowMiddleMouse={allowMiddleMouse}
      onHotkeyChange={value => changeBinding("add", value)} />
    <div className="hotkey-list">
      {hotkeys.map((value, index) => {
        const keys = shortcutDisplayKeys(value);
        const label = t("delete") + " " + keys.join("+");
        const showRemove = hotkeys.length > 1 && (!canRemove || canRemove(value));
        return <div key={value + index} className="hotkey-binding">
          <ShortcutKeys appearance={appearance} keys={keys} className="hotkey-binding-value" />
          {showRemove && (scoped
            ? <ShortcutRemove disabled={disabled || saving} label={label} onClick={() => changeBinding("remove", value)} />
            : <button type="button" className="btn-icon btn-icon-scalable btn-icon-size-hotkey"
                aria-label={label} title={label} disabled={disabled || saving} onClick={() => changeBinding("remove", value)}>
                <X size={12} strokeWidth={2.6} aria-hidden="true" />
            </button>)}
        </div>;
      })}
      {hotkeys.length === 0 && <ShortcutKeys appearance={appearance} keys={[]} placeholder={t("not_set")}
        className="hotkey-binding-value" unset />}
    </div>
    {error && <p className="hotkey-recording-error" role="alert">{error}</p>}
  </div>;
}
