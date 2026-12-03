import { readUpdatePreferences, updateErrorKey, type UpdateChannel } from "../utils/updatePolicy";

export interface UpdateSupport {
    installation: "nsis" | "app_image" | "app_image_read_only" | "deb" | "rpm" | "package_manager" | "portable" | "unpackaged";
    canInstall: boolean;
    reason: string;
    releasesUrl: string;
}

interface AvailableUpdate { id: string; version: string; notes: string | null; releaseUrl: string }
type UpdateCheckStatus = "available" | "current" | "ahead" | "unpublished";

export interface UpdateCheck {
    currentVersion: string;
    channel: UpdateChannel;
    channelVersion: string | null;
    status: UpdateCheckStatus;
    support: UpdateSupport;
    available: AvailableUpdate | null;
    unpublishedChannels: UpdateChannel[];
}

export interface CompletedCheck {
    channel: UpdateChannel;
    checkedAt: number;
    result: { Ok: UpdateCheck } | { Err: string };
}

export type UpdateProgress =
    | { event: "downloading"; downloaded: number; total: number | null }
    | { event: "verified" }
    | { event: "installing" };

type PreferenceChange = { key: "autoCheck"; value: boolean } | { key: "channel"; value: UpdateChannel };

interface UpdaterPort {
    version(): Promise<string>;
    support(): Promise<UpdateSupport>;
    completed(channel: UpdateChannel): Promise<CompletedCheck | null>;
    observeCompleted(accept: (completed: CompletedCheck) => void): Promise<void>;
    save(change: PreferenceChange): Promise<void>;
    check(channel: UpdateChannel): Promise<UpdateCheck>;
    install(updateId: string, progress: (event: UpdateProgress) => void): Promise<void>;
    open(url: string): Promise<void>;
}

interface UpdaterSnapshot {
    ready: boolean;
    currentVersion: string;
    channelVersion: string | null;
    autoCheck: boolean;
    channel: UpdateChannel;
    saving: boolean;
    phase: "idle" | "checking" | UpdateCheckStatus | "downloading" | "verified" | "installing" | "error";
    support: UpdateSupport | null;
    available: AvailableUpdate | null;
    confirmation: AvailableUpdate | null;
    unpublishedChannels: UpdateChannel[];
    downloaded: number;
    total: number | null;
    verified: boolean;
    checkedAt: number | null;
    errorKey: string | null;
}

const releaseList = "https://github.com/qiyuanhuakai/dezirclip/releases";

export function createUpdater(port: UpdaterPort, now = Date.now) {
    let snapshot: UpdaterSnapshot = {
        ready: false, currentVersion: "", channelVersion: null, autoCheck: false, channel: "stable",
        saving: false, phase: "idle", support: null, available: null, confirmation: null,
        unpublishedChannels: [], downloaded: 0, total: null, verified: false, checkedAt: null, errorKey: null,
    };
    const subscribers = new Set<() => void>();
    let initialized = false;
    let revision = 0;
    let latestCompletion = 0;
    let checking = false;
    let installation: object | null = null;

    function publish(changes: Partial<UpdaterSnapshot>) {
        snapshot = { ...snapshot, ...changes };
        subscribers.forEach(subscriber => subscriber());
    }

    function applyCheck(result: UpdateCheck, checkedAt: number) {
        const confirmation = result.status === "available" && result.support.canInstall
            && snapshot.confirmation?.id === result.available?.id ? snapshot.confirmation : null;
        publish({
            currentVersion: result.currentVersion, support: result.support, channelVersion: result.channelVersion,
            available: result.available, confirmation, unpublishedChannels: result.unpublishedChannels,
            phase: result.status, checkedAt, errorKey: null,
        });
    }

    function acceptCompleted(completed: CompletedCheck) {
        if (!snapshot.ready || checking || installation || completed.channel !== snapshot.channel
            || completed.checkedAt <= latestCompletion) return;
        if ("Ok" in completed.result && completed.result.Ok.channel !== snapshot.channel) return;
        latestCompletion = completed.checkedAt;
        if ("Ok" in completed.result) applyCheck(completed.result.Ok, completed.checkedAt);
        else publish({
            phase: "error", available: null, confirmation: null, channelVersion: null,
            unpublishedChannels: [], errorKey: updateErrorKey(completed.result.Err),
        });
    }

    async function restoreCompleted() {
        const request = revision;
        const completed = await port.completed(snapshot.channel);
        if (completed && request === revision) acceptCompleted(completed);
    }

    function canConfirm() {
        return snapshot.ready && !snapshot.saving && !checking && !installation
            && snapshot.phase === "available" && snapshot.support?.canInstall;
    }

    return {
        getSnapshot: () => snapshot,
        subscribe(subscriber: () => void) {
            subscribers.add(subscriber);
            return () => { subscribers.delete(subscriber); };
        },
        async initialize(settings: Record<string, string>) {
            if (initialized) return;
            initialized = true;
            const [version, support] = await Promise.allSettled([port.version(), port.support()]);
            const currentVersion = version.status === "fulfilled" ? version.value : "";
            publish({
                ready: true, ...readUpdatePreferences(settings, currentVersion), currentVersion,
                support: support.status === "fulfilled" ? support.value : null,
                errorKey: version.status === "rejected" || support.status === "rejected" ? "updater_error_unavailable" : null,
            });
            await port.observeCompleted(acceptCompleted).catch(() => {});
            await restoreCompleted().catch(() => {});
        },
        async savePreference(change: PreferenceChange) {
            if (!snapshot.ready || snapshot.saving || checking || installation) return;
            publish({ saving: true, errorKey: null, confirmation: null });
            try {
                await port.save(change);
                if (change.key === "autoCheck") publish({ autoCheck: change.value });
                else {
                    revision++;
                    latestCompletion = 0;
                    publish({
                        channel: change.value, phase: "idle", channelVersion: null, available: null,
                        unpublishedChannels: [], checkedAt: null,
                    });
                    void restoreCompleted().catch(() => {});
                }
            } catch {
                publish({ errorKey: "updater_error_settings" });
            } finally {
                publish({ saving: false });
            }
        },
        async check() {
            if (!snapshot.ready || checking || installation || snapshot.saving) return;
            const channel = snapshot.channel;
            checking = true;
            publish({
                phase: "checking", errorKey: null, channelVersion: null, available: null, confirmation: null,
                unpublishedChannels: [], downloaded: 0, total: null, verified: false,
            });
            try {
                const result = await port.check(channel);
                if (result.channel !== channel) throw new Error("update_invalid_manifest");
                latestCompletion = now();
                applyCheck(result, latestCompletion);
            } catch (error) {
                publish({ phase: "error", errorKey: updateErrorKey(error) });
            } finally {
                checking = false;
            }
        },
        requestConfirmation() {
            if (canConfirm() && snapshot.available && !snapshot.confirmation) {
                publish({ confirmation: { ...snapshot.available } });
            }
        },
        cancelConfirmation() {
            if (snapshot.confirmation) publish({ confirmation: null });
        },
        async confirmInstall(expected: AvailableUpdate) {
            if (!canConfirm() || !snapshot.confirmation || snapshot.confirmation !== expected
                || expected.id !== snapshot.available?.id) return;
            const attempt = {};
            installation = attempt;
            publish({ confirmation: null, phase: "downloading", downloaded: 0, total: null, verified: false, errorKey: null });
            let lastProgress = 0;
            try {
                await port.install(expected.id, event => {
                    if (installation !== attempt) return;
                    if (event.event === "downloading" && snapshot.phase === "downloading") {
                        const timestamp = now();
                        if (event.downloaded >= snapshot.downloaded
                            && (timestamp - lastProgress >= 100 || event.downloaded === event.total)) {
                            lastProgress = timestamp;
                            publish({ downloaded: event.downloaded, total: event.total });
                        }
                    } else if (event.event === "verified" && snapshot.phase === "downloading") {
                        publish({ phase: "verified", verified: true });
                    } else if (event.event === "installing" && snapshot.phase !== "installing") {
                        publish({ phase: "installing" });
                    }
                });
                if (snapshot.phase !== "installing") publish({ phase: "installing" });
            } catch (error) {
                installation = null;
                publish({ phase: "error", available: null, errorKey: updateErrorKey(error) });
            }
        },
        async openRelease() {
            try {
                await port.open(snapshot.available?.releaseUrl ?? snapshot.support?.releasesUrl ?? releaseList);
            } catch {
                publish({ errorKey: "updater_error_link" });
            }
        },
    };
}
