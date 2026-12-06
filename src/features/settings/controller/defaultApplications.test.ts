import { describe, expect, it, vi } from "vitest";
import { createDefaultApplications, defaultApplicationChoices, type ApplicationCatalog } from "./defaultApplications";

const completeDefaults = { text: "", rich_text: "", image: "", video: "", code: "System Editor", url: "" };

describe("default applications", () => {
    it("shows inherited text defaults and keeps a saved app that is absent from the installed list", () => {
        const rows = defaultApplicationChoices([
            { value: "C:\\Tools\\Editor.exe", label: "Editor" },
        ], {}, { "app.text": "C:\\Tools\\Editor.exe", "app.image": "C:\\Other\\Viewer.exe" }, key => key);
        expect(rows.find(row => row.type === "code")?.options[0]).toEqual({
            value: "__system_default__::code", label: "default_app_follow_text (Editor)",
        });
        expect(rows.find(row => row.type === "image")).toMatchObject({
            value: "C:\\Other\\Viewer.exe", savedLabel: "Viewer",
        });
        expect(rows.find(row => row.type === "image")?.options).toContainEqual({
            value: "C:\\Other\\Viewer.exe", label: "Viewer",
        });
    });

    it("clears the override for a system choice and holds later edits until the write settles", async () => {
        const controller = createDefaultApplications();
        let finish: () => void = () => {};
        const ports = {
            isCurrent: () => true,
            write: vi.fn((_type: string, _value: string) => new Promise<void>(resolve => { finish = resolve; })),
        };
        const save = controller.save("text", "__system_default__::text", ports);
        await controller.save("image", "Viewer.exe", ports);
        expect(ports.write).toHaveBeenCalledExactlyOnceWith("text", "");
        expect(controller.getSnapshot().saving).toBe(true);
        finish();
        await save;
        expect(controller.getSnapshot().saving).toBe(false);
    });

    it("retains partial data, retries only on demand and does not rescan after success", async () => {
        const controller = createDefaultApplications();
        const read = vi.fn<() => Promise<ApplicationCatalog>>()
            .mockResolvedValueOnce({ installed: [{ path: "/apps/editor", name: "Editor" }], defaults: { text: "Default" } })
            .mockResolvedValueOnce({ installed: null, defaults: completeDefaults })
            .mockResolvedValueOnce({ installed: [], defaults: completeDefaults });
        await controller.load(read);
        expect(controller.getSnapshot().phase).toBe("failed");
        await controller.load(read);
        expect(read).toHaveBeenCalledTimes(1);
        await controller.load(read, true);
        expect(controller.getSnapshot()).toMatchObject({
            installedApps: [{ value: "/apps/editor", label: "Editor" }], phase: "failed", defaults: completeDefaults,
        });
        await controller.load(read, true);
        await controller.load(read);
        expect(controller.getSnapshot()).toMatchObject({ installedApps: [], phase: "ready" });
        expect(read).toHaveBeenCalledTimes(3);
    });

    it("ignores a retired result while a replacement read is loading", async () => {
        const controller = createDefaultApplications();
        let finishFirst: ((result: ApplicationCatalog) => void) | undefined;
        let finishSecond: ((result: ApplicationCatalog) => void) | undefined;
        const read = vi.fn<() => Promise<ApplicationCatalog>>()
            .mockImplementationOnce(() => new Promise(resolve => { finishFirst = resolve; }))
            .mockImplementationOnce(() => new Promise(resolve => { finishSecond = resolve; }));
        const stale = controller.load(read);
        await controller.load(read);
        controller.retire();
        const active = controller.load(read);
        finishFirst?.({ installed: [{ name: "Old", path: "/old" }], defaults: completeDefaults });
        await stale;
        expect(controller.getSnapshot()).toMatchObject({ phase: "loading", installedApps: [] });
        finishSecond?.({ installed: [{ name: "Current", path: "/new" }], defaults: completeDefaults });
        await active;
        expect(controller.getSnapshot()).toMatchObject({ phase: "ready", installedApps: [{ label: "Current", value: "/new" }] });
        expect(read).toHaveBeenCalledTimes(2);
    });
});
