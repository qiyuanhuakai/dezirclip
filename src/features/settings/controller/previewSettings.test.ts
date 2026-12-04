import { describe, expect, it, vi } from "vitest";
import { createPreviewSettings } from "./previewSettings";

function deferred() {
    let finish: () => void = () => {};
    const promise = new Promise<void>(resolve => { finish = resolve; });
    return { promise, finish };
}

describe("preview preferences", () => {
    it("keeps the newest opacity draft while an earlier write finishes", async () => {
        const settings = createPreviewSettings();
        const first = deferred();
        const second = deferred();
        const ports = {
            isCurrent: () => true,
            write: vi.fn().mockReturnValueOnce(first.promise).mockReturnValueOnce(second.promise),
            reload: vi.fn(async () => {}),
        };
        const earlier = settings.change({ key: "opacity", value: 12 }, ports);
        const latest = settings.change({ key: "opacity", value: 62 }, ports);
        first.finish();
        await earlier;
        expect(settings.getSnapshot()).toMatchObject({ opacityDraft: 62, saving: true });
        expect(ports.reload).not.toHaveBeenCalled();
        second.finish();
        await latest;
        expect(settings.getSnapshot()).toEqual({ opacityDraft: null, saving: false, failed: false });
        expect(ports.reload).toHaveBeenCalledOnce();
    });

    it("refreshes the saved preference on failure and drops the temporary opacity", async () => {
        const settings = createPreviewSettings();
        const ports = {
            isCurrent: () => true,
            write: vi.fn(async () => { throw new Error("write failed"); }),
            reload: vi.fn(async () => {}),
        };
        await settings.change({ key: "opacity", value: 42 }, ports);
        expect(ports.reload).toHaveBeenCalledOnce();
        expect(settings.getSnapshot()).toEqual({ opacityDraft: null, saving: false, failed: true });
    });

    it("drops a previous window's response after the editor is retired", async () => {
        const settings = createPreviewSettings();
        const pending = deferred();
        const ports = {
            isCurrent: () => true,
            write: vi.fn(() => pending.promise),
            reload: vi.fn(async () => {}),
        };
        const change = settings.change({ key: "keyboardEnabled", value: true }, ports);
        settings.retire();
        pending.finish();
        await change;
        expect(ports.reload).not.toHaveBeenCalled();
        expect(settings.getSnapshot()).toEqual({ opacityDraft: null, saving: false, failed: false });
    });
});
