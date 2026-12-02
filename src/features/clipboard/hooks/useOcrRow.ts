import { useEffect, useState, useSyncExternalStore } from "react";
import { beginPrivacyAccess, invokePrivacyBound, subscribePrivacyInvalidation } from "../../../shared/lib/privacySession";
import { listen } from "@tauri-apps/api/event";
import type { ClipboardEntry } from "../../../shared/types";
import { createOcrRowController, emptyOcrRow, ocrSource, sameOcrSource, type OcrStatusEvent } from "../controller/ocrRow";

const subscribers = new Set<(event: OcrStatusEvent) => void>();
let listening = false;
let readTail = Promise.resolve();

function subscribe(subscriber: (event: OcrStatusEvent) => void) {
    subscribers.add(subscriber);
    if (!listening) {
        listening = true;
        void listen<OcrStatusEvent>("ocr:complete", ({ payload }) => {
            for (const receiver of subscribers) receiver(payload);
        }).catch(() => { listening = false; });
    }
    return () => { subscribers.delete(subscriber); };
}

export function useOcrRow(item: ClipboardEntry, hidden: boolean) {
    const [controller] = useState(() => createOcrRowController({
        access: beginPrivacyAccess,
        read(source, epoch, current) {
            const work = readTail.then(async () => {
                if (!current()) throw new Error("OcrReadSuperseded");
                const result = await invokePrivacyBound<{ item_id: number; ocr_status: string; ocr_text: string | null }>(
                    "get_ocr_status", { itemId: source.id, expectedHostInstanceId: source.host, expectedEpoch: epoch,
                        allowSensitive: source.protected, maxTextBytes: 16 * 1024 },
                );
                if (result.item_id !== source.id) throw new Error("OcrReadSuperseded");
                return { status: result.ocr_status, text: result.ocr_text };
            });
            readTail = work.then(() => undefined, () => undefined);
            return work;
        },
        async recognize(source, epoch) {
            const result = await invokePrivacyBound<{ item_id: number; status: string }>(
                "recognize_clipboard_image", { itemId: source.id, expectedHostInstanceId: source.host,
                    expectedPrivacyEpoch: epoch, allowSensitive: source.protected, maxTextBytes: 0 },
            );
            if (result.item_id !== source.id) throw new Error("OcrReadSuperseded");
            return result.status;
        },
        async copy(source, epoch) {
            await invokePrivacyBound("copy_clipboard_ocr", { itemId: source.id, expectedHostInstanceId: source.host,
                expectedPrivacyEpoch: epoch, allowSensitive: source.protected });
        },
    }));
    const source = ocrSource(item, hidden);
    const state = useSyncExternalStore(controller.subscribe, controller.getSnapshot);
    const shown = sameOcrSource(state.source, source) ? state : emptyOcrRow;
    const isImage = item.content_type === "image";
    useEffect(() => {
        controller.setRow(ocrSource(item, hidden), item.ocr_status ?? null, item.ocr_text ?? null);
    }, [controller, item, hidden]);
    useEffect(() => {
        if (!isImage) return;
        const stop = subscribe(controller.event);
        const stopPrivacy = subscribePrivacyInvalidation(scope => {
            if (scope === "all" || controller.getSnapshot().source?.protected) controller.clear();
        });
        return () => { stop(); stopPrivacy(); controller.clear(); };
    }, [controller, isImage]);
    return { state: shown, controller };
}
