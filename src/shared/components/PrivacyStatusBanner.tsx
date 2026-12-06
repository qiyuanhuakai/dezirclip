import { Button } from "@deziro/ui-react/controls";
import { StatusActions } from "@deziro/ui-react/patterns";
import { usePrivacySession } from "../hooks/usePrivacySession";
import { refreshPrivacyState, setPrivacySession } from "../lib/privacySession";

export function PrivacyStatusBanner({ t, scoped = false }: { t: (key: string) => string; scoped?: boolean }) {
  const state = usePrivacySession();
  if (state.phase === "ready" && !state.snapshot?.session.active) return null;

  const message = t(state.phase === "ready" ? "privacy_session_active"
    : state.phase === "loading" ? "privacy_state_loading" : "privacy_state_unavailable");
  const Action = scoped ? Button : "button";
  const action = state.phase === "ready"
    ? <Action type="button" disabled={state.pending}
      onClick={() => { void setPrivacySession(false).catch(() => undefined); }}>{t("privacy_session_end")}</Action>
    : state.phase === "unavailable"
      ? <Action type="button" onClick={() => { void refreshPrivacyState(); }}>{t("privacy_retry")}</Action>
      : null;
  if (scoped) {
    return <StatusActions variant="message" className="window-privacy-status" status={message}>{action}</StatusActions>;
  }
  return <div className="privacy-status-banner" role="status">
    <span>{message}</span>
    {action}
  </div>;
}
