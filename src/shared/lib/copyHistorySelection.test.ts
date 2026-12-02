// @vitest-environment node
import { beforeEach, describe, expect, it, vi } from "vitest";
import { transferWaylandHistorySelection } from "./copyHistorySelection";

const command = vi.hoisted(() => vi.fn());
vi.mock("./desktopInvoke", () => ({ invoke: command }));
vi.mock("./privacySession", () => ({}));

const t = (key: string) => key;
const current = () => true;
const request = {
  id: 7, expectedHostInstanceId: "host", content: "", contentType: "text",
  paste: true, deleteAfterUse: true, pasteWithFormat: false, pasteImageAsBase64: false,
};

beforeEach(() => command.mockReset());

describe("Wayland history delivery", () => {
  it.each([true, false])("checks the original target after copying, with target result %s", async pasted => {
    command.mockResolvedValueOnce(undefined).mockResolvedValueOnce(pasted);
    expect(await transferWaylandHistorySelection(request, t, 3, current)).toBe(pasted ? "completed" : "copied");
    expect(command.mock.calls).toEqual([
      ["copy_to_clipboard", { ...request, paste: false, deleteAfterUse: false, moveToTop: false }],
      ["paste_wayland_history_clipboard", { expectedHostInstanceId: "host", expectedPrivacyEpoch: 3 }],
    ]);
  });

  it("never hands off a superseded row or overlaps two view clipboard transfers", async () => {
    let valid = true;
    let finishCopy!: () => void;
    command.mockImplementationOnce(() => new Promise<void>(resolve => { finishCopy = resolve; }));
    const first = transferWaylandHistorySelection(request, t, 3, () => valid);
    expect(await transferWaylandHistorySelection({ ...request, id: 8 }, t, 3, current)).toBe("superseded");
    valid = false;
    finishCopy();
    expect(await first).toBe("superseded");
    expect(command).toHaveBeenCalledTimes(1);

    command.mockResolvedValueOnce(undefined).mockResolvedValueOnce(false);
    expect(await transferWaylandHistorySelection(request, t, 4, current)).toBe("copied");
  });
});
