import { describe, expect, it, vi } from "vitest";
import { createFavoritePicker } from "./favoritePicker";

const portsForPicker = () => ({
    isCurrent: () => true,
    pick: vi.fn<() => Promise<string | string[] | null>>(),
    importPaths: vi.fn(async (_paths: string[]) => {}),
    reportFailure: vi.fn(),
});

describe("favorite file picker", () => {
    it("holds the picker state through the import and rejects duplicate opens", async () => {
        const picker = createFavoritePicker();
        const ports = portsForPicker();
        let finish: () => void = () => {};
        ports.pick.mockResolvedValueOnce("picture.png");
        ports.importPaths.mockImplementationOnce(() => new Promise<void>(resolve => { finish = resolve; }));
        const selection = picker.choose(ports);
        await picker.choose(ports);
        expect(ports.pick).toHaveBeenCalledOnce();
        expect(ports.importPaths).toHaveBeenCalledExactlyOnceWith(["picture.png"]);
        expect(picker.getSnapshot()).toBe(true);
        finish();
        await selection;
        expect(picker.getSnapshot()).toBe(false);
    });

    it("discards a retired picker result and leaves the current chooser active", async () => {
        const picker = createFavoritePicker();
        const ports = portsForPicker();
        let finishOld: (result: string) => void = () => {};
        let finishNew: (result: string) => void = () => {};
        ports.pick.mockImplementationOnce(() => new Promise<string>(resolve => { finishOld = resolve; }));
        ports.pick.mockImplementationOnce(() => new Promise<string>(resolve => { finishNew = resolve; }));
        const old = picker.choose(ports);
        picker.retire();
        const current = picker.choose(ports);
        finishOld("old.png");
        await old;
        expect(picker.getSnapshot()).toBe(true);
        expect(ports.importPaths).not.toHaveBeenCalled();
        finishNew("current.png");
        await current;
        expect(ports.importPaths).toHaveBeenCalledExactlyOnceWith(["current.png"]);
        expect(picker.getSnapshot()).toBe(false);
    });
});
