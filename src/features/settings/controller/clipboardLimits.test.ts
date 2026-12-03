import { describe, expect, it, vi } from "vitest";
import { persistentLimitSetting } from "../../../shared/protocol/settings";
import { createClipboardLimits } from "./clipboardLimits";

const original = { persistentLimit: 500, persistentLimitEnabled: true, cacheLimit: 48 };

const persistentPorts = () => ({
    isCurrent: () => true,
    save: vi.fn(async () => {}),
    publish: vi.fn(),
});

const cachePorts = () => ({
    isCurrent: () => true,
    save: vi.fn(async () => true),
    read: vi.fn(async () => String(original.cacheLimit)),
    apply: vi.fn(),
});

describe("clipboard limits", () => {
    it("keeps blank history drafts local and clamps confirmed values using the shared setting", async () => {
        const controller = createClipboardLimits(original);
        const ports = persistentPorts();
        controller.editPersistent("");
        await controller.commitPersistent(ports);
        expect(controller.getSnapshot().persistentDraft).toBe("500");
        expect(ports.save).not.toHaveBeenCalled();

        controller.editPersistent(String(persistentLimitSetting.maximum + 1));
        await controller.commitPersistent(ports);
        expect(ports.save).toHaveBeenCalledExactlyOnceWith(persistentLimitSetting.key, String(persistentLimitSetting.maximum));
        expect(ports.publish).toHaveBeenCalledExactlyOnceWith({ limit: persistentLimitSetting.maximum });
        expect(controller.getSnapshot().persistentDraft).toBe(String(persistentLimitSetting.maximum));
    });

    it("drops a late limit acknowledgement after the settings view is retired", async () => {
        const controller = createClipboardLimits(original);
        const ports = persistentPorts();
        const earlier = controller.togglePersistent(false, ports);
        controller.retire();
        controller.sync({ ...original, persistentLimit: 600 });
        await earlier;
        expect(ports.publish).not.toHaveBeenCalled();
        expect(controller.getSnapshot()).toMatchObject({ persistentDraft: "600", persistentSaving: false });
    });

    it("preserves the current cache for blank input and applies a valid zero immediately", async () => {
        const controller = createClipboardLimits(original);
        const ports = cachePorts();
        await controller.commitCache("", ports);
        expect(ports.apply).not.toHaveBeenCalled();

        const save = controller.commitCache("0", ports);
        expect(ports.apply).toHaveBeenCalledExactlyOnceWith(0);
        await save;
        expect(ports.apply).toHaveBeenCalledBefore(ports.save);
        expect(controller.getSnapshot()).toMatchObject({ cacheDraft: "0", cacheSaving: false });
    });

    it("reads the saved value after an unconfirmed write and uses it for the cache and draft", async () => {
        const controller = createClipboardLimits(original);
        const ports = cachePorts();
        ports.save.mockResolvedValueOnce(false);
        ports.read.mockResolvedValueOnce("72");
        await controller.commitCache("0", ports);
        expect(ports.apply.mock.calls).toEqual([[0], [72]]);
        expect(controller.getSnapshot()).toMatchObject({ cacheDraft: "72", cacheSaving: false });
    });
});
