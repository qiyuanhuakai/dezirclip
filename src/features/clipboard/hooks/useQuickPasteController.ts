import { useEffect, useMemo, useState, useSyncExternalStore } from "react";
import { invoke } from "@tauri-apps/api/core";
import { listen } from "@tauri-apps/api/event";
import { desktopHistory } from "../../../shared/desktop/history";
import { usePrivacySession } from "../../../shared/hooks/usePrivacySession";
import { entryInstanceArgs } from "../../../shared/lib/historyIdentity";
import {
  beginPrivacyAccess, invokePrivacyBound, privacyListGeneration, subscribePrivacyInvalidation,
} from "../../../shared/lib/privacySession";
import type { ClipboardEntry, Locale } from "../../../shared/types";
import { createQuickPasteController } from "../controller/quickPaste";

type Dock = "" | "left" | "right" | "top";
export interface QuickPastePlacement {
  dock: Dock;
  revision: string | null;
  layerDragRevision: string | null;
  copyOnly: boolean;
  manualPaste: boolean;
  locale: Locale;
}

interface PlacementEvent {
  layout: string;
  dock: string | null;
  entry_slots: number | null;
  copy_only?: boolean;
  manual_paste?: boolean;
  locale?: string;
  revision?: string;
  layer_drag_revision?: string | null;
}

interface EntryEvent {
  id: number;
  host_instance_id?: string;
}

export function useQuickPasteController(onPlacement: (placement: QuickPastePlacement) => void) {
  const privacy = usePrivacySession();
  const generation = privacyListGeneration();
  const controller = useMemo(() => createQuickPasteController({
    readRecent: (access, limit) => desktopHistory.page(access, { limit, offset: 0, kind: null }),
    readCaptured: (id, host) => invokePrivacyBound<ClipboardEntry>("get_captured_entry_summary", { id, ...entryInstanceArgs(host) }),
    paste: (entry, revision) => invoke("paste_quick_paste_selection", {
      entryId: entry.id, ...entryInstanceArgs(entry.host_instance_id),
      ...(revision === null ? {} : { expectedPresentationRevision: revision }),
    }),
  }), []);
  const view = useSyncExternalStore(controller.subscribe, controller.getSnapshot, controller.getSnapshot);
  const [listenersReady, setListenersReady] = useState(false);

  useEffect(() => {
    let stopped = false;
    const capture = ({ payload }: { payload: EntryEvent }) => {
      if (!stopped) controller.capture(payload.id, payload.host_instance_id);
    };
    const stopPrivacy = subscribePrivacyInvalidation(scope => {
      if (scope === "all") controller.setAccess(null);
    });
    const listeners = [
      listen<EntryEvent>("clipboard-captured", capture),
      listen<EntryEvent>("clipboard-updated", capture),
      listen<number>("clipboard-removed", ({ payload }) => { if (!stopped) controller.remove(payload); }),
      listen("clipboard-changed", () => { if (!stopped) void controller.shown(); }),
      listen("quick-paste-shown", () => { if (!stopped) void controller.shown(); }),
      listen<PlacementEvent>("quick-paste-placement", ({ payload }) => {
        if (stopped) return;
        const dock = payload.dock === "left" || payload.dock === "right" || payload.dock === "top" ? payload.dock : "";
        const slots = payload.entry_slots;
        const revision = payload.revision ?? null;
        controller.place({
          ring: payload.layout === "ring", revision,
          slots: slots !== null && Number.isInteger(slots) && slots >= 3 && slots <= (dock ? 8 : 12)
            ? slots : dock ? 5 : 8,
        });
        onPlacement({
          dock, revision, layerDragRevision: payload.layer_drag_revision ?? null,
          copyOnly: payload.copy_only === true,
          manualPaste: payload.manual_paste ?? (payload.copy_only === true),
          locale: payload.locale === "en" || payload.locale === "tw" ? payload.locale : "zh",
        });
      }),
    ];
    void Promise.all(listeners).then(() => {
      if (!stopped) setListenersReady(true);
    }, error => { if (!stopped) console.error("Failed to register quick-paste listeners", error); });
    return () => {
      stopped = true;
      stopPrivacy();
      controller.setAccess(null);
      for (const listener of listeners) void listener.then(unlisten => unlisten(), () => undefined);
    };
  }, [controller, onPlacement]);

  useEffect(() => {
    const access = privacy.phase === "ready" ? beginPrivacyAccess("list") : null;
    controller.setAccess(access, privacy.phase === "unavailable");
  }, [controller, generation, privacy.phase]);

  return { controller, view, ready: view.initialFetchSettled && listenersReady };
}
