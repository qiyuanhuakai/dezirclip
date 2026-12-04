import { describe, expect, it, vi } from "vitest";
import { createPrivacySessionShortcut } from "./privacySessionShortcut";

const portsForShortcut = () => ({
    isCurrent: () => true,
    isOriginalHost: () => true,
    write: vi.fn(async () => "Ctrl+Shift+P"),
    changed: vi.fn(),
});

describe("privacy session shortcut", () => {
    it("keeps the previous shortcut until the host confirms the canonical shortcut", async () => {
        const shortcut = createPrivacySessionShortcut("Ctrl+P");
        const ports = portsForShortcut();
        const request = shortcut.save("ctrl+shift+p", ports);
        expect(shortcut.getSnapshot()).toMatchObject({ hotkey: "Ctrl+P", saving: true });
        expect(await request).toBe(true);
        expect(shortcut.getSnapshot()).toMatchObject({ hotkey: "Ctrl+Shift+P", saving: false });
        expect(ports.changed).toHaveBeenCalledOnce();
    });

    it("ignores a response from a previous host even if the settings view has reopened", async () => {
        const shortcut = createPrivacySessionShortcut("Ctrl+P");
        const ports = portsForShortcut();
        let sameHost = true;
        ports.isCurrent = ports.isOriginalHost = () => sameHost;
        const request = shortcut.save("ctrl+shift+p", ports);
        sameHost = false;
        shortcut.retire();
        shortcut.sync("Ctrl+Alt+L");
        expect(await request).toBe(false);
        expect(ports.changed).not.toHaveBeenCalled();
        expect(shortcut.getSnapshot()).toMatchObject({ hotkey: "Ctrl+Alt+L", saving: false, failure: null });
    });
});
