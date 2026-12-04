type PickerPorts = {
    isCurrent(): boolean;
    pick(): Promise<string | string[] | null>;
    importPaths(paths: string[]): Promise<unknown>;
    reportFailure(failed: boolean): void;
};

export function createFavoritePicker() {
    let pending: object | undefined;
    const listeners = new Set<() => void>();
    const publish = (request: object | undefined) => {
        pending = request;
        listeners.forEach(listener => listener());
    };

    return {
        getSnapshot: () => pending !== undefined,
        subscribe(listener: () => void) {
            listeners.add(listener);
            return () => { listeners.delete(listener); };
        },
        async choose(ports: PickerPorts) {
            if (pending || !ports.isCurrent()) return;
            const request = {};
            const current = () => pending === request && ports.isCurrent();
            publish(request);
            try {
                if (!current()) return;
                ports.reportFailure(false);
                const selected = await ports.pick();
                if (selected && current()) {
                    await ports.importPaths(Array.isArray(selected) ? selected : [selected]);
                }
            } catch {
                if (current()) ports.reportFailure(true);
            } finally {
                if (pending === request) publish(undefined);
            }
        },
        retire() {
            if (pending) publish(undefined);
        },
    };
}
