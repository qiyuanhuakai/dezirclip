import { describe, expect, it, vi } from "vitest";
import { createPrivacyFeedback } from "./privacyFeedback";

function fixture() {
  let host = "original";
  const access = { epoch: 3, hostInstanceId: host, isCurrent: () => host === "original" };
  const release = vi.fn();
  const port = {
    hold: vi.fn(async () => release),
    read: vi.fn(async () => ({ reason: "allow", feedback_token: "confirmation" })),
    confirm: vi.fn(async () => true),
    restoreFocus: vi.fn(async (_confirmed: boolean) => {}),
    submit: vi.fn(async (_token: string) => {}),
    pending: vi.fn(),
    done: vi.fn(),
    failed: vi.fn(),
  };
  return { controller: createPrivacyFeedback(), access, port, changeHost: () => { host = "replacement"; }, release };
}

describe("privacy feedback confirmation", () => {
  it("submits only one confirmation after restoring the original window's focus", async () => {
    const { controller, access, port, release } = fixture();
    await Promise.all([controller.run(access, port), controller.run(access, port)]);
    expect(port.restoreFocus).toHaveBeenCalledExactlyOnceWith(true);
    expect(port.submit).toHaveBeenCalledExactlyOnceWith("confirmation");
    expect(port.restoreFocus.mock.invocationCallOrder[0]).toBeLessThan(port.submit.mock.invocationCallOrder[0]);
    expect(release).toHaveBeenCalledOnce();
    expect(port.pending.mock.calls).toEqual([[true], [false]]);
  });

  it("does not submit after Host replacement at the same epoch", async () => {
    const { controller, access, port, changeHost, release } = fixture();
    port.confirm.mockImplementationOnce(async () => { changeHost(); return true; });
    await controller.run(access, port);
    expect(port.submit).not.toHaveBeenCalled();
    expect(port.failed).toHaveBeenCalledOnce();
    expect(release).toHaveBeenCalledOnce();
  });

  it("discards a decision received after the card is retired", async () => {
    const { controller, access, port } = fixture();
    port.read.mockImplementationOnce(async () => { controller.cancel(); return { reason: "allow", feedback_token: "old" }; });
    await controller.run(access, port);
    expect(port.confirm).not.toHaveBeenCalled();
    expect(port.submit).not.toHaveBeenCalled();
  });
});
