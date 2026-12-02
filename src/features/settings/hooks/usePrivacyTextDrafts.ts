import { useContext, useLayoutEffect, useState, useSyncExternalStore } from "react";
import { invoke } from "../../../shared/lib/desktopInvoke";
import { readResumeAuthority } from "../../../shared/lib/mainWindowResume";
import { getMainSettingsInstance, subscribePrivacyInvalidation } from "../../../shared/lib/privacySession";
import { usePrivacySession } from "../../../shared/hooks/usePrivacySession";
import { createPrivacyTextDrafts, customPatternsKey, type PrivacyTextKey, type PrivacyTextWrite } from "../controller/privacyTextDrafts";
import { SettingsVisibility } from "./settingsVisibility";

async function savePrivacyText(write: PrivacyTextWrite): Promise<void> {
  if (getMainSettingsInstance() !== write.instance) throw new Error("ClipboardHostInstanceChanged");
  const status = readResumeAuthority(await invoke("get_clipboard_host_status"));
  if (getMainSettingsInstance() !== write.instance || status.instanceId !== write.instance ||
      status.sessionActive !== write.private) {
    throw new Error("PrivacyEpochChanged");
  }
  await invoke("save_privacy_text", {
    key: write.key, value: write.value, expectedValue: write.expectedValue,
    expectedHostInstanceId: write.instance, expectedEpoch: status.epoch,
  });
}

export function usePrivacyTextDrafts(settings: Record<string, string>, shown: boolean, patternsOpen: boolean) {
  const [drafts] = useState(() => createPrivacyTextDrafts(savePrivacyText));
  useSyncExternalStore(drafts.subscribe, drafts.getSnapshot);
  const visible = useContext(SettingsVisibility) && shown;
  const privacy = usePrivacySession();
  const instance = getMainSettingsInstance();
  const scope = instance && privacy.phase === "ready" && privacy.snapshot && !privacy.pending
    ? { instance, private: privacy.snapshot.session.active } : null;

  useLayoutEffect(() => drafts.sync(instance, settings), [drafts, instance, settings]);
  useLayoutEffect(() => {
    if (visible) return drafts.finishAll;
  }, [drafts, visible]);
  useLayoutEffect(() => {
    if (patternsOpen) return () => drafts.finish(customPatternsKey);
  }, [drafts, patternsOpen]);
  useLayoutEffect(() => subscribePrivacyInvalidation((_scope, hidden) => {
    if (hidden) drafts.finishAll();
  }), [drafts]);

  return {
    view: drafts.view,
    disabled: scope === null,
    finish: drafts.finish,
    startComposition: drafts.startComposition,
    edit(key: PrivacyTextKey, value: string, compositionEnded = false) {
      if (scope) drafts.edit(key, value, scope, compositionEnded);
    },
    retry(key: PrivacyTextKey) {
      if (scope) drafts.retry(key, scope);
    },
  };
}
