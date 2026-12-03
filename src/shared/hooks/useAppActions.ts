import { useCallback, useEffect, useState } from "react";
import { createMaintenanceConfirmations } from "../../features/settings/controller/maintenanceConfirmations";
import { captureSettingsAccess, type SettingsAccess } from "../desktop/settings";
import { invoke } from "../lib/desktopInvoke";
import { getPrivacyHostInstance, subscribePrivacyInvalidation } from "../lib/privacySession";

interface UseAppActionsOptions {
  t: (key: string) => string;
  openConfirm: (opts: { title: string; message: string; onConfirm: () => void; onCancel: () => void }) => void;
  closeConfirm: () => void;
  pushToast: (msg: string, duration?: number) => number;
  fetchHistory: (reset?: boolean) => Promise<unknown>;
  resetSettings: (access: SettingsAccess, hostInstanceId: string) => Promise<void>;
}

function captureMaintenanceAccess() {
  const access = captureSettingsAccess();
  const hostInstanceId = getPrivacyHostInstance();
  if (!access || !hostInstanceId) return null;
  const sameHost = () => getPrivacyHostInstance() === hostInstanceId;
  return { hostInstanceId, epoch: access.epoch, sameHost, isCurrent: () => sameHost() && access.isCurrent() };
}

export const useAppActions = ({
  t,
  openConfirm,
  closeConfirm,
  pushToast,
  fetchHistory,
  resetSettings,
}: UseAppActionsOptions) => {
  const [controller] = useState(createMaintenanceConfirmations);
  useEffect(() => {
    const unsubscribe = subscribePrivacyInvalidation((_, hidden) => {
      if (hidden) controller.retire();
    });
    return () => {
      unsubscribe();
      controller.retire();
    };
  }, [controller]);

  const clearHistory = useCallback(() => {
    const access = captureMaintenanceAccess();
    if (!access) return;
    const request = controller.request({
      canDispatch: access.isCurrent,
      dispatch: () => invoke<void>("clear_clipboard_history", {
        expectedHostInstanceId: access.hostInstanceId, expectedPrivacyEpoch: access.epoch,
      }),
      canReport: access.isCurrent,
      succeeded: () => { void fetchHistory(true); },
      failed: error => console.error("清空失败", error),
    });
    if (!request) return;
    openConfirm({
      title: t("clear_confirm_title"),
      message: t("clear_confirm_message"),
      onConfirm: () => { if (request.confirm()) closeConfirm(); },
      onCancel: request.cancel,
    });
  }, [closeConfirm, controller, fetchHistory, openConfirm, t]);

  const handleResetSettings = useCallback(() => {
    const access = captureMaintenanceAccess();
    if (!access) return;
    const request = controller.request({
      canDispatch: access.isCurrent,
      dispatch: () => resetSettings(access, access.hostInstanceId),
      canReport: access.sameHost,
      succeeded: () => { if (import.meta.env.MODE !== "mygo") window.location.reload(); },
      failed: error => { pushToast(t("reset_failed") + String(error ?? ""), 3000); },
    });
    if (!request) return;
    openConfirm({
      title: t("reset_confirm"),
      message: t("reset_confirm"),
      onConfirm: () => { if (request.confirm()) closeConfirm(); },
      onCancel: request.cancel,
    });
  }, [closeConfirm, controller, openConfirm, pushToast, resetSettings, t]);

  return { clearHistory, handleResetSettings };
};
