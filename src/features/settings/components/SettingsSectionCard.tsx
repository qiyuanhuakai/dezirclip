import type { ReactNode } from "react";
import { ChevronDown, ChevronRight } from "lucide-react";
import { DisclosureView } from "@deziro/ui-react/controls";

interface SettingsSectionCardProps {
    readonly title: ReactNode;
    readonly collapsed: boolean;
    readonly onToggle?: () => void;
    readonly className?: string;
    readonly children: ReactNode;
}

export function SettingsSectionCard({ title, collapsed, onToggle, className, children }: SettingsSectionCardProps) {
    const Chevron = collapsed ? ChevronRight : ChevronDown;
    const classes = ["settings-group", "deziro-frame-slot", collapsed && "collapsed", className].filter(Boolean).join(" ");

    return <DisclosureView className={classes} label={title} open={!collapsed}
        onOpenChange={() => onToggle?.()} panelClassName="group-content" labelledPanel={Boolean(onToggle)}
        renderTrigger={button => (
            <div className={onToggle ? "group-header group-header--toggle" : "group-header group-header--static"}>
                <h3>{onToggle ? <button {...button} className="settings-group-toggle">
                    <span>{title}</span><Chevron size={16} aria-hidden="true" />
                </button> : title}</h3>
            </div>
        )}>
        {!collapsed && children}
    </DisclosureView>;
}
