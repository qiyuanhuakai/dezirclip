import type { PrivacyInvalidationScope } from "../../../shared/lib/privacyViewLifecycle";
import type { PreviewRequest } from "../components/compactPreviewProtocol";
import { acceptsPreviewRequest, createPreviewContentController, type PreviewPayload } from "./previewContent";

type ContentPorts = Parameters<typeof createPreviewContentController>[1];

type PreviewPresentationPorts = Pick<ContentPorts, "prepare" | "read"> & {
    unavailable(request: PreviewRequest): void;
    pin(requestId: string): Promise<void>;
};

interface Presentation {
    request: PreviewRequest | null;
    payload: PreviewPayload | null;
    concealed: boolean;
    presented: boolean;
    pinPending: boolean;
    actionFailed: boolean;
}

const idle: Presentation = {
    request: null, payload: null, concealed: false, presented: false, pinPending: false, actionFailed: false,
};

export function createPreviewPresentation(pinned: boolean, ports: PreviewPresentationPorts) {
    let snapshot = idle;
    let generation = 0;
    let active = false;
    let pinAttempt: object | null = null;
    const listeners = new Set<() => void>();
    const publish = (next: Presentation) => {
        snapshot = next;
        listeners.forEach(listener => listener());
    };
    const change = (patch: Partial<Presentation>) => publish({ ...snapshot, ...patch });
    const invalidateActions = () => {
        generation++;
        pinAttempt = null;
    };
    const content = createPreviewContentController(pinned, {
        prepare: ports.prepare,
        read: ports.read,
        show: payload => change({ payload, concealed: false, actionFailed: false }),
        failed: request => {
            active = false;
            invalidateActions();
            change({ payload: null, concealed: pinned, actionFailed: pinned, pinPending: false });
            ports.unavailable(request);
        },
    });

    const stop = () => {
        active = false;
        invalidateActions();
        return content.cancel();
    };
    const clear = (conceal = false) => {
        const request = stop();
        change({ payload: null, pinPending: false, concealed: snapshot.concealed || (conceal && pinned && !!snapshot.request) });
        if (request) ports.unavailable(request);
    };
    const finishPinWithError = () => {
        pinAttempt = null;
        change({ pinPending: false, actionFailed: true });
    };

    return {
        getSnapshot: () => snapshot,
        subscribe(listener: () => void) {
            listeners.add(listener);
            return () => { listeners.delete(listener); };
        },
        accept(request: PreviewRequest): boolean {
            if (!acceptsPreviewRequest(request, pinned)) return false;
            invalidateActions();
            active = true;
            publish({ ...idle, request });
            void content.load(request);
            return true;
        },
        clear: () => clear(),
        dispose() {
            const request = stop();
            publish(idle);
            if (request) ports.unavailable(request);
        },
        invalidatePrivacy(scope: PrivacyInvalidationScope): boolean {
            if (scope === "reveal" && snapshot.request?.allowSensitive === false && !snapshot.payload?.protectedContent) return false;
            clear(true);
            return true;
        },
        invalidateEntry(id: number) {
            if (pinned && snapshot.request?.id === id) clear(true);
        },
        restore(privacyEpoch: number) {
            if (!pinned || !snapshot.concealed || !snapshot.request || active) return;
            const request = { ...snapshot.request, privacyEpoch };
            if (!acceptsPreviewRequest(request, pinned)) return;
            invalidateActions();
            active = true;
            change({ request, actionFailed: false });
            void content.load(request);
        },
        markPresented(requestId: string | undefined) {
            if (active && requestId && snapshot.request?.requestId === requestId && !snapshot.presented) change({ presented: true });
        },
        pinFailed(requestId: string | undefined) {
            if (pinAttempt && snapshot.request?.requestId === requestId) finishPinWithError();
        },
        async pin(payload: PreviewPayload) {
            if (pinned || !active || snapshot.payload !== payload || pinAttempt) return;
            const attempt = {};
            pinAttempt = attempt;
            change({ pinPending: true, actionFailed: false });
            try {
                await ports.pin(payload.requestId);
            } catch {
                if (pinAttempt === attempt) finishPinWithError();
            }
        },
        captureActionStatus() {
            const ticket = generation;
            return (failed: boolean) => {
                if (generation === ticket && snapshot.actionFailed !== failed) change({ actionFailed: failed });
            };
        },
    };
}
