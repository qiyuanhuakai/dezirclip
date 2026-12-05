import { useCallback, useRef, useState, type Dispatch, type SetStateAction } from "react";
import { emit } from "@tauri-apps/api/event";
import { createSettingsWrites } from "../../features/settings/controller/settingsWrites";
import {
  privacyDetectionKindsKey, privacyProtectionKey, setPrivacyDetectionKind, type PrivacyDetectionKind,
} from "../../features/settings/controller/privacyProtectionSettings";
import { captureSettingsAccess, desktopSettings, type SettingsAccess } from "../desktop/settings";
import { getMainSettingsInstance } from "../lib/privacySession";

const confirmedKeys = new Set([
  "app.excluded_source_apps", "app.quick_paste_enabled", "app.screenshot_enabled",
  "app.quick_paste_hotkey", "app.screenshot_hotkey", "app.screenshot_full_hotkey",
  "app.delete_after_paste", "app.move_to_top_after_paste",
  "app.text", "app.rich_text", "app.image", "app.video", "app.code", "app.url",
]);

function captureWriteScope() {
  const access = captureSettingsAccess();
  const instance = getMainSettingsInstance();
  return {
    access,
    instance,
    isCurrent: () => import.meta.env.MODE === "mygo"
      ? access?.isCurrent() === true
      : !instance || getMainSettingsInstance() === instance,
  };
}

function persistStartupAppearance(key: string, value: string | undefined) {
  const storageKey = key === "app.theme" ? "dezirclip_theme"
    : key === "app.color_mode" ? "dezirclip_color_mode"
    : key === "app.compact_mode" ? "dezirclip_compact_mode" : null;
  if (!storageKey) return;
  try {
    if (value === undefined) localStorage.removeItem(storageKey);
    else localStorage.setItem(storageKey, value);
  } catch { /* Storage can be unavailable in the webview. */ }
}

interface SettingsWritesOptions {
  settings: Record<string, string>;
  setSettings: Dispatch<SetStateAction<Record<string, string>>>;
  setCustomBackground(value: string): void;
  t(key: string): string;
  pushToast(message: string): number;
}

export function useSettingsWrites({ settings, setSettings, setCustomBackground, t, pushToast }: SettingsWritesOptions) {
  const [controller] = useState(createSettingsWrites);
  const settingsRef = useRef(settings);
  settingsRef.current = settings;

  const save = useCallback((key: string, value: string, optimistic: boolean) => {
    const { access, instance, isCurrent } = captureWriteScope();
    const privacyPolicy = key === privacyProtectionKey || key === privacyDetectionKindsKey;
    if (privacyPolicy && import.meta.env.MODE !== "mygo" && !instance) {
      pushToast(t("privacy_action_failed"));
      return Promise.resolve(false);
    }
    return controller.save({ key, value }, settingsRef.current[key], optimistic, {
      isCurrent,
      write: change => desktopSettings.save(change, access, instance ?? undefined),
      read: desktopSettings.read,
      publish: (savedKey, next, phase) => {
        setSettings(previous => {
          if (!isCurrent() || next === previous[savedKey]) return previous;
          const updated = { ...previous };
          if (next === undefined) delete updated[savedKey];
          else updated[savedKey] = next;
          return updated;
        });
        if (phase !== "draft") persistStartupAppearance(savedKey, next);
        if (savedKey === "app.custom_background" && phase === "restored") setCustomBackground(next ?? "");
        if (savedKey === "app.custom_background" && phase === "saved" && import.meta.env.MODE === "mygo") {
          void emit("custom-background-changed", next).catch(console.error);
        }
      },
      failed: error => {
        if (privacyPolicy || key === "app.excluded_source_apps") pushToast(t("privacy_action_failed"));
        else if (key === "app.custom_background") pushToast(t("custom_background_save_failed"));
        else pushToast(t("native_setting_save_failed"));
        console.error("Preference write failed", key, error);
      },
    });
  }, [controller, pushToast, setCustomBackground, setSettings, t]);

  const savePrivacyProtection = useCallback((enabled: boolean) => {
    void save(privacyProtectionKey, String(enabled), true);
  }, [save]);

  const savePrivacyDetectionKind = useCallback((kind: PrivacyDetectionKind, enabled: boolean) => {
    const latest = controller.projectSnapshot(settingsRef.current)[privacyDetectionKindsKey];
    void save(privacyDetectionKindsKey, setPrivacyDetectionKind(latest, kind, enabled), true);
  }, [controller, save]);

  const saveAppSetting = useCallback((type: string, value: string) => {
    const key = `app.${type}`;
    return save(key, value, !confirmedKeys.has(key));
  }, [save]);

  const saveSetting = useCallback((key: string, value: string) => {
    void save(key, value, false);
  }, [save]);

  const resetSettings = useCallback((access: SettingsAccess, hostInstanceId: string) => {
    return controller.reset(access.isCurrent, () => desktopSettings.reset(access, hostInstanceId));
  }, [controller]);

  const acceptSnapshot = useCallback((saved: Record<string, string>) => {
    setSettings(controller.projectSnapshot(saved));
  }, [controller, setSettings]);

  return { saveAppSetting, saveSetting, savePrivacyProtection, savePrivacyDetectionKind, resetSettings, acceptSnapshot };
}
