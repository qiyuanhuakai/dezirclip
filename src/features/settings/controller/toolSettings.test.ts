import { describe, expect, it, vi } from "vitest";
import { createToolSettings, readToolPreferences } from "./toolSettings";

const makeSettings = () => createToolSettings<string>();

describe("tool settings", () => {
    it("defaults Quick Paste to Alt+C only for a missing binding", () => {
        expect(readToolPreferences({}).quickPasteHotkey).toBe("Alt+C");
        expect(readToolPreferences({ "app.quick_paste_hotkey": "" }).quickPasteHotkey).toBe("");
    });

    it("keeps a stored empty shortcut and derives tool preferences from the supplied snapshot", () => {
        expect(readToolPreferences({ "app.screenshot_enabled": "false", "app.screenshot_hotkey": "",
            "app.quick_paste_hotkey": "Alt+F9", "app.ocr_enabled": "false" })).toEqual({
            screenshotEnabled: false, screenshotHotkey: "", screenshotFullHotkey: "Ctrl+Shift+F",
            quickPasteEnabled: true, quickPasteHotkey: "Alt+F9", ocrEnabled: false,
        });
    });

    it("reports a rejected hotkey write and clears the error after a confirmed retry", async () => {
        const settings = makeSettings();
        const ports = {
            isCurrent: () => true,
            save: vi.fn(async () => true),
            report: vi.fn(),
        };
        ports.save.mockResolvedValueOnce(false);
        await settings.changeHotkey("quick_paste_hotkey", "Ctrl+4", ports);
        expect(settings.getSnapshot()).toMatchObject({
            panelSaving: false, hotkeyFailed: true,
        });
        await settings.changeHotkey("quick_paste_hotkey", "Ctrl+4", ports);
        expect(ports.save).toHaveBeenLastCalledWith("quick_paste_hotkey", "Ctrl+4");
        expect(settings.getSnapshot()).toMatchObject({
            panelSaving: false, hotkeyFailed: false,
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
