import type { ComponentProps, ReactNode } from "react";
import { SettingHelp } from "./SettingHelp";

type SettingsFieldProps = ComponentProps<"div"> & {
    readonly stacked?: boolean;
    readonly last?: boolean;
    readonly detail?: boolean;
};

export function SettingsField({ stacked, last, detail, className, ...props }: SettingsFieldProps) {
    const classes = ["setting-item", stacked && "column", last && "no-border", detail && "setting-item--detail", className]
        .filter(Boolean).join(" ");
    return <div {...props} className={classes} />;
}

type SettingsToggleProps = Omit<ComponentProps<"input">, "className" | "type">;

export function SettingsToggle(props: SettingsToggleProps) {
    return <label className="switch">
        <input {...props} className="cb" type="checkbox" />
        <span className="toggle" aria-hidden="true"><span className="left" /><span className="right" /></span>
    </label>;
}

export function SettingsToggleField({ label, helpLabel, description, detail, ...input }: SettingsToggleProps & {
    readonly label: string;
    readonly helpLabel: string;
    readonly description: ReactNode;
    readonly detail?: boolean;
}) {
    return <SettingsField detail={detail}>
        <div className="item-label-group">
            <div className="settings-label-line">
                <span className="item-label">{label}</span>
                {description && <SettingHelp label={label} helpLabel={helpLabel}>{description}</SettingHelp>}
            </div>
        </div>
        <SettingsToggle {...input} aria-label={label} />
    </SettingsField>;
}
