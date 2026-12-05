export type SettingChange = { readonly key: string; readonly value: string };

interface PreferenceWrite {
  isCurrent(): boolean;
  write(change: SettingChange): Promise<void>;
  read(): Promise<Record<string, string>>;
  publish(key: string, value: string | undefined, phase: "draft" | "saved" | "restored"): void;
  failed(error: unknown): void;
}

interface PendingWrite {
  value: string;
  optimistic: boolean;
  current(): boolean;
  done: Promise<boolean>;
}

interface SettingLane {
  committed: string | undefined;
  queued: PendingWrite | null;
}

/** Owns ordering and acknowledgement for writes issued by a single settings view. */
export function createSettingsWrites() {
  const lanes = new Map<string, SettingLane>();
  let resetPending = false;

  const save = (change: SettingChange, saved: string | undefined, optimistic: boolean, port: PreferenceWrite) => {
    if (resetPending || !port.isCurrent()) return Promise.resolve(false);
    const { key, value } = change;
    let lane = lanes.get(key);
    if (lane?.queued?.value === value && lane.queued.current()) return lane.queued.done;
    if (!lane || !lane.queued?.current()) {
      if (!lane && saved === value) return Promise.resolve(true);
      lane = { committed: saved, queued: lane?.queued ?? null };
      lanes.set(key, lane);
    }
    const owner = lane;
    const before = owner.queued?.done;
    const request: PendingWrite = {
      value, optimistic, current: port.isCurrent, done: Promise.resolve(false),
    };
    const latest = () => lanes.get(key) === owner && owner.queued === request && port.isCurrent();
    owner.queued = request;
    if (optimistic) port.publish(key, value, "draft");
    request.done = (async () => {
      await before;
      try {
        if (!port.isCurrent()) return false;
        await port.write(change);
        owner.committed = value;
        if (!latest()) return false;
        port.publish(key, value, "saved");
        return true;
      } catch (error) {
        if (latest()) {
          port.failed(error);
          if (optimistic) {
            // A lost acknowledgement can follow a successful write.
            let persisted = owner.committed;
            try { persisted = (await port.read())[key]; }
            catch { /* Retain the last acknowledged value. */ }
            if (latest()) port.publish(key, persisted, "restored");
          }
        }
        return false;
      } finally {
        if (lanes.get(key) === owner && owner.queued === request) lanes.delete(key);
      }
    })();
    return request.done;
  };

  return {
    save,
    projectSnapshot(saved: Record<string, string>) {
      let projected = saved;
      for (const [key, lane] of lanes) {
        const draft = lane.queued;
        if (!draft?.optimistic || !draft.current() || saved[key] === draft.value) continue;
        if (projected === saved) projected = { ...saved };
        projected[key] = draft.value;
      }
      return projected;
    },
    async reset(isCurrent: () => boolean, restore: () => Promise<void>) {
      if (resetPending || !isCurrent()) throw new Error("SettingsResetUnavailable");
      resetPending = true;
      try {
        await Promise.all([...lanes.values()].map(lane => lane.queued?.done));
        if (!isCurrent()) throw new Error("SettingsResetSuperseded");
        await restore();
      } finally {
        resetPending = false;
      }
    },
  };
}
