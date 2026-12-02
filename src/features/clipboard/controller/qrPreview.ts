import type { ClipboardEntry } from "../../../shared/types";
import { errorMessage } from "../../../shared/lib/errorMessage";
import { isSensitiveEntry, isRamImageSource } from "../../../shared/lib/privacyRuntime";

interface QrAccess {
    epoch: number;
    isCurrent(): boolean;
}

export interface QrTarget {
    id: number;
    host: string;
    protected: boolean;
    access: QrAccess;
}

interface QrPreview {
    image: string;
    summary: string;
    content_sha256: string;
}

interface QrPorts {
    read(target: QrTarget): Promise<QrPreview>;
    copyAccess(): QrAccess | null;
    copy(target: QrTarget, digest: string): Promise<void>;
}

type QrState = { phase: "idle" | "loading" | "unavailable" } | {
    phase: "ready";
    image: string;
    summary: string;
    copying: boolean;
    feedback: "copied" | "copyFailed" | "changed" | null;
};

export function qrTarget(entry: ClipboardEntry, revealed: boolean,
    authorize: (scope: "list" | "reveal") => QrAccess | null): QrTarget | null {
    if (!entry.host_instance_id || !Number.isSafeInteger(entry.id) || entry.id === 0 ||
        ["", "image", "video", "file", "files"].includes(entry.content_type)) return null;
    const protectedContent = isSensitiveEntry(entry);
    if (protectedContent && !revealed) return null;
    const access = authorize(protectedContent ? "reveal" : "list");
    return access ? { id: entry.id, host: entry.host_instance_id, protected: protectedContent, access } : null;
}

export function createQrController(ports: QrPorts) {
    let active: { target: QrTarget; digest?: string } | null = null;
    let state: QrState = { phase: "idle" };
    const listeners = new Set<() => void>();
    const publish = (next: QrState) => {
        state = next;
        for (const listener of listeners) listener();
    };

    function close() {
        active = null;
        publish({ phase: "idle" });
    }

    async function load(target: QrTarget) {
        if (!target.access.isCurrent()) { close(); return; }
        const request: NonNullable<typeof active> = { target };
        active = request;
        publish({ phase: "loading" });
        const current = () => active === request && target.access.isCurrent();
        try {
            const preview = await ports.read(target);
            if (!current()) return;
            if (!isRamImageSource(preview.image) || !/^[a-f0-9]{64}$/.test(preview.content_sha256)) {
                throw new Error("QrPreviewInvalid");
            }
            request.digest = preview.content_sha256;
            publish({ phase: "ready", image: preview.image, summary: preview.summary, copying: false, feedback: null });
        } catch {
            if (current()) publish({ phase: "unavailable" });
        }
    }

    async function copy() {
        const request = active;
        if (!request?.digest || !request.target.access.isCurrent() || state.phase !== "ready" ||
            state.copying || state.feedback === "changed") return;
        const access = ports.copyAccess();
        if (!access || access.epoch !== request.target.access.epoch) return;
        const view = state;
        const current = () => active === request && request.target.access.isCurrent() && access.isCurrent();
        publish({ ...view, copying: true, feedback: null });
        try {
            await ports.copy(request.target, request.digest);
            if (current()) publish({ ...view, copying: false, feedback: "copied" });
        } catch (reason) {
            if (current()) publish({ ...view, copying: false,
                feedback: errorMessage(reason).includes("HistoryRevisionChanged") ? "changed" : "copyFailed" });
        } finally {
            if (active === request && state.phase === "ready" && state.copying) {
                publish({ ...view, copying: false, feedback: null });
            }
        }
    }

    return {
        load, close, copy,
        displays: (target: QrTarget) => active?.target === target && target.access.isCurrent(),
        getSnapshot: () => state,
        subscribe(listener: () => void) {
            listeners.add(listener);
            return () => { listeners.delete(listener); };
        },
    };
}
