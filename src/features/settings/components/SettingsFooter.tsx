import { useContext } from "react";
import { isBuiltinTheme } from "@deziro/ui-react/theme-ids";
import { SettingsTheme } from "../hooks/settingsTheme";
import { Button } from "@deziro/ui-react/controls";
import { openUrl } from "@tauri-apps/plugin-opener";
import { Github, MessageSquare, RotateCcw } from "lucide-react";

const repository = "https://github.com/qiyuanhuakai/dezirclip";

export default function SettingsFooter({ t, onResetSettings, compact = false }: {
    readonly t: (key: string) => string;
    readonly onResetSettings: () => void;
    readonly compact?: boolean;
}) {
    const theme = useContext(SettingsTheme);
    const Action = theme && !isBuiltinTheme(theme) ? Button : "button";
    const openWebsite = () => { void openUrl(repository); };
    return <div className={`settings-footer${compact ? " settings-footer--compact" : ""}`}>
        <div className="settings-footer-actions">
            <Action type="button" className="settings-group settings-footer-action settings-footer-card"
                onClick={() => { void openUrl(repository + "/issues"); }}>
                <span className="settings-footer-card-content">
                    <MessageSquare size={16} aria-hidden="true" />
                    <span className="settings-footer-action-label settings-footer-card-label">{t("feedback")}</span>
                </span>
            </Action>
            <Action type="button" className="settings-group settings-footer-action settings-footer-card" onClick={onResetSettings}>
                <span className="settings-footer-card-content">
                    <RotateCcw size={16} aria-hidden="true" />
                    <span className="settings-footer-action-label settings-footer-card-label">{t("reset_defaults")}</span>
                </span>
            </Action>
        </div>
        <div className="settings-footer-meta">
            <div className="settings-footer-version">DezirClip</div>
            <div className="settings-footer-links">
                <Action type="button" className="settings-footer-link" onClick={openWebsite}>{t("official_website")}</Action>
                <Action type="button" className="settings-footer-link" onClick={openWebsite}>
                    <Github size={12} aria-hidden="true" /><span>GitHub</span>
                </Action>
            </div>
        </div>
    </div>;
}
