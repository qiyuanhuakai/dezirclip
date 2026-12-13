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
  it("does not copy on direct insertion or an uncertain result", async () => {
    command.mockResolvedValueOnce(true).mockRejectedValueOnce(new Error("PasteDeliveryUnconfirmed"));
    expect(await transferWaylandHistorySelection(request, t, 3, current)).toBe("completed");
    await expect(transferWaylandHistorySelection(request, t, 3, current)).rejects.toThrow("PasteDeliveryUnconfirmed");
    expect(command.mock.calls.map(([name]) => name)).toEqual(["try_insert_wayland_history", "try_insert_wayland_history"]);
  });
  it.each([true, false])("checks the original target after copying, with target result %s", async pasted => {
    command.mockResolvedValueOnce(false).mockResolvedValueOnce(undefined).mockResolvedValueOnce(pasted);
    expect(await transferWaylandHistorySelection(request, t, 3, current)).toBe(pasted ? "completed" : "copied");
    expect(command.mock.calls).toEqual([
      ["try_insert_wayland_history", { id: 7, expectedHostInstanceId: "host", expectedPrivacyEpoch: 3, pasteWithFormat: false }],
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

    command.mockResolvedValueOnce(false).mockResolvedValueOnce(undefined).mockResolvedValueOnce(false);
    expect(await transferWaylandHistorySelection(request, t, 4, current)).toBe("copied");
  });
});
