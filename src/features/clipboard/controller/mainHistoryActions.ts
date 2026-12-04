import type { ClipboardEntry } from "../../../shared/types";
import { entryIdentityArgs, entryInstanceArgs, matchesEntryIdentity } from "../../../shared/lib/historyIdentity";
import { capturePrivacyMetadataIntent, needsMetadataPersistenceConfirmation, privacyMetadataWriteArgs } from "../../../shared/lib/privacyMetadataIntent";
import type { PrivacyMetadataIntent } from "../../../shared/lib/privacyMetadataIntent";
import type { PrivacyViewState } from "../../../shared/lib/privacyViewState";
import type { CopyRequest } from "../../../shared/lib/copyHistorySelection";
import type { desktopHistory } from "../../../shared/desktop/history";

interface ActionAccess {
  readonly epoch: number;
  isCurrent(): boolean;
}

interface MainHistoryActionPorts extends Pick<typeof desktopHistory, "open" | "remove" | "pin" | "updateTags"> {
  copy(request: CopyRequest, isCurrent: () => boolean): Promise<"completed" | "copied">;
  transferWayland(request: CopyRequest, access: ActionAccess): Promise<"completed" | "copied" | "superseded">;
  beginAccess(scope: "list" | "reveal"): ActionAccess | null;
  privacy(): PrivacyViewState;
  confirmPersistence(): Promise<boolean>;
  refreshPrivacy(expectedEpoch?: number): Promise<unknown>;
}

interface MainHistoryActionEffects {
  releaseInput(): void;
  clearSearch(): void;
  afterPaste(): Promise<void>;
  updateRows(update: (rows: ClipboardEntry[]) => ClipboardEntry[]): void;
  notify(key: "platform_capabilities_unavailable" | "wayland_unavailable" | "wayland_manual_copy_done"
    | "copy_failed" | "open_failed" | "delete_failed" | "pin_failed" | "unpin_failed" | "privacy_action_failed",
    error?: unknown): void;
}

interface HistoryCopyPolicy {
  deleteAfterPaste: boolean;
  capabilitiesPending: boolean;
  canWrite: boolean;
  canWriteForeground: boolean;
  useWayland: boolean;
}

export function createMainHistoryActionOwner() {
  let presentation = {};
  let copyPending = false;
  return {
    invalidate() { presentation = {}; },
    beginCopy() {
      if (copyPending) return null;
      copyPending = true;
      const original = presentation;
      return {
        isCurrent: () => presentation === original,
        finish() { copyPending = false; },
      };
    },
  };
}

export function createMainHistoryActions(ports: MainHistoryActionPorts, effects: MainHistoryActionEffects,
  policy: HistoryCopyPolicy, owner = createMainHistoryActionOwner()) {
  function currentAccess(): ActionAccess {
    const access = ports.beginAccess("list");
    if (!access?.isCurrent()) throw new Error("PrivacyStateUnavailable");
    return access;
  }

  async function authorizeMetadataWrite(id: number, persists: boolean, original?: PrivacyMetadataIntent) {
    const intent = original ?? capturePrivacyMetadataIntent(ports.privacy());
    if (!intent) throw new Error("PrivacyStateUnavailable");
    let confirmed = false;
    if (needsMetadataPersistenceConfirmation(intent, id, persists)) {
      confirmed = await ports.confirmPersistence();
      await ports.refreshPrivacy(confirmed ? intent.epoch : undefined);
      if (!confirmed) return null;
    }
    return privacyMetadataWriteArgs(intent, ports.privacy(), confirmed);
  }

  return {
    async copyToClipboard(id: number, content: string, contentType: string, pasteWithFormat = false,
      pasteImageAsBase64 = false, expectedPrivacyEpoch?: number, derivedFromId?: number, hostInstanceId?: string) {
      if (policy.capabilitiesPending) {
        effects.notify("platform_capabilities_unavailable");
        return;
      }
      const foreground = policy.canWriteForeground && id !== 0 && derivedFromId === undefined;
      if (!policy.canWrite && !foreground) {
        effects.notify("wayland_unavailable");
        return;
      }
      const operation = owner.beginCopy();
      if (!operation) return;
      let isCurrent = operation.isCurrent;
      try {
        const access = ports.beginAccess(expectedPrivacyEpoch === undefined ? "list" : "reveal");
        if (!access || (expectedPrivacyEpoch !== undefined && expectedPrivacyEpoch !== access.epoch)) return;
        isCurrent = () => operation.isCurrent() && access.isCurrent();
        if (!isCurrent()) return;
        effects.releaseInput();
        if (!isCurrent()) return;
        const request = {
          id, content, contentType, pasteWithFormat, pasteImageAsBase64, expectedPrivacyEpoch, derivedFromId, foreground,
          paste: !policy.useWayland, deleteAfterUse: !policy.useWayland && policy.deleteAfterPaste,
          ...entryInstanceArgs(hostInstanceId),
        };
        if (policy.useWayland) {
          const outcome = await ports.transferWayland(request, { epoch: access.epoch, isCurrent });
          if (!isCurrent()) return;
          if (outcome === "completed") effects.clearSearch();
          if (outcome === "copied") effects.notify("wayland_manual_copy_done");
          return;
        }
        const outcome = await ports.copy(request, isCurrent);
        if (!isCurrent()) return;
        if (outcome === "copied") {
          effects.notify("wayland_manual_copy_done");
          return;
        }
        effects.clearSearch();
        await effects.afterPaste();
      } catch (error) {
        if (isCurrent()) effects.notify("copy_failed", error);
      } finally {
        operation.finish();
      }
    },

    async openContent(item: ClipboardEntry, expectedPrivacyEpoch?: number) {
      try {
        await ports.open({
          ...entryIdentityArgs(item), content: item.content, contentType: item.content_type, expectedPrivacyEpoch,
        });
      } catch (error) {
        effects.notify("open_failed", error);
      }
    },

    async deleteEntry(id: number, hostInstanceId?: string) {
      try {
        const access = currentAccess();
        await ports.remove({ id, ...entryInstanceArgs(hostInstanceId), expectedPrivacyEpoch: access.epoch });
        if (!access.isCurrent()) return;
        effects.updateRows(rows => {
          if (!access.isCurrent()) return rows;
          const matches = (entry: ClipboardEntry) => matchesEntryIdentity(entry, id, hostInstanceId);
          return rows.some(matches) ? rows.filter(entry => !matches(entry)) : rows;
        });
      } catch (error) {
        effects.notify("delete_failed", error);
      }
    },

    async togglePin(id: number, currentPinned: boolean, hostInstanceId?: string, intent?: PrivacyMetadataIntent) {
      try {
        const access = currentAccess();
        const isPinned = !currentPinned;
        const authorized = await authorizeMetadataWrite(id, isPinned, intent);
        if (!authorized || !access.isCurrent()) return;
        await ports.pin({ id, isPinned, ...entryInstanceArgs(hostInstanceId), ...authorized });
        if (!access.isCurrent()) return;
        effects.updateRows(rows => {
          if (!access.isCurrent()) return rows;
          const index = rows.findIndex(entry => matchesEntryIdentity(entry, id, hostInstanceId));
          if (index < 0 || rows[index].is_pinned === isPinned) return rows;
          const next = rows.slice();
          next[index] = { ...next[index], is_pinned: isPinned };
          next.sort((a, b) => a.is_pinned === b.is_pinned ? b.timestamp - a.timestamp : a.is_pinned ? -1 : 1);
          return next;
        });
      } catch (error) {
        effects.notify(currentPinned ? "unpin_failed" : "pin_failed", error);
      }
    },

    async handleUpdateTags(id: number, tags: string[], hostInstanceId?: string, intent?: PrivacyMetadataIntent) {
      try {
        const access = currentAccess();
        const authorized = await authorizeMetadataWrite(id, true, intent);
        if (!authorized || !access.isCurrent()) return;
        const newId = await ports.updateTags({ id, tags, ...entryInstanceArgs(hostInstanceId), ...authorized });
        if (!access.isCurrent()) return;
        effects.updateRows(rows => {
          if (!access.isCurrent()) return rows;
          const index = rows.findIndex(entry => matchesEntryIdentity(entry, id, hostInstanceId));
          if (index < 0) return rows;
          const next = rows.slice();
          next[index] = { ...next[index], id: newId, tags };
          return next;
        });
      } catch (error) {
        effects.notify("privacy_action_failed", error);
      }
    },
  };
}
