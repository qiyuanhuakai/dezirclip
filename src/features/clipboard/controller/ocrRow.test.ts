/** @vitest-environment node */
import { describe, expect, it, vi } from "vitest";
import { createOcrRowController, ocrSource } from "./ocrRow";
import type { ClipboardEntry } from "../../../shared/types";

const image: ClipboardEntry = {
    id: 18, host_instance_id: "mock-host", timestamp: 1234,
    content_type: "image", content: "", preview: "", tags: [],
    is_pinned: false, source_app: "", ocr_status: "done", ocr_text: null,
};

function setup() {
    let permitted = true;
    const ports: Parameters<typeof createOcrRowController>[0] = {
        access: vi.fn(() => ({ epoch: 4, isCurrent: () => permitted })),
        read: vi.fn(async () => ({ status: "done", text: "Invoice 0842" })),
        recognize: vi.fn(async () => "done"),
        copy: vi.fn(async () => undefined),
    };
    const controller = createOcrRowController(ports);
    const setImage = (row = image) => controller.setRow(ocrSource(row, false), row.ocr_status ?? null, row.ocr_text ?? null);
    return { controller, setImage, ports, revoke() { permitted = false; } };
}

function deferred<T>() {
    let resolve!: (value: T) => void;
    const promise = new Promise<T>(done => { resolve = done; });
    return { promise, resolve };
}

describe("OCR row loading and authority", () => {
    it("displays the badge during scrolling without fetching text and copies collapsed results directly", async () => {
        const { controller, ports, setImage } = setup();
        for (let index = 0; index < 40; index++) setImage({ ...image, id: index + 1 });
        expect(controller.getSnapshot().status).toBe("done");
        expect(ports.read).not.toHaveBeenCalled();
        expect(await controller.copy()).toBe(true);
        expect(ports.copy).toHaveBeenCalledWith(expect.objectContaining({ id: 40, host: "mock-host" }), 4);
        expect(ports.read).not.toHaveBeenCalled();
    });

    it("reads only once on expansion and preserves the open result through identical metadata refreshes", async () => {
        const { controller, ports, setImage } = setup();
        setImage();
        controller.toggle();
        setImage({ ...image });
        await Promise.resolve();
        expect(controller.getSnapshot()).toMatchObject({ text: "Invoice 0842", expanded: true });
        controller.toggle();
        controller.toggle();
        expect(ports.read).toHaveBeenCalledTimes(1);
    });

    it("ignores a replaced Host and invalidates an already queued protected read", async () => {
        const { controller, ports, setImage, revoke } = setup();
        const old = deferred<{ status: string; text: string }>();
        vi.mocked(ports.read).mockReturnValueOnce(old.promise);
        setImage({ ...image, tags: ["sensitive"] });
        controller.toggle();
        expect(ports.access).toHaveBeenCalledWith("reveal");
        revoke();
        controller.clear();
        setImage({ ...image, host_instance_id: "new-host", ocr_status: "pending" });
        controller.event({ item_id: image.id, host_instance_id: "mock-host", status: "done" });
        old.resolve({ status: "done", text: "private data" });
        await old.promise;
        expect(controller.getSnapshot()).toMatchObject({ status: "pending", text: null, expanded: false });
    });

    it("does not accept a completed read after collapse", async () => {
        const { controller, ports, setImage } = setup();
        const pending = deferred<{ status: string; text: string }>();
        vi.mocked(ports.read).mockReturnValueOnce(pending.promise);
        setImage();
        controller.toggle();
        controller.toggle();
        pending.resolve({ status: "done", text: "discard when collapsed" });
        await pending.promise;
        expect(controller.getSnapshot()).toMatchObject({ text: null, body: "idle", expanded: false });
    });

    it("coalesces manual recognition and leaves the body unread after completion", async () => {
        const { controller, ports, setImage } = setup();
        const operation = deferred<string>();
        vi.mocked(ports.recognize).mockReturnValueOnce(operation.promise);
        setImage();
        const pending = controller.recognize();
        await controller.recognize();
        controller.event({ item_id: image.id, host_instance_id: "mock-host", status: "done" });
        operation.resolve("done");
        await pending;
        expect(ports.recognize).toHaveBeenCalledTimes(1);
        expect(ports.read).not.toHaveBeenCalled();
        expect(controller.getSnapshot()).toMatchObject({ status: "done", text: null, recognizing: false });
    });
});
