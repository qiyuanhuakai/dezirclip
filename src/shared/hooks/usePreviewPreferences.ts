import { createContext, useSyncExternalStore } from "react";
import { createPreviewPreferencesStore } from "../../features/settings/controller/previewPreferencesStore";
import { loadPreviewPreferences, subscribePreviewPreferenceChanges } from "../lib/previewPreferenceClient";
import { usePrivacySession } from "./usePrivacySession";

const preview = createPreviewPreferencesStore({ read: loadPreviewPreferences, subscribe: subscribePreviewPreferenceChanges });
export const PreviewOpacityContext = createContext(preview.getSnapshot().preferences.opacity);

export function usePreviewPreferences() {
  const privacy = usePrivacySession();
  const { preferences, ready, error } = useSyncExternalStore(preview.subscribe, preview.getSnapshot);
  const canSave = import.meta.env.MODE !== "mygo" || (privacy.phase === "ready" && !!privacy.snapshot && !privacy.pending);
  return { preferences, ready: ready && canSave, error, reload: preview.reload };
}
