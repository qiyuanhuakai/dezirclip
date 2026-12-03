// @vitest-environment node
import { describe, expect, it } from "vitest";
import { createWinVChange } from "./winVChange";

function fixture() {
    const calls: string[] = [];
    const winV = createWinVChange();
    const ports = {
        isCurrent: () => true,
        display: (enabled: boolean) => { calls.push(`display:${enabled}`); },
        save: async (enabled: boolean) => { calls.push(`save:${enabled}`); },
        begin: async (enabled: boolean) => {
            calls.push(`begin:${enabled}`);
            return [true, "registry-receipt"] as const;
        },
        finish: async (token: string, rollback: boolean) => { calls.push(`finish:${token}:${rollback}`); },
        confirmRestart: async () => { calls.push("confirm"); return true; },
        restartExplorer: async () => { calls.push("restart"); },
        addBinding: async (binding: string) => { calls.push(`add:${binding}`); return true; },
        removeBinding: async (binding: string) => { calls.push(`remove:${binding}`); return true; },
        registerBindings: async () => { calls.push("register"); },
    };
    return { calls, winV, ports };
}

const enable = { enabled: true, previousEnabled: false, hotkeys: ["Ctrl+Shift+C"] };

describe("Win+V settings transaction", () => {
    it("defers registration until Explorer restarts and commits the registry receipt once", async () => {
        const { calls, winV, ports } = fixture();
        const request = winV.change(enable, ports);
        expect(winV.isBusy()).toBe(true);
        expect(await winV.change(enable, ports)).toBeNull();
        expect(await request).toEqual({ status: "applied", restarted: true });
        expect(winV.isBusy()).toBe(false);
        expect(calls).toEqual([
            "display:true", "begin:true", "confirm", "restart", "add:Win+V", "save:true",
            "finish:registry-receipt:false",
        ]);
    });

    it("restores the previous binding and preference when Explorer restart is declined", async () => {
        const { calls, winV, ports } = fixture();
        ports.confirmRestart = async () => { calls.push("decline"); return false; };
        expect(await winV.change({
            enabled: false, previousEnabled: true, hotkeys: ["Super+V"], matchedBinding: "Super+V",
        }, ports)).toEqual({ status: "declined" });
        expect(calls).toEqual([
            "display:false", "remove:Super+V", "begin:false", "decline",
            "finish:registry-receipt:true", "add:Super+V", "display:true",
        ]);
    });

    it("releases the acquired shortcut before restoring the system shortcut if commit fails", async () => {
        const { calls, winV, ports } = fixture();
        const failure = new Error("fixture commit failure");
        const finish = ports.finish;
        ports.finish = async (token, rollback) => {
            await finish(token, rollback);
            if (!rollback) throw failure;
        };
        expect(await winV.change(enable, ports)).toEqual({ status: "failed", errors: [failure] });
        expect(calls).toEqual([
            "display:true", "begin:true", "confirm", "restart", "add:Win+V", "save:true", "finish:registry-receipt:false",
            "remove:Win+V", "finish:registry-receipt:true", "restart", "save:false", "display:false",
        ]);
    });

    it("rolls back the original receipt when its authorization expires during confirmation", async () => {
        const { calls, winV, ports } = fixture();
        let current = true;
        ports.isCurrent = () => current;
        ports.confirmRestart = async () => { calls.push("confirm"); current = false; return true; };
        expect(await winV.change(enable, ports)).toMatchObject({ status: "failed" });
        expect(calls).toEqual([
            "display:true", "begin:true", "confirm", "finish:registry-receipt:true",
        ]);
    });
});
