import { describe, expect, it, vi } from "vitest";
import { createPrivacySessionChange, type SessionAuthority } from "./privacySessionChange";

describe("privacy session changes", () => {
  const original = { instance: "host", epoch: 3, active: false };
  const enabled = { ...original, epoch: 4, active: true };
  const fixture = () => {
    let current = original;
    const port = {
      read: () => current,
      apply: vi.fn(async (_authority: SessionAuthority, _enabled: boolean, _durationMs: number | null) => enabled),
      refresh: vi.fn(async () => {}),
      prepare: vi.fn(),
      finish: vi.fn(),
    };
    return { controller: createPrivacySessionChange(port), port, publish: (authority: SessionAuthority) => { current = authority; } };
  };

  it("confirms the original Host's exact receipt and admits only one mutation", async () => {
    const { controller, port, publish } = fixture();
    port.refresh.mockImplementation(async () => publish(enabled));
    const change = controller.set(true, 600);
    await expect(controller.set(true, null)).rejects.toThrow("PrivacyRequestPending");
    await change;
    expect(port.apply).toHaveBeenCalledExactlyOnceWith(original, true, 600);
    expect(port.refresh).toHaveBeenCalledOnce();
    expect(port.finish).toHaveBeenCalledOnce();
  });

  it("does not treat a newer session with the same enabled value as the receipt", async () => {
    const { controller, port, publish } = fixture();
    port.refresh.mockImplementation(async () => publish({ ...enabled, epoch: 6 }));
    await expect(controller.set(true, null)).rejects.toThrow("PrivacyEpochChanged");
    expect(port.apply).toHaveBeenCalledOnce();
    expect(port.finish).toHaveBeenCalledOnce();
  });

  it("drops a hidden presentation's completion while its replacement is pending", async () => {
    const { controller, port, publish } = fixture();
    let finishPrevious!: (authority: SessionAuthority) => void;
    let finishCurrent!: (authority: SessionAuthority) => void;
    port.apply.mockImplementationOnce(() => new Promise(resolve => { finishPrevious = resolve; }))
      .mockImplementationOnce(() => new Promise(resolve => { finishCurrent = resolve; }));
    const previous = controller.set(true, null);
    controller.retire();
    const current = controller.set(true, null);
    finishPrevious(enabled);
    await previous;
    expect(port.finish).not.toHaveBeenCalled();
    expect(port.refresh).not.toHaveBeenCalled();
    port.refresh.mockImplementation(async () => publish(enabled));
    finishCurrent(enabled);
    await current;
    expect(port.finish).toHaveBeenCalledOnce();
  });
});
