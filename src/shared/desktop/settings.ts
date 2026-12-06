import { invoke as tauriInvoke } from "@tauri-apps/api/core";
import { getPrivacyViewState } from "../lib/privacyViewState";
import { getPrivacyHostInstance, privacyListGeneration } from "../lib/privacySession";
import { shellCall } from "../mygo/bridge";
import { privacyDetectionKindsKey, privacyProtectionKey, readPrivacyDetectionKinds } from "../../features/settings/controller/privacyProtectionSettings";

type Settings = Record<string, string>;
type Change = { key: string; value: string };
export type SettingsAccess = { readonly epoch: number; readonly hostInstanceId?: string; isCurrent(): boolean };

function captureAccess(readGeneration: () => number): SettingsAccess | null {
  const { phase, pending, snapshot } = getPrivacyViewState();
  if (phase !== "ready" || pending || !snapshot) return null;
  const generation = readGeneration();
  const epoch = snapshot.privacy_epoch;
  const hostInstanceId = getPrivacyHostInstance() ?? undefined;
  return {
    epoch,
    hostInstanceId,
    isCurrent() {
      const current = getPrivacyViewState();
      return current.phase === "ready" && !current.pending && readGeneration() === generation &&
        current.snapshot?.privacy_epoch === epoch &&
        (hostInstanceId === undefined || getPrivacyHostInstance() === hostInstanceId);
    },
  };
}

export function captureSettingsAccess(): SettingsAccess | null {
  return captureAccess(() => getPrivacyViewState().generation);
}

/** A file picker can revoke revealed content while preserving this window's settings authority. */
export function captureSettingsDialogAccess(): SettingsAccess | null {
  return captureAccess(privacyListGeneration);
}

function authorizedEpoch(access: SettingsAccess | null): number {
  if (!access) throw new Error("PrivacyStateUnavailable");
  if (!access.isCurrent()) throw new Error("PrivacyEpochChanged");
  return access.epoch;
}

function booleanSetting(value: string): boolean {
  if (value !== "true" && value !== "false") throw new Error("ViewSettingInvalid");
  return value === "true";
}

export const desktopSettings = {
  read(): Promise<Settings> {
    return import.meta.env.MODE === "mygo"
      ? window.mygo.call<Settings>("Library.Preferences")
      : tauriInvoke<Settings>("get_settings");
  },
  async save(change: Change, access: SettingsAccess | null, expectedHostInstanceId?: string): Promise<void> {
    const { key, value } = change;
    if (import.meta.env.MODE !== "mygo") {
      // These commands synchronize Tauri's privacy policy and publish the resulting invalidation.
      if (key === privacyProtectionKey) {
        return tauriInvoke<void>("set_privacy_protection", { enabled: booleanSetting(value), expectedHostInstanceId });
      }
      if (key === privacyDetectionKindsKey) {
        return tauriInvoke<void>("set_privacy_protection_kinds", { kinds: readPrivacyDetectionKinds(value), expectedHostInstanceId });
      }
      const expectedPrivacyEpoch = authorizedEpoch(access);
      const host = access?.hostInstanceId;
      if (!host || (expectedHostInstanceId !== undefined && host !== expectedHostInstanceId)) {
        throw new Error("ClipboardHostInstanceChanged");
      }
      return tauriInvoke<void>("save_setting", { ...change, expectedHostInstanceId: host, expectedPrivacyEpoch });
    }

    const epoch = authorizedEpoch(access);
    switch (key) {
      case "app.search_hotkey":
        return shellCall<void>("SetSearchHotkey", value, epoch);
      case "app.sequential_hotkey":
      case "app.rich_paste_hotkey":
        return shellCall<void>("SetPasteHotkey", key, value, epoch);
      case "app.quick_paste_hotkey":
      case "app.screenshot_hotkey":
      case "app.screenshot_full_hotkey":
        return shellCall<void>("SetPanelHotkey", key, value, epoch);
      case "app.hotkey":
        return shellCall<void>("SetMainHotkeys", value, epoch);
      case "app.quick_paste_enabled":
      case "app.screenshot_enabled":
        return shellCall<void>("SetNativePanelEnabled", key === "app.quick_paste_enabled" ? "quick-paste" : "screenshot",
          booleanSetting(value), epoch);
      case "app.disable_webview_gpu":
        return shellCall<void>("SetWebviewGpuDisabled", booleanSetting(value), epoch);
      default:
        return window.mygo.call<void>("Library.SetSetting", key, value, epoch);
    }
  },
  async reset(access: SettingsAccess | null, hostInstanceId: string): Promise<void> {
    const epoch = authorizedEpoch(access);
    return import.meta.env.MODE === "mygo"
      ? shellCall<void>("ResetSettings", epoch)
      : tauriInvoke<void>("reset_settings", { expectedHostInstanceId: hostInstanceId, expectedPrivacyEpoch: epoch });
  },
};
