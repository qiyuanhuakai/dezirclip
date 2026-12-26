import { SettingsField, SettingsToggleField } from "../SettingsFields";
import { Button } from "@deziro/ui-react/controls";
import { ChoiceButtons } from "@deziro/ui-react/patterns";
import { Download, ExternalLink, RefreshCw, ShieldCheck } from "lucide-react";
import { Suspense, lazy, useContext, useLayoutEffect, useSyncExternalStore } from "react";
import { SettingHelp, SettingsLabel } from "../SettingHelp";
import SettingsDetails from "../SettingsDetails";
import { updater } from "../../utils/updaterClient";
import { SettingsTheme } from "../../hooks/settingsTheme";
import { SettingsVisibility } from "../../hooks/settingsVisibility";
import { updateAutoCheckSetting, updateChannelSetting } from "../../../../shared/protocol/settings";

const UpdateConfirmation = lazy(() => import("../UpdateConfirmation"));

function UpdateVersionRow({ label, version }: { readonly label: string; readonly version?: string }) {
    return <div className="update-version-row">
        <span>{label}</span><strong>{version ? "v" + version : "—"}</strong>
    </div>;
}

const supportKey = (reason: string | undefined): string => {
    switch (reason) {
        case "nsis_in_place": return "updater_support_nsis";
        case "appimage_in_place": return "updater_support_appimage";
        case "system_package_install": return "updater_support_system_install";
        case "appimage_not_writable": return "updater_support_readonly";
        case "use_package_manager": return "updater_support_package";
        case "system_package_tools_missing": return "updater_support_package_tools_missing";
        case "system_package_signature_missing": return "updater_support_package_signature_missing";
        case "replace_portable_manually": return "updater_support_portable";
        default: return "updater_support_unavailable";
    }
};

const UpdateSettingsSection = ({ t }: { t: (key: string) => string }) => {
    const state = useSyncExternalStore(updater.subscribe, updater.getSnapshot);
    const visible = useContext(SettingsVisibility);
    const themed = useContext(SettingsTheme);
    const actionClass = themed ? "settings-action" : "btn-icon settings-action";
    const busy = ["checking", "downloading", "verified", "installing"].includes(state.phase);
    const disabled = !state.ready || busy || state.saving;
    const available = state.available;
    const channelVersion = state.channelVersion ?? available?.version;
    const percent = state.total && state.total > 0 ? Math.min(100, Math.floor(state.downloaded / state.total * 100)) : null;
    const installPhase = ["downloading", "verified", "installing"].includes(state.phase);
    const installProgress = state.phase === "downloading" ? percent : 100;
    const confirmation = state.confirmation;
    const showConfirmation = visible && confirmation !== null && !disabled;
    useLayoutEffect(() => {
        if (visible) return updater.cancelConfirmation;
    }, [visible]);
    return (
        <section className="update-settings" aria-labelledby="update-settings-title">
            <h4 id="update-settings-title" className="settings-label-line">{t("updater_title")}
                <SettingHelp label={t("updater_title")}>
                    {t(supportKey(state.support?.reason))}
                    {state.phase === "idle" && <><br />{t("updater_not_checked")}</>}
                </SettingHelp>
            </h4>
            <p className="update-status" role="note">{t("updater_migration_notice")}</p>
            <SettingsToggleField label={t(updateAutoCheckSetting.labelKey)} helpLabel={t("settings_help")}
                description={t("updater_auto_hint")} checked={state.autoCheck} disabled={disabled}
                onChange={event => void updater.savePreference({ key: "autoCheck", value: event.target.checked })} />
            <SettingsField className="update-channel-row">
                <SettingsLabel label={t(updateChannelSetting.labelKey)} hintKey={updateChannelSetting.labelKey}
                    hint={t(state.channel === "stable" ? "updater_stable_hint" : "updater_preview_hint")} />
                <ChoiceButtons appearance={themed ? "scoped" : "desktop"} segmented
                    className={themed ? "appearance-choices update-channel-choices" : undefined}
                    label={t(updateChannelSetting.labelKey)} value={state.channel} disabled={disabled}
                    options={updateChannelSetting.values.map(value => ({ value, label: t(updateChannelSetting.optionLabelKeys[value]) }))}
                    onChange={channel => void updater.savePreference({ key: "channel", value: channel })} />
            </SettingsField>
            <UpdateVersionRow label={t("updater_current_version")} version={state.currentVersion} />
            {channelVersion && <UpdateVersionRow label={t("updater_channel_version")} version={channelVersion} />}
            <div className="setting-btn-group update-actions">
                <Button className={actionClass} disabled={disabled}
                    onClick={() => void updater.check()}>
                    <RefreshCw size={14} aria-hidden="true" />
                    {t(state.phase === "checking" ? "updater_checking" : "updater_check_now")}
                </Button>
                {available && state.support?.canInstall && (
                    <Button className={actionClass} disabled={disabled} onClick={updater.requestConfirmation}>
                        <Download size={14} aria-hidden="true" />
                        {t("updater_install")}
                    </Button>
                )}
                <Button className={actionClass} onClick={() => void updater.openRelease()}>
                    <ExternalLink size={14} aria-hidden="true" />
                    {t(available ? "updater_open_release" : "updater_all_releases")}
                </Button>
            </div>
            {installPhase && <div className="update-download" role="status" aria-live="polite">
                <div className="settings-range-header">
                    <span>{t(state.phase === "downloading" ? "updater_downloading"
                        : state.phase === "verified" ? "updater_verified" : "updater_installing")}</span>
                    <span>{installProgress === null
                        ? `${(state.downloaded / 1048576).toFixed(1)} MiB` : `${installProgress}%`}</span>
                </div>
                <div className={installProgress === null ? "update-progress is-indeterminate" : "update-progress"}
                    role="progressbar" aria-label={t("updater_download_progress")} aria-valuemin={0}
                    aria-valuemax={100} aria-valuenow={installProgress ?? undefined}>
                    <span className="update-progress-fill" style={{ transform: `scaleX(${(installProgress ?? 35) / 100})` }} />
                </div>
                {state.verified && <p className="update-verified">
                    <ShieldCheck size={14} aria-hidden="true" />{t("updater_verified")}
                </p>}
            </div>}
            <div className="update-status" role="status" aria-live="polite">
                {state.phase === "current" && <p>{t("updater_current")}</p>}
                {state.phase === "ahead" && <p>{t("updater_ahead")}</p>}
                {state.phase === "unpublished" && <p>{t("updater_unpublished")}</p>}
                {state.phase === "available" && <p>{t("updater_found")}</p>}
                {state.phase === "available" && (state.support?.reason === "system_package_tools_missing"
                    || state.support?.reason === "system_package_signature_missing")
                    && <p className="update-note">{t(supportKey(state.support.reason))}</p>}
                {state.checkedAt && <p className="update-note">{t("updater_checked_at")} {new Date(state.checkedAt).toLocaleTimeString()}</p>}
                {state.channel === "preview" && state.phase !== "unpublished" && state.unpublishedChannels.includes("preview")
                    && <p className="update-note">{t("updater_preview_index_missing")}</p>}
            </div>
            {state.errorKey && <p className="update-error" role="alert">{t(state.errorKey)}</p>}
            {showConfirmation && <Suspense fallback={null}>
                <UpdateConfirmation title={`${t("updater_confirm_title")} v${confirmation.version}`}
                    message={t("updater_confirm_message")} cancelLabel={t("updater_cancel")}
                    installLabel={t("updater_confirm_install")} onCancel={updater.cancelConfirmation}
                    onConfirm={() => { void updater.confirmInstall(confirmation); }} />
            </Suspense>}
            {available && <SettingsDetails className="update-release-notes" title={t("updater_release_notes")}>
                <pre>{available.notes || t("updater_no_notes")}</pre>
            </SettingsDetails>}
        </section>
    );
};

export default UpdateSettingsSection;
