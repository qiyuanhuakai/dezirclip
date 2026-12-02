import { describe, expect, it } from "vitest";
import { createBackupRestore } from "./backupRestore";

describe("backup restoration", () => {
    it("requires the latest inspected selection even when the path is identical", () => {
        const restore = createBackupRestore();
        const authority = { expectedHostInstanceId: "original", expectedEpoch: 3, isCurrent: () => true };
        const first = restore.select(restore.beginPicker(), "/backup.json", authority);
        const second = restore.select(restore.beginPicker(), "/backup.json", authority);
        if (!first || !second) throw new Error("fixture selection failed");
        expect(restore.acceptInspection(first)).toBe(false);
        expect(restore.beginImport("replace")).toBeNull();
        expect(restore.acceptInspection(second, "a".repeat(64))).toBe(true);
        expect(restore.beginImport("replace")).toEqual({
            path: "/backup.json", expectedHostInstanceId: "original", expectedEpoch: 3, expectedSourceSha256: "a".repeat(64),
        });
        expect(restore.beginImport("replace")).toBeNull();
        restore.clear();
        expect(restore.finishImport()).toBe(false);
    });

    it("rejects inspections and dispatches after the selected authority expires", () => {
        const restore = createBackupRestore();
        let current = true;
        const authority = { expectedHostInstanceId: "original", expectedEpoch: 3, isCurrent: () => current };
        const source = restore.select(restore.beginPicker(), "/backup.dzc", authority);
        if (!source) throw new Error("fixture selection failed");
        current = false;
        expect(restore.acceptInspection(source)).toBe(false);
        current = true;
        expect(restore.acceptInspection(source)).toBe(true);
        expect(restore.beginImport("replace")).toBeNull();
        const merge = restore.beginImport("merge");
        expect(merge?.expectedHostInstanceId).toBe("original");
        current = false;
        expect(restore.finishImport()).toBe(false);
    });
});
