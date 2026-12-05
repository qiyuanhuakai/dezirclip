import { observeSettingsSnapshots } from "./settingsSnapshots";
import { readPreviewPreferences, type PreviewPreferences } from "../../../shared/lib/previewPreferences";

interface PreviewPreferencesPort {
  read(): Promise<PreviewPreferences>;
  subscribe(changed: () => void): Promise<() => void>;
}

const initial = { preferences: readPreviewPreferences({}), ready: false, error: false };

export function createPreviewPreferencesStore(ports: PreviewPreferencesPort) {
  const listeners = new Set<() => void>();
  let snapshot = initial;
  let observer: ReturnType<typeof observeSettingsSnapshots<PreviewPreferences>> | undefined;
  const publish = (next: typeof initial) => {
    if (next.ready === snapshot.ready && next.error === snapshot.error &&
      next.preferences.opacity === snapshot.preferences.opacity &&
      next.preferences.keyboardEnabled === snapshot.preferences.keyboardEnabled) return;
    snapshot = next;
    listeners.forEach(listener => listener());
  };
  const fail = () => publish({ ...snapshot, error: true });

  return {
    getSnapshot: () => snapshot,
    subscribe(listener: () => void) {
      listeners.add(listener);
      observer ??= observeSettingsSnapshots({
        read: ports.read,
        subscribe: ports.subscribe,
        publish: preferences => publish({ preferences, ready: true, error: false }),
        readFailed: fail,
        subscriptionFailed: fail,
      });
      return () => {
        listeners.delete(listener);
        if (listeners.size !== 0) return;
        observer?.stop();
        observer = undefined;
        snapshot = initial;
      };
    },
    reload: () => observer?.reload() ?? Promise.resolve(),
  };
}
