import { arrowKeySelectionSetting, captureFilesSetting } from "../../../shared/protocol/settings";

export function readMainControlSettings(settings: Readonly<Record<string, string>>) {
  const volume = Number.parseInt(settings["app.sound_volume"] ?? "", 10);
  return {
    persistent: settings["app.persistent"] !== "false",
    deduplicate: settings["app.deduplicate"] !== "false",
    captureFiles: settings[captureFilesSetting.key] !== "false",
    captureRichText: settings["app.capture_rich_text"] === "true",
    arrowKeySelection: settings[arrowKeySelectionSetting.key] !== "false",
    soundVolume: Number.isFinite(volume) ? Math.min(100, Math.max(0, volume)) : 70,
  };
}
