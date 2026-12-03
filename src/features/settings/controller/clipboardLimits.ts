import { resolveRichTextSnapshotCacheLimit } from "../../../shared/lib/richTextSnapshotCache";
import { persistentLimitEnabledSetting, persistentLimitSetting } from "../../../shared/protocol/settings";

type Limits = {
    persistentLimit: number;
    persistentLimitEnabled: boolean;
    cacheLimit: number;
};

type PersistentChange = { enabled: boolean } | { limit: number };

type PersistentPorts = {
    isCurrent(): boolean;
    save(key: typeof persistentLimitSetting.key | typeof persistentLimitEnabledSetting.key, value: string): Promise<void>;
    publish(change: PersistentChange): void;
};

type CachePorts = {
    isCurrent(): boolean;
    save(value: number): void | Promise<void | boolean>;
    read(): Promise<string | undefined>;
    apply(value: number): void;
};

const draftOf = (values: Limits) => ({
    persistentDraft: String(values.persistentLimit),
    cacheDraft: String(values.cacheLimit),
    persistentSaving: false,
    cacheSaving: false,
    persistentError: "",
});

export function createClipboardLimits(initial: Limits) {
    let saved = initial;
    let view = draftOf(saved);
    let persistentRequest: object | undefined;
    let cacheRequest: object | undefined;
    const listeners = new Set<() => void>();
    const publish = (next: typeof view) => {
        view = next;
        listeners.forEach(listener => listener());
    };

    const changePersistent = async (change: PersistentChange, ports: PersistentPorts) => {
        if (persistentRequest || !ports.isCurrent()) return;
        const request = {};
        const current = () => persistentRequest === request && ports.isCurrent();
        persistentRequest = request;
        publish({ ...view, persistentSaving: true, persistentError: "" });
        let error = "";
        try {
            if (!current()) return;
            const key = "enabled" in change ? persistentLimitEnabledSetting.key : persistentLimitSetting.key;
            await ports.save(key, String("enabled" in change ? change.enabled : change.limit));
            if (!current()) return;
            saved = { ...saved, ...("enabled" in change ? { persistentLimitEnabled: change.enabled } : { persistentLimit: change.limit }) };
            ports.publish(change);
        } catch (reason) {
            error = String(reason);
        } finally {
            if (persistentRequest === request) {
                const persistentError = current() ? error : "";
                persistentRequest = undefined;
                publish({ ...view, persistentDraft: String(saved.persistentLimit), persistentSaving: false, persistentError });
            }
        }
    };

    return {
        getSnapshot: () => view,
        subscribe(listener: () => void) {
            listeners.add(listener);
            return () => { listeners.delete(listener); };
        },
        sync(values: Limits) {
            const persistentChanged = saved.persistentLimit !== values.persistentLimit ||
                saved.persistentLimitEnabled !== values.persistentLimitEnabled;
            const cacheChanged = saved.cacheLimit !== values.cacheLimit;
            saved = values;
            if (persistentChanged || cacheChanged) publish({
                ...view,
                persistentDraft: persistentChanged ? String(saved.persistentLimit) : view.persistentDraft,
                cacheDraft: cacheChanged ? String(saved.cacheLimit) : view.cacheDraft,
            });
        },
        editPersistent(persistentDraft: string) {
            if (/^\d*$/.test(persistentDraft)) publish({ ...view, persistentDraft });
        },
        editCache(cacheDraft: string) {
            if (/^\d*$/.test(cacheDraft)) publish({ ...view, cacheDraft });
        },
        togglePersistent(enabled: boolean, ports: PersistentPorts) {
            return changePersistent({ enabled }, ports);
        },
        commitPersistent(ports: PersistentPorts) {
            const parsed = Number.parseInt(view.persistentDraft, 10);
            const { minimum, maximum } = persistentLimitSetting;
            const limit = Number.isFinite(parsed) ? Math.max(minimum, Math.min(maximum, parsed)) : saved.persistentLimit;
            if (limit === saved.persistentLimit) {
                publish({ ...view, persistentDraft: String(limit) });
                return;
            }
            return changePersistent({ limit }, ports);
        },
        async commitCache(raw: string | undefined, ports: CachePorts) {
            if (cacheRequest || !ports.isCurrent()) return;
            const source = raw ?? view.cacheDraft;
            const previous = saved.cacheLimit;
            const value = /^\d+$/.test(source) ? resolveRichTextSnapshotCacheLimit(source) : previous;
            if (value === previous) {
                publish({ ...view, cacheDraft: String(value) });
                return;
            }
            const request = {};
            const current = () => cacheRequest === request && ports.isCurrent();
            cacheRequest = request;
            publish({ ...view, cacheDraft: String(value), cacheSaving: true });
            try {
                if (!current()) return;
                // Change the cache immediately so a lower limit releases existing entries.
                ports.apply(value);
                let written: boolean;
                try {
                    written = (await ports.save(value)) !== false;
                } catch {
                    written = false;
                }
                if (!current()) return;
                if (written) {
                    saved = { ...saved, cacheLimit: value };
                    return;
                }
                const restored = await ports.read().then(resolveRichTextSnapshotCacheLimit, () => previous);
                if (current()) {
                    saved = { ...saved, cacheLimit: restored };
                    ports.apply(restored);
                }
            } finally {
                if (cacheRequest === request) {
                    cacheRequest = undefined;
                    publish({ ...view, cacheDraft: String(saved.cacheLimit), cacheSaving: false });
                }
            }
        },
        retire() {
            persistentRequest = undefined;
            cacheRequest = undefined;
            publish(draftOf(saved));
        },
    };
}
