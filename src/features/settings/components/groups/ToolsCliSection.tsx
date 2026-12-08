import { useContext, useEffect, useSyncExternalStore } from "react";
import { FolderOpen } from "lucide-react";
import { Button } from "@deziro/ui-react/controls";
import { StatusActions } from "@deziro/ui-react/patterns";
import { SettingsLabel } from "../SettingHelp";
import { invoke } from "../../../../shared/lib/desktopInvoke";
import { displayPath } from "../../utils/displayPath";
import { CliToolsController, cliStatus, guidePath, type CliInfo, type CliPathResult } from "../../controller/cliTools";
import { SettingsVisibility } from "../../hooks/settingsVisibility";

const tools = new CliToolsController({
    read: () => invoke<CliInfo>("get_cli_info"),
    register: () => invoke<CliPathResult>("add_cli_to_path"),
    open: skill => invoke("open_agent_skill_folder", { skill }),
});

export default function ToolsCliSection({ t }: { readonly t: (key: string) => string }) {
    const visible = useContext(SettingsVisibility);
    const view = useSyncExternalStore(tools.subscribe, tools.getSnapshot);
    const { info: cliInfo, pending, notice } = view;
    useEffect(() => { if (visible) void tools.load(); }, [visible]);

    const statusKey = cliStatus(view);
    const action = statusKey === "cli_info_load_failed"
        ? { label: t("common_retry"), run: () => void tools.load(true) }
        : statusKey === "cli_path_missing_badge" ? {
            label: t(pending === "register" ? "processing" : "add_to_path"),
            run: () => void tools.register(),
        } : undefined;
    const guides = [
        { id: "dzc-cli", label: t("skill_cli") },
        { id: "dezirclip-theme", label: t("skill_theme") },
    ] as const;
    const noticeText = notice && `${t(notice.key)} ${"path" in notice ? displayPath(notice.path) : notice.error}`;
    return <>
        <div className="setting-item settings-section-title">
            <SettingsLabel label={t("dzc_cli")} hintKey="dzc_cli" />
        </div>
        {cliInfo?.cli_path && <ToolValue label={t("cli_path")} value={displayPath(cliInfo.cli_path)} path />}
        {cliInfo?.cli_version && <ToolValue label={t("cli_version")} value={cliInfo.cli_version} />}
        <div className="setting-item setting-item--detail tools-action-row">
            <div className="item-label-group"><span className="item-label">{t("cli_path_status")}</span></div>
            <StatusActions className="tools-path-status-actions" status={t(statusKey)}
                positive={statusKey === "cli_path_ready_badge"}>
                {action && <Button className="btn-icon settings-action settings-action--compact"
                    disabled={pending !== null} onClick={action.run}>{action.label}</Button>}
            </StatusActions>
        </div>
        {cliInfo?.cli_path_conflict && cliInfo.path_cli_path && <>
            <ToolValue label={t("cli_path_active_path")} value={displayPath(cliInfo.path_cli_path)} path />
            {cliInfo.path_cli_version && <ToolValue label={t("cli_path_active_version")} value={cliInfo.path_cli_version} />}
        </>}
        {noticeText && <div className="setting-item setting-item--detail tools-note-item">
            <span className="tools-note" role="status">{noticeText}</span>
        </div>}
        <div className="setting-item settings-section-title">
            <SettingsLabel label={t("agent_skill")} hintKey="agent_skill" />
        </div>
        {guides.map(guide => {
            const path = displayPath(guidePath(cliInfo, guide.id) ?? "");
            const openLabel = t("open_skill_folder");
            return <div key={guide.id} className="setting-item setting-item--detail tools-action-row">
                <div className="item-label-group">
                    <span className="item-label">{guide.label}</span>
                    <span className="tools-path-text" title={path || undefined}>{path || guide.id}</span>
                </div>
                <Button className="btn-icon settings-action settings-action--compact"
                    disabled={!path || pending !== null} onClick={() => void tools.open(guide.id)}
                    title={openLabel} aria-label={`${openLabel}: ${guide.label}`}>
                    <FolderOpen size={14} aria-hidden="true" />
                </Button>
            </div>;
        })}
    </>;
}

function ToolValue({ label, value, path }: { label: string; value: string; path?: boolean }) {
    return <div className="setting-item setting-item--detail">
        <div className="item-label-group"><span className="item-label">{label}</span></div>
        <span className={path ? "tools-path-text" : "tools-note"} title={path ? value : undefined}>{value}</span>
    </div>;
}
