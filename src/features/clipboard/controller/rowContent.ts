import type { ClipboardEntry } from "../../../shared/types";
import { matchesEntryIdentity } from "../../../shared/lib/historyIdentity";
import { projectHistoryPreview, type HistoryPreviewContent, type HistoryPreviewPhase } from "../../../shared/lib/historyPreview";
import { isSensitiveEntry } from "../../../shared/lib/privacyRuntime";

type Access = { epoch: number; isCurrent(): boolean };
type RevealOwner = object | null;
type ReadPorts = {
    access(): Access | null;
    isSourceCurrent(source: ClipboardEntry): boolean;
    read(source: ClipboardEntry, access: Access, current: () => boolean): Promise<ClipboardEntry>;
};
type RevealPorts = ReadPorts & {
    canReveal(): boolean;
    register(source: ClipboardEntry): void;
    shown?(): void;
    failed(): void;
};
type ResourcePorts = {
    access(): Access | null;
    isSourceCurrent(source: ClipboardEntry): boolean;
    read(source: ClipboardEntry, access: Access, signal: AbortSignal): Promise<ClipboardEntry>;
};

type Disclosure = {
    source: ClipboardEntry;
    owner: RevealOwner;
    detail: ClipboardEntry | null;
};
type Resource = {
    source: ClipboardEntry;
    epoch: number;
    phase: HistoryPreviewPhase;
    value: HistoryPreviewContent | null;
};
type Snapshot = { disclosure: Disclosure | null; resource: Resource | null };

export function createRowContent() {
    let snapshot: Snapshot = { disclosure: null, resource: null };
    let detailGeneration = 0;
    let resourceRequest: AbortController | null = null;
    let fullRead: {
        source: ClipboardEntry;
        owner: RevealOwner;
        access: Access;
        current(): boolean;
        result: Promise<ClipboardEntry>;
    } | null = null;
    const listeners = new Set<() => void>();
    const publish = (next: Snapshot) => {
        if (next.disclosure === snapshot.disclosure && next.resource === snapshot.resource) return;
        snapshot = next;
        listeners.forEach(listener => listener());
    };

    function readFull(source: ClipboardEntry, owner: RevealOwner, ports: ReadPorts, access = ports.access()) {
        if (!access) return Promise.reject(new Error("PrivacyStateUnavailable"));
        const generation = detailGeneration;
        const current = () => generation === detailGeneration && access.isCurrent() && ports.isSourceCurrent(source);
        if (!current()) return Promise.reject(new Error("PrivacyReadSuperseded"));
        if (fullRead?.source === source && fullRead.owner === owner && fullRead.access.epoch === access.epoch && fullRead.current()) {
            return fullRead.result;
        }
        const result = ports.read(source, access, current).then(value => {
            if (!current() || !matchesEntryIdentity(value, source.id, source.host_instance_id)) throw new Error("PrivacyReadSuperseded");
            return value;
        }).finally(() => {
            if (fullRead?.result === result) fullRead = null;
        });
        fullRead = { source, owner, access, current, result };
        return result;
    }

    function retireDisclosure() {
        detailGeneration++;
        fullRead = null;
        publish({ ...snapshot, disclosure: null });
    }

    function retireResource() {
        resourceRequest?.abort();
        resourceRequest = null;
        publish({ ...snapshot, resource: null });
    }

    function reveal(source: ClipboardEntry, owner: RevealOwner, ports: RevealPorts) {
        retireDisclosure();
        const access = ports.access();
        if (!access) return;
        const generation = detailGeneration;
        const current = () => generation === detailGeneration && access.isCurrent() && ports.isSourceCurrent(source)
            && ports.canReveal();
        if (!current()) return;
        publish({ ...snapshot, disclosure: { source, owner, detail: null } });
        void readFull(source, owner, { ...ports, isSourceCurrent: entry => ports.isSourceCurrent(entry) && ports.canReveal() }, access).then(detail => {
            if (!current()) return;
            ports.register(source);
            publish({ ...snapshot, disclosure: { source, owner, detail } });
            ports.shown?.();
        }, () => {
            if (current()) ports.failed();
        }).finally(() => {
            if (generation === detailGeneration && snapshot.disclosure?.detail === null) {
                publish({ ...snapshot, disclosure: null });
            }
        });
        return () => {
            if (generation === detailGeneration) retireDisclosure();
        };
    }

    function loadResource(source: ClipboardEntry, epoch: number, ports: ResourcePorts) {
        if (snapshot.resource?.source === source && snapshot.resource.epoch === epoch && snapshot.resource.phase === "ready") return;
        const access = ports.access();
        if (!access || access.epoch !== epoch || !access.isCurrent() || !ports.isSourceCurrent(source)) return;
        resourceRequest?.abort();
        const request = new AbortController();
        resourceRequest = request;
        const current = () => resourceRequest === request && access.isCurrent() && ports.isSourceCurrent(source);
        publish({ ...snapshot, resource: { source, epoch, phase: "loading", value: null } });
        void ports.read(source, access, request.signal).then(value => {
            if (!current()) return;
            if (!matchesEntryIdentity(value, source.id, source.host_instance_id) || isSensitiveEntry(value)) {
                throw new Error("PrivacyReadSuperseded");
            }
            publish({ ...snapshot, resource: { source, epoch, phase: "ready", value: projectHistoryPreview(value) } });
        }).catch(() => {
            if (current()) publish({ ...snapshot, resource: { source, epoch, phase: "error", value: null } });
        });
        return () => {
            if (resourceRequest !== request) return;
            resourceRequest = null;
            request.abort();
        };
    }

    return {
        getSnapshot: () => snapshot,
        subscribe(listener: () => void) {
            listeners.add(listener);
            return () => { listeners.delete(listener); };
        },
        readFull,
        reveal,
        retireDisclosure,
        loadResource,
        retireResource,
    };
}
