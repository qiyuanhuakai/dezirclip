export type QueueAuthority = { readonly instanceId: string; readonly epoch: number };

type QueueStatus = {
  count: number;
  revision: string;
};

type QueuePort = {
  read(authority: QueueAuthority): Promise<QueueStatus>;
  clear(authority: QueueAuthority, revision: string): Promise<void>;
};

const empty = {
  count: 0,
  canClear: false,
  clearing: false,
  readFailed: false,
  clearFailed: false,
};

export function createPasteQueueController(port: QueuePort) {
  const listeners = new Set<() => void>();
  let owner: QueueAuthority | null = null;
  let view = empty;
  let revision: string | null = null;
  let read: QueueAuthority | null = null;
  let generation = 0;

  const publish = (patch: Partial<typeof view>) => {
    view = { ...view, ...patch };
    listeners.forEach(listener => listener());
  };

  async function refresh() {
    const authority = owner;
    if (!authority || read === authority || view.clearing) return;
    read = authority;
    const started = generation;
    try {
      const status = await port.read(authority);
      if (owner !== authority || started !== generation) return;
      if (!Number.isSafeInteger(status.count) || status.count < 0 || status.count > 32768 || status.revision.length !== 36) {
        throw new Error("PasteQueueStatusInvalid");
      }
      revision = status.revision;
      publish({ count: status.count, canClear: status.count > 0, readFailed: false, clearFailed: status.count > 0 && view.clearFailed });
    } catch {
      if (owner === authority && started === generation) {
        revision = null;
        publish({ canClear: false, readFailed: true });
      }
    } finally {
      if (read === authority) read = null;
      if (owner === authority && started !== generation) void refresh();
    }
  }

  function invalidate() {
    if (!owner) return;
    generation++;
    revision = null;
    if (view.canClear) publish({ canClear: false });
    void refresh();
  }

  return {
    subscribe(listener: () => void) {
      listeners.add(listener);
      return () => { listeners.delete(listener); };
    },
    getSnapshot: () => view,
    bind(next: QueueAuthority | null) {
      if (owner?.instanceId === next?.instanceId && owner?.epoch === next?.epoch) return;
      owner = next;
      generation++;
      revision = null;
      publish(empty);
      void refresh();
    },
    invalidate,
    async clear() {
      const authority = owner;
      const expected = revision;
      if (!authority || !expected || !view.canClear || view.clearing) return;
      publish({ canClear: false, clearing: true, clearFailed: false });
      let failed = false;
      try {
        await port.clear(authority, expected);
      } catch {
        failed = true;
      } finally {
        if (owner === authority) {
          revision = null;
          generation++;
          publish({ clearing: false, clearFailed: failed });
          void refresh();
        }
      }
    },
  };
}
