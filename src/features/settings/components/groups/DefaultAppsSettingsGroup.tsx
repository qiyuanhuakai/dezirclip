import { useContext, useEffect, useMemo, useState, useSyncExternalStore } from "react";
import { SettingsSectionCard } from "@deziro/ui-react/components/SettingsSectionCard";
import { SettingsField } from "@deziro/ui-react/components/SettingsField";
import SettingsComboBox from "../SettingsComboBox";
import { getClipboardTypeName } from "../../../../shared/lib/clipboardTypeName";
import { captureSettingsAccess } from "../../../../shared/desktop/settings";
import { getMainSettingsInstance } from "../../../../shared/lib/privacySession";
import { createDefaultApplications, defaultApplicationChoices, type ApplicationCatalog } from "../../controller/defaultApplications";
import { SettingsVisibility } from "../../hooks/settingsVisibility";
import { invoke } from "../../../../shared/lib/desktopInvoke";

interface DefaultAppsSettingsGroupProps {
    t: (key: string) => string;
    collapsed: boolean;
    onToggle?: () => void;
    shown: boolean;
    appSettings: Record<string, string>;
    saveAppSetting: (key: string, val: string) => void | Promise<boolean | void>;
}

const readApplicationCatalog = () => invoke<ApplicationCatalog>("get_application_catalog");

const DefaultAppsSettingsGroup = ({
    t,
    collapsed,
    onToggle,
    shown,
    appSettings,
    saveAppSetting
}: DefaultAppsSettingsGroupProps) => {
    const [controller] = useState(createDefaultApplications);
    const visible = useContext(SettingsVisibility);
    const { phase, installedApps, defaults, saving } = useSyncExternalStore(controller.subscribe, controller.getSnapshot);
    useEffect(() => () => controller.retire(), [controller]);
    useEffect(() => {
        if (visible && shown && !collapsed) void controller.load(readApplicationCatalog);
    }, [visible, shown, collapsed, controller]);
    const rows = useMemo(() => defaultApplicationChoices(installedApps, defaults, appSettings, t),
        [installedApps, defaults, appSettings, t]);
    const changeDefault = (type: Parameters<typeof controller.save>[0], selected: string) => {
        const host = getMainSettingsInstance();
        const access = captureSettingsAccess();
        void controller.save(type, selected, {
            isCurrent: () => getMainSettingsInstance() === host && (!access || access.isCurrent()),
            write: saveAppSetting,
        });
    };

    return (
        <SettingsSectionCard title={t("default_apps")} collapsed={collapsed} onToggle={onToggle}>
            {phase === "loading" && <p className="settings-description settings-row--wide" role="status">{t("searching_apps")}</p>}
            {phase === "failed" && <div className="setting-item settings-row--wide">
                <span role="status">{t("native_application_lookup_failed")}</span>
                <button type="button" className="btn-icon settings-action"
                    onClick={() => void controller.load(readApplicationCatalog, true)}>{t("common_retry")}</button>
            </div>}
            {rows.map(({ type, systemDefault, options, value, savedLabel }, idx, arr) => (
                    <SettingsField key={type} stacked last={idx === arr.length - 1}>
                        <div className="item-label-group" style={{ marginBottom: '8px' }}>
                            <span className="item-label" style={{ textTransform: 'uppercase', fontSize: '11px', opacity: 0.8 }}>
                                {getClipboardTypeName(type, t)}
                            </span>
                        </div>
                        <SettingsComboBox
                            label={getClipboardTypeName(type, t)}
                            busy={saving}
                            keepFocusOnSelect
                            options={options}
                            value={value}
                            width="100%"
                            placeholder={!systemDefault ? t('not_configured') : undefined}
                            emptyMessage={t('no_matching_apps') || '无匹配应用'}
                            onChange={(val) => changeDefault(type, val)}
                        />
                        {savedLabel && (
                            <span className="hint" style={{ fontSize: '10px', color: 'var(--text-secondary)', marginTop: '2px', wordBreak: 'break-all' }}>
                                {savedLabel}
                            </span>
                        )}
                    </SettingsField>
            ))}
        </SettingsSectionCard>
    );
};

export default DefaultAppsSettingsGroup;
