// @vitest-environment node
import { expect, it, vi } from "vitest";
import { createBackupExport } from "./backupExport";

it("submits the validated format, destination and original Host authorization", async () => {
    const exporter = createBackupExport({ hostInstanceId: "host", epoch: 7, isCurrent: () => true });
    exporter.setFormat("encrypted");
    await exporter.choose(async () => "archive.dzc");
    exporter.setPassphrase("😀".repeat(11));
    const write = vi.fn(async () => {});
    expect(await exporter.submit(write)).toBe(false);
    expect(exporter.getSnapshot()).toMatchObject({ passphraseError: true, confirmationError: true });
    expect(write).not.toHaveBeenCalled();

    const passphrase = "😀".repeat(12);
    exporter.setPassphrase(passphrase);
    exporter.setConfirmation(passphrase);
    expect(await exporter.submit(write)).toBe(true);
    expect(write).toHaveBeenCalledExactlyOnceWith({
        path: "archive.dzc", format: "encrypted", passphrase,
        expectedHostInstanceId: "host", expectedEpoch: 7,
    });
    expect(exporter.getSnapshot().passphrase).toBe("");
});

it("ignores a picker result after retirement and rejects a superseded authorization", async () => {
    let current = true;
    const exporter = createBackupExport({ hostInstanceId: "old", epoch: 7, isCurrent: () => current });
    let choose!: (path: string) => void;
    const picking = exporter.choose(() => new Promise(resolve => { choose = resolve; }));
    exporter.retire();
    choose("retired.json");
    await picking;
    expect(exporter.getSnapshot().filePath).toBe("");

    await exporter.choose(async () => "valid.json");
    current = false;
    const write = vi.fn(async () => {});
    expect(await exporter.submit(write)).toBe(false);
    expect(write).not.toHaveBeenCalled();
    expect(exporter.getSnapshot().filePath).toBe("");
});

it("prevents duplicate writes and suppresses stale export completions", async () => {
    const exporter = createBackupExport({ hostInstanceId: "host", epoch: 7, isCurrent: () => true });
    await exporter.choose(async () => "archive.json");
    let complete!: () => void;
    const write = vi.fn(() => new Promise<void>(resolve => { complete = resolve; }));
    const submitting = exporter.submit(write);
    expect(await exporter.submit(write)).toBe(false);
    exporter.retire();
    complete();
    expect(await submitting).toBe(false);
    expect(write).toHaveBeenCalledTimes(1);
    expect(exporter.getSnapshot()).toMatchObject({ status: "idle", failure: null, filePath: "" });
});
