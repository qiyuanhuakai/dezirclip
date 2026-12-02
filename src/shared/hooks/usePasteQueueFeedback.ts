import { useEffect } from "react";
import { listen } from "@tauri-apps/api/event";

export function usePasteQueueFeedback(t: (key: string) => string, pushToast: (message: string) => number) {
  useEffect(() => {
    const subscriptions = [
      listen<string>("paste-queue-unavailable", ({ payload }) => {
        if (payload === "PasteQueueBusy" || payload === "ClipboardHostBusy") return;
        const delivered = typeof payload === "string" && payload.startsWith("PasteCompletedMetadataUpdateFailed");
        pushToast(t(payload === "PasteDeliveryUnconfirmed" ? "sequential_paste_delivery_unconfirmed"
          : delivered ? "sequential_paste_history_update_failed" : "sequential_paste_queue_unavailable"));
      }),
      listen("paste-queue-empty", () => pushToast(t("sequential_paste_queue_empty"))),
    ];
    return () => subscriptions.forEach(subscription => void subscription.then(stop => stop()).catch(console.error));
  }, [t, pushToast]);
}
