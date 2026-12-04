import { describe, expect, it, vi } from "vitest";
import { createToolSettings } from "./toolSettings";

const makeSettings = () => createToolSettings<string>({
    screenshot_hotkey: "Ctrl+1",
    screenshot_full_hotkey: "Ctrl+2",
    quick_paste_hotkey: "Ctrl+3",
});

describe("tool settings", () => {
    it("only displays a new hotkey after its owned save is confirmed", async () => {
        const settings = makeSettings();
        const ports = {
            isCurrent: () => true,
            save: vi.fn(async () => true),
            publishEnabled: vi.fn(),
            report: vi.fn(),
        };
        ports.save.mockResolvedValueOnce(false);
        await settings.changeHotkey("quick_paste_hotkey", "Ctrl+4", ports);
        expect(settings.getSnapshot()).toMatchObject({
            panelSaving: false, hotkeyFailed: true, hotkeys: { quick_paste_hotkey: "Ctrl+3" },
        });
        await settings.changeHotkey("quick_paste_hotkey", "Ctrl+4", ports);
        expect(ports.save).toHaveBeenLastCalledWith("quick_paste_hotkey", "Ctrl+4");
        expect(settings.getSnapshot()).toMatchObject({
            panelSaving: false, hotkeyFailed: false, hotkeys: { quick_paste_hotkey: "Ctrl+4" },
        });
    });

    it("suppresses an old capture failure and keeps a second launch from interrupting the current capture", async () => {
        const settings = makeSettings();
        let current = true;
        const start = vi.fn(async () => {
            current = false;
            throw new Error("old capture failed");
        });
        const ports = { isCurrent: () => current, start };
        const capture = settings.launch("region", ports);
        await settings.launch("screen", ports);
        await capture;
        expect(start).toHaveBeenCalledExactlyOnceWith("region");
        expect(settings.getSnapshot().capture).toEqual({ busy: false, error: null });
    });

    it("keeps the newest OCR engine result when an older query completes later", async () => {
        const settings = makeSettings();
        const report = vi.fn();
        let finish: (value: string) => void = () => {};
        const earlier = settings.refreshOcr(() => new Promise<string>(resolve => { finish = resolve; }), report);
        await settings.refreshOcr(async () => "current engine", report);
        finish("previous engine");
        await earlier;
        expect(settings.getSnapshot().ocr).toEqual({ info: "current engine", loading: false, failed: false });
    });
});
