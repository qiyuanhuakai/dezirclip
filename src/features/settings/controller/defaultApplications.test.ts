import { describe, expect, it, vi } from "vitest";
import { createDefaultApplications, defaultApplicationChoices } from "./defaultApplications";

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
        expect(controller.getSnapshot()).toBe(true);
        finish();
        await save;
        expect(controller.getSnapshot()).toBe(false);
    });
});
