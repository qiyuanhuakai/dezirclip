/** @vitest-environment node */
import { describe, expect, it, vi } from "vitest";
import { createEntryEditController, entryEditTarget } from "./entryEdit";
import type { ClipboardEntry } from "../../../shared/types";

const row: ClipboardEntry = {
    id: 7, host_instance_id: "original-host", timestamp: 42, content_type: "text",
    content: "original", source_app: "", preview: "original", is_pinned: false, tags: [],
};

function deferred<T>() {
    let resolve!: (value: T) => void;
    const promise = new Promise<T>(done => { resolve = done; });
    return { promise, resolve };
}

function setup() {
    let authorized = true;
    const authorize = vi.fn(() => ({ epoch: 6, isCurrent: () => authorized }));
    const ports = {
        read: vi.fn(async () => row),
        digest: vi.fn(async () => "original-digest"),
        write: vi.fn<Parameters<typeof createEntryEditController>[0]["write"]>().mockResolvedValue(undefined),
    };
    return {
        authorize, ports, editor: createEntryEditController(ports),
        target: entryEditTarget(row, false, authorize)!,
        revoke() { authorized = false; },
    };
}

describe("entry editor authority and conflicts", () => {
    it("saves against the original Host, epoch and body digest", async () => {
        const { editor, target, ports } = setup();
        await editor.load(target);
        editor.setDraft("updated");

        expect(await editor.save(false)).toBe(true);
        expect(ports.write).toHaveBeenCalledWith({
            id: 7, expectedHostInstanceId: "original-host", expectedPrivacyEpoch: 6,
            expectedEntrySha256: "original-digest", newContent: "updated",
            allowSensitive: false, confirmPersistence: false,
        });
        expect(editor.getSnapshot()).toEqual({ phase: "idle" });
    });

    it("keeps the draft on conflict and refuses to save it against the same obsolete body", async () => {
        const { editor, target, ports } = setup();
        await editor.load(target);
        editor.setDraft("keep my draft");
        ports.write.mockRejectedValueOnce("验证错误: HistoryRevisionChanged");

        expect(await editor.save(false)).toBe(false);
        expect(editor.getSnapshot()).toMatchObject({ draft: "keep my draft", feedback: "conflict", saving: false });
        editor.setDraft("still editing");
        expect(await editor.save(false)).toBe(false);
        expect(ports.write).toHaveBeenCalledTimes(1);
    });

    it("never hashes a body returned for a different Host", async () => {
        const { editor, target, ports } = setup();
        ports.read.mockResolvedValueOnce({ ...row, host_instance_id: "replacement" });
        await editor.load(target);

        expect(editor.getSnapshot()).toEqual({ phase: "failed", feedback: "loadFailed" });
        expect(ports.digest).not.toHaveBeenCalled();
    });

    it("discards a digest that arrives after the editor closes", async () => {
        const { editor, target, ports } = setup();
        const digest = deferred<string>();
        ports.digest.mockReturnValueOnce(digest.promise);
        const loading = editor.load(target);
        await Promise.resolve();
        editor.close();
        digest.resolve("late");
        await loading;

        expect(editor.getSnapshot()).toEqual({ phase: "idle" });
        expect(await editor.save(false)).toBe(false);
    });

    it("does not apply a late success to a replacement editor", async () => {
        const { editor, target, ports } = setup();
        const write = deferred<void>();
        ports.write.mockReturnValueOnce(write.promise);
        await editor.load(target);
        const old = editor.save(false);
        expect(await editor.save(false)).toBe(false);
        await editor.load(target);
        editor.setDraft("replacement draft");
        write.resolve();
        expect(await old).toBe(false);

        expect(ports.write).toHaveBeenCalledTimes(1);
        expect(editor.getSnapshot()).toMatchObject({ draft: "replacement draft", saving: false });
    });

    it("requires the original reveal and confirmation on a private save", async () => {
        const { editor, ports, authorize, revoke } = setup();
        const protectedRow = { ...row, tags: ["password"] };
        expect(entryEditTarget(protectedRow, false, authorize)).toBeNull();
        const target = entryEditTarget(protectedRow, true, authorize)!;
        ports.read.mockResolvedValueOnce(protectedRow);
        await editor.load(target);
        expect(authorize).toHaveBeenLastCalledWith("reveal");
        expect(await editor.save(true)).toBe(false);
        editor.confirm(true);
        revoke();
        expect(await editor.save(true)).toBe(false);
        expect(ports.write).not.toHaveBeenCalled();
    });
});
