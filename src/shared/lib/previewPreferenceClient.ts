import { desktopSettings, captureSettingsAccess } from "../desktop/settings";
import { emit, listen } from "@tauri-apps/api/event";
import { normalizePreviewOpacity, PREVIEW_KEYBOARD_KEY, PREVIEW_OPACITY_KEY, readPreviewPreferences } from "./previewPreferences";
import { getMainSettingsInstance } from "./privacySession";

const CHANGED_EVENT = "preview-preferences-changed";
let saveQueue = Promise.resolve();

export async function loadPreviewPreferences() {
  return readPreviewPreferences(await desktopSettings.read());
}

export function savePreviewPreference(key: "keyboardEnabled", value: boolean): Promise<void>;
export function savePreviewPreference(key: "opacity", value: number): Promise<void>;
export function savePreviewPreference(key: "keyboardEnabled" | "opacity", value: boolean | number): Promise<void> {
  const setting = key === "keyboardEnabled" ? PREVIEW_KEYBOARD_KEY : PREVIEW_OPACITY_KEY;
  if ((key === "keyboardEnabled" && typeof value !== "boolean") || (key === "opacity" && (typeof value !== "number" || !Number.isFinite(value)))) {
    return Promise.reject(new Error("InvalidPreviewPreference"));
  }
  const storedValue = key === "opacity" ? String(normalizePreviewOpacity(Number(value))) : String(value);
  const writeAccess = captureSettingsAccess();
  const host = getMainSettingsInstance();
  const saved = saveQueue.then(async () => {
    if (getMainSettingsInstance() !== host) throw new Error("ClipboardHostInstanceChanged");
    if (writeAccess && !writeAccess.isCurrent()) throw new Error("PrivacyEpochChanged");
    await desktopSettings.save({ key: setting, value: storedValue }, writeAccess);
    if (getMainSettingsInstance() !== host) return;
    await emit(CHANGED_EVENT, { key: setting }).catch(error => {
      console.warn("[preview] Failed to notify other windows", error);
    });
  });
  saveQueue = saved.catch(() => undefined);
  return saved;
}

/** Events only invalidate metadata; every window reads committed settings itself. */
export async function subscribePreviewPreferenceChanges(changed: () => void): Promise<() => void> {
  const subscriptions = await Promise.allSettled([
    listen(CHANGED_EVENT, changed),
    listen("appearance-changed", changed),
    listen("settings-changed", changed)
  ]);
  const stops = subscriptions.flatMap(result => result.status === "fulfilled" ? [result.value] : []);
  if (subscriptions.some(result => result.status === "rejected")) {
    stops.forEach(stop => stop());
    throw new Error("PreviewPreferencesUnavailable");
  }
  return () => { stops.forEach(stop => stop()); };
}
