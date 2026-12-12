import type { ClipboardEntry } from "../../../shared/types";
import { isSensitiveEntry } from "../../../shared/lib/privacyRuntime";
import type { PreviewRequest } from "../components/compactPreviewProtocol";

export type PreviewPayload = PreviewRequest & {
    protectedContent: boolean;
    contentType: string;
    content: string;
    preview?: string;
    htmlContent?: string;
    sourceApp?: string;
    timestamp?: number;
};

interface PreviewAccess {
    isCurrent(): boolean;
    release(): void;
}

interface PreviewLoad {
    request: PreviewRequest;
    access: PreviewAccess | null;
}

interface PreviewContentPorts {
    prepare(request: PreviewRequest, current: () => boolean): Promise<PreviewAccess>;
    read(request: PreviewRequest, full: boolean): Promise<ClipboardEntry>;
    show(payload: PreviewPayload): void;
    failed(request: PreviewRequest): void;
}

export function acceptsPreviewRequest(request: PreviewRequest, pinned: boolean): boolean {
    return !!request && typeof request.requestId === "string" && Number.isSafeInteger(request.id) && request.id !== 0
        && Number.isSafeInteger(request.privacyEpoch) && request.privacyEpoch >= 0 && !!request.pinned === pinned
        && Number.isFinite(request.maxWidth) && request.maxWidth > 0 && request.maxWidth <= 560
        && Number.isFinite(request.maxHeight) && request.maxHeight > 0 && request.maxHeight <= 560;
}

/** The view owns presentation; the controller owns the request and its read lease. */
export function createPreviewContentController(pinned: boolean, ports: PreviewContentPorts) {
    let active: PreviewLoad | null = null;
    function cancel() {
        const previous = active;
        active = null;
        previous?.access?.release();
        return previous?.request ?? null;
    }
    async function load(request: PreviewRequest): Promise<void> {
        if (!acceptsPreviewRequest(request, pinned)) return;
        cancel();
        const ticket: PreviewLoad = { request, access: null };
        const current = () => active === ticket;
        active = ticket;
        try {
            const access = await ports.prepare(request, current);
            if (!current()) {
                access.release();
                return;
            }
            ticket.access = access;
            if (!access.isCurrent()) throw new Error("PreviewAccessExpired");
            const entry = await ports.read(request, pinned || request.allowSensitive);
            if (!current()) return;
            if (!access.isCurrent() || entry.id !== request.id ||
                (request.expectedHostInstanceId !== undefined && request.expectedHostInstanceId !== entry.host_instance_id)) {
                throw new Error("PreviewRequestSuperseded");
            }
            ports.show({
                ...request, expectedHostInstanceId: entry.host_instance_id, protectedContent: isSensitiveEntry(entry), contentType: entry.content_type,
                content: entry.content, preview: entry.preview, htmlContent: entry.html_content,
                sourceApp: entry.source_app, timestamp: entry.timestamp,
            });
        } catch {
            if (!current()) return;
            cancel();
            ports.failed(request);
        }
    }
    return { load, cancel };
}
