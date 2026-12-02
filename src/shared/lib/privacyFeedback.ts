export interface PrivacyFeedbackAccess {
  readonly epoch: number;
  readonly hostInstanceId: string;
  isCurrent(): boolean;
}

interface FeedbackDecision {
  reason: string;
  source_app?: string;
  feedback_token?: string;
}

interface FeedbackPort {
  hold(): Promise<() => void>;
  read(): Promise<FeedbackDecision>;
  confirm(decision: FeedbackDecision): Promise<boolean>;
  restoreFocus(confirmed: boolean): Promise<void>;
  submit(token: string): Promise<void>;
  pending(value: boolean): void;
  done(): void;
  failed(): void;
}

export function createPrivacyFeedback() {
  let pending: symbol | null = null;
  return {
    cancel() { pending = null; },
    async run(access: PrivacyFeedbackAccess, port: FeedbackPort) {
      if (pending || !access.isCurrent()) return;
      const request = Symbol();
      pending = request;
      const current = () => pending === request;
      let release: (() => void) | undefined;
      port.pending(true);
      try {
        release = await port.hold();
        if (!current() || !access.isCurrent()) return;
        const decision = await port.read();
        if (!current() || !access.isCurrent()) return;
        if (!decision.feedback_token) throw new Error("PrivacyFeedbackUnavailable");
        const confirmed = await port.confirm(decision);
        if (!current()) return;
        if (!access.isCurrent()) {
          if (confirmed) port.failed();
          return;
        }
        await port.restoreFocus(confirmed);
        if (!current() || !confirmed) return;
        if (!access.isCurrent()) throw new Error("PrivacyEpochChanged");
        await port.submit(decision.feedback_token);
        if (current()) port.done();
      } catch {
        if (current()) port.failed();
      } finally {
        release?.();
        if (current()) {
          pending = null;
          port.pending(false);
        }
      }
    },
  };
}
