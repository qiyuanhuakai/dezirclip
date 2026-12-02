/** Serializes native window changes while cancelling obsolete hover requests immediately. */
export function createPreviewSessionQueue<T>() {
    let sequence = 0;
    let active: { id: number; owner: object; value: T; valid: () => boolean } | null = null;
    const idle = Promise.resolve();
    let tail = idle;
    let cleanupVersion = 0;
    let cleanupPending: Promise<void> | null = null;
    const get = (id: number) => active?.id === id && active.valid() ? active.value : null;
    const enqueue = (action: () => Promise<void>) => {
        const result = tail.then(action);
        tail = result.catch(() => undefined);
        return result;
    };
    return {
        begin(owner: object, value: T, valid: () => boolean) {
            active = { id: ++sequence, owner, value, valid };
            return sequence;
        },
        get,
        owns(owner: object) { return active?.owner === owner; },
        current() { return active && get(active.id) ? active.id : null; },
        run(id: number, steps: Array<(value: T) => Promise<void>>) {
            return enqueue(async () => {
                for (const step of steps) {
                    const value = get(id);
                    if (value === null) return;
                    await step(value);
                }
            });
        },
        cancel(cleanup: () => Promise<void>, owner?: object) {
            if (owner && active?.owner !== owner) return idle;
            if (!active && cleanupVersion === sequence) return cleanupPending ?? idle;
            active = null;
            const version = sequence;
            cleanupVersion = version;
            const task = enqueue(cleanup).catch(error => {
                if (cleanupVersion === version) cleanupVersion = -1;
                throw error;
            }).finally(() => {
                if (cleanupPending === task) cleanupPending = null;
            });
            cleanupPending = task;
            return task;
        }
    };
}
