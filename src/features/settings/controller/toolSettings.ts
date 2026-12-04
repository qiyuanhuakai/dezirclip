type ToggleKey = "screenshot_enabled" | "quick_paste_enabled";
type HotkeyKey = "screenshot_hotkey" | "screenshot_full_hotkey" | "quick_paste_hotkey";
type Hotkeys = Record<HotkeyKey, string>;
type Launch = "region" | "screen" | "quickPaste";
type LaunchLane = "capture" | "quickPaste";

type Scope = { isCurrent(): boolean };
type PanelChange = { key: ToggleKey; enabled: boolean } | { key: HotkeyKey; hotkey: string };
type PanelPorts = Scope & {
    save(key: ToggleKey | HotkeyKey, value: string): void | Promise<boolean | void>;
    publishEnabled(key: ToggleKey, enabled: boolean): void;
    report(error: unknown): void;
};

const idleLaunch: { busy: boolean; error: string | null } = { busy: false, error: null };

export function createToolSettings<EngineInfo>(hotkeys: Hotkeys) {
    let view = {
        capture: idleLaunch,
        quickPaste: idleLaunch,
        panelSaving: false,
        hotkeyFailed: false,
        hotkeys,
        ocr: { info: null as EngineInfo | null, loading: false, failed: false },
    };
    const launches = new Map<LaunchLane, object>();
    let panelRequest: object | undefined;
    let ocrVersion = 0;
    const listeners = new Set<() => void>();
    const publish = (change: Partial<typeof view>) => {
        view = { ...view, ...change };
        listeners.forEach(listener => listener());
    };

    const savePanel = async (change: PanelChange, ports: PanelPorts) => {
        if (panelRequest || !ports.isCurrent()) return;
        const request = {};
        const current = () => panelRequest === request && ports.isCurrent();
        panelRequest = request;
        publish("hotkey" in change ? { panelSaving: true, hotkeyFailed: false } : { panelSaving: true });
        let confirmed = false;
        try {
            if (!current()) return;
            confirmed = (await ports.save(change.key, "hotkey" in change ? change.hotkey : String(change.enabled))) !== false;
            if (!confirmed || !current()) return;
            if ("hotkey" in change) {
                publish({ hotkeys: { ...view.hotkeys, [change.key]: change.hotkey } });
            } else {
                ports.publishEnabled(change.key, change.enabled);
            }
        } catch (error) {
            if (current()) ports.report(error);
        } finally {
            if (panelRequest === request) {
                const hotkeyFailed = "hotkey" in change && !confirmed && current();
                panelRequest = undefined;
                publish({ panelSaving: false, ...(hotkeyFailed ? { hotkeyFailed } : {}) });
            }
        }
    };

    return {
        getSnapshot: () => view,
        subscribe(listener: () => void) {
            listeners.add(listener);
            return () => { listeners.delete(listener); };
        },
        syncHotkey(key: HotkeyKey, value: string) {
            if (view.hotkeys[key] !== value) publish({ hotkeys: { ...view.hotkeys, [key]: value } });
        },
        changeEnabled(key: ToggleKey, enabled: boolean, ports: PanelPorts) {
            return savePanel({ key, enabled }, ports);
        },
        changeHotkey(key: HotkeyKey, hotkey: string, ports: PanelPorts) {
            return savePanel({ key, hotkey }, ports);
        },
        async launch(action: Launch, ports: Scope & { start(action: Launch): Promise<unknown> }) {
            const lane = action === "quickPaste" ? "quickPaste" : "capture";
            if (launches.has(lane) || !ports.isCurrent()) return;
            const request = {};
            const current = () => launches.get(lane) === request && ports.isCurrent();
            launches.set(lane, request);
            publish({ [lane]: { busy: true, error: null } });
            let error: string | null = null;
            try {
                if (current()) await ports.start(action);
            } catch (reason) {
                error = String(reason);
            } finally {
                if (launches.get(lane) === request) {
                    const result = current() ? { busy: false, error } : idleLaunch;
                    launches.delete(lane);
                    publish({ [lane]: result });
                }
            }
        },
        async refreshOcr(load: () => Promise<EngineInfo | null>, report: (error: unknown) => void) {
            const version = ++ocrVersion;
            publish({ ocr: { ...view.ocr, loading: true, failed: false } });
            try {
                const info = await load();
                if (version === ocrVersion) publish({ ocr: { info, loading: false, failed: false } });
            } catch (error) {
                if (version === ocrVersion) {
                    report(error);
                    publish({ ocr: { ...view.ocr, loading: false, failed: true } });
                }
            }
        },
        retire() {
            launches.clear();
            panelRequest = undefined;
            ocrVersion++;
            publish({
                capture: idleLaunch, quickPaste: idleLaunch, panelSaving: false, hotkeyFailed: false,
                ocr: { ...view.ocr, loading: false },
            });
        },
    };
}
