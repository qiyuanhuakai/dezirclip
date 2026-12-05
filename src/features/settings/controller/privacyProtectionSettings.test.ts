/** @vitest-environment node */
import { expect, it } from "vitest";
import { privacyProtectionEnabled, readPrivacyDetectionKinds, setPrivacyDetectionKind } from "./privacyProtectionSettings";

it("distinguishes an empty detection policy from missing defaults", () => {
  expect(privacyProtectionEnabled({})).toBe(true);
  expect(privacyProtectionEnabled({ "app.privacy_protection": "false" })).toBe(false);
  expect(readPrivacyDetectionKinds(undefined)).toEqual(["phone", "idcard", "email", "secret", "password"]);
  expect(readPrivacyDetectionKinds("")).toEqual([]);
  expect(setPrivacyDetectionKind("phone", "phone", false)).toBe("");
});

it("updates one kind while retaining stored values not shown in this frontend", () => {
  expect(setPrivacyDetectionKind("email, phone, future-kind", "phone", false)).toBe("email,future-kind");
  expect(setPrivacyDetectionKind("future-kind,phone", "phone", true)).toBe("future-kind,phone");
  expect(setPrivacyDetectionKind("", "password", true)).toBe("password");
});
