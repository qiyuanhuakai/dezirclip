// @vitest-environment node
import { describe, expect, it, vi } from "vitest";
import { createCharacterSend } from "./characterSend";

type Effects = Parameters<ReturnType<typeof createCharacterSend>["send"]>[2];
const character = { content: "∑", contentType: "text" };
const wayland = { manualCopy: true, foregroundClipboard: true };

describe("character send", () => {
    it("copies foreground characters under the original Host and privacy epoch", async () => {
        const controller = createCharacterSend();
        const access = { hostInstanceId: "original", epoch: 3, isCurrent: () => true };
        const foregroundCopy = vi.fn(async () => {});
        const transfer = vi.fn(async () => {});
        await controller.send(character, wayland, { capture: () => access, foregroundCopy, transfer });
        expect(foregroundCopy).toHaveBeenCalledWith(character, access);
        expect(transfer).not.toHaveBeenCalled();
        expect(controller.getSnapshot()).toBe("wayland_manual_copy_done");
    });

    it("drops stale queued actions and keeps later clipboard writes ordered", async () => {
        const controller = createCharacterSend();
        const desktop = { manualCopy: false, foregroundClipboard: false };
        let finish!: () => void;
        const transfer = vi.fn<Effects["transfer"]>()
            .mockImplementationOnce(() => new Promise<void>(resolve => { finish = resolve; }))
            .mockResolvedValue(undefined);
        const foregroundCopy = vi.fn(async () => {});
        const old = { hostInstanceId: "old", epoch: 3, isCurrent: () => true };
        const next = { ...old, hostInstanceId: "new" };
        const earlier = controller.send(character, desktop, { capture: () => old, foregroundCopy, transfer });
        await Promise.resolve();
        const queued = controller.send({ content: "old image", contentType: "image" }, desktop,
            { capture: () => old, foregroundCopy, transfer });
        controller.retire();
        const current = controller.send({ content: "new image", contentType: "image" }, desktop,
            { capture: () => next, foregroundCopy, transfer });
        expect(transfer).toHaveBeenCalledOnce();
        finish();
        await Promise.all([earlier, queued, current]);
        expect(transfer.mock.calls).toEqual([
            [character, old, true],
            [{ content: "new image", contentType: "image" }, next, true],
        ]);
        expect(controller.getSnapshot()).toBe("idle");
    });
});
