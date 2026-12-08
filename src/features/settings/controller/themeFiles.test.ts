// @vitest-environment node
import { describe, expect, it, vi } from "vitest";
import { createThemeFiles } from "./themeFiles";
import compiled from "@deziro/ui-react/recipes/macos.json";
import { parseThemePackage } from "../../../shared/lib/themePackage";

function fixture() {
    const controller = createThemeFiles();
    const ports = {
        isCurrent: () => true,
        pickImport: vi.fn(async () => "/theme.json"),
        pickExport: vi.fn(async () => "/export.json"),
        confirmRemoval: vi.fn(async () => true),
        importTheme: vi.fn(async () => "imported"),
        exportTheme: vi.fn(async () => {}),
        removeTheme: vi.fn(async () => {}),
        refreshCatalog: vi.fn(async () => {}),
        currentTheme: () => "custom:original",
        chooseTheme: vi.fn(async () => {}),
    };
    return { controller, ports };
}

describe("theme file changes", () => {
    it("serializes imports and activates the imported theme after the catalog refresh", async () => {
        const { controller, ports } = fixture();
        const request = controller.change({ kind: "import" }, ports);
        await controller.change({ kind: "import" }, ports);
        await request;
        expect(ports.pickImport).toHaveBeenCalledOnce();
        expect(ports.importTheme).toHaveBeenCalledWith("/theme.json");
        expect(ports.refreshCatalog.mock.invocationCallOrder[0]).toBeLessThan(ports.chooseTheme.mock.invocationCallOrder[0]);
        expect(ports.chooseTheme).toHaveBeenCalledWith("custom:imported");
        expect(controller.getSnapshot()).toMatchObject({ busy: false, notice: "theme_imported" });
    });

    it("does not dispatch a picker reply from a retired presentation", async () => {
        const { controller, ports } = fixture();
        let finishPicker!: (path: string) => void;
        ports.pickImport.mockImplementation(() => new Promise(resolve => { finishPicker = resolve; }));
        const retired = controller.change({ kind: "import" }, ports);
        controller.retire();
        await controller.change({ kind: "export", theme: { id: "current", name: "Current" } }, ports);
        finishPicker("/old-theme.json");
        await retired;
        expect(ports.importTheme).not.toHaveBeenCalled();
        expect(ports.exportTheme).toHaveBeenCalledWith("current", "/export.json");
        expect(controller.getSnapshot()).toMatchObject({ busy: false, notice: "theme_exported" });
    });

    it("requires current confirmation before importing the bytes that were previewed", async () => {
        const { controller, ports } = fixture();
        const theme = parseThemePackage({
            format: "dezirclip-theme", version: 2, id: "portable", name: "Portable", base: "macos", recipe: compiled,
        });
        const sha256 = "b".repeat(64);
        const inspected = { ...ports, inspectTheme: async () => ({ theme, sha256 }) };
        const hidden = controller.change({ kind: "import" }, inspected);
        await vi.waitFor(() => expect(controller.getSnapshot().preview).toEqual(theme));
        controller.retire();
        controller.answerPreview(true);
        await hidden;
        expect(ports.importTheme).not.toHaveBeenCalled();

        const confirmed = controller.change({ kind: "import" }, inspected);
        await vi.waitFor(() => expect(controller.getSnapshot().preview).toEqual(theme));
        expect(ports.importTheme).not.toHaveBeenCalled();
        controller.answerPreview(true);
        await confirmed;
        expect(ports.importTheme).toHaveBeenCalledExactlyOnceWith("/theme.json", sha256);
        expect(ports.chooseTheme).toHaveBeenCalledExactlyOnceWith("custom:imported");
    });

    it("binds the delete action to the confirmed theme and preserves a newer selection", async () => {
        const { controller, ports } = fixture();
        let active = "custom:original";
        ports.currentTheme = () => active;
        ports.confirmRemoval.mockImplementation(async () => { active = "custom:newer"; return true; });
        await controller.change({ kind: "remove", theme: { id: "original", name: "Original theme" } }, ports);
        expect(ports.confirmRemoval).toHaveBeenCalledWith("Original theme");
        expect(ports.removeTheme).toHaveBeenCalledWith("original");
        expect(ports.chooseTheme).not.toHaveBeenCalled();
    });
});
