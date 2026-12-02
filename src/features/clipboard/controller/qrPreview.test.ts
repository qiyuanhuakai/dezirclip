/** @vitest-environment node */
import { describe, expect, it, vi } from "vitest";
import { createQrController, qrTarget } from "./qrPreview";
import type { ClipboardEntry } from "../../../shared/types";

const entry: ClipboardEntry = {
    id: -4, host_instance_id: "original", content_type: "text", content: "protected fixture",
    preview: "", tags: ["password"], is_pinned: false, timestamp: 0, source_app: "",
};
const preview = { image: "data:image/png;base64,AAAA", summary: "summary", content_sha256: "a".repeat(64) };

function setup() {
    let current = true;
    const authorize = vi.fn(() => ({ epoch: 5, isCurrent: () => current }));
    const ports = {
        copyAccess: authorize,
        read: vi.fn<Parameters<typeof createQrController>[0]["read"]>().mockResolvedValue(preview),
        copy: vi.fn<Parameters<typeof createQrController>[0]["copy"]>().mockResolvedValue(undefined),
    };
    const target = qrTarget(entry, true, authorize)!;
    return { editor: createQrController(ports), target, ports, authorize, revoke() { current = false; } };
}

function deferred<T>() {
    let resolve!: (value: T) => void;
    const promise = new Promise<T>(done => { resolve = done; });
    return { promise, resolve };
}

describe("QR preview authorization", () => {
    it("captures the protected selection and copies only using the Host digest", async () => {
        const { editor, target, ports, authorize } = setup();
        expect(qrTarget(entry, false, authorize)).toBeNull();
        expect(authorize).toHaveBeenCalledWith("reveal");
        expect(target).not.toHaveProperty("content");
        await editor.copy();
        expect(ports.copy).not.toHaveBeenCalled();
        await editor.load(target);
        await editor.copy();
        expect(ports.copy).toHaveBeenCalledWith(target, preview.content_sha256);
        expect(editor.getSnapshot()).toMatchObject({ feedback: "copied", copying: false });
    });

    it("rejects an outdated QR and does not dispatch another copy until a fresh load", async () => {
        const { editor, target, ports } = setup();
        ports.copy.mockRejectedValueOnce("HistoryRevisionChanged");
        await editor.load(target);
        await editor.copy();
        await editor.copy();
        expect(ports.copy).toHaveBeenCalledTimes(1);
        expect(editor.getSnapshot()).toMatchObject({ feedback: "changed" });
        await editor.load(target);
        await editor.copy();
        expect(ports.copy).toHaveBeenCalledTimes(2);
    });

    it("does not restore a QR whose load finishes after closing", async () => {
        const { editor, target, ports, revoke } = setup();
        const pending = deferred<typeof preview>();
        ports.read.mockReturnValueOnce(pending.promise);
        const loading = editor.load(target);
        revoke();
        editor.close();
        pending.resolve(preview);
        await loading;
        expect(editor.getSnapshot()).toEqual({ phase: "idle" });
    });

    it("drops a late acknowledgment without releasing a newer copy early", async () => {
        const { editor, target, ports } = setup();
        const first = deferred<void>();
        const second = deferred<void>();
        ports.copy.mockReturnValueOnce(first.promise).mockReturnValueOnce(second.promise);
        await editor.load(target);
        const oldCopy = editor.copy();
        await editor.load({ ...target, host: "replacement" });
        const currentCopy = editor.copy();
        first.resolve();
        await oldCopy;
        expect(editor.getSnapshot()).toMatchObject({ copying: true, feedback: null });
        await editor.copy();
        expect(ports.copy).toHaveBeenCalledTimes(2);
        second.resolve();
        await currentCopy;
        expect(editor.getSnapshot()).toMatchObject({ copying: false, feedback: "copied" });
    });
});
