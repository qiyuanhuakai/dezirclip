import { shortcutKeyFromEvent } from "../../../shared/lib/shortcutKeys";

type HotkeyEvent = Pick<KeyboardEvent, "key" | "ctrlKey" | "shiftKey" | "altKey" | "metaKey">
  & Partial<Pick<KeyboardEvent, "code" | "isComposing">>;

export function shortcutDisplayKeys(value: string, platform = globalThis.navigator?.platform ?? ""): string[] {
  const keys = value.split("+");
  const modifier = /^win/i.test(platform) ? "Win" : /^linux/i.test(platform) ? "Super" : undefined;
  if (!modifier) return keys;
  return keys.map((key, index) => index < keys.length - 1 && /^(super|meta|win|windows|cmd|command)$/i.test(key.trim())
    ? modifier : key);
}

export function hotkeyChord(event: HotkeyEvent, platform?: string): string | null {
  if (event.isComposing) return null;
  const key = shortcutKeyFromEvent(event, platform);
  if (!key || key === "MouseMiddle") return null;
  const modifiers = [];
  if (event.ctrlKey) modifiers.push("Ctrl");
  if (event.altKey) modifiers.push("Alt");
  if (event.shiftKey) modifiers.push("Shift");
  if (event.metaKey) modifiers.push("Super");
  return [...modifiers, key].join("+");
}
