import { describe, expect, it, vi } from "vitest";
import { createClipboardModes } from "./clipboardModes";

const pasteMethodPorts = () => ({
    isCurrent: () => true,
    isAdmin: vi.fn(async () => false),
    confirmRestart: vi.fn(async () => true),
    write: vi.fn(async () => {}),
    publish: vi.fn(),
    restart: vi.fn(async () => {}),
    readSavedMethod: vi.fn(async () => "game_mode"),
    restore: vi.fn(async () => {}),
    report: vi.fn(),
});

describe("clipboard modes", () => {
    it("drops the original confirmation when the settings scope changes", async () => {
        const modes = createClipboardModes();
        const ports = pasteMethodPorts();
        let current = true;
        ports.isCurrent = () => current;
        ports.confirmRestart.mockImplementationOnce(async () => {
            current = false;
            return true;
        });
        await modes.setPasteMethod("game_mode", "ctrl_v", ports);
        expect(ports.confirmRestart).toHaveBeenCalledOnce();
        expect(ports.write).not.toHaveBeenCalled();
        expect(ports.restart).not.toHaveBeenCalled();
        expect(modes.getSnapshot().method).toBe("idle");
    });

    it("stages game mode before restart and restores the previous value after restart fails", async () => {
        const modes = createClipboardModes();
        const ports = pasteMethodPorts();
        const failure = new Error("restart cancelled");
        ports.restart.mockRejectedValueOnce(failure);
        await modes.setPasteMethod("game_mode", "ctrl_v", ports);
        expect(ports.write).toHaveBeenCalledExactlyOnceWith("game_mode");
        expect(ports.write).toHaveBeenCalledBefore(ports.restart);
        expect(ports.restart).toHaveBeenCalledBefore(ports.restore);
        expect(ports.restore).toHaveBeenCalledExactlyOnceWith("ctrl_v");
        expect(ports.publish).not.toHaveBeenCalled();
        expect(ports.report).toHaveBeenCalledWith(failure);
        expect(modes.getSnapshot().method).toBe("failed");
    });

    it("clears a conflicting shortcut only after the current queue mode is saved", async () => {
        const modes = createClipboardModes();
        const ports = {
            isCurrent: () => true,
            write: vi.fn(async () => {}),
            publish: vi.fn(),
            hasShortcutConflict: () => true,
            clearShortcut: vi.fn(),
        };
        const retired = modes.setSequential(true, ports);
        modes.retire();
        await retired;
        expect(ports.publish).not.toHaveBeenCalled();
        expect(ports.clearShortcut).not.toHaveBeenCalled();
        await modes.setSequential(true, ports);
        expect(ports.publish).toHaveBeenCalledExactlyOnceWith(true);
        expect(ports.clearShortcut).toHaveBeenCalledOnce();
        expect(ports.publish).toHaveBeenCalledBefore(ports.clearShortcut);
    });

    it("does not overwrite a newer paste method after the restart fails", async () => {
        const modes = createClipboardModes();
        const ports = pasteMethodPorts();
        ports.restart.mockRejectedValueOnce(new Error("restart cancelled"));
        ports.readSavedMethod.mockResolvedValueOnce("shift_insert");
        await modes.setPasteMethod("game_mode", "ctrl_v", ports);
        expect(ports.restore).not.toHaveBeenCalled();
        expect(modes.getSnapshot().method).toBe("failed");
    });
});
