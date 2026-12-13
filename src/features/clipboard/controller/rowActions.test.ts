/** @vitest-environment node */
import { describe, expect, it, vi } from "vitest";
import { createRowActions } from "./rowActions";

type Ports = Parameters<ReturnType<typeof createRowActions>>[1];
function fixture() {
    const item = { id: 8, timestamp: 14, host_instance_id: "host-a", tags: ["password"], content_type: "text",
        content: "text", preview: "text", source_app: "", is_pinned: false };
    return {
        item, mygo: false, hidden: false, access: () => ({ epoch: 3, isCurrent: () => true }),
        current: () => true, invoke: vi.fn<Ports["invoke"]>(), share: vi.fn<NonNullable<Ports["share"]>>(),
        failed: vi.fn(), copied: vi.fn(), message: (key: string) => key,
    };
}

describe("history row action ownership", () => {
    it.each(["image", "transform", "share"] as const)("drops a late %s completion without replay", async type => {
        for (const fail of [true, false]) {
            const ports = fixture();
            if (type === "image") ports.item.content_type = "image";
            let current = true;
            ports.current = () => current;
            if (type === "transform") ports.invoke.mockResolvedValueOnce("converted");
            let finish!: () => void;
            ports.invoke.mockImplementationOnce(() => new Promise((resolve, reject) => {
                finish = () => fail ? reject(new Error("unknown")) : resolve(true);
            }));
            const run = createRowActions();
            const op = { type, kind: "upper" };
            const result = run(op, ports);
            await Promise.resolve();
            current = false;
            finish();
            await result;
            expect(ports.invoke).toHaveBeenCalledTimes(type === "transform" ? 2 : 1);
            expect(ports.copied).not.toHaveBeenCalled();
            expect(ports.failed).not.toHaveBeenCalled();
            expect(ports.share).not.toHaveBeenCalled();
        }
    });

    it("checks the grant and the full body identity before dispatch", async () => {
        const ports = fixture();
        const run = createRowActions();
        const op = { type: "transform", kind: "upper" } as const;
        await run(op, { ...ports, hidden: true });
        await run(op, { ...ports, access: () => null });
        await run(op, { ...ports, read: async () => ({ ...ports.item, host_instance_id: "other" }) });
        expect(ports.invoke).not.toHaveBeenCalled();
        let granted = true;
        ports.invoke.mockImplementationOnce(async () => { granted = false; return "changed"; });
        await run(op, { ...ports, access: () => ({ epoch: 3, isCurrent: () => granted }) });
        expect(ports.invoke).toHaveBeenCalledTimes(1);
        expect(ports.copied).not.toHaveBeenCalled();
    });

    it("preserves source authorization and rejects concurrent writes", async () => {
        for (const mygo of [false, true]) {
            const ports = fixture();
            ports.mygo = mygo;
            ports.invoke.mockResolvedValueOnce("changed");
            const op = { type: "transform", kind: "upper" } as const;
            const run = createRowActions();
            await Promise.all([run(op, ports), run(op, ports)]);
            expect(ports.invoke).toHaveBeenCalledTimes(2);
            expect(ports.invoke).toHaveBeenLastCalledWith("copy_to_clipboard", expect.objectContaining({
                id: 0, expectedHostInstanceId: "host-a", expectedPrivacyEpoch: 3, derivedFromId: 8,
                content: "changed", ...(mygo ? { allowSensitive: true } : { foregroundSourceId: 8 }),
            }));
            expect(ports.copied).toHaveBeenCalledOnce();
            ports.item.content_type = "image";
            await run({ type: "image" }, ports);
            expect(ports.invoke).toHaveBeenLastCalledWith("copy_to_clipboard", expect.objectContaining({
                id: 8, pasteImageAsBase64: true, expectedPrivacyEpoch: 3, ...(mygo ? { viewEpoch: 3 } : {}),
            }));
        }
    });

    it("never retries a native share via Web Share and releases the guard after failure", async () => {
        const ports = fixture();
        const run = createRowActions();
        ports.invoke.mockRejectedValueOnce(new Error("unknown"));
        const share = () => run({ type: "share" }, ports);
        await Promise.all([share(), share()]);
        expect(ports.invoke).toHaveBeenCalledExactlyOnceWith("share_history_entry", {
            id: 8, expectedHostInstanceId: "host-a", expectedPrivacyEpoch: 3, allowSensitive: true,
        });
        expect(ports.failed).toHaveBeenCalledWith("share", "share_in_progress");
        expect(ports.failed).toHaveBeenCalledWith("share", "native_share_unavailable");
        expect(ports.share).not.toHaveBeenCalled();
        ports.mygo = true;
        await share();
        expect(ports.share).toHaveBeenCalledExactlyOnceWith("text");
    });
});
