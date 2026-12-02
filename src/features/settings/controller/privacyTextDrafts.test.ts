import { describe, expect, it, vi } from "vitest";
import { createPrivacyTextDrafts, customPatternsKey, sourceExclusionsKey, type PrivacyTextWrite } from "./privacyTextDrafts";

const scope = { instance: "profile", private: false };

describe("privacy text drafts", () => {
  it("saves the latest edit on close against the acknowledged value of an in-flight write", async () => {
    let acknowledge!: () => void;
    const first = new Promise<void>(resolve => { acknowledge = resolve; });
    const save = vi.fn<(request: PrivacyTextWrite) => Promise<void>>()
      .mockReturnValueOnce(first).mockResolvedValue(undefined);
    const drafts = createPrivacyTextDrafts(save);
    drafts.sync(scope.instance, { [sourceExclusionsKey]: "Editor A" });
    drafts.edit(sourceExclusionsKey, "Editor B", scope);
    drafts.finish(sourceExclusionsKey);
    await vi.waitFor(() => expect(save).toHaveBeenCalledTimes(1));

    drafts.edit(sourceExclusionsKey, "Editor A", scope);
    drafts.finishAll();
    acknowledge();

    await vi.waitFor(() => expect(save).toHaveBeenCalledTimes(2));
    expect(save.mock.calls[1][0]).toEqual({
      ...scope, key: sourceExclusionsKey, expectedValue: "Editor B", value: "Editor A",
    });
    expect(drafts.view(sourceExclusionsKey).value).toBe("Editor A");
  });

  it("drops queued writes and ignores old acknowledgements when the profile changes", async () => {
    let acknowledge!: () => void;
    const first = new Promise<void>(resolve => { acknowledge = resolve; });
    const save = vi.fn<(request: PrivacyTextWrite) => Promise<void>>().mockReturnValue(first);
    const drafts = createPrivacyTextDrafts(save);
    drafts.sync(scope.instance, {});
    drafts.edit(sourceExclusionsKey, "Editor", scope);
    drafts.finish(sourceExclusionsKey);
    await vi.waitFor(() => expect(save).toHaveBeenCalledTimes(1));

    drafts.edit(customPatternsKey, "private-[0-9]+", scope);
    drafts.finishAll();
    drafts.sync("other profile", { [customPatternsKey]: "other-rule" });
    acknowledge();
    await first;
    await Promise.resolve();

    expect(save).toHaveBeenCalledTimes(1);
    expect(drafts.view(customPatternsKey).value).toBe("other-rule");
  });

  it("flushes the committed text in the original privacy mode while an IME preview is active", async () => {
    const save = vi.fn<(request: PrivacyTextWrite) => Promise<void>>().mockResolvedValue(undefined);
    const drafts = createPrivacyTextDrafts(save);
    drafts.sync(scope.instance, {});
    drafts.edit(customPatternsKey, "规则", scope);
    drafts.startComposition(customPatternsKey);
    drafts.edit(customPatternsKey, "规则wei", { ...scope, private: true });
    expect(drafts.view(customPatternsKey).value).toBe("规则wei");

    drafts.finishAll();
    await vi.waitFor(() => expect(save).toHaveBeenCalledWith({
      ...scope, key: customPatternsKey, expectedValue: "", value: "规则",
    }));
  });
});
