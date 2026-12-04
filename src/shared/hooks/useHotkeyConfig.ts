import { useCallback, useEffect, useState } from "react";
import { createHotkeyConfiguration } from "../../features/settings/controller/hotkeyConfiguration";
import { captureSettingsAccess } from "../desktop/settings";
import { invoke } from "../lib/desktopInvoke";
import { getMainSettingsInstance } from "../lib/privacySession";

interface UseHotkeyConfigOptions {
  hotkey: string;
  setHotkey: (val: string) => void;
  sequentialHotkey: string;
  setSequentialHotkey: (val: string) => void;
  richPasteHotkey: string;
  setRichPasteHotkey: (val: string) => void;
  searchHotkey: string;
  setSearchHotkey: (val: string) => void;
  sequentialMode: boolean;
  setIsRecording: (val: boolean) => void;
  saveAppSetting: (type: string, value: string) => void;
  t: (key: string) => string;
  pushToast: (msg: string, duration?: number) => number;
}

const labels = {
  main: "global_hotkey",
  sequential: "sequential_paste_hotkey_label",
  rich: "rich_paste_hotkey_label",
  search: "search_hotkey_label",
};

const commands = {
  sequential: "set_sequential_hotkey",
  rich: "set_rich_paste_hotkey",
  search: "set_search_hotkey",
} as const;

export const useHotkeyConfig = ({
  hotkey, setHotkey, sequentialHotkey, setSequentialHotkey, richPasteHotkey, setRichPasteHotkey,
  searchHotkey, setSearchHotkey, sequentialMode, setIsRecording, saveAppSetting, t, pushToast,
}: UseHotkeyConfigOptions) => {
  const [configuration] = useState(() => createHotkeyConfiguration({
    main: hotkey, sequential: sequentialHotkey, rich: richPasteHotkey, search: searchHotkey, sequentialMode,
  }));
  useEffect(() => configuration.sync({
    main: hotkey, sequential: sequentialHotkey, rich: richPasteHotkey, search: searchHotkey, sequentialMode,
  }), [configuration, hotkey, sequentialHotkey, richPasteHotkey, searchHotkey, sequentialMode]);

  const notifyConflict = useCallback((mode: keyof typeof labels) => {
    pushToast(t("hotkey_conflict_toast").replace("{name}", t(labels[mode])), 5000);
  }, [pushToast, t]);

  const checkHotkeyConflict = useCallback((value: string, mode: keyof typeof labels) => {
    const conflict = configuration.conflict(value, mode);
    if (conflict) notifyConflict(conflict);
    return !!conflict;
  }, [configuration, notifyConflict]);

  const change = useCallback((request: Parameters<typeof configuration.change>[0]) => {
    const host = getMainSettingsInstance();
    const access = captureSettingsAccess();
    const setters = { main: setHotkey, sequential: setSequentialHotkey, rich: setRichPasteHotkey, search: setSearchHotkey };
    const errorText = (error: unknown) => (error instanceof Error ? error.message : String(error ?? "")).trim() || t("hotkey_unavailable");
    const availabilityError = (value: string, error: unknown) => new Error(`${value}: ${errorText(error)}`);
    return configuration.change(request, {
      isCurrent: () => getMainSettingsInstance() === host && (!access || access.isCurrent()),
      testAvailable: value => invoke<boolean>("test_hotkey_available", { hotkey: value }),
      registerMain: value => invoke("register_hotkey", { hotkey: value }),
      saveMain: import.meta.env.MODE === "mygo" ? undefined : value => saveAppSetting("hotkey", value),
      registerAction: (mode, value) => invoke(commands[mode], { hotkey: value }),
      apply: (mode, value) => setters[mode](value),
      finishRecording: () => setIsRecording(false),
      availabilityError,
      notify(notice) {
        if (notice.kind === "conflict") notifyConflict(notice.mode);
        else if (notice.kind === "unavailable") {
          pushToast(notice.value ? availabilityError(notice.value, notice.error).message : t("hotkey_unavailable"), 5000);
        } else {
          const message = notice.main ? String(notice.error ?? "") : errorText(notice.error);
          pushToast(t("hotkey_register_failed") + message, notice.main ? 3000 : 5000);
        }
      },
    });
  }, [configuration, notifyConflict, pushToast, saveAppSetting, setHotkey, setIsRecording, setRichPasteHotkey, setSearchHotkey, setSequentialHotkey, t]);

  const updateHotkey = useCallback(async (value: string) => { await change({ kind: "replace", value }); }, [change]);
  const addMainHotkey = useCallback((value: string, options?: { skipAvailabilityCheck?: boolean }) =>
    change({ kind: "add", value, skipAvailabilityCheck: options?.skipAvailabilityCheck }), [change]);
  const removeMainHotkey = useCallback((value: string) => change({ kind: "remove", value }), [change]);
  const updateSequentialHotkey = useCallback(async (value: string) => { await change({ kind: "action", mode: "sequential", value }); }, [change]);
  const updateRichPasteHotkey = useCallback(async (value: string) => { await change({ kind: "action", mode: "rich", value }); }, [change]);
  const updateSearchHotkey = useCallback(async (value: string) => { await change({ kind: "action", mode: "search", value }); }, [change]);

  return { checkHotkeyConflict, updateHotkey, addMainHotkey, removeMainHotkey, updateSequentialHotkey, updateRichPasteHotkey, updateSearchHotkey };
};
