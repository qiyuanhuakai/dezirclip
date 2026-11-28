import type { PrivacyRuntimeSnapshot } from "./privacyRuntime";

export interface PrivacyViewState {
  phase: "loading" | "ready" | "unavailable";
  snapshot: PrivacyRuntimeSnapshot | null;
  pending: boolean;
  generation: number;
}

// The session owns updates and invalidates its request fences before publishing.
export let privacyViewState: PrivacyViewState = {
  phase: "loading",
  snapshot: null,
  pending: false,
  generation: 0,
};
export const getPrivacyViewState = () => privacyViewState;

export function requirePrivacyViewEpoch(): number {
  const { phase, snapshot, pending } = privacyViewState;
  if (phase !== "ready" || !snapshot || pending) throw new Error("PrivacyStateUnavailable");
  return snapshot.privacy_epoch;
}

export function setPrivacyViewState(next: PrivacyViewState) {
  privacyViewState = next;
}
