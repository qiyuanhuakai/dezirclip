/** @vitest-environment node */
import { describe, expect, it, vi } from "vitest";
import recipe from "@deziro/ui-react/recipes/macos.json";
import { replaceCustomThemes } from "../../../shared/lib/themeCatalog";
import type { ClipboardEntry } from "../../../shared/types";
import { previewDocument, type PreviewRequest } from "../components/compactPreviewProtocol";
import { createPreviewPresentation } from "./previewPresentation";

function request(id: number, pinned = false): PreviewRequest {
    return {
        pinned, requestId: `preview:${id}`, id, privacyEpoch: 1, expectedHostInstanceId: "fixture",
        allowSensitive: false, language: "en", theme: "flat-white", colorMode: "light",
        richTextSnapshotPreview: false, maxWidth: 560, maxHeight: 560,
    };
}

function entry(id: number, sensitive = false): ClipboardEntry {
    return {
        id, host_instance_id: "fixture", content_type: "text", content: "fixture body",
        preview: "fixture", tags: sensitive ? ["sensitive"] : [], source_app: "fixture",
        timestamp: 0, is_pinned: false,
    };
}

function fixture(pinned = false) {
    const access = { isCurrent: vi.fn(() => true), release: vi.fn() };
    const ports = {
        prepare: vi.fn(async (_request: PreviewRequest, _current: () => boolean) => access),
        read: vi.fn(async (input: PreviewRequest, _full: boolean) => entry(input.id)),
        unavailable: vi.fn(),
        pin: vi.fn(async (_requestId: string) => {}),
    };
    return { access, ports, preview: createPreviewPresentation(pinned, ports) };
}

async function nextPayload(preview: ReturnType<typeof createPreviewPresentation>, id: number) {
    await vi.waitFor(() => expect(preview.getSnapshot().payload?.id).toBe(id));
    const payload = preview.getSnapshot().payload;
    if (!payload) throw new Error("Preview did not load");
    return payload;
}

it("uses the isolated preview document for portable recipes and retains the CSS compatibility document", () => {
    replaceCustomThemes([
        { format: "dezirclip-theme", version: 1, id: "css", name: "CSS", base: "macos", css: ":root{color:#123456}" },
        { format: "dezirclip-theme", version: 2, id: "portable", name: "Portable", base: "macos", recipe },
    ]);
    try {
        expect(previewDocument("custom:portable")).toBe("compact-preview.html?window=compact-preview");
        expect(previewDocument("custom:portable", true)).toBe("compact-preview.html?window=compact-preview&pinned=true");
        expect(previewDocument("custom:css")).toBe("index.html?window=compact-preview");
        expect(previewDocument("custom:css", true)).toBe("index.html?window=compact-preview&pinned=true");
    } finally {
        replaceCustomThemes([]);
    }
});

describe("preview presentation ownership", () => {
    it("ignores duplicate pin input and stale presentation or window failures", async () => {
        const { ports, preview } = fixture();
        expect(preview.accept(request(1))).toBe(true);
        const first = await nextPayload(preview, 1);
        let rejectPin!: (error: Error) => void;
        ports.pin.mockReturnValueOnce(new Promise<void>((_, reject) => { rejectPin = reject; }));
        const pinning = preview.pin(first);
        const report = preview.captureActionStatus();
        await preview.pin(first);
        expect(ports.pin).toHaveBeenCalledTimes(1);
        expect(preview.getSnapshot().pinPending).toBe(true);

        expect(preview.accept(request(2))).toBe(true);
        const second = await nextPayload(preview, 2);
        await preview.pin(second);
        rejectPin(new Error("The old window closed"));
        await pinning;
        report(true);
        preview.pinFailed(first.requestId);
        preview.markPresented(first.requestId);
        await preview.pin(first);
        expect(preview.getSnapshot()).toMatchObject({ payload: second, pinPending: true, presented: false, actionFailed: false });
        expect(ports.pin).toHaveBeenCalledTimes(2);

        preview.pinFailed(second.requestId);
        expect(preview.getSnapshot()).toMatchObject({ pinPending: false, actionFailed: true });
        await preview.pin(second);
        expect(preview.getSnapshot()).toMatchObject({ pinPending: true, actionFailed: false });
        expect(ports.pin.mock.calls).toEqual([[first.requestId], [second.requestId], [second.requestId]]);
    });

    it("conceals a pinned preview and restores it once under the current epoch", async () => {
        const { ports, preview, access } = fixture(true);
        const initial = { ...request(1, true), allowSensitive: true };
        ports.read.mockResolvedValueOnce(entry(1, true));
        expect(preview.accept(initial)).toBe(true);
        await nextPayload(preview, 1);
        preview.markPresented(initial.requestId);
        preview.invalidateEntry(2);
        expect(preview.getSnapshot().payload?.protectedContent).toBe(true);

        expect(preview.invalidatePrivacy("reveal")).toBe(true);
        expect(preview.getSnapshot()).toMatchObject({ request: initial, payload: null, concealed: true, presented: true });
        expect(access.release).toHaveBeenCalledTimes(1);
        expect(ports.unavailable).toHaveBeenCalledExactlyOnceWith(initial);
        preview.restore(7);
        preview.restore(7);
        expect(await nextPayload(preview, 1)).toMatchObject({ privacyEpoch: 7 });
        expect(ports.read).toHaveBeenCalledTimes(2);
        expect(ports.read).toHaveBeenLastCalledWith({ ...initial, privacyEpoch: 7 }, true);
        expect(preview.getSnapshot()).toMatchObject({ concealed: false, presented: true });
    });

    it("keeps ordinary content on reveal-only invalidation and clears it on exit", async () => {
        const { ports, preview, access } = fixture();
        const ordinary = request(1);
        preview.markPresented(undefined);
        expect(preview.getSnapshot().presented).toBe(false);
        expect(preview.accept({ ...ordinary, maxHeight: 0 })).toBe(false);
        expect(preview.accept(ordinary)).toBe(true);
        const current = await nextPayload(preview, 1);

        expect(preview.invalidatePrivacy("reveal")).toBe(false);
        expect(preview.getSnapshot().payload).toBe(current);
        expect(access.release).not.toHaveBeenCalled();
        const report = preview.captureActionStatus();
        preview.clear();
        report(true);
        preview.markPresented(ordinary.requestId);
        expect(preview.getSnapshot()).toMatchObject({ payload: null, actionFailed: false, presented: false, concealed: false });
        expect(access.release).toHaveBeenCalledTimes(1);
        expect(ports.unavailable).toHaveBeenCalledExactlyOnceWith(ordinary);
        preview.dispose();
        expect(preview.getSnapshot().request).toBeNull();
        expect(ports.unavailable).toHaveBeenCalledTimes(1);
    });
});
