import { useCallback, useEffect, useRef, useState, useSyncExternalStore } from "react";
import type { ClipboardEntry } from "../../../shared/types";
import { usePrivacySession } from "../../../shared/hooks/usePrivacySession";
import { shouldLoadHistoryPreview } from "../../../shared/lib/historyPreview";
import { schedulePreview } from "../../../shared/lib/previewQueue";
import { isSensitiveEntry } from "../../../shared/lib/privacyRuntime";
import {
    beginPrivacyAccess, forgetPrivacyReveal, getPrivacyEntry, invokePrivacyBound,
    registerPrivacyReveal, subscribePrivacyInvalidation,
} from "../../../shared/lib/privacySession";
import { createRowContent } from "../controller/rowContent";

type RevealOwner = Parameters<ReturnType<typeof createRowContent>["reveal"]>[1];
type RevealEffects = { canReveal?(): boolean; shown?(): void; failed(): void };

export function useHistoryRowContent(item: ClipboardEntry, compact: boolean, owner: RevealOwner = null) {
    const [content] = useState(createRowContent);
    const snapshot = useSyncExternalStore(content.subscribe, content.getSnapshot);
    const source = useRef(item);
    source.current = item;
    const live = useRef(false);
    const privacy = usePrivacySession();
    const epoch = privacy.snapshot?.privacy_epoch;
    const ready = privacy.phase === "ready";
    const needsResource = shouldLoadHistoryPreview(item, compact);
    const disclosure = snapshot.disclosure?.source === item && snapshot.disclosure.owner === owner ? snapshot.disclosure : null;
    const resource = ready && snapshot.resource?.source === item && snapshot.resource.epoch === epoch ? snapshot.resource : null;

    const isSourceCurrent = useCallback((requested: ClipboardEntry) => live.current && source.current === requested, []);
    const [readPorts] = useState<Parameters<typeof content.readFull>[2]>(() => ({
        access: beginPrivacyAccess,
        isSourceCurrent,
        read: (entry, access, current) => isSensitiveEntry(entry) ? getPrivacyEntry(entry.id, entry.host_instance_id, current)
            : invokePrivacyBound<ClipboardEntry>("get_privacy_entry", {
                id: entry.id, expectedHostInstanceId: entry.host_instance_id, expectedEpoch: access.epoch, reveal: false,
            }),
    }));

    useEffect(() => {
        live.current = true;
        const unsubscribe = subscribePrivacyInvalidation(scope => {
            if (scope === "reveal" && !isSensitiveEntry(source.current)) return;
            content.retireDisclosure();
            if (scope !== "reveal") content.retireResource();
        });
        return () => {
            live.current = false;
            unsubscribe();
            content.retireDisclosure();
            content.retireResource();
        };
    }, [content]);

    useEffect(() => {
        content.retireDisclosure();
        return () => forgetPrivacyReveal(item);
    }, [content, item, owner]);

    useEffect(() => {
        if (!needsResource) { content.retireResource(); return; }
        if (!ready || epoch === undefined) return;
        return content.loadResource(item, epoch, {
            access: () => beginPrivacyAccess("list"),
            isSourceCurrent,
            read: (entry, access, signal) => schedulePreview(signal, () =>
                invokePrivacyBound<ClipboardEntry>("get_history_resource_preview", {
                    id: entry.id, expectedHostInstanceId: entry.host_instance_id, expectedEpoch: access.epoch, maxDimension: 480,
                })),
        });
    }, [content, epoch, isSourceCurrent, item, needsResource, privacy.generation, ready]);

    const loadFullItem = useCallback(() => content.readFull(item, owner, readPorts), [content, item, owner, readPorts]);
    const reveal = useCallback((effects: RevealEffects) => content.reveal(item, owner, {
        ...readPorts,
        canReveal: effects.canReveal ?? (() => true),
        register: registerPrivacyReveal,
        shown: effects.shown,
        failed: effects.failed,
    }), [content, item, owner, readPorts]);
    const conceal = useCallback(() => {
        forgetPrivacyReveal(item);
        content.retireDisclosure();
    }, [content, item]);

    return { detail: disclosure?.detail ?? null, revealPending: !!disclosure && !disclosure.detail,
        needsResource, resource, loadFullItem, reveal, conceal };
}
