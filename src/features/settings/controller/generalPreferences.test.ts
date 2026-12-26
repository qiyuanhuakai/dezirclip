import { describe, expect, it, vi } from "vitest";
import { createGeneralPreferences, readSilentStart } from "./generalPreferences";

const togglePorts = () => ({
    isCurrent: () => true,
    write: vi.fn(async () => {}),
    readAutoStart: vi.fn(async () => false),
    publish: vi.fn(),
});

describe("general preferences", () => {
    it("starts visibly unless the profile explicitly enables Silent Start", () => {
        expect(readSilentStart()).toBe(false);
        expect(readSilentStart({})).toBe(false);
        expect(readSilentStart({ "app.silent_start": "false" })).toBe(false);
        expect(readSilentStart({ "app.silent_start": "true" })).toBe(true);
    });

    it("publishes the OS startup state after the request instead of the proposed value", async () => {
        const preferences = createGeneralPreferences(60);
        const ports = togglePorts();
        await preferences.toggle("autoStart", true, ports);
        expect(ports.write).toHaveBeenCalledExactlyOnceWith("autoStart", true);
        expect(ports.readAutoStart).toHaveBeenCalledOnce();
        expect(ports.publish).toHaveBeenCalledExactlyOnceWith("autoStart", false);
    });

    it("limits idle seconds and restores the saved draft if the write fails", async () => {
        const preferences = createGeneralPreferences(60);
        const ports = { isCurrent: () => true, write: vi.fn(async () => {}), publish: vi.fn() };
        await preferences.commitIdle("", ports);
        expect(ports.write).not.toHaveBeenCalled();
        ports.write.mockRejectedValueOnce(new Error("write failed"));
        await preferences.commitIdle("3601", ports);
        expect(ports.write).toHaveBeenCalledExactlyOnceWith(3600);
        expect(ports.publish).not.toHaveBeenCalled();
        expect(preferences.getSnapshot()).toMatchObject({
            idleDraft: "60", activity: { idle: { saving: false, error: "Error: write failed" } },
        });
    });

    it("serializes the two sound controls and drops a retired write acknowledgement", async () => {
        const preferences = createGeneralPreferences(60);
        const ports = togglePorts();
        const old = preferences.toggle("soundEnabled", true, ports);
        preferences.retire();
        const current = preferences.toggle("pasteSoundEnabled", true, ports);
        await preferences.toggle("soundEnabled", false, ports);
        await Promise.all([old, current]);
        expect(ports.write.mock.calls).toEqual([["soundEnabled", true], ["pasteSoundEnabled", true]]);
        expect(ports.publish).toHaveBeenCalledExactlyOnceWith("pasteSoundEnabled", true);
    });
});
