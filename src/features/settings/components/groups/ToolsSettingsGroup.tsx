import { SettingsSectionCard } from "@deziro/ui-react/components/SettingsSectionCard";
import type { ToolsCaptureSectionProps } from "./ToolsCaptureSection";
import ToolsCaptureSection from "./ToolsCaptureSection";
import ToolsCliSection from "./ToolsCliSection";

interface ToolsSettingsGroupProps extends ToolsCaptureSectionProps {
    readonly collapsed: boolean;
    readonly onToggle?: () => void;
}

const ToolsSettingsGroup = ({ collapsed, onToggle, ...capture }: ToolsSettingsGroupProps) => (
    <SettingsSectionCard title={capture.t("tools_settings")} collapsed={collapsed} onToggle={onToggle}>
        <ToolsCaptureSection {...capture} />
        <ToolsCliSection t={capture.t} />
    </SettingsSectionCard>
);

export default ToolsSettingsGroup;
