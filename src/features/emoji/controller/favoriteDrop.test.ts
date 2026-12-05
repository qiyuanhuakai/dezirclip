/** @vitest-environment node */
import { describe, expect, it, vi } from "vitest";
import type { FavoriteAccess, FavoriteInput } from "../emojiFavorites";
import { createFavoriteDrop, type FavoriteDropFile } from "./favoriteDrop";

const access = (): FavoriteAccess => ({ epoch: 4, hostInstanceId: "fixture-host", isCurrent: () => true });
const image = "data:image/png;base64,aW1hZ2U=";

function file(name: string, options: Partial<FavoriteDropFile> = {}): FavoriteDropFile {
    return { name, mediaType: "", read: vi.fn(async () => image), ...options };
}

function fixture() {
    const ports = {
        readUrl: vi.fn(async (_url: string, _signal: AbortSignal): Promise<string | null> => null),
        import: vi.fn(async (_sources: readonly FavoriteInput[], _access: FavoriteAccess) => {}),
        fileFailed: vi.fn(),
    };
    return { ports, drop: createFavoriteDrop(ports) };
}

describe("favorite drop ownership", () => {
    it("uses the file route exclusively and keeps native paths without reading bytes", async () => {
        const { ports, drop } = fixture();
        const native = file("Sample.PNG", { path: " /fixture/Sample.PNG " });
        const local = file("capture", { mediaType: "image/png" });
        const invalid = file("notes.txt");
        const wrongPath = file("alias.PNG", { path: "/fixture/unsafe.txt" });
        await drop.drop({ files: [invalid, native, local, wrongPath], urls: ["https://example.test/image.png"] }, access());

        expect(native.read).not.toHaveBeenCalled();
        expect(invalid.read).not.toHaveBeenCalled();
        expect(wrongPath.read).not.toHaveBeenCalled();
        expect(local.read).toHaveBeenCalledTimes(1);
        expect(ports.readUrl).not.toHaveBeenCalled();
        expect(ports.import).toHaveBeenCalledWith(
            [{ path: "/fixture/Sample.PNG" }, { dataUrl: image, fileName: "capture" }],
            expect.objectContaining({ epoch: 4, hostInstanceId: "fixture-host" }),
        );
    });

    it("keeps inline images first, deduplicates URLs and tolerates one failed remote read", async () => {
        const { ports, drop } = fixture();
        const remote = "https://example.test/emoji.png";
        const failed = "https://example.test/failed.png";
        const remoteImage = "data:image/png;base64,cmVtb3Rl";
        ports.readUrl.mockResolvedValueOnce(remoteImage).mockRejectedValueOnce(new Error("Remote read failed"));
        await drop.drop({ files: [], urls: [remote, "file:///fixture/local.png", image, remote + " ", failed, image] }, access());
        expect(ports.readUrl.mock.calls.map(([url]) => url)).toEqual([remote, failed]);
        expect(ports.import.mock.calls[0][0]).toEqual([{ dataUrl: image }, { dataUrl: remoteImage }]);
    });

    it("aborts file preparation on retirement and discards even a late non-abortable response", async () => {
        const { ports, drop } = fixture();
        let finish!: (source: string) => void;
        const oldFile = file("old.png", { read: vi.fn((_signal: AbortSignal) => new Promise<string>(resolve => { finish = resolve; })) });
        const oldDrop = drop.drop({ files: [oldFile], urls: [] }, access());
        const signal = vi.mocked(oldFile.read).mock.calls[0][0];
        const failed = file("bad.png", { read: vi.fn(async () => { throw new Error("Bad PNG"); }) });
        const current = file("current.png");
        drop.retire();
        expect(signal.aborted).toBe(true);
        await drop.drop({ files: [failed, current], urls: [] }, access());
        finish(image);
        await oldDrop;
        expect(ports.fileFailed).toHaveBeenCalledTimes(1);
        expect(ports.import).toHaveBeenCalledTimes(1);
        expect(ports.import.mock.calls[0][0]).toEqual([{ dataUrl: image, fileName: "current.png" }]);
    });

    it("checks Host and privacy access again after preparing sources and while queued for import", async () => {
        const { ports, drop } = fixture();
        let current = true;
        const bound = { ...access(), isCurrent: () => current };
        const data = file("after-host-change.png", { read: vi.fn(async () => { current = false; return image; }) });
        await drop.drop({ files: [data], urls: [] }, bound);
        expect(ports.import).not.toHaveBeenCalled();

        current = true;
        let finish!: () => void;
        ports.import.mockImplementationOnce(() => new Promise(resolve => { finish = resolve; }));
        const work = drop.drop({ files: [], urls: [image] }, bound);
        await vi.waitFor(() => expect(ports.import).toHaveBeenCalledTimes(1));
        const queued = ports.import.mock.calls[0][1];
        expect(queued.isCurrent()).toBe(true);
        drop.retire();
        expect(queued.isCurrent()).toBe(false);
        finish();
        await work;
    });
});
