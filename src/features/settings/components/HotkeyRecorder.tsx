import { useContext, useEffect, useState } from "react";
import { invoke } from "../../../shared/lib/desktopInvoke";
import { Button } from "@deziro/ui-react/controls";
import { ShortcutKeys } from "@deziro/ui-react/patterns";
import { useHotkeyRecording } from "../../../shared/hooks/useHotkeyRecording";
import { hotkeyChord, shortcutDisplayKeys } from "../utils/hotkeyChord";
import { SettingsTheme } from "../hooks/settingsTheme";
import { SettingHelp } from "./SettingHelp";

interface HotkeyRecorderProps {
    readonly t: (key: string) => string;
    readonly labelKey: string;
    readonly hotkey: string;
    readonly recording: boolean;
    readonly setRecording: (val: boolean) => void;
    readonly onHotkeyChange: (val: string) => void | Promise<void>;
    readonly onClear?: () => void;
    readonly clearLabel?: string;
    readonly description?: string;
    readonly disabled?: boolean;
    readonly placeholder?: string;
    readonly allowMiddleMouse?: boolean;
}
const HotkeyRecorder = ({ t, labelKey, hotkey, recording, setRecording, onHotkeyChange, onClear, clearLabel, description, disabled = false, placeholder, allowMiddleMouse = false }: HotkeyRecorderProps) => {
    const scoped = useContext(SettingsTheme);
    const [recordingError, setRecordingError] = useState<string | null>(null);
    const [saving, setSaving] = useState(false);
    const blocked = disabled || saving;
    useEffect(() => {
        if (recording) return () => setRecording(false);
    }, [recording, setRecording]);
    const { record, cancel, nativeReady } = useHotkeyRecording({ recording: recording && !blocked,
        onRecorded: async value => {
            if (value === "MouseMiddle" && !allowMiddleMouse) {
                setRecordingError(t("hotkey_unavailable"));
                return;
            }
            setSaving(true);
            try { await onHotkeyChange(value); }
            catch (error) { setRecordingError(t("hotkey_register_failed") + String(error)); }
            finally { setSaving(false); }
        },
        onCancelled: () => setRecording(false),
        onError: error => setRecordingError(t("hotkey_register_failed") + String(error)),
    });
    const startRecording = () => {
        if (blocked) return;
        setRecordingError(null);
        setRecording(true);
        invoke("focus_clipboard_window").catch(console.error);
    };
    const handleKeyDown = (e: React.KeyboardEvent) => {
        if (blocked || e.repeat) return;
        if (!recording) {
            if (e.key === "Enter" || e.key === " ") {
                e.preventDefault();
                e.stopPropagation();
                startRecording();
            }
            return;
        }
        e.preventDefault();
        e.stopPropagation();
        if (e.key === "Escape" && !e.ctrlKey && !e.shiftKey && !e.altKey && !e.metaKey) {
            cancel();
            return;
        }
        const newHotkey = hotkeyChord(e);
        if (!newHotkey) return;
        record(newHotkey);
    };

    const label = t(labelKey);
    const active = recording && !blocked;
    const keys = hotkey ? shortcutDisplayKeys(hotkey) : [];
    const waiting = t("waiting_for_input");
    const reset = clearLabel ?? "Clear shortcut";
    return <div className="setting-item setting-item--detail hotkey-recorder">
        <div className="item-label-group">
            <div className="settings-label-line">
                <span className="item-label">{label}</span>
                {(description || (onClear && hotkey)) && <SettingHelp label={label} helpLabel={t("settings_help")}>
                    {description}
                    {onClear && hotkey && <Button
                        className={scoped ? "hotkey-clear-action" : "btn-icon btn-icon-data-action hotkey-clear-action"}
                        disabled={blocked || recording} onClick={onClear}>
                        {scoped ? reset : <span>{reset}</span>}
                    </Button>}
                </SettingHelp>}
            </div>
        </div>
        <div className="hotkey-binding">
            <ShortcutKeys appearance={scoped ? "scoped" : "desktop"} keys={keys} recording={active}
                placeholder={active ? waiting : placeholder || t("not_set")} unset={!placeholder}
                role="button" aria-label={label} aria-description={active ? waiting : keys.join("+") || undefined}
                aria-pressed={active} aria-busy={saving || (recording && !nativeReady)}
                aria-disabled={blocked} tabIndex={blocked ? -1 : 0}
                onClick={event => { startRecording(); event.currentTarget.focus(); }} onKeyDown={handleKeyDown}
                onMouseDown={event => {
                    if (!recording || blocked || event.button !== 1) return;
                    event.preventDefault();
                    if (allowMiddleMouse) record("MouseMiddle");
                }}
                onBlur={() => setRecording(false)} />
        </div>
        {recordingError && <p className="hotkey-recording-error" role="alert">{recordingError}</p>}
    </div>;
};

export default HotkeyRecorder;
