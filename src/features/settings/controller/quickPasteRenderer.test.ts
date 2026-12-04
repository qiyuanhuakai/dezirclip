import { describe, expect, it, vi } from "vitest";
import { createQuickPasteRenderer } from "./quickPasteRenderer";

const createPorts = () => ({
    isCurrent: () => true,
    isOriginalHost: () => true,
    checkHelper: vi.fn(async () => true),
    save: vi.fn(async () => {}),
    changed: vi.fn(),
});

describe("Quick Paste renderer setting", () => {
    it("rechecks the helper before writing and keeps the current renderer if it disappeared", async () => {
        const choice = createQuickPasteRenderer("tauri");
        const ports = createPorts();
        await choice.refresh("tauri", ports.checkHelper);
        ports.checkHelper.mockResolvedValueOnce(false);
        await choice.change("mygo", ports);
        expect(ports.checkHelper).toHaveBeenCalledTimes(2);
        expect(ports.save).not.toHaveBeenCalled();
        expect(ports.changed).not.toHaveBeenCalled();
        expect(choice.getSnapshot()).toMatchObject({ value: "tauri", availability: "missing", saving: false });
    });

    it("rejects the write if the original settings scope expires during the helper check", async () => {
        const choice = createQuickPasteRenderer("tauri");
        const ports = createPorts();
        await choice.refresh("tauri", ports.checkHelper);
        let current = true;
        ports.isCurrent = () => current;
        ports.checkHelper.mockImplementationOnce(async () => {
            current = false;
            return true;
        });
        await choice.change("mygo", ports);
        expect(ports.save).not.toHaveBeenCalled();
        expect(choice.getSnapshot()).toMatchObject({ value: "tauri", saving: false });
    });

    it("keeps the selected renderer until the write confirms and then publishes the change", async () => {
        const choice = createQuickPasteRenderer("mygo");
        const ports = createPorts();
        ports.save.mockRejectedValueOnce(new Error("write failed"));
        await choice.change("tauri", ports);
        expect(choice.getSnapshot()).toMatchObject({ value: "mygo", failed: true, saving: false });
        expect(ports.changed).not.toHaveBeenCalled();

        const confirmed = choice.change("tauri", ports);
        expect(choice.getSnapshot()).toMatchObject({ value: "mygo", saving: true });
        await confirmed;
        expect(choice.getSnapshot()).toMatchObject({ value: "tauri", failed: false, saving: false });
        expect(ports.changed).toHaveBeenCalledOnce();
    });
});
