import { describe, expect, it, vi } from "vitest";
import { createRegionCapture, type RegionCapturePort, type RegionCaptureSession } from "./regionCapture";

const first: RegionCaptureSession = {
  token: "first", generation: 1, presented: false, x: 0, y: 0, width: 800, height: 600, scale: 1,
};
const second = { ...first, token: "second", generation: 2 };

function fixture() {
  let session = first;
  const port = {
    readSession: vi.fn(async () => session),
    readFrame: vi.fn(async (_token: string) => [1, 2, 3]),
    isVisible: vi.fn(async () => true),
    canDecode: vi.fn(() => true),
    matchesLayout: vi.fn(() => true),
    decode: vi.fn(async (_bytes, frame) => frame.token),
    showFrame: vi.fn<(frame: string, session: RegionCaptureSession, revision: number) => void>(),
    releaseFrame: vi.fn(),
    resetFrame: vi.fn(),
    present: vi.fn(async () => {}),
    park: vi.fn<(token: string) => Promise<void>>().mockResolvedValue(undefined),
    crop: vi.fn(async () => {}),
    report: vi.fn(),
  } satisfies RegionCapturePort<string>;
  return { port, controller: createRegionCapture(port), next() { session = second; } };
}

describe("region capture session", () => {
  it("cancels only the announced token while the frame is still loading", async () => {
    const { controller, port, next } = fixture();
    let receive!: (bytes: number[]) => void;
    const frame = new Promise<number[]>(resolve => { receive = resolve; });
    port.readFrame.mockReturnValueOnce(frame);
    controller.sync(first);
    await vi.waitFor(() => expect(port.readFrame).toHaveBeenCalledWith(first.token));

    expect(controller.cancel()).toBe(true);
    expect(port.park).toHaveBeenCalledExactlyOnceWith(first.token);
    next();
    controller.sync(second);
    receive([1]);

    await vi.waitFor(() => expect(port.showFrame).toHaveBeenCalledTimes(1));
    expect(port.showFrame.mock.calls[0]?.[1]).toBe(second);
    expect(port.readFrame.mock.calls).toEqual([[first.token], [second.token]]);
  });

  it("discards a cancellation event for an earlier generation and suppresses the old crop callback", async () => {
    const { controller, port, next } = fixture();
    let finish!: () => void;
    port.crop.mockReturnValueOnce(new Promise<void>(resolve => { finish = resolve; }));
    controller.sync(first);
    await vi.waitFor(() => expect(port.showFrame).toHaveBeenCalledTimes(1));
    expect(controller.decoded(first, port.showFrame.mock.calls[0][2])).toBe(true);
    const result = controller.submit(first, { x: 5, y: 10, width: 30, height: 50 });
    next();
    controller.sync(second);
    controller.sync({ token: null, generation: 1 });

    await vi.waitFor(() => expect(port.showFrame).toHaveBeenCalledTimes(2));
    expect(controller.decoded(second, port.showFrame.mock.calls[1][2])).toBe(true);
    finish();
    expect(await result).toBe(false);
    expect(controller.ready()).toBe(second);
    expect(port.park).toHaveBeenCalledExactlyOnceWith(first.token);
  });

  it("does not redisplay a frame after the Host announces completion at the same generation", async () => {
    const { controller, port } = fixture();
    controller.sync(first);
    await vi.waitFor(() => expect(port.showFrame).toHaveBeenCalledTimes(1));
    controller.sync({ token: null, generation: first.generation });
    controller.sync(first);
    controller.sync();
    await Promise.resolve();

    expect(controller.ready()).toBeNull();
    expect(port.readFrame).toHaveBeenCalledTimes(1);
  });
});
