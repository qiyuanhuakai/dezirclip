import { describe, expect, it, vi } from "vitest";
import { createTagRowMetadata } from "./tagRowMetadata";

const makePorts = () => ({
    isCurrent: () => true,
    capture: () => ({ epoch: 4 }),
    needsConfirmation: () => true,
    confirm: vi.fn(async () => true),
    refresh: vi.fn(async (_epoch?: number) => {}),
    authorize: vi.fn((_intent: { epoch: number }, confirmed: boolean) => ({ expectedEpoch: 4, confirmed })),
    write: vi.fn(async (_authorization: { expectedEpoch: number; confirmed: boolean }) => {}),
    applied: vi.fn(),
    failed: vi.fn(),
});

describe("tag row metadata", () => {
    it("refreshes the captured permission before applying a confirmed update", async () => {
        const row = createTagRowMetadata();
        const ports = makePorts();
        await row.change({ kind: "tags", entryId: 7, persists: true }, ports);
        expect(ports.refresh).toHaveBeenCalledExactlyOnceWith(4);
        expect(ports.refresh).toHaveBeenCalledBefore(ports.authorize);
        expect(ports.write).toHaveBeenCalledExactlyOnceWith({ expectedEpoch: 4, confirmed: true });
        expect(ports.applied).toHaveBeenCalledOnce();
        expect(row.getTagsBusy()).toBe(false);
    });

    it("does not authorize a confirmed update after the original row is replaced", async () => {
        const row = createTagRowMetadata();
        const ports = makePorts();
        let current = true;
        ports.isCurrent = () => current;
        ports.confirm.mockImplementationOnce(async () => {
            current = false;
            return true;
        });
        await row.change({ kind: "pin", entryId: 7, persists: true }, ports);
        expect(ports.authorize).not.toHaveBeenCalled();
        expect(ports.write).not.toHaveBeenCalled();
        expect(ports.applied).not.toHaveBeenCalled();
    });
});
