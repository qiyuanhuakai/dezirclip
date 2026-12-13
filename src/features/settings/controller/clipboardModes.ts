type Lane = "sequential" | "method" | "pasteBehavior";
type Phase = "idle" | "saving" | "failed";
type PasteToggle = "delete_after_paste" | "move_to_top_after_paste";

type Scope = {
    isCurrent(): boolean;
};

type SequentialPorts = Scope & {
    write(enabled: boolean): Promise<void>;
    publish(enabled: boolean): void;
    hasShortcutConflict(): boolean;
    clearShortcut(): void;
};

type PasteMethodPorts = Scope & {
    write(value: string): Promise<void>;
    publish(value: string): void;
    report(error: unknown): void;
};

type PasteBehaviorPorts = Scope & {
    write(key: PasteToggle, enabled: boolean): Promise<boolean | void> | void;
    publish(key: PasteToggle, enabled: boolean): void;
};

const idle: Record<Lane, Phase> = { sequential: "idle", method: "idle", pasteBehavior: "idle" };

export function createClipboardModes() {
    let view = idle;
    const pending = new Map<Lane, object>();
    const listeners = new Set<() => void>();
    const publish = (next: Record<Lane, Phase>) => {
        view = next;
        listeners.forEach(listener => listener());
    };
    const run = async (lane: Lane, scope: Scope, action: (current: () => boolean) => Promise<void>,
        report?: (error: unknown) => void) => {
        if (pending.has(lane) || !scope.isCurrent()) return;
        const request = {};
        const current = () => pending.get(lane) === request && scope.isCurrent();
        pending.set(lane, request);
        publish({ ...view, [lane]: "saving" });
        let phase: Phase = "idle";
        try {
            if (current()) await action(current);
        } catch (error) {
            phase = "failed";
            report?.(error);
        } finally {
            if (pending.get(lane) === request) {
                const next = current() ? phase : "idle";
                pending.delete(lane);
                publish({ ...view, [lane]: next });
            }
        }
    };

    return {
        getSnapshot: () => view,
        subscribe(listener: () => void) {
            listeners.add(listener);
            return () => { listeners.delete(listener); };
        },
        setSequential(enabled: boolean, ports: SequentialPorts) {
            return run("sequential", ports, async current => {
                await ports.write(enabled);
                if (!current()) return;
                ports.publish(enabled);
                if (enabled && ports.hasShortcutConflict() && current()) ports.clearShortcut();
            });
        },
        setPasteMethod(value: string, ports: PasteMethodPorts) {
            return run("method", ports, async current => {
                if (!current()) return;
                await ports.write(value);
                if (current()) ports.publish(value);
            }, ports.report);
        },
        setPasteBehavior(key: PasteToggle, enabled: boolean, ports: PasteBehaviorPorts) {
            return run("pasteBehavior", ports, async current => {
                if (await ports.write(key, enabled) !== false && current()) ports.publish(key, enabled);
            });
        },
        retire() {
            pending.clear();
            if (view !== idle) publish(idle);
        },
    };
}
