type Renderer = "tauri" | "mygo";
type Availability = "checking" | "installed" | "missing" | "failed";

type RendererPorts = {
    isCurrent(): boolean;
    isOriginalHost(): boolean;
    checkHelper(): Promise<boolean>;
    save(renderer: Renderer): Promise<void>;
    changed(): void;
};

const rendererValue = (value: string): Renderer => value === "mygo" ? "mygo" : "tauri";

async function probeHelper(check: () => Promise<boolean>): Promise<Availability> {
    try {
        const available = await check();
        return available === true ? "installed" : available === false ? "missing" : "failed";
    } catch {
        return "failed";
    }
}

export function createQuickPasteRenderer(renderer: string) {
    let view = { value: rendererValue(renderer), availability: "checking" as Availability, saving: false, failed: false };
    let probeVersion = 0;
    let pending: object | undefined;
    const listeners = new Set<() => void>();
    const publish = (change: Partial<typeof view>) => {
        view = { ...view, ...change };
        listeners.forEach(listener => listener());
    };

    return {
        getSnapshot: () => view,
        subscribe(listener: () => void) {
            listeners.add(listener);
            return () => { listeners.delete(listener); };
        },
        async refresh(renderer: string, checkHelper: RendererPorts["checkHelper"]) {
            const version = ++probeVersion;
            publish({ value: rendererValue(renderer), availability: "checking" });
            const availability = await probeHelper(checkHelper);
            if (version === probeVersion) publish({ availability });
        },
        async change(next: string, ports: RendererPorts) {
            if (pending || !ports.isCurrent() || next === view.value || (next !== "tauri" && next !== "mygo") ||
                (next === "mygo" && view.availability !== "installed")) return;
            const request = {};
            const current = () => pending === request && ports.isCurrent();
            pending = request;
            publish({ saving: true, failed: false });
            try {
                if (!current()) return;
                if (next === "mygo") {
                    const version = ++probeVersion;
                    const availability = await probeHelper(ports.checkHelper);
                    if (!current() || version !== probeVersion) return;
                    publish({ availability });
                    if (availability !== "installed" || !current()) return;
                }
                await ports.save(next);
                if (current()) publish({ value: next });
                if (ports.isOriginalHost()) ports.changed();
            } catch {
                if (current()) publish({ failed: true });
            } finally {
                if (pending === request) {
                    pending = undefined;
                    publish({ saving: false });
                }
            }
        },
        retire() {
            probeVersion++;
            pending = undefined;
            if (view.saving) publish({ saving: false });
        },
    };
}
