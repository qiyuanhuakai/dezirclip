const maxBackgroundBytes = 10 * 1024 * 1024;

type BackgroundResult = "saved" | "cancelled" | "too-large" | "failed" | "stale";

type BackgroundPorts = {
    isCurrent: () => boolean;
    choose: () => Promise<string | null>;
    fileSize: (path: string) => Promise<number>;
    save: (path: string) => Promise<boolean | void>;
    reportFileSizeFailure: (error: unknown) => void;
};

export function createBackgroundFiles() {
    let pending: object | undefined;
    const subscribers = new Set<() => void>();

    const setPending = (request: object | undefined) => {
        pending = request;
        subscribers.forEach(notify => notify());
    };

    const change = async (kind: "choose" | "clear", ports: BackgroundPorts): Promise<BackgroundResult> => {
        if (pending || !ports.isCurrent()) return "stale";
        const request = {};
        const isCurrent = () => pending === request && ports.isCurrent();
        setPending(request);
        try {
            const path = kind === "choose" ? await ports.choose() : "";
            if (!isCurrent()) return "stale";
            if (path === null) return "cancelled";
            if (path) {
                const size = await ports.fileSize(path).catch(error => {
                    ports.reportFileSizeFailure(error);
                });
                if (!isCurrent()) return "stale";
                if (size !== undefined && size > maxBackgroundBytes) return "too-large";
            }
            const saved = await ports.save(path);
            if (!isCurrent()) return "stale";
            return saved === false ? "failed" : "saved";
        } catch {
            return isCurrent() ? "failed" : "stale";
        } finally {
            if (pending === request) setPending(undefined);
        }
    };

    return {
        change,
        getSnapshot: () => pending !== undefined,
        subscribe: (notify: () => void) => {
            subscribers.add(notify);
            return () => { subscribers.delete(notify); };
        },
        retire: () => {
            if (pending) setPending(undefined);
        },
    };
}
