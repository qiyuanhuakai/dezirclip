/** Coalesce reloads and keep a stale snapshot from replacing newer live events. */
export function createSnapshotRefresh<T>(
  read: () => Promise<T>,
  publish: (snapshot: T) => void,
  onError: (error: unknown) => void,
) {
  let revision = 0;
  let cancelled = false;
  let pending: Promise<void> | null = null;

  const run = async () => {
    try {
      while (!cancelled) {
        const request = revision;
        let snapshot: T;
        try { snapshot = await read(); }
        catch (error) {
          if (cancelled) return;
          if (request !== revision) continue;
          onError(error);
          return;
        }
        if (cancelled) return;
        if (request !== revision) continue;
        publish(snapshot);
        if (request === revision) return;
      }
    } finally {
      pending = null;
    }
  };

  return {
    refresh() {
      revision += 1;
      cancelled = false;
      if (pending) return pending;
      let finish!: () => void;
      let fail!: (error: unknown) => void;
      const next = new Promise<void>((resolve, reject) => { finish = resolve; fail = reject; });
      pending = next;
      void run().then(finish, fail);
      return next;
    },
    invalidate() {
      if (pending) revision += 1;
    },
    cancel() {
      cancelled = true;
      revision += 1;
    },
  };
}
