import { displayPath } from "../utils/displayPath";

export interface ProfileAuthority {
    readonly expectedHostInstanceId: string;
    readonly expectedEpoch: number;
    isCurrent(): boolean;
}

interface ProfileMoveReceipt {
    path: string;
    reconnect: boolean;
}

interface ProfileMovePort {
    pending(): Promise<ProfileMoveReceipt | null>;
    move(path: string, authority: ProfileAuthority): Promise<ProfileMoveReceipt | null>;
    restart(): Promise<void>;
    openFolder(): Promise<void>;
}

interface ProfileDialogs {
    select(currentPath: string): Promise<string | null>;
    confirm(path: string): Promise<boolean>;
    moved(receipt: ProfileMoveReceipt): Promise<void>;
}

type ProfileError = { kind: "picker" | "open" } | { kind: "move" | "restart"; detail: string };
type ProfileView = {
    checking: boolean;
    busy: boolean;
    receipt: ProfileMoveReceipt | null;
    error: ProfileError | null;
};

export function createProfileMoveController(port: ProfileMovePort) {
    const listeners = new Set<() => void>();
    let view: ProfileView = { checking: true, busy: false, receipt: null, error: null };
    let selection = 0;

    function publish(patch: Partial<ProfileView>) {
        view = { ...view, ...patch };
        listeners.forEach(listener => listener());
    }

    async function restart() {
        try {
            await port.restart();
        } catch (error) {
            publish({ error: { kind: "restart", detail: String(error) } });
        }
    }

    return {
        subscribe(listener: () => void) {
            listeners.add(listener);
            return () => { listeners.delete(listener); };
        },
        getSnapshot: () => view,
        loadPending() {
            let current = true;
            void port.pending().then(receipt => {
                if (current && receipt) publish({ receipt });
            }).catch(() => undefined).finally(() => {
                if (current) publish({ checking: false });
            });
            return () => { current = false; };
        },
        cancelSelection() { selection++; },
        async change(currentPath: string, authority: ProfileAuthority, dialogs: ProfileDialogs) {
            if (!currentPath || view.checking || view.busy || view.receipt || !authority.isCurrent()) return;
            const request = ++selection;
            const current = () => request === selection && authority.isCurrent();
            publish({ busy: true, error: null });
            try {
                let path: string | null;
                try {
                    path = await dialogs.select(currentPath);
                    if (!path || displayPath(path) === displayPath(currentPath) || !current()) return;
                    if (!await dialogs.confirm(path) || !current()) return;
                } catch {
                    if (current()) publish({ error: { kind: "picker" } });
                    return;
                }
                const receipt = await port.move(path, authority);
                if (!receipt) return;
                // Once the Host commits the move, only the restart can be retried.
                publish({ receipt });
                await dialogs.moved(receipt).catch(() => undefined);
                await restart();
            } catch (error) {
                publish({ error: { kind: "move", detail: String(error) } });
            } finally {
                publish({ busy: false });
            }
        },
        async retryRestart() {
            if (!view.receipt || view.busy) return;
            publish({ busy: true, error: null });
            try {
                await restart();
            } finally {
                publish({ busy: false });
            }
        },
        async openFolder() {
            if (view.checking || view.busy || view.receipt) return;
            publish({ busy: true, error: null });
            try {
                await port.openFolder();
            } catch {
                publish({ error: { kind: "open" } });
            } finally {
                publish({ busy: false });
            }
        },
    };
}
