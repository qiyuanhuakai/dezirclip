import type { ClipboardEntry } from "../../../shared/types";
import { errorMessage } from "../../../shared/lib/errorMessage";
import { isSensitiveEntry } from "../../../shared/lib/privacyRuntime";

interface OcrSource {
    id: number;
    host: string;
    timestamp: number;
    protected: boolean;
}

interface OcrAccess {
    epoch: number;
    isCurrent(): boolean;
}

interface OcrResult {
    status: string | null;
    text: string | null;
}

export interface OcrStatusEvent {
    item_id: number;
    host_instance_id: string;
    status: string;
}

interface OcrPorts {
    access(scope: "list" | "reveal"): OcrAccess | null;
    read(source: OcrSource, epoch: number, current: () => boolean): Promise<OcrResult>;
    recognize(source: OcrSource, epoch: number): Promise<string>;
    copy(source: OcrSource, epoch: number): Promise<void>;
}

interface OcrState {
    source: OcrSource | null;
    status: string | null;
    text: string | null;
    expanded: boolean;
    body: "idle" | "loading" | "loaded" | "failed";
    recognizing: boolean;
}

export const emptyOcrRow: OcrState = {
    source: null, status: null, text: null, expanded: false, body: "idle", recognizing: false,
};

export function ocrSource(item: ClipboardEntry, hidden: boolean): OcrSource | null {
    if (hidden || item.content_type !== "image" || item.id <= 0) return null;
    return { id: item.id, host: item.host_instance_id ?? "", timestamp: item.timestamp, protected: isSensitiveEntry(item) };
}

export function sameOcrSource(a: OcrSource | null, b: OcrSource | null): boolean {
    return a === b || (!!a && !!b && a.id === b.id && a.host === b.host &&
        a.timestamp === b.timestamp && a.protected === b.protected);
}

export function createOcrRowController(ports: OcrPorts) {
    let state = emptyOcrRow;
    let metadata: OcrResult | null = null;
    let readTicket = 0;
    let writeTicket = 0;
    let copyTicket: object | null = null;
    const listeners = new Set<() => void>();
    const publish = (next: OcrState) => {
        state = next;
        for (const listener of listeners) listener();
    };

    function setRow(source: OcrSource | null, status: string | null, text: string | null) {
        const previous = metadata;
        metadata = source ? { status, text } : null;
        if (!sameOcrSource(state.source, source)) {
            retireRequests();
            publish(source ? { ...emptyOcrRow, source, status, text, body: text != null ? "loaded" : "idle" } : emptyOcrRow);
            return;
        }
        if (!source || (previous?.status === status && previous?.text === text) || state.recognizing) return;
        if (status === "done" && state.status === "done" && text == null) return;
        readTicket++;
        publish({ ...state, status, text, expanded: status === "done" && state.expanded,
            body: text != null ? "loaded" : "idle" });
        if (state.expanded) void read();
    }

    function retireRequests() {
        readTicket++;
        writeTicket++;
        copyTicket = null;
    }

    function clear() {
        metadata = null;
        retireRequests();
        if (state !== emptyOcrRow) publish(emptyOcrRow);
    }

    async function read() {
        const source = state.source;
        if (!source?.host || !state.expanded || state.status !== "done" ||
            state.body === "loading" || state.body === "loaded") return;
        const access = ports.access(source.protected ? "reveal" : "list");
        if (!access) { publish({ ...state, body: "failed" }); return; }
        const ticket = ++readTicket;
        const current = () => state.source === source && ticket === readTicket && access.isCurrent();
        publish({ ...state, body: "loading" });
        try {
            const result = await ports.read(source, access.epoch, current);
            if (!current()) return;
            publish({ ...state, status: result.status, text: result.text, body: "loaded",
                expanded: result.status === "done" && state.expanded });
        } catch {
            if (current()) publish({ ...state, body: "failed" });
        }
    }

    function event(event: OcrStatusEvent) {
        const source = state.source;
        if (!source || source.id !== event.item_id || source.host !== event.host_instance_id) return;
        if (!["processing", "done", "failed", "unsupported"].includes(event.status)) return;
        if (state.recognizing) {
            metadata = { status: event.status, text: null };
            return;
        }
        readTicket++;
        publish({ ...state, status: event.status, text: null, body: "idle",
            expanded: event.status === "done" && state.expanded });
        if (state.expanded) void read();
    }

    async function recognize() {
        const source = state.source;
        if (!source || state.recognizing || state.status === "processing") return;
        const access = ports.access("reveal");
        if (!source.host || !access) throw new Error("OcrAccessUnavailable");
        readTicket++;
        const ticket = ++writeTicket;
        publish({ ...state, status: "processing", text: null, body: "idle", expanded: false, recognizing: true });
        try {
            const status = await ports.recognize(source, access.epoch);
            if (state.source === source && ticket === writeTicket && access.isCurrent()) {
                publish({ ...state, status, recognizing: false });
            }
        } catch (reason) {
            if (state.source === source && ticket === writeTicket && access.isCurrent()) {
                const status = errorMessage(reason).includes("OcrEngineUnavailable") ? "unsupported" : "failed";
                publish({ ...state, status, recognizing: false });
            }
        } finally {
            if (state.source === source && ticket === writeTicket && state.recognizing) {
                publish({ ...state, status: metadata?.status ?? null, recognizing: false });
            }
        }
    }

    async function copy(): Promise<boolean> {
        const source = state.source;
        if (!source || state.status !== "done" || copyTicket) return false;
        const access = ports.access("reveal");
        if (!source.host || !access) throw new Error("OcrAccessUnavailable");
        const ticket = {};
        copyTicket = ticket;
        try {
            await ports.copy(source, access.epoch);
            return copyTicket === ticket && state.source === source && access.isCurrent();
        } catch (reason) {
            if (copyTicket === ticket && state.source === source && access.isCurrent()) throw reason;
            return false;
        } finally {
            if (copyTicket === ticket) copyTicket = null;
        }
    }

    return {
        getSnapshot: () => state,
        subscribe(listener: () => void) {
            listeners.add(listener);
            return () => { listeners.delete(listener); };
        },
        setRow, event, clear, recognize, copy,
        toggle() {
            if (state.status !== "done") return;
            if (state.expanded && state.body === "loading") {
                readTicket++;
                publish({ ...state, expanded: false, body: "idle" });
                return;
            }
            publish({ ...state, expanded: !state.expanded });
            if (state.expanded) void read();
        },
    };
}
