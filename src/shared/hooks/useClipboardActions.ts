import { useCallback, useLayoutEffect, useMemo, useState } from "react";
import type { Dispatch, MouseEvent, SetStateAction } from "react";
import { ask } from "../desktop/dialog";
import { createMainHistoryActions, createMainHistoryActionOwner } from "../../features/clipboard/controller/mainHistoryActions";
import { desktopHistory } from "../desktop/history";
import { copyHistorySelection, transferWaylandHistorySelection } from "../lib/copyHistorySelection";
import { invoke } from "../lib/desktopInvoke";
import { beginPrivacyAccess, getPrivacyViewState, refreshPrivacyAfterConfirmation } from "../lib/privacySession";
import type { PrivacyMetadataIntent } from "../lib/privacyMetadataIntent";
import type { ClipboardEntry } from "../types";
import { usePlatformCapabilities } from "./usePlatformCapabilities";

interface UseClipboardActionsOptions {
  t: (key: string) => string;
  pushToast: (msg: string, duration?: number) => number;
  deleteAfterPaste: boolean;
  isWindowPinned: boolean;
  search: string;
  typeFilter: string | null;
  historyViewActive: boolean;
  setSearch: (val: string) => void;
  setHistory: Dispatch<SetStateAction<ClipboardEntry[]>>;
}

export const useClipboardActions = ({
  t, pushToast, deleteAfterPaste, isWindowPinned, search, typeFilter, historyViewActive, setSearch, setHistory,
}: UseClipboardActionsOptions) => {
  const [owner] = useState(createMainHistoryActionOwner);
  useLayoutEffect(() => () => owner.invalidate(), [owner, search, typeFilter, historyViewActive]);
  const { report, pending, failed, foregroundClipboard } = usePlatformCapabilities();
  const canWrite = report?.write.availability.status === "available";
  const useWayland = report?.native_wayland === true;
  const actions = useMemo(() => createMainHistoryActions({
    open: desktopHistory.open,
    remove: desktopHistory.remove,
    pin: desktopHistory.pin,
    updateTags: desktopHistory.updateTags,
    copy: (request, isCurrent) => copyHistorySelection(request, t, "copy_to_clipboard", isCurrent),
    transferWayland: (request, access) => transferWaylandHistorySelection(request, t, access.epoch, access.isCurrent),
    beginAccess: beginPrivacyAccess,
    privacy: getPrivacyViewState,
    confirmPersistence: () => ask(t("privacy_metadata_persist_confirm"), {
      title: t("privacy_metadata_persist_title"), kind: "warning",
    }),
    refreshPrivacy: refreshPrivacyAfterConfirmation,
  }, {
    releaseInput: () => {
      if (document.activeElement instanceof HTMLElement) document.activeElement.blur();
    },
    clearSearch: () => setSearch(""),
    afterPaste: async () => {
      if (import.meta.env.MODE === "mygo" && !isWindowPinned) {
        await invoke("hide_window_cmd", { afterPaste: true }).catch(console.error);
      }
    },
    updateRows: setHistory,
    notify: (key, error) => {
      const detail = error == null ? "" : String(error);
      pushToast(t(key) + (detail ? ` · ${detail}` : ""), key === "wayland_manual_copy_done" ? undefined : 3000);
    },
  }, {
    deleteAfterPaste, canWrite, canWriteForeground: foregroundClipboard, useWayland, capabilitiesPending: pending || failed,
  }, owner), [canWrite, deleteAfterPaste, failed, foregroundClipboard, isWindowPinned, owner, pending, pushToast, setHistory, setSearch, t, useWayland]);

  const deleteEntry = useCallback((event: MouseEvent, id: number, hostInstanceId?: string) => {
    event.stopPropagation();
    return actions.deleteEntry(id, hostInstanceId);
  }, [actions]);

  const togglePin = useCallback((event: MouseEvent, id: number, currentPinned: boolean, hostInstanceId?: string, intent?: PrivacyMetadataIntent) => {
    event.stopPropagation();
    return actions.togglePin(id, currentPinned, hostInstanceId, intent);
  }, [actions]);

  return { ...actions, deleteEntry, togglePin };
};
