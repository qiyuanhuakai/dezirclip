import { SettingsToggleField } from "@deziro/ui-react/components/SettingsToggle";
import { useEffect, useState, useSyncExternalStore } from "react";
import { usePreviewPreferences } from "../../../../shared/hooks/usePreviewPreferences";
import { savePreviewPreference } from "../../../../shared/lib/previewPreferenceClient";
import { captureSettingsAccess } from "../../../../shared/desktop/settings";
import { getMainSettingsInstance } from "../../../../shared/lib/privacySession";
import { createPreviewSettings } from "../../controller/previewSettings";

export default function KeyboardPreviewSetting({ t, arrowKeySelection }: {
    t: (key: string) => string;
    arrowKeySelection: boolean;
}) {
    const { preferences, ready, error, reload } = usePreviewPreferences();
    const [controller] = useState(createPreviewSettings);
    const { saving, failed } = useSyncExternalStore(controller.subscribe, controller.getSnapshot);
    useEffect(() => () => controller.retire(), [controller]);
    const change = (enabled: boolean) => {
        const host = getMainSettingsInstance();
        const access = captureSettingsAccess();
        void controller.change({ key: "keyboardEnabled", value: enabled }, {
            isCurrent: () => getMainSettingsInstance() === host && (!access || access.isCurrent()),
            write: () => savePreviewPreference("keyboardEnabled", enabled),
            reload,
        });
    };
    return <>
        <SettingsToggleField detail id="preview-keyboard-enabled" label={t("preview_keyboard_enabled")} helpLabel={t("settings_help")}
            description={t("preview_keyboard_enabled_hint")} checked={preferences.keyboardEnabled}
            disabled={!arrowKeySelection || !ready || saving} onChange={event => { void change(event.target.checked); }} />
        {(failed || error) && <p className="hint" role="alert">{t("preview_preferences_failed")}</p>}
    </>;
}
