import { useEffect, useRef } from "react";
import { listen } from "@tauri-apps/api/event";
import { createMainHistoryEvents } from "../../features/clipboard/controller/mainHistoryEvents";
import type { ClipboardEntry } from "../types";
import { invokePrivacyBound, subscribePrivacyInvalidation } from "../lib/privacySession";
import { entryInstanceArgs } from "../lib/historyIdentity";

type UseClipboardEventsOptions = Omit<Parameters<typeof createMainHistoryEvents>[0], "readSummary">;
type EntryEvent = { id: number; host_instance_id?: string };

export const useClipboardEvents = (options: UseClipboardEventsOptions) => {
  const callbacks = useRef(options);
  useEffect(() => { callbacks.current = options; }, [options]);
  useEffect(() => {
    const events = createMainHistoryEvents({
      readSummary: (id, hostInstanceId) =>
        invokePrivacyBound<ClipboardEntry>("get_captured_entry_summary", { id, ...entryInstanceArgs(hostInstanceId) }),
      onUpdated: entry => callbacks.current.onUpdated(entry),
      onRemoved: ids => callbacks.current.onRemoved(ids),
      onChanged: () => callbacks.current.onChanged(),
    });
    const capture = ({ payload }: { payload: EntryEvent }) => events.capture(payload.id, payload.host_instance_id);
    const subscriptions = [
      listen<EntryEvent>("clipboard-captured", capture),
      listen<EntryEvent>("clipboard-updated", capture),
      listen<number>("clipboard-removed", event => events.remove(event.payload)),
      listen<{ removedIds?: number[] } | undefined>("clipboard-changed", event => events.changed(event.payload?.removedIds)),
    ];
    const stopPrivacy = subscribePrivacyInvalidation(events.privacyInvalidated);
    void Promise.all(subscriptions).catch(events.listenerFailed);

    return () => {
      stopPrivacy();
      events.dispose();
      for (const subscription of subscriptions) {
        void subscription.then(unlisten => unlisten(), () => undefined);
      }
    };
  }, []);
};
