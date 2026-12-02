import type { ClipboardEntry } from "../../../shared/types";
import { isSensitiveEntry } from "../../../shared/lib/privacyRuntime";
import { errorMessage } from "../../../shared/lib/errorMessage";

type EditableKind = "text" | "code";
export interface EntryEditTarget {
    id: number;
    hostInstanceId: string;
    timestamp: number;
    kind: EditableKind;
    protected: boolean;
    access: EditAccess;
}

interface EditAccess {
    epoch: number;
    isCurrent(): boolean;
}

interface EditWrite {
    id: number;
    expectedHostInstanceId: string;
    expectedPrivacyEpoch: number;
    expectedEntrySha256: string;
    newContent: string;
    allowSensitive: boolean;
    confirmPersistence: boolean;
}

interface EntryEditPorts {
    read(target: EntryEditTarget, epoch: number, current: () => boolean): Promise<ClipboardEntry>;
    digest(kind: EditableKind, content: string): Promise<string>;
    write(request: EditWrite): Promise<void>;
}

type EditFeedback = "loadFailed" | "tooLarge" | "conflict" | "saveFailed";
type EditState =
    | { phase: "idle" | "loading" }
    | { phase: "failed"; feedback: EditFeedback }
    | { phase: "editing"; draft: string; confirmed: boolean; saving: boolean; feedback: EditFeedback | null };

const idle: EditState = { phase: "idle" };

export function entryEditTarget(row: ClipboardEntry, canReveal: boolean,
    authorize: (scope: "reveal" | "list") => EditAccess | null): EntryEditTarget | null {
    if (!row.host_instance_id || !Number.isSafeInteger(row.id) || row.id === 0 ||
        (row.content_type !== "text" && row.content_type !== "code")) return null;
    const protectedContent = isSensitiveEntry(row);
    if (protectedContent && !canReveal) return null;
    const access = authorize(protectedContent ? "reveal" : "list");
    if (!access) return null;
    return { id: row.id, hostInstanceId: row.host_instance_id, timestamp: row.timestamp,
        kind: row.content_type, protected: protectedContent, access };
}

function editableTextFits(text: string): boolean {
    // Match the Host's editor limit without walking drafts until they approach it.
    if (text.length <= 524288) return true;
    if (text.length > 1048576) return false;
    let characters = 0;
    for (const _ of text) {
        if (++characters > 524288) return false;
    }
    return true;
}

export function createEntryEditController(ports: EntryEditPorts) {
    interface EditTicket {
        target: EntryEditTarget;
        digest: string | null;
    }
    let active: EditTicket | null = null;
    let state: EditState = idle;
    const listeners = new Set<() => void>();
    const publish = (next: EditState) => {
        state = next;
        for (const listener of listeners) listener();
    };
    const current = (ticket: EditTicket) => active === ticket && ticket.target.access.isCurrent();

    function close() {
        active = null;
        publish(idle);
    }

    async function load(target: EntryEditTarget) {
        close();
        if (!target.access.isCurrent()) return;
        const ticket: EditTicket = { target, digest: null };
        active = ticket;
        publish({ phase: "loading" });
        try {
            const entry = await ports.read(target, target.access.epoch, () => current(ticket));
            if (!current(ticket)) return;
            if (entry.id !== target.id || entry.host_instance_id !== target.hostInstanceId ||
                entry.timestamp !== target.timestamp || entry.content_type !== target.kind ||
                isSensitiveEntry(entry) !== target.protected) throw new Error("EntryEditTargetChanged");
            if (!editableTextFits(entry.content)) {
                publish({ phase: "failed", feedback: "tooLarge" });
                return;
            }
            const digest = await ports.digest(target.kind, entry.content);
            if (!current(ticket)) return;
            ticket.digest = digest;
            publish({ phase: "editing", draft: entry.content, confirmed: false, saving: false, feedback: null });
        } catch {
            if (current(ticket)) publish({ phase: "failed", feedback: "loadFailed" });
        }
    }

    async function save(privateSession: boolean): Promise<boolean> {
        const ticket = active;
        if (!ticket?.digest || !current(ticket) || state.phase !== "editing" || state.saving ||
            state.feedback === "conflict" || !state.draft.trim() || (privateSession && !state.confirmed)) return false;
        const editing = state;
        if (!editableTextFits(editing.draft)) {
            publish({ ...editing, feedback: "tooLarge" });
            return false;
        }
        const { target } = ticket;
        publish({ ...editing, saving: true, feedback: null });
        try {
            await ports.write({
                id: target.id, expectedHostInstanceId: target.hostInstanceId, expectedPrivacyEpoch: target.access.epoch,
                expectedEntrySha256: ticket.digest, newContent: editing.draft,
                allowSensitive: target.protected, confirmPersistence: privateSession && editing.confirmed,
            });
            if (!current(ticket)) return false;
            close();
            return true;
        } catch (reason) {
            if (!current(ticket)) return false;
            const conflict = errorMessage(reason).includes("HistoryRevisionChanged");
            publish({ ...editing, feedback: conflict ? "conflict" : "saveFailed" });
            return false;
        }
    }

    return {
        getSnapshot: () => state,
        subscribe(listener: () => void) {
            listeners.add(listener);
            return () => { listeners.delete(listener); };
        },
        load, save, close,
        setDraft(draft: string) {
            if (state.phase === "editing" && !state.saving) {
                publish({ ...state, draft, feedback: state.feedback === "conflict" ? "conflict" : null });
            }
        },
        confirm(confirmed: boolean) {
            if (state.phase === "editing" && !state.saving) publish({ ...state, confirmed });
        },
    };
}
