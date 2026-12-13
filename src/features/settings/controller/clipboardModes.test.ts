import { describe, expect, it, vi } from "vitest";
import { createClipboardModes } from "./clipboardModes";

describe("clipboard modes", () => {
    it("saves keyboard insertion without checking elevation and ignores stale completions", async () => {
        const modes = createClipboardModes();
        const ports = {isCurrent: () => true, write: vi.fn(async () => {}), publish: vi.fn(), report: vi.fn()};
        const save = modes.setPasteMethod("keyboard:8", ports);
        modes.retire();
        await save;
        expect(ports.publish).not.toHaveBeenCalled();
        await modes.setPasteMethod("keyboard:8", ports);
        expect(ports.publish).toHaveBeenCalledExactlyOnceWith("keyboard:8");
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

});
