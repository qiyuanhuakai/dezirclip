type BindingChange = { kind: "add" | "remove"; value: string };
type BindingPorts = {
    isCurrent(): boolean;
    add(value: string, options: { readonly skipAvailabilityCheck: boolean }): Promise<boolean>;
    remove(value: string): Promise<boolean>;
};

const idle = { saving: false, failure: null as null | { kind: "unavailable" } | { kind: "error"; detail: string } };

export function createHotkeyBindings() {
    let view = idle;
    let active: object | undefined;
    const listeners = new Set<() => void>();
    const publish = (next: typeof view) => {
        view = next;
        listeners.forEach(listener => listener());
    };

    return {
        getSnapshot: () => view,
        subscribe(listener: () => void) {
            listeners.add(listener);
            return () => { listeners.delete(listener); };
        },
        async change(change: BindingChange, ports: BindingPorts) {
            if (active || !ports.isCurrent()) return;
            const request = {};
            active = request;
            publish({ saving: true, failure: null });
            let failure: typeof idle.failure = null;
            try {
                if (active !== request || !ports.isCurrent()) return;
                const value = change.value;
                const saved = change.kind === "add"
                    ? await ports.add(value, { skipAvailabilityCheck: value === "MouseMiddle" })
                    : await ports.remove(value);
                if (!saved) failure = { kind: "unavailable" };
            } catch (error) {
                failure = { kind: "error", detail: String(error) };
            } finally {
                if (active === request) {
                    active = undefined;
                    publish(ports.isCurrent() ? { saving: false, failure } : idle);
                }
            }
        },
        retire() {
            active = undefined;
            if (view !== idle) publish(idle);
        },
    };
}
