import { useEffect, useMemo, useState, useSyncExternalStore } from "react";
import { SettingsSectionCard } from "@deziro/ui-react/components/SettingsSectionCard";
import { SettingsField } from "@deziro/ui-react/components/SettingsField";
import SettingsComboBox from "../SettingsComboBox";
import type { DefaultAppsMap, InstalledAppOption } from "../../../app/types";
import { getClipboardTypeName } from "../../../../shared/lib/clipboardTypeName";
import { captureSettingsAccess } from "../../../../shared/desktop/settings";
import { getMainSettingsInstance } from "../../../../shared/lib/privacySession";
import { createDefaultApplications, defaultApplicationChoices } from "../../controller/defaultApplications";

interface DefaultAppsSettingsGroupProps {
    t: (key: string) => string;
    collapsed: boolean;
    onToggle?: () => void;
    installedApps: InstalledAppOption[];
    appSettings: Record<string, string>;
    defaultApps: DefaultAppsMap;
    saveAppSetting: (key: string, val: string) => void | Promise<boolean | void>;
}

const DefaultAppsSettingsGroup = ({
    t,
    collapsed,
    onToggle,
    installedApps,
    appSettings,
    defaultApps,
    saveAppSetting
}: DefaultAppsSettingsGroupProps) => {
    const [controller] = useState(createDefaultApplications);
    const saving = useSyncExternalStore(controller.subscribe, controller.getSnapshot);
    useEffect(() => () => controller.retire(), [controller]);
    const rows = useMemo(() => defaultApplicationChoices(installedApps, defaultApps, appSettings, t),
        [installedApps, defaultApps, appSettings, t]);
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
