import { describe, expect, it, vi } from "vitest";
import { createHotkeyBindings } from "./hotkeyBindings";

const portsForBindings = () => ({
    isCurrent: () => true,
    add: vi.fn(async (_value: string, _options: { readonly skipAvailabilityCheck: boolean }) => true),
    remove: vi.fn(async (_value: string) => true),
});

describe("main hotkey edits", () => {
    it("uses the existing middle-button exception and reports a rejected binding", async () => {
        const bindings = createHotkeyBindings();
        const ports = portsForBindings();
        ports.add.mockResolvedValueOnce(false);
        await bindings.change({ kind: "add", value: "MouseMiddle" }, ports);
        expect(ports.add).toHaveBeenCalledExactlyOnceWith("MouseMiddle", { skipAvailabilityCheck: true });
        expect(bindings.getSnapshot()).toEqual({ saving: false, failure: { kind: "unavailable" } });
        await bindings.change({ kind: "add", value: "Win+A" }, ports);
        expect(ports.add).toHaveBeenLastCalledWith("Win+A", { skipAvailabilityCheck: false });
        expect(bindings.getSnapshot().failure).toBeNull();
    });

    it("keeps a retired edit from publishing a failure over the current operation", async () => {
        const bindings = createHotkeyBindings();
        const ports = portsForBindings();
        let finishOld: (value: boolean) => void = () => {};
        let finishNew: (value: boolean) => void = () => {};
        ports.add.mockImplementationOnce(() => new Promise(resolve => { finishOld = resolve; }));
        ports.remove.mockImplementationOnce(() => new Promise(resolve => { finishNew = resolve; }));
        const old = bindings.change({ kind: "add", value: "Win+A" }, ports);
        bindings.retire();
        const current = bindings.change({ kind: "remove", value: "Win+B" }, ports);
        finishOld(false);
        await old;
        expect(bindings.getSnapshot()).toEqual({ saving: true, failure: null });
        finishNew(true);
        await current;
        expect(bindings.getSnapshot()).toEqual({ saving: false, failure: null });
    });
});
