import { expect, it, vi } from "vitest";
import { createProfileMoveController } from "./profileMove";

const receipt = { path: "/new-profile", reconnect: true };

async function setup() {
    const move = vi.fn().mockResolvedValue(receipt);
    const restart = vi.fn().mockResolvedValue(undefined);
    const dialogs = {
        select: vi.fn().mockResolvedValue(receipt.path),
        confirm: vi.fn().mockResolvedValue(true),
        moved: vi.fn().mockResolvedValue(undefined),
    };
    const authority = { expectedHostInstanceId: "original", expectedEpoch: 5, isCurrent: vi.fn(() => true) };
    const controller = createProfileMoveController({
        pending: async () => null, move, restart, openFolder: vi.fn(),
    });
    controller.loadPending();
    await vi.waitFor(() => expect(controller.getSnapshot().checking).toBe(false));
    return { controller, move, restart, dialogs, authority };
}

it.each(["settings closed", "authorization changed"])("rejects a confirmation delayed until %s", async reason => {
    const { controller, move, dialogs, authority } = await setup();
    let finish!: (confirmed: boolean) => void;
    dialogs.confirm.mockReturnValueOnce(new Promise<boolean>(resolve => { finish = resolve; }));
    const change = controller.change("/original-profile", authority, dialogs);
    await vi.waitFor(() => expect(dialogs.confirm).toHaveBeenCalledWith(receipt.path));
    if (reason === "settings closed") controller.cancelSelection();
    else authority.isCurrent.mockReturnValue(false);
    finish(true);
    await change;
    expect(move).not.toHaveBeenCalled();
    expect(controller.getSnapshot()).toMatchObject({ receipt: null, busy: false });
});

it("keeps a committed move while the requested restart is retried", async () => {
    const { controller, move, restart, dialogs, authority } = await setup();
    let commit!: (value: typeof receipt) => void;
    move.mockReturnValueOnce(new Promise<typeof receipt>(resolve => { commit = resolve; }));
    restart.mockRejectedValueOnce(new Error("launcher unavailable"));
    const change = controller.change("/original-profile", authority, dialogs);
    await vi.waitFor(() => expect(move).toHaveBeenCalledExactlyOnceWith(receipt.path, authority));
    controller.cancelSelection();
    authority.isCurrent.mockReturnValue(false);
    commit(receipt);
    await change;
    expect(controller.getSnapshot()).toMatchObject({ receipt, busy: false, error: { kind: "restart" } });

    await controller.change("/original-profile", authority, dialogs);
    await controller.retryRestart();
    expect(move).toHaveBeenCalledTimes(1);
    expect(restart).toHaveBeenCalledTimes(2);
    expect(controller.getSnapshot()).toMatchObject({ receipt, busy: false, error: null });
});
