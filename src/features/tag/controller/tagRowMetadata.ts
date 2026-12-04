type MetadataIntent = { readonly epoch: number };
type Mutation = "tags" | "pin";
type MetadataChange<Intent> = { kind: Mutation; entryId: number; persists: boolean; intent?: Intent };

type MetadataPorts<Intent, Authorization> = {
    isCurrent(): boolean;
    capture(): Intent | null;
    needsConfirmation(intent: Intent, entryId: number, persists: boolean): boolean;
    confirm(): Promise<boolean>;
    refresh(expectedEpoch?: number): Promise<unknown>;
    authorize(intent: Intent, confirmed: boolean): Authorization;
    write(authorization: Authorization): Promise<unknown>;
    applied(): void;
    failed(error: unknown): void;
};

export function createTagRowMetadata() {
    const pending = new Map<Mutation, object>();
    const listeners = new Set<() => void>();
    const publish = () => listeners.forEach(listener => listener());

    return {
        getTagsBusy: () => pending.has("tags"),
        subscribe(listener: () => void) {
            listeners.add(listener);
            return () => { listeners.delete(listener); };
        },
        async change<Intent extends MetadataIntent, Authorization>(
            change: MetadataChange<Intent>, ports: MetadataPorts<Intent, Authorization>,
        ) {
            if (pending.has(change.kind) || !ports.isCurrent()) return;
            const request = {};
            const current = () => pending.get(change.kind) === request && ports.isCurrent();
            pending.set(change.kind, request);
            publish();
            try {
                if (!current()) return;
                const intent = change.intent ?? ports.capture();
                if (!intent) throw new Error("PrivacyStateUnavailable");
                let confirmed = false;
                if (ports.needsConfirmation(intent, change.entryId, change.persists)) {
                    confirmed = await ports.confirm();
                    await ports.refresh(confirmed ? intent.epoch : undefined);
                    if (!confirmed) return;
                }
                if (!current()) return;
                const authorization = ports.authorize(intent, confirmed);
                await ports.write(authorization);
                if (current()) ports.applied();
            } catch (error) {
                if (current()) ports.failed(error);
            } finally {
                if (pending.get(change.kind) === request) {
                    pending.delete(change.kind);
                    publish();
                }
            }
        },
        retire() {
            if (pending.size === 0) return;
            pending.clear();
            publish();
        },
    };
}
