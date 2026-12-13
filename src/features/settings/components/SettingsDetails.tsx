import { SettingsTheme } from "../hooks/settingsTheme";
import { useContext, useState, type ReactNode } from "react";
import { ChevronDown, ChevronRight } from "lucide-react";
import { DisclosureView } from "@deziro/ui-react/controls";

interface SettingsDetailsProps {
    readonly title: string;
    readonly className: string;
    readonly children: ReactNode;
}

export default function SettingsDetails({ title, className, children }: SettingsDetailsProps) {
    const themed = useContext(SettingsTheme);
    const [open, setOpen] = useState(false);
    const Chevron = open ? ChevronDown : ChevronRight;

    return <DisclosureView label={title} open={open} onOpenChange={setOpen}
        className={`settings-disclosure ${className}`}
        renderTrigger={button => <button {...button} className="settings-disclosure-toggle">
            <span className={themed ? "settings-action settings-disclosure-chevron" : "btn-icon settings-disclosure-chevron"} aria-hidden="true"><Chevron size={14} /></span>
            <span className="item-label">{title}</span>
        </button>}>
        {children}
    </DisclosureView>;
}
