type ShortcutPorts = {
    isCurrent(): boolean;
    isOriginalHost(): boolean;
    write(value: string): Promise<string>;
    changed(): void;
};

export function createPrivacySessionShortcut(hotkey: string) {
    let view = { hotkey, saving: false, failure: null as string | null };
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
        sync(hotkey: string) {
            if (view.hotkey !== hotkey) publish({ hotkey });
        },
        clearFailure() {
            if (view.failure !== null) publish({ failure: null });
        },
        async save(value: string, ports: ShortcutPorts): Promise<boolean> {
            if (pending || !ports.isCurrent()) return false;
            const request = {};
            const current = () => pending === request && ports.isCurrent();
            pending = request;
            publish({ saving: true, failure: null });
            try {
                if (!current()) return false;
                const hotkey = await ports.write(value);
                const accepted = current();
                if (accepted) publish({ hotkey });
                if (ports.isOriginalHost()) ports.changed();
                return accepted;
            } catch (error) {
                if (current()) {
                    publish({ failure: error instanceof Error ? error.message : String(error ?? "PrivacyHotkeyUnavailable") });
                }
                return false;
            } finally {
                if (pending === request) {
                    pending = undefined;
                    publish({ saving: false });
                }
            }
        },
        retire() {
            pending = undefined;
            if (view.saving) publish({ saving: false });
        },
    };
}
