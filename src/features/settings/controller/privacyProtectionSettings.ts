export const privacyProtectionKey = "app.privacy_protection";
export const privacyDetectionKindsKey = "app.privacy_protection_kinds";

export const privacyDetectionKinds = ["phone", "idcard", "email", "secret", "password"] as const;
export type PrivacyDetectionKind = typeof privacyDetectionKinds[number];

export function privacyProtectionEnabled(settings: Readonly<Record<string, string>>) {
  return settings[privacyProtectionKey] !== "false";
}

export function readPrivacyDetectionKinds(value: string | undefined): readonly string[] {
  return value === undefined ? privacyDetectionKinds : value.split(",").map(kind => kind.trim()).filter(Boolean);
}

export function setPrivacyDetectionKind(value: string | undefined, kind: PrivacyDetectionKind, enabled: boolean): string {
  const kinds = new Set(readPrivacyDetectionKinds(value));
  if (enabled) kinds.add(kind);
  else kinds.delete(kind);
  return [...kinds].join(",");
}
