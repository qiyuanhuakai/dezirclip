import { SETTINGS_GROUPS, type SettingsGroupId } from "../utils/settingsLayout";

export default function SettingsRail({ t, activeGroup, onSelect }: {
    readonly t: (key: string) => string;
    readonly activeGroup: SettingsGroupId;
    readonly onSelect: (id: SettingsGroupId) => void;
}) {
    return <nav className="settings-rail" aria-label={t("settings")}>
        {SETTINGS_GROUPS.map(({ id, labelKey }) => {
            const active = id === activeGroup;
            return <button key={id} type="button" className={`settings-rail-item${active ? " is-active" : ""}`}
                aria-current={active} onClick={() => onSelect(id)}>
                {t(labelKey)}
            </button>;
        })}
    </nav>;
}
