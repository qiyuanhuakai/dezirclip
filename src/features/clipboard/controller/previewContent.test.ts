/** @vitest-environment node */
import { describe, expect, it, vi } from "vitest";
import type { ClipboardEntry } from "../../../shared/types";
import type { PreviewRequest } from "../components/compactPreviewProtocol";
import { createPreviewContentController } from "./previewContent";

function deferred<T>() {
    let resolve!: (value: T) => void;
    const promise = new Promise<T>(done => { resolve = done; });
    return { promise, resolve };
}

function request(id: number, expectedHostInstanceId = "host"): PreviewRequest {
    return {
        requestId: `${expectedHostInstanceId}:${id}`, id, expectedHostInstanceId,
        privacyEpoch: 1, allowSensitive: false, language: "en", theme: "flat-white",
        colorMode: "light", richTextSnapshotPreview: false, maxWidth: 560, maxHeight: 560,
    };
}

function entry(id: number, host = "host"): ClipboardEntry {
    return {
        id, host_instance_id: host, content_type: "text", content: String(id), preview: String(id),
        tags: [], source_app: "fixture", timestamp: 0, is_pinned: false,
    };
}

function access() {
    return { isCurrent: vi.fn(() => true), release: vi.fn() };
}

function ports() {
    return {
        prepare: vi.fn(async (_request: PreviewRequest, _current: () => boolean) => access()),
        read: vi.fn(async (input: PreviewRequest, _full: boolean) => entry(input.id, input.expectedHostInstanceId)),
        show: vi.fn(),
        failed: vi.fn(),
    };
}

describe("preview content ownership", () => {
    it("releases superseded preparation without reading the old entry", async () => {
        const oldAccess = access();
        const prepared = deferred<typeof oldAccess>();
        const io = ports();
        io.prepare.mockImplementationOnce(() => prepared.promise);
        const preview = createPreviewContentController(false, io);

        const old = preview.load(request(1));
        await preview.load(request(2));
        prepared.resolve(oldAccess);
        await old;

        expect(oldAccess.release).toHaveBeenCalledTimes(1);
        expect(io.read.mock.calls).toEqual([[request(2), false]]);
        expect(io.show).toHaveBeenCalledTimes(1);
        expect(io.failed).not.toHaveBeenCalled();
    });

    it("drops a late result even when the new Host uses the same entry ID", async () => {
        const oldAccess = access();
        const oldBody = deferred<ClipboardEntry>();
        const reading = deferred<void>();
        const io = ports();
        io.prepare.mockResolvedValueOnce(oldAccess);
        io.read.mockImplementationOnce(() => { reading.resolve(); return oldBody.promise; });
        const preview = createPreviewContentController(false, io);

        const old = preview.load(request(1));
        await reading.promise;
        await preview.load(request(1, "next-host"));
        oldBody.resolve(entry(1));
        await old;

        expect(oldAccess.release).toHaveBeenCalledTimes(1);
        expect(io.show).toHaveBeenCalledTimes(1);
        expect(io.show).toHaveBeenCalledWith(expect.objectContaining({ expectedHostInstanceId: "next-host" }));
        expect(io.failed).not.toHaveBeenCalled();
    });

    it.each([entry(2), entry(1, "old-host")])("rejects an incorrectly bound row %#", async (body) => {
        const lease = access();
        const io = ports();
        io.prepare.mockResolvedValueOnce(lease);
        io.read.mockResolvedValueOnce(body);
        const preview = createPreviewContentController(false, io);

        await preview.load(request(1));

        expect(io.show).not.toHaveBeenCalled();
        expect(io.failed).toHaveBeenCalledWith(request(1));
        expect(preview.cancel()).toBeNull();
        expect(lease.release).toHaveBeenCalledTimes(1);
    });

    it("releases the lease while hidden and ignores a read already in flight", async () => {
        const lease = access();
        const body = deferred<ClipboardEntry>();
        const reading = deferred<void>();
        const io = ports();
        io.prepare.mockResolvedValueOnce(lease);
        io.read.mockImplementationOnce(() => { reading.resolve(); return body.promise; });
        const preview = createPreviewContentController(false, io);
        const pending = preview.load(request(1));
        await reading.promise;

        expect(preview.cancel()).toEqual(request(1));
        expect(preview.cancel()).toBeNull();
        body.resolve(entry(1));
        await pending;

        expect(lease.release).toHaveBeenCalledTimes(1);
        expect(io.show).not.toHaveBeenCalled();
        expect(io.failed).not.toHaveBeenCalled();
    });

    it("reads full content for a pinned preview or a requested reveal", async () => {
        const io = ports();
        const pinned = { ...request(1), pinned: true };
        const reveal = { ...request(2), allowSensitive: true };

        await createPreviewContentController(true, io).load(pinned);
        await createPreviewContentController(false, io).load(reveal);

        expect(io.read.mock.calls).toEqual([[pinned, true], [reveal, true]]);
    });
});
