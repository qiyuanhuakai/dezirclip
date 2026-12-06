import { HotkeyError, HotkeyList, HotkeyListLayout } from "@deziro/ui-react/components/HotkeyBinding";
import { useContext, useEffect, useState, useSyncExternalStore } from "react";
import { captureSettingsAccess } from "../../../shared/desktop/settings";
import { getMainSettingsInstance } from "../../../shared/lib/privacySession";
import { createHotkeyBindings } from "../controller/hotkeyBindings";
import { SettingsTheme } from "../hooks/settingsTheme";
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
  return <HotkeyListLayout>
    <HotkeyRecorder t={t} labelKey={labelKey} hotkey="" placeholder={`+ ${t(labelKey)}`}
      recording={recording} setRecording={setRecording} disabled={disabled || saving} allowMiddleMouse={allowMiddleMouse}
      onHotkeyChange={value => changeBinding("add", value)} />
    <HotkeyList appearance={scoped ? "scoped" : "desktop"} values={hotkeys} emptyLabel={t("not_set")} removeLabel={t("delete")}
      disabled={disabled || saving} canRemove={canRemove}
      onRemove={value => changeBinding("remove", value)} />
    <HotkeyError message={error} />
  </HotkeyListLayout>;
}
