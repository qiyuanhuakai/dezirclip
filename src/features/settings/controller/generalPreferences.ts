import { silentStartSetting } from "../../../shared/protocol/settings";

export function readSilentStart(settings?: Readonly<Record<string, string>>) {
    return (settings?.[silentStartSetting.key] ?? silentStartSetting.seedDefault) === "true";
}

const laneFor = {
    autoStart: "login",
    hideTrayIcon: "tray",
    edgeDocking: "dock",
    followMouse: "follow",
    disableWebviewGpu: "gpu",
    idleDestroyEnabled: "idle",
    soundEnabled: "sound",
    pasteSoundEnabled: "sound",
    silentStart: "silent",
} as const;

type Toggle = keyof typeof laneFor;
type Lane = typeof laneFor[Toggle] | "restart";
type Scope = { isCurrent(): boolean };

type TogglePorts = Scope & {
    write(key: Toggle, enabled: boolean): Promise<void>;
    readAutoStart(): Promise<boolean>;
    publish(key: Toggle, enabled: boolean): void;
};

const idle = { saving: false, error: "" };
const idleLanes: Record<Lane, typeof idle> = {
    login: idle, tray: idle, dock: idle, follow: idle, gpu: idle,
    idle: idle, sound: idle, silent: idle, restart: idle,
};

export function createGeneralPreferences(savedIdleSeconds: number) {
    let idleSeconds = savedIdleSeconds;
    let view = { activity: idleLanes, idleDraft: String(idleSeconds) };
    const pending = new Map<Lane, object>();
    const listeners = new Set<() => void>();
    const publish = (change: Partial<typeof view>) => {
        view = { ...view, ...change };
        listeners.forEach(listener => listener());
    };
    const setActivity = (lane: Lane, activity: typeof idle) => publish({
        activity: { ...view.activity, [lane]: activity },
    });
    const run = async (lane: Lane, scope: Scope, action: (current: () => boolean) => Promise<void>,
        onError?: (error: unknown) => void) => {
        if (pending.has(lane) || !scope.isCurrent()) return;
        const ticket = {};
        const current = () => pending.get(lane) === ticket && scope.isCurrent();
        pending.set(lane, ticket);
        setActivity(lane, { saving: true, error: "" });
        let error = "";
        try {
            if (current()) await action(current);
        } catch (reason) {
            error = String(reason);
            if (current()) onError?.(reason);
        } finally {
            if (pending.get(lane) === ticket) {
                const result = current() ? { saving: false, error } : idle;
                pending.delete(lane);
                setActivity(lane, result);
            }
        }
    };

    return {
        getSnapshot: () => view,
        subscribe(listener: () => void) {
            listeners.add(listener);
            return () => { listeners.delete(listener); };
        },
        syncIdle(seconds: number) {
            if (seconds === idleSeconds) return;
            idleSeconds = seconds;
            publish({ idleDraft: String(seconds) });
        },
        editIdle(idleDraft: string) {
            if (/^\d*$/.test(idleDraft)) publish({ idleDraft });
        },
        toggle(key: Toggle, enabled: boolean, ports: TogglePorts) {
            return run(laneFor[key], ports, async current => {
                await ports.write(key, enabled);
                if (!current()) return;
                const confirmed = key === "autoStart" ? await ports.readAutoStart() : enabled;
                if (current()) ports.publish(key, confirmed);
            });
        },
        commitIdle(raw: string, ports: Scope & { write(seconds: number): Promise<void>; publish(seconds: number): void }) {
            if (pending.has("idle") || !ports.isCurrent()) return;
            const seconds = /^\d+$/.test(raw) ? Math.max(5, Math.min(3600, Number.parseInt(raw, 10))) : idleSeconds;
            if (seconds === idleSeconds) {
                publish({ idleDraft: String(seconds) });
                return;
            }
            return run("idle", ports, async current => {
                publish({ idleDraft: String(seconds) });
                try {
                    await ports.write(seconds);
                } catch (error) {
                    if (current()) publish({ idleDraft: String(idleSeconds) });
                    throw error;
                }
                if (current()) {
                    idleSeconds = seconds;
                    ports.publish(seconds);
                }
            });
        },
        restart(ports: Scope & { launch(): Promise<void>; onError(error: unknown): void }) {
            return run("restart", ports, () => ports.launch(), ports.onError);
        },
        retire() {
            pending.clear();
            publish({ activity: idleLanes, idleDraft: String(idleSeconds) });
        },
    };
}
