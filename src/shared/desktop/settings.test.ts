import { afterEach, describe, expect, it, vi } from "vitest";
import { invoke } from "@tauri-apps/api/core";
import { emit } from "@tauri-apps/api/event";
import { captureSettingsAccess, desktopSettings } from "./settings";
import { setPrivacyViewState } from "../lib/privacyViewState";
import { savePreviewPreference } from "../lib/previewPreferenceClient";

vi.mock("@tauri-apps/api/core", () => ({ invoke: vi.fn() }));
vi.mock("@tauri-apps/api/event", () => ({ emit: vi.fn() }));

const ready = (generation: number, pending = false) => setPrivacyViewState({
  phase: "ready",
  pending,
  generation,
  snapshot: { privacy_epoch: 0, history_revision: 4, session: { active: false, expires_at_ms: null } },
});

afterEach(() => {
  vi.resetAllMocks();
  vi.unstubAllEnvs();
  vi.unstubAllGlobals();
  setPrivacyViewState({ phase: "loading", pending: false, snapshot: null, generation: 0 });
});

describe("desktop settings", () => {
  it("sends the initiating Host and privacy epoch with a Tauri preference write", async () => {
    vi.stubEnv("MODE", "production");
    const change = { key: "app.update_channel", value: "preview" };
    const values = { "app.update_channel": "stable" };
    vi.mocked(invoke).mockResolvedValueOnce(values);
    expect(await desktopSettings.read()).toBe(values);
    const access = { hostInstanceId: "active-host", epoch: 0, isCurrent: () => true };
    await desktopSettings.save(change, access);
    await desktopSettings.reset({ epoch: 4, isCurrent: () => true }, "active-host");
    expect(vi.mocked(invoke).mock.calls).toEqual([
      ["get_settings"], ["save_setting", { ...change, expectedHostInstanceId: "active-host", expectedPrivacyEpoch: 0 }],
      ["reset_settings", { expectedHostInstanceId: "active-host", expectedPrivacyEpoch: 4 }],
    ]);
  });

  it("rejects a missing or revoked Tauri write scope before calling the backend", async () => {
    vi.stubEnv("MODE", "production");
    const change = { key: "app.ocr_enabled", value: "false" };
    const access = { hostInstanceId: "original", epoch: 0, isCurrent: () => true };
    await expect(desktopSettings.save(change, null)).rejects.toThrow("PrivacyStateUnavailable");
    await expect(desktopSettings.save(change, { ...access, isCurrent: () => false })).rejects.toThrow("PrivacyEpochChanged");
    await expect(desktopSettings.save(change, access, "replacement")).rejects.toThrow("ClipboardHostInstanceChanged");
    expect(invoke).not.toHaveBeenCalled();
  });

  it("preserves MyGo's resident routes, string settings, and epoch zero", async () => {
    vi.stubEnv("MODE", "mygo");
    ready(1);
    const access = captureSettingsAccess();
    const values = { "app.quick_paste_layout": "ring" };
    const call = vi.fn().mockResolvedValueOnce(values);
    vi.stubGlobal("mygo", { call });
    expect(await desktopSettings.read()).toBe(values);

    const operations = [
      ["app.update_channel", "preview", ["Library.SetSetting", "app.update_channel", "preview", 0]],
      ["app.search_hotkey", "Alt+G", ["DesktopShell.SetSearchHotkey", "Alt+G", 0]],
      ["app.sequential_hotkey", "Alt+V", ["DesktopShell.SetPasteHotkey", "app.sequential_hotkey", "Alt+V", 0]],
      ["app.rich_paste_hotkey", "Alt+R", ["DesktopShell.SetPasteHotkey", "app.rich_paste_hotkey", "Alt+R", 0]],
      ["app.quick_paste_hotkey", "Alt+A", ["DesktopShell.SetPanelHotkey", "app.quick_paste_hotkey", "Alt+A", 0]],
      ["app.screenshot_hotkey", "Alt+S", ["DesktopShell.SetPanelHotkey", "app.screenshot_hotkey", "Alt+S", 0]],
      ["app.screenshot_full_hotkey", "Alt+F", ["DesktopShell.SetPanelHotkey", "app.screenshot_full_hotkey", "Alt+F", 0]],
      ["app.hotkey", "Super+V", ["DesktopShell.SetMainHotkeys", "Super+V", 0]],
      ["app.quick_paste_enabled", "true", ["DesktopShell.SetNativePanelEnabled", "quick-paste", true, 0]],
      ["app.screenshot_enabled", "false", ["DesktopShell.SetNativePanelEnabled", "screenshot", false, 0]],
      ["app.disable_webview_gpu", "true", ["DesktopShell.SetWebviewGpuDisabled", true, 0]],
    ] as const;

    for (const [key, value] of operations) await desktopSettings.save({ key, value }, access);
    await desktopSettings.reset(access, "active-host");
    expect(call.mock.calls).toEqual([
      ["Library.Preferences"], ...operations.map(([, , expected]) => expected), ["DesktopShell.ResetSettings", 0],
    ]);
    expect(invoke).not.toHaveBeenCalled();
  });

  it("rejects queued writes across a privacy generation change even when the epoch is reused", async () => {
    vi.stubEnv("MODE", "mygo");
    const call = vi.fn();
    vi.stubGlobal("mygo", { call });
    const change = { key: "app.custom_background", value: "new.png" };
    await expect(desktopSettings.save(change, captureSettingsAccess())).rejects.toThrow("PrivacyStateUnavailable");

    ready(1);
    const access = captureSettingsAccess();
    ready(2);
    await expect(desktopSettings.save(change, access)).rejects.toThrow("PrivacyEpochChanged");
    await expect(desktopSettings.reset(access, "active-host")).rejects.toThrow("PrivacyEpochChanged");
    const current = captureSettingsAccess();
    ready(2, true);
    await expect(desktopSettings.save(change, current)).rejects.toThrow("PrivacyEpochChanged");
    expect(call).not.toHaveBeenCalled();
  });

  it("keeps the authorization of a preview change while it waits in the save queue", async () => {
    vi.stubEnv("MODE", "mygo");
    vi.mocked(emit).mockResolvedValue(undefined);
    ready(1);
    let completeFirst!: () => void;
    const firstReply = new Promise<void>(resolve => { completeFirst = resolve; });
    const call = vi.fn().mockReturnValueOnce(firstReply);
    vi.stubGlobal("mygo", { call });

    const first = savePreviewPreference("opacity", 70);
    const second = savePreviewPreference("keyboardEnabled", false);
    const rejected = expect(second).rejects.toThrow("PrivacyEpochChanged");
    await vi.waitFor(() => expect(call).toHaveBeenCalledWith("Library.SetSetting", "app.preview_opacity", "70", 0));
    ready(2);
    completeFirst();
    await first;
    await rejected;
    expect(call).toHaveBeenCalledTimes(1);
    expect(emit).toHaveBeenCalledTimes(1);
  });

  it("rejects malformed toggles before sending a native request", async () => {
    vi.stubEnv("MODE", "mygo");
    const call = vi.fn();
    vi.stubGlobal("mygo", { call });
    ready(1);
    for (const key of ["app.quick_paste_enabled", "app.screenshot_enabled", "app.disable_webview_gpu"]) {
      await expect(desktopSettings.save({ key, value: "yes" }, captureSettingsAccess())).rejects.toThrow("ViewSettingInvalid");
    }
    expect(call).not.toHaveBeenCalled();
  });
});
