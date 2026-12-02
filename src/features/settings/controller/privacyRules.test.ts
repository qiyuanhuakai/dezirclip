import { describe, expect, it, vi } from "vitest";
import { createPrivacyRules, type PrivacyRule } from "./privacyRules";

const rule: PrivacyRule = { id: "rule", kind: "ignore_source", source_app: "Editor", created_at_ms: 1 };

describe("privacy rules", () => {
  it("requires a fresh confirmation after the Host changes at the same epoch", async () => {
    const remove = vi.fn(async () => {});
    const authority = { epoch: 3, hostInstanceId: "original", isCurrent: () => currentHost === "original" };
    let currentHost = authority.hostInstanceId;
    const controller = createPrivacyRules({ list: async () => [rule], remove, refresh: async () => {} });
    await controller.load(authority);
    controller.confirm(rule.id);
    currentHost = "next";
    await controller.remove(rule.id);
    expect(remove).not.toHaveBeenCalled();
    const next = { ...authority, hostInstanceId: "next", isCurrent: () => currentHost === "next" };
    await controller.load(next);
    controller.confirm(rule.id);
    await Promise.all([controller.remove(rule.id), controller.remove(rule.id)]);
    expect(remove).toHaveBeenCalledExactlyOnceWith(rule.id, next);
  });

  it("drops a list response and any pending confirmation after leaving settings", async () => {
    let finish!: (value: PrivacyRule[]) => void;
    const list = vi.fn(() => new Promise<PrivacyRule[]>(resolve => { finish = resolve; }));
    const remove = vi.fn(async () => {});
    const controller = createPrivacyRules({ list, remove, refresh: async () => {} });
    const pending = controller.load({ epoch: 3, hostInstanceId: "host", isCurrent: () => true });
    await controller.load(null);
    finish([rule]);
    await pending;
    controller.confirm(rule.id);
    await controller.remove(rule.id);
    expect(controller.getSnapshot()).toMatchObject({ rules: [], confirmation: null });
    expect(remove).not.toHaveBeenCalled();
  });
});
