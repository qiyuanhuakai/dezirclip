import { expect, it, vi } from "vitest";
import { createUpdater, type CompletedCheck, type UpdateCheck, type UpdateProgress } from "./updater";

const support: UpdateCheck["support"] = {
    installation: "nsis", canInstall: true, reason: "nsis_in_place", releasesUrl: "https://github.com/example/releases",
};
const available = { id: "original", version: "2.0.0", notes: null, releaseUrl: support.releasesUrl };
const result: UpdateCheck = {
    currentVersion: "1.0.0", channel: "stable", channelVersion: "2.0.0", status: "available", support,
    available, unpublishedChannels: [],
};

async function setup() {
    let accept!: (completed: CompletedCheck) => void;
    const save = vi.fn().mockResolvedValue(undefined);
    const check = vi.fn().mockResolvedValue(result);
    const install = vi.fn<(id: string, progress: (event: UpdateProgress) => void) => Promise<void>>();
    const updater = createUpdater({
        version: async () => "1.0.0", support: async () => support, completed: async () => null,
        observeCompleted: async listener => { accept = listener; },
        save, check, install, open: async () => {},
    }, () => 1000);
    await updater.initialize({});
    return {
        updater, install, check, save,
        complete: (value: UpdateCheck, checkedAt: number) => accept({ channel: value.channel, checkedAt, result: { Ok: value } }),
    };
}

it("does not let a queued confirmation install a replacement or revive a closed prompt", async () => {
    const { updater, install, complete } = await setup();
    complete(result, 1000);
    updater.requestConfirmation();
    const before = updater.getSnapshot().confirmation!;
    complete({ ...result, available: { ...available, id: "replacement" } }, 1001);
    expect(updater.getSnapshot().confirmation).toBeNull();
    await updater.confirmInstall(before);
    complete(result, 1000);
    expect(updater.getSnapshot().available?.id).toBe("replacement");

    updater.requestConfirmation();
    const closed = updater.getSnapshot().confirmation!;
    updater.cancelConfirmation();
    updater.requestConfirmation();
    await updater.confirmInstall(closed);
    expect(install).not.toHaveBeenCalled();
});

it("binds progress to one installation and requires another check after a failure", async () => {
    const { updater, install, complete } = await setup();
    let oldProgress!: (progress: UpdateProgress) => void;
    install.mockImplementationOnce(async (_id, progress) => {
        oldProgress = progress;
        progress({ event: "downloading", downloaded: 5, total: 10 });
        throw new Error("update_download_or_signature_failed");
    });
    complete(result, 1000);
    updater.requestConfirmation();
    await updater.confirmInstall(updater.getSnapshot().confirmation!);
    expect(updater.getSnapshot()).toMatchObject({
        phase: "error", available: null, errorKey: "updater_error_download_verify",
    });
    updater.requestConfirmation();
    expect(updater.getSnapshot().confirmation).toBeNull();

    install.mockImplementationOnce(async (_id, progress) => {
        oldProgress({ event: "installing" });
        expect(updater.getSnapshot().phase).toBe("downloading");
        progress({ event: "verified" });
        progress({ event: "downloading", downloaded: 10, total: 10 });
        expect(updater.getSnapshot().phase).toBe("verified");
    });
    await updater.check();
    updater.requestConfirmation();
    await updater.confirmInstall(updater.getSnapshot().confirmation!);
    expect(updater.getSnapshot()).toMatchObject({ phase: "installing", verified: true });
    expect(install.mock.calls.map(([id]) => id)).toEqual([available.id, available.id]);
});

it("cancels consent on channel changes and keeps results from the selected channel", async () => {
    const { updater, install, complete, save } = await setup();
    complete(result, 1000);
    updater.requestConfirmation();
    const previous = updater.getSnapshot().confirmation!;
    await updater.savePreference({ key: "channel", value: "preview" });
    expect(save).toHaveBeenCalledWith({ key: "channel", value: "preview" });
    complete(result, 1001);
    await updater.confirmInstall(previous);
    expect(install).not.toHaveBeenCalled();
    expect(updater.getSnapshot()).toMatchObject({ phase: "idle", channel: "preview", confirmation: null });
});
