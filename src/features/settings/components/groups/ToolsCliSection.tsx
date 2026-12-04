import { useCallback, useEffect, useState } from "react";
import { FolderOpen } from "lucide-react";
import { SettingsField } from "@deziro/ui-react/components/SettingsField";
import { StatusActions } from "@deziro/ui-react/patterns";
import { SettingsLabel } from "../SettingHelp";
import { invoke } from "../../../../shared/lib/desktopInvoke";
import { displayPath } from "../../utils/displayPath";

interface CliInfo {
    readonly cli_path: string | null;
    readonly cli_version: string;
    readonly skill_path: string | null;
    readonly theme_skill_path: string | null;
    readonly cli_on_path: boolean;
    readonly cli_registered_for_user: boolean;
    readonly path_cli_path: string | null;
    readonly path_cli_version: string | null;
    readonly cli_path_conflict: boolean;
}

interface CliPathResult {
    readonly path_entry: string;
    readonly already_linked: boolean;
    readonly requires_new_terminal: boolean;
}

let cachedCliInfo: CliInfo | null = null;
let pendingCliInfoRequest: Promise<CliInfo> | null = null;

const loadCliInfo = (refresh: boolean): Promise<CliInfo> => {
    if (pendingCliInfoRequest) return pendingCliInfoRequest;
    if (!refresh && cachedCliInfo) return Promise.resolve(cachedCliInfo);
    pendingCliInfoRequest = invoke<CliInfo>("get_cli_info").then((info) => {
        cachedCliInfo = info;
        return info;
    }).finally(() => { pendingCliInfoRequest = null; });
    return pendingCliInfoRequest;
};

export default function ToolsCliSection({ t }: { readonly t: (key: string) => string }) {
    const [cliInfo, setCliInfo] = useState<CliInfo | null>(cachedCliInfo);
    const [loading, setLoading] = useState(cachedCliInfo === null);
    const [loadFailed, setLoadFailed] = useState(false);
    const [pathUpdating, setPathUpdating] = useState(false);
    const [notice, setNotice] = useState("");

    const refreshCliInfo = useCallback(async (force = false) => {
        setLoading(true);
        setLoadFailed(false);
        try {
            setCliInfo(await loadCliInfo(force));
        } catch {
            setLoadFailed(true);
        } finally {
            setLoading(false);
        }
    }, []);

    useEffect(() => { void refreshCliInfo(); }, [refreshCliInfo]);

    const addToPath = async () => {
        setPathUpdating(true);
        setNotice("");
        try {
            const result = await invoke<CliPathResult>("add_cli_to_path");
            const key = result.already_linked ? "cli_path_already_linked"
                : result.requires_new_terminal ? "cli_path_added_restart" : "cli_path_added";
            setNotice(`${t(key)} ${displayPath(result.path_entry)}`);
            await refreshCliInfo(true);
        } catch (error) {
            setNotice(`${t("cli_path_add_failed")} ${error instanceof Error ? error.message : String(error)}`);
        } finally {
            setPathUpdating(false);
        }
    };

    const openGuide = async (skill: string) => {
        try {
            await invoke("open_agent_skill_folder", { skill });
        } catch (error) {
            setNotice(`${t("open_skill_folder_failed")} ${error instanceof Error ? error.message : String(error)}`);
        }
    };

    const statusKey = loading ? "processing" : loadFailed ? "cli_info_load_failed"
        : cliInfo?.cli_path_conflict ? "cli_path_other_copy_badge"
        : cliInfo?.cli_on_path ? "cli_path_ready_badge"
        : cliInfo?.cli_registered_for_user ? "cli_path_registered_badge"
        : cliInfo?.cli_path ? "cli_path_missing_badge" : "cli_path_not_found_badge";
    const needsPath = cliInfo?.cli_path && !cliInfo.cli_on_path && !cliInfo.cli_registered_for_user;
    const action = loadFailed
        ? { label: t("common_retry"), run: () => void refreshCliInfo(true) }
        : needsPath ? { label: t(pathUpdating ? "processing" : "add_to_path"), disabled: pathUpdating || loading, run: () => void addToPath() }
        : undefined;
    const guides = [
        { id: "dzc-cli", label: t("skill_cli"), path: cliInfo?.skill_path },
        { id: "dezirclip-theme", label: t("skill_theme"), path: cliInfo?.theme_skill_path },
    ];
    return <>
        <SettingsField className="settings-section-title">
            <SettingsLabel label={t("dzc_cli")} hintKey="dzc_cli" />
        </SettingsField>
        {cliInfo?.cli_path && <ToolValue label={t("cli_path")} value={displayPath(cliInfo.cli_path)} path />}
        {cliInfo?.cli_version && <ToolValue label={t("cli_version")} value={cliInfo.cli_version} />}
        <SettingsField detail className="tools-action-row">
            <div className="item-label-group"><span className="item-label">{t("cli_path_status")}</span></div>
            <StatusActions className="tools-path-status-actions" status={t(statusKey)}
                positive={!loadFailed && Boolean(cliInfo?.cli_on_path && !cliInfo.cli_path_conflict)}>
                {action && <button type="button" className="btn-icon settings-action settings-action--compact"
                    disabled={action.disabled} onClick={action.run}>{action.label}</button>}
            </StatusActions>
        </SettingsField>
        {cliInfo?.cli_path_conflict && cliInfo.path_cli_path && <>
            <ToolValue label={t("cli_path_active_path")} value={displayPath(cliInfo.path_cli_path)} path />
            {cliInfo.path_cli_version && <ToolValue label={t("cli_path_active_version")} value={cliInfo.path_cli_version} />}
        </>}
        {notice && <SettingsField detail className="tools-note-item">
            <span className="tools-note" role="status">{notice}</span>
        </SettingsField>}
        <SettingsField className="settings-section-title">
            <SettingsLabel label={t("agent_skill")} hintKey="agent_skill" />
        </SettingsField>
        {guides.map(guide => {
            const path = displayPath(guide.path ?? "");
            const openLabel = t("open_skill_folder");
            return <SettingsField key={guide.id} detail className="tools-action-row">
                <div className="item-label-group">
                    <span className="item-label">{guide.label}</span>
                    <span className="tools-path-text" title={path || undefined}>{path || guide.id}</span>
                </div>
                <button type="button" className="btn-icon settings-action settings-action--compact"
                    disabled={!path || pathUpdating} onClick={() => void openGuide(guide.id)}
                    title={openLabel} aria-label={`${openLabel}: ${guide.label}`}>
                    <FolderOpen size={14} aria-hidden="true" />
                </button>
            </SettingsField>;
        })}
    </>;
}

function ToolValue({ label, value, path }: { label: string; value: string; path?: boolean }) {
    return <SettingsField detail>
        <div className="item-label-group"><span className="item-label">{label}</span></div>
        <span className={path ? "tools-path-text" : "tools-note"} title={path ? value : undefined}>{value}</span>
    </SettingsField>;
}
