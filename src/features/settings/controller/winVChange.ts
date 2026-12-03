interface WinVIntent {
    enabled: boolean;
    previousEnabled: boolean;
    hotkeys: readonly string[];
    matchedBinding?: string;
}

interface WinVPorts {
    isCurrent(): boolean;
    display(enabled: boolean): void;
    save(enabled: boolean): Promise<void>;
    begin(enabled: boolean): Promise<readonly [changed: boolean, token: string]>;
    finish(token: string, rollback: boolean): Promise<void>;
    confirmRestart(): Promise<boolean>;
    restartExplorer(): Promise<void>;
    addBinding(binding: string): Promise<boolean>;
    removeBinding(binding: string): Promise<boolean>;
    registerBindings(bindings: readonly string[]): Promise<void>;
}

type Outcome =
    | { status: "applied"; restarted: boolean }
    | { status: "declined" }
    | { status: "failed"; errors: readonly unknown[] };

async function applyChange(intent: WinVIntent, ports: WinVPorts): Promise<Outcome> {
    const { enabled, previousEnabled, hotkeys, matchedBinding } = intent;
    const errors: unknown[] = [];
    let token: string | undefined;
    let preferenceAttempted = false;
    let restarted = false;
    let removalAttempted = false;
    let additionAttempted = false;
    let bindingAdded = false;

    const requireCurrent = () => {
        if (!ports.isCurrent()) throw new Error("Win+V settings authorization expired");
    };
    const attempt = async (action: () => Promise<void>) => {
        try {
            await action();
        } catch (error) {
            errors.push(error);
        }
    };

    try {
        requireCurrent();
        ports.display(enabled);
        if (!enabled && matchedBinding) {
            removalAttempted = true;
            if (!await ports.removeBinding(matchedBinding)) {
                removalAttempted = false;
                throw new Error("Win+V shortcut removal was not completed");
            }
        }
        requireCurrent();
        const [changed, receipt] = await ports.begin(enabled);
        if (!receipt) throw new Error("Win+V registry change did not return a receipt");
        token = receipt;
        requireCurrent();
        if (!changed || await ports.confirmRestart()) {
            requireCurrent();
            if (changed) {
                await ports.restartExplorer();
                restarted = true;
                requireCurrent();
            }
            if (enabled) {
                if (matchedBinding) {
                    await ports.registerBindings(hotkeys);
                } else {
                    additionAttempted = true;
                    bindingAdded = await ports.addBinding("Win+V");
                    if (!bindingAdded) throw new Error("Win+V shortcut registration was not completed");
                }
            }
            requireCurrent();
            preferenceAttempted = true;
            await ports.save(enabled);
            requireCurrent();
            await ports.finish(token, false);
            return { status: "applied", restarted };
        }
    } catch (error) {
        errors.push(error);
    }

    // Release the new binding before restoring Explorer's system shortcut.
    if (additionAttempted) await attempt(async () => {
        const removed = await ports.removeBinding("Win+V");
        if (bindingAdded && !removed) throw new Error("Win+V shortcut rollback did not complete");
    });
    if (token !== undefined) {
        const rollbackToken = token;
        await attempt(async () => {
            await ports.finish(rollbackToken, true);
            if (restarted) await ports.restartExplorer();
        });
    }
    if (removalAttempted && matchedBinding) await attempt(async () => {
        if (!await ports.addBinding(matchedBinding)) throw new Error("Win+V shortcut restoration did not complete");
    });
    if (preferenceAttempted) await attempt(() => ports.save(previousEnabled));
    if (ports.isCurrent()) ports.display(previousEnabled);
    return errors.length ? { status: "failed", errors } : { status: "declined" };
}

export function createWinVChange() {
    let busy = false;
    const subscribers = new Set<() => void>();
    const setBusy = (value: boolean) => {
        busy = value;
        subscribers.forEach(subscriber => subscriber());
    };

    return {
        isBusy: () => busy,
        subscribe(subscriber: () => void) {
            subscribers.add(subscriber);
            return () => { subscribers.delete(subscriber); };
        },
        async change(intent: WinVIntent, ports: WinVPorts): Promise<Outcome | null> {
            if (busy || !ports.isCurrent() || intent.enabled === intent.previousEnabled) return null;
            setBusy(true);
            try {
                return await applyChange(intent, ports);
            } finally {
                setBusy(false);
            }
        },
    };
}
