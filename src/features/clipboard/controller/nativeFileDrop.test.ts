import { describe, expect, it, vi } from "vitest";
import { createFileDropController } from "./nativeFileDrop";

const viewCurrent = () => true;
const history = { kind: "history" } as const;

function fixture() {
  let authorized = true;
  const access = { epoch: 4, hostInstanceId: "original-host", isCurrent: () => authorized };
  const port = {
    access: vi.fn(() => access),
    copy: vi.fn(async () => true),
    saved: vi.fn(),
    failed: vi.fn(),
  };
  return { drop: createFileDropController(port), port, revoke() { authorized = false; } };
}

describe("native file drop", () => {
  it("routes a favorite drop only to favorites and coalesces in-flight duplicates", async () => {
    const { drop, port } = fixture();
    const importPaths = vi.fn(async () => {});
    const paths = ["/test/图 片.PNG", "/test/b.jpg"];
    const first = drop([...paths, paths[0]], { kind: "favorites", importPaths }, viewCurrent);
    await drop([...paths].reverse(), history, viewCurrent);
    await first;
    expect(importPaths).toHaveBeenCalledExactlyOnceWith(paths, expect.objectContaining({
      epoch: 4,
      hostInstanceId: "original-host",
    }));
    expect(port.copy).not.toHaveBeenCalled();
    expect(port.saved).not.toHaveBeenCalled();

    await drop(paths, history, viewCurrent);
    expect(port.copy).toHaveBeenCalledTimes(1);
    expect(port.saved).toHaveBeenCalledTimes(1);
  });

  it("ignores a late success after switching views and a late failure after changing authorization", async () => {
    const { drop, port, revoke } = fixture();
    let open = true;
    const first = drop(["/test/a.txt"], history, () => open);
    open = false;
    await first;
    expect(port.saved).not.toHaveBeenCalled();

    port.copy.mockRejectedValueOnce(new Error("request failed"));
    const second = drop(["/test/b.txt"], history, viewCurrent);
    revoke();
    await second;
    expect(port.failed).not.toHaveBeenCalled();
  });

  it("passes a view-bound authorization to the favorite import", async () => {
    const { drop, port } = fixture();
    let open = true;
    await drop(["/test/a.png"], {
      kind: "favorites",
      async importPaths(_paths, access) {
        expect(access.isCurrent()).toBe(true);
        open = false;
        expect(access.isCurrent()).toBe(false);
      },
    }, () => open);
    expect(port.copy).not.toHaveBeenCalled();
  });
});
