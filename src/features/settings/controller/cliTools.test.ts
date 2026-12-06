import { describe, expect, it, vi } from "vitest";
import { CliToolsController, cliStatus, type CliInfo } from "./cliTools";

const installed: CliInfo = {
    cli_path: "/opt/dezirclip/dzc", cli_version: "1.0.0",
    skill_path: "/opt/dezirclip/skills/dzc-cli", theme_skill_path: null,
    cli_on_path: false, cli_registered_for_user: false,
    path_cli_path: null, path_cli_version: null, cli_path_conflict: false,
};

describe("CLI tools", () => {
    it("keeps the registration receipt and retries only the status read", async () => {
        const read = vi.fn().mockResolvedValueOnce(installed)
            .mockRejectedValueOnce(new Error("status unavailable"))
            .mockResolvedValueOnce({ ...installed, cli_registered_for_user: true });
        const register = vi.fn().mockResolvedValue({ path_entry: "/opt/dezirclip", requires_new_terminal: true });
        const open = vi.fn();
        const tools = new CliToolsController({ read, register, open });
        await Promise.all([tools.load(), tools.load()]);
        expect(read).toHaveBeenCalledTimes(1);
        await Promise.all([tools.register(), tools.register(), tools.open("dzc-cli")]);
        expect(open).not.toHaveBeenCalled();
        expect(cliStatus(tools.getSnapshot())).toBe("cli_info_load_failed");
        expect(tools.getSnapshot().notice).toEqual({ key: "cli_path_added_restart", path: "/opt/dezirclip" });
        await tools.load();
        await tools.register();
        expect(read).toHaveBeenCalledTimes(2);
        await tools.load(true);
        expect(read).toHaveBeenCalledTimes(3);
        expect(register).toHaveBeenCalledTimes(1);
        expect(cliStatus(tools.getSnapshot())).toBe("cli_path_registered_badge");
        expect(tools.getSnapshot().notice?.key).toBe("cli_path_added_restart");
    });

    it("checks current PATH state after an uncertain write and guards conflicting copies", async () => {
        const read = vi.fn().mockResolvedValueOnce(installed).mockResolvedValueOnce({
            ...installed, cli_on_path: true, cli_path_conflict: true, path_cli_path: "/usr/bin/dzc",
        });
        const register = vi.fn().mockRejectedValue(new Error("registration response timed out"));
        const open = vi.fn().mockRejectedValue(new Error("folder unavailable"));
        const tools = new CliToolsController({ read, register, open });
        await tools.load();
        await tools.register();
        expect(cliStatus(tools.getSnapshot())).toBe("cli_path_other_copy_badge");
        expect(tools.getSnapshot().notice).toEqual({ key: "cli_path_add_failed", error: "registration response timed out" });
        expect(tools.getSnapshot().info?.path_cli_path).toBe("/usr/bin/dzc");
        await tools.register();
        await tools.open("dezirclip-theme");
        expect(register).toHaveBeenCalledTimes(1);
        expect(open).not.toHaveBeenCalled();
        await Promise.all([tools.open("dzc-cli"), tools.open("dzc-cli")]);
        expect(open).toHaveBeenCalledExactlyOnceWith("dzc-cli");
        expect(tools.getSnapshot().notice).toEqual({ key: "open_skill_folder_failed", error: "folder unavailable" });
    });
});