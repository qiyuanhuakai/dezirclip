import { describe, expect, it, vi } from "vitest";
import { createEmojiFavorites, type FavoriteAccess } from "./emojiFavorites";

const authority = { epoch: 3, hostInstanceId: "original", isCurrent: () => true };

function fixture() {
  let order = ["old.png"];
  const publish = vi.fn((next: string[]) => { order = next; });
  const reportFailure = vi.fn();
  const port = {
    list: vi.fn(async (_access: FavoriteAccess) => ["old.png"]),
    importPath: vi.fn(async (path: string, _access: FavoriteAccess) => path),
    importData: vi.fn(async (_dataUrl: string, _access: FavoriteAccess, _fileName?: string) => "data.png"),
    remove: vi.fn(async (_path: string, _access: FavoriteAccess) => {}),
  };
  return { controller: createEmojiFavorites(port, { order: () => order, publish, reportFailure }), port, publish, reportFailure };
}

describe("emoji favorites", () => {
  it("discards a listing started before an import and deduplicates its input", async () => {
    const { controller, port, publish } = fixture();
    let finishList!: (paths: string[]) => void;
    port.list.mockImplementationOnce(() => new Promise(resolve => { finishList = resolve; }));
    port.list.mockResolvedValueOnce(["from-disk.png", "old.png", "new.png"]);
    const listing = controller.reconcile(authority);
    await Promise.resolve();
    await controller.import([{ path: " new.png " }, { path: "new.png" }], authority);
    finishList(["from-disk.png", "old.png"]);
    await listing;
    expect(port.importPath).toHaveBeenCalledExactlyOnceWith("new.png", authority);
    expect(publish.mock.calls).toEqual([
      [["old.png", "new.png"]],
      [["old.png", "new.png", "from-disk.png"]],
    ]);
  });

  it("drops an import result and its remaining inputs after the authority changes", async () => {
    const { controller, port, publish } = fixture();
    let active = true;
    const access = { ...authority, isCurrent: () => active };
    let saved!: (path: string) => void;
    port.importPath.mockImplementationOnce(() => new Promise(resolve => { saved = resolve; }));
    const importJob = controller.import([{ path: "first.png" }, { path: "second.png" }], access);
    await Promise.resolve();
    active = false;
    saved("first.png");
    await importJob;
    expect(port.importPath).toHaveBeenCalledExactlyOnceWith("first.png", access);
    expect(publish).not.toHaveBeenCalled();
  });

  it("rejects a file chooser result after its panel closes", async () => {
    const { controller, port } = fixture();
    const selection = controller.bind(authority);
    controller.invalidate();
    await controller.import([{ path: "late.png" }], selection);
    expect(port.importPath).not.toHaveBeenCalled();
  });
});
