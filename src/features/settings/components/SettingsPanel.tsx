import { memo, useEffect, useState, type CSSProperties } from "react";
import { motion } from "framer-motion";
import type { SettingsPanelProps } from "./SettingsPanel.types";
import { SettingsLabel, SettingsTranslation } from "./SettingHelp";
import SettingsGroups from "./SettingsGroups";
import SettingsRail from "./SettingsRail";
import SettingsFooter from "./SettingsFooter";
import { useSettingsLayout } from "../hooks/useSettingsLayout";
import { DEFAULT_SETTINGS_GROUP, type SettingsGroupId } from "../utils/settingsLayout";
import { settingsNavigation } from "../../../shared/lib/settingsNavigation";
import { quoteFamily } from "../../../shared/lib/appearanceRuntime";
import { isBuiltinTheme } from "../../../shared/lib/themePackage";
import type { ThemeMode } from "../../../shared/lib/themePreference";
import "../../../styles/main-settings.css";

const SettingsPanel = (props: SettingsPanelProps & { appearanceMode?: ThemeMode }) => {
    const { t, handleResetSettings, appearanceMode, theme, surfaceOpacity, fontMain } = props;
    const scoped = appearanceMode !== undefined && isBuiltinTheme(theme);
    const style = scoped ? {
        "--settings-opacity": Math.min(100, Math.max(0, surfaceOpacity)) / 100,
        "--settings-font-override": fontMain.trim() ? quoteFamily(fontMain) : undefined,
    } as CSSProperties : undefined;

    const layout = useSettingsLayout();
    const [activeGroup, setActiveGroup] = useState<SettingsGroupId>(DEFAULT_SETTINGS_GROUP);
    const [navigationRevision, setNavigationRevision] = useState(0);

    useEffect(() => {
        const apply = () => {
            const request = settingsNavigation.take();
            if (!request) return;
            if (request.destination === "closed") {
                setActiveGroup(group => group === "privacy" ? DEFAULT_SETTINGS_GROUP : group);
                setNavigationRevision(0);
                return;
            }
            setActiveGroup("privacy");
            if (props.collapsedGroups.privacy) props.toggleGroup("privacy");
            setNavigationRevision(request.id);
        };
        const stop = settingsNavigation.subscribe(apply);
        apply();
        return stop;
    }, [props.collapsedGroups, props.toggleGroup]);

    useEffect(() => {
        if (navigationRevision === 0) return;
        const frame = requestAnimationFrame(() => {
            const target = document.getElementById("privacy-rule-manager");
            target?.scrollIntoView({ block: "start", behavior: "auto" });
            target?.focus({ preventScroll: true });
        });
        return () => cancelAnimationFrame(frame);
    }, [navigationRevision]);

    const [privacyKindsOpen, setPrivacyKindsOpen] = useState(false);
    const [privacyRulesOpen, setPrivacyRulesOpen] = useState(false);

    const groups = (
        <SettingsGroups
            settings={props}
            LabelWithHint={SettingsLabel}
            split={layout.split}
            activeGroup={activeGroup}
            privacyKindsOpen={privacyKindsOpen}
            setPrivacyKindsOpen={setPrivacyKindsOpen}
            privacyRulesOpen={privacyRulesOpen}
            setPrivacyRulesOpen={setPrivacyRulesOpen}
        />
    );

    // Stack keeps the centred single column the accordion has always had. Split
    // gives the rail and the pane a bounded height so the pane is what scrolls,
    // and folds the footer onto one line so it costs a row rather than a screen.
    const paneClass = `settings-pane settings-pane--cols-${layout.paneColumns}`;

    return (
        <SettingsTranslation.Provider value={t}>
        <motion.div
            initial={{ opacity: 0, x: 20 }}
            animate={{ opacity: 1, x: 0 }}
            className={`settings-layout settings-layout--${layout.split ? "split" : "stack"}`}
            data-settings-theme={scoped ? theme : undefined}
            data-settings-mode={scoped ? appearanceMode : undefined}
            style={style}
        >
            {/* This wrapper exists only to keep `groups` at the same position and
                the same element type across the breakpoint. Rendering `groups`
                directly in stack mode and a `<div>` around it in split mode made
                React rebuild every group on each crossing, dropping open dialogs
                and half-filled forms. `display: contents` lifts the wrapper out of
                the flow in stack mode, so the accordion renders exactly as before;
                the rail is present but hidden, which keeps the child list identical
                on both sides rather than relying on how React reconciles a null
                slot. */}
            <div className={`settings-split-row${layout.split ? "" : " settings-split-row--inert"}`}>
                <SettingsRail t={t} activeGroup={activeGroup} onSelect={setActiveGroup} />
                <div className={layout.split ? paneClass : "settings-pane settings-pane--inert"}>{groups}</div>
            </div>

            <SettingsFooter
                t={t}
                onResetSettings={handleResetSettings}
                compact={layout.split}
            />

        </motion.div>
        </SettingsTranslation.Provider>
    );
};

export default memo(SettingsPanel);
