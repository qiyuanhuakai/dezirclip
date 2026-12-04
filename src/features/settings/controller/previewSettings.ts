import { normalizePreviewOpacity } from "../../../shared/lib/previewPreferences";

type Change = { key: "opacity"; value: number } | { key: "keyboardEnabled"; value: boolean };
type PreviewPorts = {
    isCurrent(): boolean;
    write(change: Change): Promise<void>;
    reload?(): Promise<unknown>;
};

const idle = { opacityDraft: null as number | null, saving: false, failed: false };

export function createPreviewSettings() {
    let view = idle;
    let version = 0;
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
        async change(change: Change, ports: PreviewPorts) {
            if (!ports.isCurrent() || (change.key === "keyboardEnabled" && view.saving)) return;
            const request = ++version;
            const current = () => request === version && ports.isCurrent();
            const value = change.key === "opacity" ? normalizePreviewOpacity(change.value) : null;
            publish({ opacityDraft: value, saving: true, failed: false });
            let failed = false;
            try {
                if (current()) await ports.write(change);
            } catch {
                failed = true;
            }
            if (current() && ports.reload) {
                try {
                    await ports.reload();
                } catch {
                    failed = true;
                }
            }
            if (request === version) publish(current() ? { ...idle, failed } : idle);
        },
        retire() {
            version++;
            if (view !== idle) publish(idle);
        },
    };
}
