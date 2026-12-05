/** @vitest-environment node */
import { expect, it } from "vitest";
import { readMainControlSettings } from "./mainControlSettings";

it("derives the main control values from the committed or draft snapshot", () => {
  expect(readMainControlSettings({
    "app.persistent": "false",
    "app.deduplicate": "false",
    "app.capture_files": "false",
    "app.capture_rich_text": "true",
    "app.arrow_key_selection": "false",
    "app.sound_volume": "103",
  })).toEqual({
    persistent: false, deduplicate: false, captureFiles: false, captureRichText: true,
    arrowKeySelection: false, soundVolume: 100,
  });
  expect(readMainControlSettings({ "app.sound_volume": "-4" }).soundVolume).toBe(0);
});

it("keeps the main window defaults for missing settings and malformed volume", () => {
  const defaults = {
    persistent: true, deduplicate: true, captureFiles: true, captureRichText: false,
    arrowKeySelection: true, soundVolume: 70,
  };
  expect(readMainControlSettings({})).toEqual(defaults);
  expect(readMainControlSettings({ "app.sound_volume": "invalid" })).toEqual(defaults);
});
