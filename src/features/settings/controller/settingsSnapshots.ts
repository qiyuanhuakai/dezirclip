import { createSnapshotRefresh } from "../../../shared/lib/snapshotRefresh";

type SettingsObservation<T> = {
  read(): Promise<T>;
  subscribe(changed: () => void, isActive: () => boolean): Promise<() => void>;
  publish(snapshot: T): void;
  readFailed(error: unknown): void;
  subscriptionFailed(error: unknown): void;
};

export function observeSettingsSnapshots<T>(ports: SettingsObservation<T>) {
  let active = true;
  let listening = false;
  let unsubscribe: (() => void) | undefined;
  const reads = createSnapshotRefresh(ports.read, ports.publish, ports.readFailed);

  const start = async () => {
    try {
      const detach = await ports.subscribe(() => {
        if (active && listening) void reads.refresh();
      }, () => active);
      if (!active) {
        detach();
        return;
      }
      unsubscribe = detach;
    } catch (error) {
      if (!active) return;
      ports.subscriptionFailed(error);
    }
    if (!active) return;
    listening = true;
    await reads.refresh();
  };
  const started = start();

  return {
    reload() {
      if (!active) return Promise.resolve();
      return listening ? reads.refresh() : started;
    },
    stop() {
      if (!active) return;
      active = false;
      reads.cancel();
      unsubscribe?.();
    },
  };
}
