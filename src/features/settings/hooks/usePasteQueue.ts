import { useContext, useLayoutEffect, useState, useSyncExternalStore } from "react";
import { listen } from "@tauri-apps/api/event";
import { usePrivacySession } from "../../../shared/hooks/usePrivacySession";
import { invoke } from "../../../shared/lib/desktopInvoke";
import { getMainPageStamp, subscribePrivacyInvalidation } from "../../../shared/lib/privacySession";
import { createPasteQueueController } from "../controller/pasteQueue";
import { SettingsVisibility } from "./settingsVisibility";

export function usePasteQueue(shown: boolean) {
  const visible = useContext(SettingsVisibility) && shown;
  const privacy = usePrivacySession();
  const stamp = privacy.phase === "ready" && !privacy.pending ? getMainPageStamp() : null;
  const instanceId = visible ? stamp?.instanceId : undefined;
  const epoch = stamp?.epoch;
  const [controller] = useState(() => createPasteQueueController({
    read: authority => invoke("get_paste_queue_status_owned", {
      expectedHostInstanceId: authority.instanceId, expectedEpoch: authority.epoch,
    }),
    clear: (authority, revision) => invoke("clear_paste_queue_owned", {
      expectedHostInstanceId: authority.instanceId, expectedEpoch: authority.epoch, expectedRevision: revision,
    }),
  }));
  const view = useSyncExternalStore(controller.subscribe, controller.getSnapshot);

  useLayoutEffect(() => {
    if (!instanceId || epoch === undefined) return;
    let authorized = true;
    const unsubscribe = subscribePrivacyInvalidation((scope, hidden) => {
      if (scope === "all" || hidden) {
        authorized = false;
        controller.bind(null);
      }
    });
    const subscription = listen("paste-queue-changed", controller.invalidate);
    void subscription.catch(console.error).then(() => {
      if (authorized) controller.bind({ instanceId, epoch });
    });
    window.addEventListener("focus", controller.invalidate);
    return () => {
      authorized = false;
      controller.bind(null);
      unsubscribe();
      void subscription.then(stop => stop(), () => {});
      window.removeEventListener("focus", controller.invalidate);
    };
  }, [controller, instanceId, epoch, privacy.generation]);

  return { ...view, refresh: controller.invalidate, clear: controller.clear };
}
