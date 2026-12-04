/** @vitest-environment node */
import { describe, expect, it, vi } from "vitest";
import { createHotkeyConfiguration } from "./hotkeyConfiguration";

const initial = { main: "Win+V", rich: "Ctrl+Shift+V", search: "Win+S", sequential: "Ctrl+B", sequentialMode: true };
type Ports = Parameters<ReturnType<typeof createHotkeyConfiguration>["change"]>[1];
const createPorts = () => ({
    isCurrent: vi.fn(() => true),
    testAvailable: vi.fn<Ports["testAvailable"]>().mockResolvedValue(true),
    registerMain: vi.fn<Ports["registerMain"]>().mockResolvedValue(undefined),
    registerAction: vi.fn<Ports["registerAction"]>().mockResolvedValue(undefined),
    apply: vi.fn<Ports["apply"]>(),
    finishRecording: vi.fn(),
    notify: vi.fn<Ports["notify"]>(),
    availabilityError: (value: string, error: unknown) => new Error(`${value}: ${error}`),
});

describe("hotkey configuration", () => {
    it("serializes main mutations against the latest confirmed list before the next React render", async () => {
        const configuration = createHotkeyConfiguration(initial);
        const ports = createPorts();
        const added = configuration.change({ kind: "add", value: "MouseMiddle", skipAvailabilityCheck: true }, ports);
        const removed = configuration.change({ kind: "remove", value: "Win+V" }, ports);
        await expect(added).resolves.toBe(true);
        await expect(removed).resolves.toBe(true);
        expect(ports.registerMain.mock.calls).toEqual([["Win+V\nMouseMiddle"], ["MouseMiddle"]]);
        expect(ports.testAvailable).not.toHaveBeenCalled();
        expect(ports.apply).toHaveBeenLastCalledWith("main", "MouseMiddle");
    });

    it("rejects a conflicting shortcut and a stale availability result before registration", async () => {
        const configuration = createHotkeyConfiguration(initial);
        const ports = createPorts();
        await configuration.change({ kind: "action", mode: "rich", value: "Win+V" }, ports);
        expect(ports.notify).toHaveBeenCalledWith({ kind: "conflict", mode: "main" });
        ports.testAvailable.mockImplementationOnce(async () => {
            ports.isCurrent.mockReturnValue(false);
            return true;
        });
        await expect(configuration.change({ kind: "action", mode: "rich", value: "Win+R" }, ports)).resolves.toBe(false);
        expect(ports.registerAction).not.toHaveBeenCalled();
        expect(ports.apply).not.toHaveBeenCalled();
    });
});
