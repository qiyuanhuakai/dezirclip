export interface SessionAuthority {
  readonly instance: string;
  readonly epoch: number;
  readonly active: boolean;
}

interface PrivacySessionPort {
  read(): SessionAuthority | null;
  prepare(): void;
  apply(authority: SessionAuthority, enabled: boolean, durationMs: number | null): Promise<SessionAuthority>;
  refresh(): Promise<void>;
  finish(): void;
}

export function createPrivacySessionChange(port: PrivacySessionPort) {
  let pending: symbol | null = null;

  return {
    retire() { pending = null; },
    async set(enabled: boolean, durationMs: number | null) {
      if (pending) throw new Error("PrivacyRequestPending");
      const authority = port.read();
      if (!authority) throw new Error("PrivacyStateUnavailable");
      const request = Symbol();
      pending = request;
      try {
        port.prepare();
        let receipt: SessionAuthority;
        try {
          receipt = await port.apply(authority, enabled, durationMs);
        } catch (error) {
          if (pending === request) await port.refresh();
          const current = pending === request ? port.read() : null;
          if (pending === request && (!current || current.instance === authority.instance)) throw error;
          return;
        }
        if (pending !== request) return;
        await port.refresh();
        if (pending !== request) return;
        const current = port.read();
        if (current && current.instance !== authority.instance) return;
        if (!current || receipt.instance !== authority.instance
          || current.epoch !== receipt.epoch || receipt.epoch < authority.epoch
          || current.active !== enabled || receipt.active !== enabled) {
          throw new Error("PrivacyEpochChanged");
        }
      } finally {
        if (pending === request) {
          pending = null;
          port.finish();
        }
      }
    },
  };
}
