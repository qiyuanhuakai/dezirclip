import { useRef } from "react";
import { act, fireEvent, render, renderHook } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { useKeyboardNavigation } from "./useKeyboardNavigation";

const { invoke, listen } = vi.hoisted(() => ({
  invoke: vi.fn(async () => undefined),
  listen: vi.fn<(event: string, callback: (event: { payload: string }) => Promise<void>) => Promise<() => void>>(),
}));

vi.mock("../lib/desktopInvoke", () => ({ invoke }));
vi.mock("@tauri-apps/api/event", () => ({ listen }));
vi.mock("./useWindowVisibility", () => ({
  useWindowVisibility: () => ({ current: true }),
}));
vi.mock("../lib/desktopWindow", () => ({
  getCurrentWindow: () => ({ isVisible: async () => true }),
}));

describe("history navigation and modal input", () => {
  it("leaves keys and native navigation events with the active dialog", async () => {
    listen.mockResolvedValue(() => {});
    const setSearch = vi.fn();
    const setSelectedIndex = vi.fn();
    const setIsKeyboardMode = vi.fn();
    const copyToClipboard = vi.fn(async () => {});
    const { unmount } = renderHook(() => useKeyboardNavigation({
      filteredHistory: [], selectedIndex: 0, isKeyboardMode: true,
      setSelectedIndex, setIsKeyboardMode, copyToClipboard, setSearch,
      showSettings: false, showTagManager: false, searchTagPickerOpen: false,
      searchResultsReady: true, isComposing: false, dialogOpen: false, editingTagsId: null,
      arrowKeySelection: true, richPasteHotkey: "", searchInputRef: useRef(null),
    }));
    const view = render(null);
    const dialog = document.createElement("dialog");
    const button = document.createElement("button");
    dialog.open = true;
    dialog.append(button);
    view.container.append(dialog);
    button.focus();
    invoke.mockClear();

    expect(fireEvent.keyDown(button, { key: "Escape" })).toBe(true);
    expect(fireEvent.keyDown(button, { key: "Enter" })).toBe(true);
    expect(fireEvent.keyDown(button, { key: "ArrowDown" })).toBe(true);
    expect(invoke).not.toHaveBeenCalled();
    const subscription = listen.mock.calls.find(([name]) => name === "navigation-action");
    expect(subscription).toBeDefined();
    await act(async () => subscription?.[1]({ payload: "escape" }));
    expect(setSelectedIndex).not.toHaveBeenCalled();
    expect(setSearch).not.toHaveBeenCalled();
    expect(copyToClipboard).not.toHaveBeenCalled();

    dialog.open = false;
    fireEvent.keyDown(document.body, { key: "Escape" });
    expect(invoke).toHaveBeenCalledWith("hide_window_cmd");
    unmount();
  });
});
