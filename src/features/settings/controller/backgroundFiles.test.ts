import { describe, expect, it, vi } from "vitest";
import { createBackgroundFiles } from "./backgroundFiles";

const createPorts = () => ({
    isCurrent: () => true,
    choose: vi.fn(async () => "/wallpaper.png"),
    fileSize: vi.fn(async (_path: string) => 12),
    save: vi.fn(async (_path: string) => true),
    reportFileSizeFailure: vi.fn(),
});

describe("background files", () => {
    it("leaves the setting alone when the selected image exceeds the size limit", async () => {
        const controller = createBackgroundFiles();
        const ports = createPorts();
        ports.fileSize.mockResolvedValue((10 << 20) + 1);
        expect(await controller.change("choose", ports)).toBe("too-large");
        expect(controller.getSnapshot()).toBe(false);
        expect(ports.save).not.toHaveBeenCalled();
    });

    it("does not save from a picker that returned after the original Host changed", async () => {
        const controller = createBackgroundFiles();
        const ports = createPorts();
        let current = true;
        ports.isCurrent = () => current;
        const result = controller.change("choose", ports);
        current = false;
        expect(await result).toBe("stale");
        expect(ports.fileSize).not.toHaveBeenCalled();
        expect(ports.save).not.toHaveBeenCalled();
    });

    it("keeps a retired picker from releasing a newer clear request", async () => {
        const controller = createBackgroundFiles();
        const ports = createPorts();
        const previous = controller.change("choose", ports);
        expect(controller.getSnapshot()).toBe(true);
        expect(await controller.change("clear", ports)).toBe("stale");
        controller.retire();
        let finishSave: (saved: boolean) => void = () => {};
        ports.save.mockReturnValueOnce(new Promise<boolean>(resolve => { finishSave = resolve; }));
        const clear = controller.change("clear", ports);
        expect(await previous).toBe("stale");
        expect(controller.getSnapshot()).toBe(true);
        expect(ports.save).toHaveBeenCalledExactlyOnceWith("");
        finishSave(false);
        expect(await clear).toBe("failed");
        expect(controller.getSnapshot()).toBe(false);
    });
});
