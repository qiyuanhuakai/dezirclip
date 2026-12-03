import { invoke } from "./desktopInvoke";
import { emit, listen } from "@tauri-apps/api/event";
import { getAllWindows, getCurrentWindow } from "./desktopWindow";
import { createPrivacyFence, parsePrivacySnapshot } from "./privacyRuntime";
import type { PrivacyRuntimeSnapshot } from "./privacyRuntime";
import { privacyViewState as model, setPrivacyViewState } from "./privacyViewState";
import type { PrivacyViewState } from "./privacyViewState";
import type { ClipboardEntry } from "../types";
import type { DesktopRuntimeValue, ServiceStatus } from "../protocol/wire";
import { createPrivacySessionChange } from "./privacySessionChange";
import type { PrivacyFeedbackAccess } from "./privacyFeedback";
import { entryInstanceArgs } from "./historyIdentity";
import { privacyBlurScope, samePrivacyAuthority, sharesPrivacyFocusLifecycle } from "./privacyViewLifecycle";
import type { PrivacyInvalidationScope } from "./privacyViewLifecycle";
import { isPinnedPreviewLabel } from "./previewWindowLabels";
import { createHiddenPreparationGate } from "./hiddenPreparation";
import { readResumeAuthority } from "./mainWindowResume";
import type { PageStamp } from "./resumePage";
import { privacyStatusRecoveryDelay } from "./privacyStatusRecovery";
export type { PrivacyInvalidationScope } from "./privacyViewLifecycle";

export { getPrivacyViewState } from "./privacyViewState";
export type { PrivacyViewState } from "./privacyViewState";
const fence = createPrivacyFence();
const listFence = createPrivacyFence();
let mainPageStamp: PageStamp | null = null;
export const getMainPageStamp = () => mainPageStamp;
let privacyHostStamp: PageStamp | null = null;
export const getPrivacyHostInstance = () => privacyHostStamp?.instanceId ?? null;
let mainSettingsInstance: string | null = null;
export const getMainSettingsInstance = () => mainSettingsInstance;
const reveals = new WeakMap<ClipboardEntry, ReturnType<typeof fence.capture>>();
const observers = new Set<() => void>();
const invalidators = new Set<(scope: PrivacyInvalidationScope, hidden: boolean) => void>();
let stopEvents: (() => void) | null = null;
let lifecycle = 0;
let expiryTimer: ReturnType<typeof setTimeout> | null = null;
let recoveryTimer: ReturnType<typeof setTimeout> | null = null;
let recoveryAttempts = 0;
let refreshRequest: Promise<void> | null = null;
let activationRequest: Promise<void> | null = null;
let viewSuspended = false;
let visibilityRevision = 0;
let activeView = true;
let nativeBlurPending = false;
const hiddenPreparation = createHiddenPreparationGate();

export function registerPrivacyReveal(entry: ClipboardEntry): void {
  if (model.phase !== "ready" || !activeView) throw new Error("PrivacyStateUnavailable");
  reveals.set(entry, fence.capture());
}
export function forgetPrivacyReveal(entry: ClipboardEntry): void { reveals.delete(entry); }
export function privacyRevealEpoch(entry: ClipboardEntry): number | null {
  const grant = reveals.get(entry);
  return model.phase === "ready" && grant && fence.isCurrent(grant)
    ? model.snapshot?.privacy_epoch ?? null : null;
}

const publish = (next: Partial<PrivacyViewState>) => {
  setPrivacyViewState({ ...model, ...next, generation: fence.current() });
  observers.forEach(observer => observer());
};
const revoke = (scope: PrivacyInvalidationScope = "all", hidden = false) => {
  if (scope === "all") {
    if (recoveryTimer !== null) clearTimeout(recoveryTimer);
    recoveryTimer = null;
    mainPageStamp = null;
    privacyHostStamp = null;
    hiddenPreparation.revoke();
    listFence.revoke();
  }
  fence.revoke();
  invalidators.forEach(invalidate => { try { invalidate(scope, hidden); } catch { /* The request fence remains revoked. */ } });
};
export function subscribePrivacyInvalidation(invalidate: (scope: PrivacyInvalidationScope, hidden: boolean) => void): () => void {
  invalidators.add(invalidate);
  return () => { invalidators.delete(invalidate); };
}
const scheduleExpiry = () => {
  if (expiryTimer !== null) clearTimeout(expiryTimer);
  expiryTimer = null;
  const session = model.snapshot?.session;
  if (model.phase === "ready" && session?.active && session.expires_at_ms !== null) {
    expiryTimer = setTimeout(() => { invalidatePrivacyState(); void refreshPrivacyState(); },
      Math.min(2_147_000_000, Math.max(1, session.expires_at_ms - Date.now() + 50)));
  }
};
const acceptHostStatus = (snapshot: PrivacyRuntimeSnapshot, stamp: PageStamp) => {
  if (recoveryTimer !== null) clearTimeout(recoveryTimer);
  recoveryTimer = null;
  recoveryAttempts = 0;
  const changedHost = privacyHostStamp !== null && privacyHostStamp.instanceId !== stamp.instanceId;
  if (changedHost) sessionChange.retire();
  if (changedHost || (model.phase === "ready" && model.snapshot && !samePrivacyAuthority(model.snapshot, snapshot))) revoke();
  privacyHostStamp = stamp;
  if (getCurrentWindow().label === "main") {
    mainPageStamp = stamp;
    mainSettingsInstance = stamp.instanceId;
  }
  publish({ phase: "ready", snapshot, pending: !changedHost && model.pending });
  scheduleExpiry();
};

async function readHostStatus() {
  const status = await invoke<ServiceStatus>("get_clipboard_host_status");
  const authority = readResumeAuthority(status);
  const snapshot = parsePrivacySnapshot({ history_revision: status.state.history_revision, privacy_epoch: authority.epoch,
    session: { active: status.privacy.active, expires_at_ms: status.privacy.expires_at_ms } });
  return { snapshot, stamp: authority };
}

export async function refreshPrivacyState(): Promise<void> {
  if (viewSuspended) return;
  if (model.phase !== "ready") publish({ phase: "loading" });
  if (refreshRequest) return refreshRequest;
  refreshRequest = (async () => {
    for (;;) {
      if (viewSuspended) return;
      const token = listFence.capture();
      try {
        const { snapshot, stamp } = await readHostStatus();
        if (listFence.isCurrent(token)) { acceptHostStatus(snapshot, stamp); return; }
      } catch (error) {
        if (listFence.isCurrent(token)) {
          revoke();
          publish({ phase: "unavailable", snapshot: null });
          const delay = privacyStatusRecoveryDelay(error, recoveryAttempts);
          if (delay !== null && !viewSuspended && observers.size > 0) {
            recoveryAttempts++;
            const generation = listFence.capture();
            const started = lifecycle;
            recoveryTimer = setTimeout(() => {
              recoveryTimer = null;
              if (started === lifecycle && listFence.isCurrent(generation) && !viewSuspended) void refreshPrivacyState();
            }, delay);
          }
          return;
        }
      }
      if (observers.size === 0) return;
    }
  })().finally(() => { refreshRequest = null; });
  return refreshRequest;
}

const onFocus = () => {
  recoveryAttempts = 0;
  if (nativeBlurPending) { nativeBlurPending = false; revokeApplicationReveals(); }
  const revision = ++visibilityRevision;
  if (document.hidden) { onDomHidden(); return; }
  const preparing = hiddenPreparation.current();
  if (preparing) {
    // A native show/focus pair can arrive while the resumed main window is
    // still reading its Host identity. Its owner finishes that check first.
    if (!preparing.releaseOnFocus) return;
    const started = lifecycle;
    void getCurrentWindow().isVisible().then(visible => {
      if (started !== lifecycle || revision !== visibilityRevision || !visible || document.hidden
        || hiddenPreparation.current() !== preparing) return;
      hiddenPreparation.revoke();
      viewSuspended = false;
      activeView = true;
      if (model.phase !== "ready") void refreshPrivacyState();
    }, () => undefined);
    return;
  }
  if (viewSuspended) {
    const started = lifecycle;
    void getCurrentWindow().isVisible().then(visible => {
      if (started !== lifecycle || revision !== visibilityRevision || !visible || document.hidden) return;
      viewSuspended = false;
      activeView = true;
      void refreshPrivacyState();
    }, () => undefined);
    return;
  }
  const needsRefresh = !activeView || model.phase !== "ready";
  viewSuspended = false;
  activeView = true;
  if (needsRefresh) void refreshPrivacyState();
};
const onHide = () => {
  nativeBlurPending = false;
  visibilityRevision += 1;
  viewSuspended = true;
  activeView = false;
  sessionChange.retire();
  if (expiryTimer !== null) clearTimeout(expiryTimer);
  expiryTimer = null;
  revoke("all", true);
  publish({ phase: "loading", pending: false });
};
const onDomHidden = () => {
  if (!hiddenPreparation.current()) onHide();
};
const releaseVisiblePreparation = async (lease: { isCurrent: () => boolean; release: () => void }) => {
  if (document.hidden) return;
  const started = lifecycle;
  const revision = visibilityRevision;
  const visible = await getCurrentWindow().isVisible();
  if (visible && !document.hidden && started === lifecycle && revision === visibilityRevision && lease.isCurrent()) {
    lease.release();
    viewSuspended = false;
    activeView = true;
  }
};
const revokeApplicationReveals = () => {
  activeView = false;
  revoke("reveal");
  publish({});
  void emit("privacy-application-blurred", { source: getCurrentWindow().label }).catch(() => undefined);
};
const onBlur = (event?: Event | boolean) => {
  const nativeBlur = event === true;
  if (nativeBlur) nativeBlurPending = true;
  const revision = nativeBlur ? ++visibilityRevision : visibilityRevision;
  const started = lifecycle;
  const current = getCurrentWindow();
  void (async () => {
    const visible = await current.isVisible();
    const focused = nativeBlur && visible && !document.hidden ? await current.isFocused() : false;
    const windows = nativeBlur && visible && !focused && !document.hidden ? await getAllWindows() : [];
    const ownedFocused = (await Promise.all(windows.filter(window => window.label !== current.label
      && sharesPrivacyFocusLifecycle(window.label))
      .map(window => window.isFocused().catch(() => false)))).some(Boolean);
    return { visible, focused, ownedFocused };
  })().then(({ visible, focused, ownedFocused }) => {
      if (started !== lifecycle || revision !== visibilityRevision) return;
      if (nativeBlur) nativeBlurPending = false;
      const scope = privacyBlurScope(visible && !document.hidden, focused || !nativeBlur, ownedFocused);
      if (scope === "all") { if (nativeBlur) onHide(); else onDomHidden(); }
      else if (scope === "reveal") revokeApplicationReveals();
    }, () => {
      if (started === lifecycle && revision === visibilityRevision) {
        if (nativeBlur) { nativeBlurPending = false; revokeApplicationReveals(); }
        else onHide();
      }
    });
};
const invalidatePrivacyState = () => { revoke(); publish({ phase: "loading" }); };
const onVisibility = () => { if (document.hidden) onDomHidden(); else onFocus(); };
export function subscribePrivacyState(observer: () => void): () => void {
  observers.add(observer);
  if (observers.size === 1) {
    const started = ++lifecycle;
    window.addEventListener("focus", onFocus);
    window.addEventListener("blur", onBlur);
    window.addEventListener("pagehide", onHide);
    document.addEventListener("visibilitychange", onVisibility);
    const subscriptions = [listen<unknown>("privacy-state-changed", () => {
      if (started === lifecycle) { invalidatePrivacyState(); void refreshPrivacyState(); }
    }), getCurrentWindow().listen("privacy-view-hidden", () => { if (started === lifecycle) onHide(); }),
      getCurrentWindow().listen("privacy-view-shown", () => { if (started === lifecycle) onFocus(); }),
      listen("clipboard-host-changed", () => {
        if (started === lifecycle) {
          mainSettingsInstance = null;
          sessionChange.retire();
          revoke();
          publish({ phase: "loading", pending: false });
          void refreshPrivacyState();
        }
      }), listen("clipboard-host-unavailable", () => {
        if (started === lifecycle) {
          mainSettingsInstance = null;
          sessionChange.retire();
          revoke();
          publish({ phase: "unavailable", snapshot: null, pending: false });
        }
      }),
      listen<{ source: string }>("privacy-application-blurred", event => {
        if (started !== lifecycle || !sharesPrivacyFocusLifecycle(event.payload?.source)
          || event.payload.source === getCurrentWindow().label) return;
        activeView = false;
        revoke("reveal");
        publish({});
      }),
      getCurrentWindow().onFocusChanged(({ payload: focused }) => {
        if (started === lifecycle) { if (focused) onFocus(); else onBlur(true); }
      })];
    void Promise.all(subscriptions).then(stops => {
      const stop = () => { stops.forEach(unlisten => unlisten()); };
      if (started !== lifecycle) { stop(); return; }
      stopEvents = stop;
      void refreshPrivacyState();
    }, () => {
      subscriptions.forEach(subscription => { void subscription.then(stop => stop(), () => undefined); });
      if (started === lifecycle) {
        revoke();
        publish({ phase: "unavailable", snapshot: null });
      }
    });
  }
  return () => {
    observers.delete(observer);
    if (observers.size === 0) {
      lifecycle += 1;
      visibilityRevision += 1;
      stopEvents?.();
      stopEvents = null;
      window.removeEventListener("focus", onFocus);
      window.removeEventListener("blur", onBlur);
      window.removeEventListener("pagehide", onHide);
      document.removeEventListener("visibilitychange", onVisibility);
      if (expiryTimer !== null) clearTimeout(expiryTimer);
      expiryTimer = null;
      revoke();
      sessionChange.retire();
      viewSuspended = false;
      activeView = true;
      nativeBlurPending = false;
      activationRequest = null;
      recoveryAttempts = 0;
      mainSettingsInstance = null;
      setPrivacyViewState({ phase: "loading", snapshot: null, pending: false, generation: fence.current() });
    }
  };
}

const sessionChange = createPrivacySessionChange({
  read: () => {
    const stamp = privacyHostStamp;
    const snapshot = model.snapshot;
    if (viewSuspended || model.phase !== "ready" || !snapshot || !stamp || stamp.epoch !== snapshot.privacy_epoch) return null;
    return { instance: stamp.instanceId, epoch: stamp.epoch, active: snapshot.session.active };
  },
  prepare: () => {
    revoke();
    publish({ phase: "loading", pending: true });
  },
  apply: async (authority, enabled, durationMs) => {
    const result = await invoke<DesktopRuntimeValue>("set_privacy_session_owned", {
      enabled, durationMs, expectedHostInstanceId: authority.instance, expectedEpoch: authority.epoch,
    });
    const stamp = readResumeAuthority(result);
    return { instance: stamp.instanceId, epoch: stamp.epoch, active: result.privacy.active };
  },
  refresh: refreshPrivacyState,
  finish: () => publish({ pending: false }),
});

export function setPrivacySession(enabled: boolean, durationMs: number | null = null): Promise<void> {
  return sessionChange.set(enabled, durationMs);
}

export async function invokePrivacyBound<T>(command: string, args?: Record<string, unknown>): Promise<T> {
  if (model.phase !== "ready" || (command === "get_privacy_entry" && args?.reveal !== false && !activeView)) throw new Error("PrivacyStateUnavailable");
  // Only commands whose backend projects protected records to placeholders can survive blur.
  const publicRead = publicReadCommands.has(command) || (command === "get_privacy_entry" && args?.reveal === false)
    || ((command === "get_ocr_status" || command === "get_history_qr") && args?.allowSensitive === false);
  const guard = publicRead ? listFence : fence;
  const token = guard.capture();
  const boundArgs = import.meta.env.MODE === "mygo" && publicReadCommands.has(command)
    ? { expectedEpoch: model.snapshot?.privacy_epoch, ...args } : args;
  const result = await invoke<T>(command, boundArgs);
  if (!guard.isCurrent(token) || model.phase !== "ready") throw new Error("PrivacyEpochChanged");
  return result;
}

const publicReadCommands = new Set(["get_captured_entry_summary", "get_history_resource_preview", "get_source_app_icon"]);

export const privacyListGeneration = () => listFence.current();

export function beginPrivacyAccess(scope: "reveal" | "list" = "reveal") {
  const epoch = model.snapshot?.privacy_epoch;
  if (model.phase !== "ready" || epoch === undefined) return null;
  const guard = scope === "list" ? listFence : fence;
  const token = guard.capture();
  return { epoch, isCurrent: () => guard.isCurrent(token) && model.phase === "ready" };
}

/** An owner-authorized preview can prepare offscreen without pretending it received focus. */
export async function prepareOwnedPreview(expectedEpoch: number, requestIsCurrent: () => boolean, allowSensitive: boolean) {
  const current = getCurrentWindow();
  const pinned = isPinnedPreviewLabel(current.label);
  if (current.label !== "compact-preview" && !pinned) throw new Error("PrivacyStateUnavailable");
  const guard = allowSensitive ? fence : listFence;
  const token = guard.capture();
  const started = lifecycle;
  visibilityRevision += 1;
  const lease = hiddenPreparation.begin("preview", () => requestIsCurrent()
    && started === lifecycle && guard.isCurrent(token));
  try {
  // A pinned window can explicitly reveal again without reopening the clipboard panel.
  const owner = pinned && await current.isVisible() ? current
    : (await getAllWindows()).find(window => window.label === "main");
  if (!owner || !(await owner.isVisible()) || (allowSensitive && !(await owner.isFocused()))
    || !requestIsCurrent() || started !== lifecycle || !guard.isCurrent(token)) {
    throw new Error("PrivacyStateUnavailable");
  }
  viewSuspended = false;
  activeView = true;
  await refreshPrivacyState();
  if (!(await owner.isVisible()) || (allowSensitive && !(await owner.isFocused()))
    || !requestIsCurrent() || started !== lifecycle || !guard.isCurrent(token) || model.phase !== "ready"
    || model.snapshot?.privacy_epoch !== expectedEpoch) throw new Error("PrivacyEpochChanged");
  await releaseVisiblePreparation(lease);
  if (!requestIsCurrent() || started !== lifecycle || !guard.isCurrent(token)) throw new Error("PrivacyEpochChanged");
  const access = beginPrivacyAccess(allowSensitive ? "reveal" : "list");
  if (!access) throw new Error("PrivacyStateUnavailable");
  return { ...access, release: lease.release };
  } catch (error) {
    lease.release();
    throw error;
  }
}

/** Prepare a fresh protected list for an explicit native show request, while still hidden. */
export async function prepareMainWindowResume(requestIsCurrent: () => boolean) {
  if (getCurrentWindow().label !== "main" || !requestIsCurrent()) throw new Error("PrivacyStateUnavailable");
  const started = lifecycle;
  const token = listFence.capture();
  visibilityRevision += 1;
  const lease = hiddenPreparation.begin("main", () => requestIsCurrent()
    && started === lifecycle && listFence.isCurrent(token));
  viewSuspended = false;
  activeView = false;
  try {
  const { snapshot, stamp } = await readHostStatus();
  if (!lease.isCurrent() || !requestIsCurrent()) throw new Error("PrivacyEpochChanged");
  acceptHostStatus(snapshot, stamp);
  lease.allowFocusRelease();
  await releaseVisiblePreparation(lease);
  if (!requestIsCurrent() || started !== lifecycle || !listFence.isCurrent(token) || viewSuspended || model.phase !== "ready") throw new Error("PrivacyStateUnavailable");
  const access = beginPrivacyAccess("list");
  if (!access) throw new Error("PrivacyStateUnavailable");
  return { ...access, authority: stamp, release: lease.release };
  } catch (error) {
    lease.release();
    throw error;
  }
}

export async function getPrivacyEntry(id: number, hostInstanceId?: string, requestIsCurrent?: () => boolean): Promise<ClipboardEntry> {
  const checkRequest = () => { if (requestIsCurrent && !requestIsCurrent()) throw new Error("PrivacyReadSuperseded"); };
  checkRequest();
  const epoch = model.snapshot?.privacy_epoch;
  if (model.phase !== "ready" || epoch === undefined) throw new Error("PrivacyStateUnavailable");
  const token = fence.capture();
  const current = getCurrentWindow();
  if (current.label === "main") {
    const focused = await current.isFocused();
    checkRequest();
    if (!fence.isCurrent(token)) throw new Error("PrivacyEpochChanged");
    if (!focused) {
      if (!activationRequest) {
        const request = refreshPrivacyAfterConfirmation(epoch).finally(() => {
          if (activationRequest === request) activationRequest = null;
        });
        activationRequest = request;
      }
      await activationRequest;
    } else if (!activeView) {
      activeView = true;
      await refreshPrivacyState();
    }
  }
  checkRequest();
  if (!fence.isCurrent(token)) throw new Error("PrivacyEpochChanged");
  const entry = await invokePrivacyBound<ClipboardEntry>("get_privacy_entry", { id, expectedEpoch: epoch, ...entryInstanceArgs(hostInstanceId) });
  checkRequest();
  return entry;
}

export type PrivacyFeedbackAction = "not_sensitive" | "exact_exception" | "ignore_source" | "protect_source";
export function capturePrivacyFeedbackAccess(id: number, entryHost?: string): PrivacyFeedbackAccess | null {
  const access = beginPrivacyAccess("list");
  const stamp = getMainPageStamp();
  if (!access || !stamp || access.epoch !== stamp.epoch || !Number.isSafeInteger(id) || id === 0 || entryHost !== stamp.instanceId) {
    return null;
  }
  return {
    epoch: access.epoch,
    hostInstanceId: stamp.instanceId,
    isCurrent: () => access.isCurrent() && getMainPageStamp()?.instanceId === stamp.instanceId,
  };
}

export async function submitPrivacyFeedback(id: number, action: PrivacyFeedbackAction, access: PrivacyFeedbackAccess, feedbackToken: string): Promise<void> {
  if (!access.isCurrent() || !activeView || viewSuspended) throw new Error("PrivacyEpochChanged");
  try {
    await invoke("privacy_feedback", { id, expectedEpoch: access.epoch, expectedHostInstanceId: access.hostInstanceId, action, feedbackToken });
  } finally {
    await refreshPrivacyState();
  }
}

export async function refreshPrivacyAfterConfirmation(expectedEpoch?: number): Promise<void> {
  const token = fence.capture();
  const started = lifecycle;
  const current = getCurrentWindow();
  const deadline = Date.now() + 2000;
  const wait = async <T>(request: Promise<T>): Promise<T> => {
    let timeout: ReturnType<typeof setTimeout> | null = null;
    return Promise.race([
      request,
      new Promise<never>((_, reject) => { timeout = setTimeout(() => reject(new Error("PrivacyStateUnavailable")), Math.max(1, deadline - Date.now())); }),
    ]).finally(() => { if (timeout !== null) clearTimeout(timeout); });
  };
  await wait(invoke("activate_window_focus"));
  for (;;) {
    if (started !== lifecycle || !fence.isCurrent(token)) throw new Error("PrivacyEpochChanged");
    const revision = visibilityRevision;
    const [visible, focused] = await wait(Promise.all([current.isVisible(), current.isFocused()]));
    if (started !== lifecycle || !fence.isCurrent(token)) throw new Error("PrivacyEpochChanged");
    if (revision === visibilityRevision && visible && focused && !document.hidden) {
      viewSuspended = false;
      activeView = true;
      await wait(refreshPrivacyState());
      if (!fence.isCurrent(token)) throw new Error("PrivacyEpochChanged");
      if (model.phase !== "ready" || viewSuspended || !activeView) throw new Error("PrivacyStateUnavailable");
      if (expectedEpoch !== undefined && model.snapshot?.privacy_epoch !== expectedEpoch) throw new Error("PrivacyEpochChanged");
      if (revision !== visibilityRevision) continue;
      return;
    }
    if (Date.now() >= deadline || document.hidden) throw new Error("PrivacyStateUnavailable");
    await new Promise<void>(resolve => setTimeout(resolve, 25));
  }
}
