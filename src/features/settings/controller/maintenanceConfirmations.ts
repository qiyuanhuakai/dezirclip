type MaintenanceAction = {
  canDispatch(): boolean;
  dispatch(): Promise<void>;
  canReport(): boolean;
  succeeded(): void;
  failed(error: unknown): void;
};

export function createMaintenanceConfirmations() {
  let pending: symbol | null = null;
  let running = false;
  let presentation = 0;

  async function execute(action: MaintenanceAction, started: number): Promise<void> {
    running = true;
    try {
      await action.dispatch();
      if (presentation === started && action.canReport()) action.succeeded();
    } catch (error) {
      if (presentation === started && action.canReport()) action.failed(error);
    } finally {
      running = false;
    }
  }

  return {
    request(action: MaintenanceAction) {
      if (running || !action.canDispatch()) return null;
      const ticket = Symbol();
      pending = ticket;
      return {
        confirm() {
          if (pending !== ticket) return null;
          pending = null;
          return action.canDispatch() ? execute(action, presentation) : Promise.resolve();
        },
        cancel() {
          if (pending === ticket) pending = null;
        },
      };
    },

    retire() {
      pending = null;
      presentation += 1;
    },
  };
}
