// @vitest-environment node
import { describe, expect, it, vi } from "vitest";
import { createBackupRestore, type BackupInspection } from "./backupRestore";

const inspection = (result: BackupInspection) => ({ result, canReveal: () => true });

describe("backup restoration", () => {
    it("binds replacement confirmation to the latest inspected selection even at the same path", async () => {
        const restore = createBackupRestore();
        const authority = { expectedHostInstanceId: "original", expectedEpoch: 3, isCurrent: () => true };
        const digest = "a".repeat(64);
        const stale = inspection({ encrypted: true, source_sha256: "b".repeat(64), entries: [] });
        let finishOld!: (result: typeof stale) => void;
        const pending = new Promise<typeof stale>(resolve => { finishOld = resolve; });
        const choose = async () => "/backup.json";
        const first = restore.browse(authority, choose, () => pending);
        await Promise.resolve();
        expect(restore.getSnapshot().status).toBe("picking");
        restore.retire();
        await restore.browse(authority, choose, async () => inspection({ encrypted: false, source_sha256: digest, entries: [] }));
        finishOld(stale);
        await first;
        expect(restore.getSnapshot().format).toBe("json");

        restore.setMode("replace");
        const write = vi.fn(async () => { throw new Error("BackupSourceChanged"); });
        expect(await restore.submit(write)).toBeNull();
        expect(write).not.toHaveBeenCalled();
        restore.setConfirmed(true);
        expect(await restore.submit(write)).toBeNull();
        expect(write).toHaveBeenCalledWith({
            path: "/backup.json", expectedHostInstanceId: "original", expectedEpoch: 3,
            expectedSourceSha256: digest, mode: "replace", passphrase: undefined,
        });
        expect(restore.getSnapshot()).toMatchObject({
            status: "idle", format: null, replaceConfirmed: false, failure: "native_backup_source_changed",
        });
    });

    it("clears preview and draft state at the corresponding authorization boundaries", async () => {
        const restore = createBackupRestore();
        let current = true;
        const authority = { expectedHostInstanceId: "original", expectedEpoch: 3, isCurrent: () => current };
        const choose = async () => "/backup.dzc";
        const read = async () => {
            restore.hidePreview();
            return inspection({ encrypted: true, entries: [{ content: "retired preview" }] });
        };
        await restore.browse(authority, choose, read);
        expect(restore.getSnapshot().previewEntries).toEqual([]);
        restore.setMode("replace");
        restore.setConfirmed(true);
        expect(restore.canSubmit()).toBe(false);
        restore.setMode("merge");
        const write = vi.fn(async () => {
            current = false;
            return { imported: 2, skipped: 0 };
        });
        expect(await restore.submit(write)).toBeNull();
        expect(restore.getSnapshot().passphraseError).toBe(true);
        expect(write).not.toHaveBeenCalled();
        restore.setPassphrase("valid phrase");
        expect(await restore.submit(write)).toBeNull();
        expect(write).toHaveBeenCalledOnce();
        expect(restore.getSnapshot()).toMatchObject({ status: "idle", filePath: "", passphrase: "" });
    });
});
