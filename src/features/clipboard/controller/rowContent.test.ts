/** @vitest-environment node */
import { describe, expect, it, vi } from "vitest";
import type { ClipboardEntry } from "../../../shared/types";
import { createRowContent } from "./rowContent";

type Model = ReturnType<typeof createRowContent>;
const source: ClipboardEntry = {
    id: 7, host_instance_id: "host-a", timestamp: 42, content_type: "text",
    content: "", source_app: "", preview: "", is_pinned: false, tags: [],
};
const detail = { ...source, content: "full body", preview: "summary" };
const access = () => ({ epoch: 6, isCurrent: () => true });

describe("row content request ownership", () => {
    it("rejects the result of a body read when the same row id has a different source", async () => {
        const row = createRowContent();
        let currentSource = source;
        let resolveRead!: (value: ClipboardEntry) => void;
        const read = vi.fn<Parameters<Model["readFull"]>[2]["read"]>(() => new Promise(resolve => { resolveRead = resolve; }));
        const ports = { access, isSourceCurrent: (entry: ClipboardEntry) => currentSource === entry, read };
        const previous = row.readFull(source, null, ports);
        const rejected = expect(previous).rejects.toThrow("PrivacyReadSuperseded");
        currentSource = { ...source };
        resolveRead(detail);
        await rejected;
    });

    it("does not reveal a protected body after bulk permission is revoked", async () => {
        const row = createRowContent();
        let allowed = true;
        let resolveRead!: (value: ClipboardEntry) => void;
        const read = vi.fn<Parameters<Model["reveal"]>[2]["read"]>(() => new Promise(resolve => { resolveRead = resolve; }));
        const register = vi.fn();
        const failed = vi.fn();
        row.reveal(source, {}, { access, isSourceCurrent: () => true, read, canReveal: () => allowed, register, failed });
        expect(row.getSnapshot().disclosure?.detail).toBeNull();
        allowed = false;
        resolveRead(detail);
        await vi.waitFor(() => expect(row.getSnapshot().disclosure).toBeNull());
        expect(register).not.toHaveBeenCalled();
        expect(failed).not.toHaveBeenCalled();
    });

    it("cancels an old resource request without clearing the new resource", async () => {
        const row = createRowContent();
        let resolveRead!: (value: ClipboardEntry) => void;
        let signal: AbortSignal | undefined;
        const read = vi.fn<Parameters<Model["loadResource"]>[2]["read"]>()
            .mockImplementationOnce((_source, _access, previous) => {
                signal = previous;
                return new Promise(resolve => { resolveRead = resolve; });
            }).mockResolvedValueOnce({ ...detail, preview: "new" });
        const ports = { access, isSourceCurrent: () => true, read };
        const cancel = row.loadResource(source, 6, ports);
        const replacement = { ...source };
        row.loadResource(replacement, 6, ports);
        cancel?.();
        expect(signal?.aborted).toBe(true);
        resolveRead(detail);
        await vi.waitFor(() => expect(row.getSnapshot().resource?.value?.preview).toBe("new"));
        expect(row.getSnapshot().resource?.source).toBe(replacement);
    });
});
