export interface PrivacyRule {
  id: string;
  kind: "exact_exception" | "ignore_source" | "protect_source";
  source_app: string | null;
  created_at_ms: number;
}

export interface RuleAccess {
  readonly epoch: number;
  readonly hostInstanceId: string;
  isCurrent(): boolean;
}

interface RulesPort {
  list(access: RuleAccess): Promise<PrivacyRule[]>;
  remove(id: string, access: RuleAccess): Promise<unknown>;
  refresh(): Promise<void>;
}

interface RulesView {
  access: RuleAccess | null;
  phase: "loading" | "ready" | "failed";
  rules: readonly PrivacyRule[];
  confirmation: string | null;
  busy: boolean;
  error: boolean;
}

export function createPrivacyRules(port: RulesPort) {
  let state: RulesView = { access: null, phase: "loading", rules: [], confirmation: null, busy: false, error: false };
  const listeners = new Set<() => void>();
  const update = (next: Partial<RulesView>) => {
    state = { ...state, ...next };
    listeners.forEach(listener => listener());
  };

  async function load(access: RuleAccess | null) {
    update({ access, phase: "loading", rules: [], confirmation: null, busy: false, error: false });
    const request = state;
    if (!access?.isCurrent()) return;
    try {
      const rules = await port.list(access);
      if (state === request && access.isCurrent()) update({ phase: "ready", rules });
    } catch {
      if (state === request && access.isCurrent()) update({ phase: "failed" });
    }
  }

  return {
    getSnapshot: () => state,
    subscribe(listener: () => void) {
      listeners.add(listener);
      return () => { listeners.delete(listener); };
    },
    load,
    async retry() {
      if (state.access?.isCurrent()) await load(state.access);
      else await port.refresh();
    },
    confirm(id: string | null) {
      if (!state.busy && state.access?.isCurrent() && (id === null || state.rules.some(rule => rule.id === id))) {
        update({ confirmation: id, error: false });
      }
    },
    async remove(id: string) {
      const access = state.access;
      if (state.busy || state.confirmation !== id || !access?.isCurrent()) return;
      update({ busy: true, error: false });
      const request = state;
      let removed = false;
      try {
        await port.remove(id, access);
        removed = true;
      } catch {
        // The Host may retire the epoch even if post-commit cleanup failed.
      } finally {
        await port.refresh().catch(() => {});
        if (state === request && access.isCurrent()) {
          if (removed) await load(access);
          else update({ busy: false, error: true });
        }
      }
    },
  };
}
