import { captureFilesSetting, persistentLimitEnabledSetting, persistentLimitSetting } from "../../../../shared/protocol/settings";
import { SettingsField } from "@deziro/ui-react/components/SettingsField";
import { SettingsToggle, SettingsToggleField } from "@deziro/ui-react/components/SettingsToggle";
import { usePlatformCapabilities } from "../../../../shared/hooks/usePlatformCapabilities";
import { useEffect, useRef, useState } from "react";
import type { ComponentType, CSSProperties, ReactNode } from "react";
import { invoke } from "../../../../shared/lib/desktopInvoke";
import { getMainPageStamp, getMainSettingsInstance } from "../../../../shared/lib/privacySession";
import { usePasteQueue } from "../../hooks/usePasteQueue";
import { desktopSettings, captureSettingsAccess } from "../../../../shared/desktop/settings";
import { ask, message } from "../../../../shared/desktop/dialog";
import { ChevronDown, ChevronRight } from "lucide-react";
import ThemedSelect from "../ThemedSelect";
import { resolveRichTextSnapshotCacheLimit } from "../../../../shared/lib/richTextSnapshotCache";
import { setRichTextSnapshotCacheLimit as applySnapshotCacheLimit } from "../../../../shared/lib/richTextSnapshot";
import HotkeyListEditor from "../HotkeyListEditor";
import HotkeyRecorder from "../HotkeyRecorder";
import type { SettingsPanelProps } from "../SettingsPanel.types";
import { NumberField } from "@deziro/ui-react/components/TextField";

interface LabelWithHintProps {
    label: string;
    hint?: string | ReactNode;
    hintKey: string;
    labelStyle?: CSSProperties;
}

interface ClipboardSettingsGroupProps {
    t: (key: string) => string;
    collapsed: boolean;
    onToggle: () => void;
    LabelWithHint: ComponentType<LabelWithHintProps>;
    persistent: boolean;
    setPersistent: (val: boolean) => void;
    persistentLimitEnabled: boolean;
    setPersistentLimitEnabled: (val: boolean) => void;
    persistentLimit: number;
    setPersistentLimit: (val: number) => void;
    saveAppSetting: (key: string, val: string) => void | Promise<boolean | void>;
    deduplicate: boolean;
    setDeduplicate: (val: boolean) => void;
    captureFiles: boolean;
    setCaptureFiles: (val: boolean) => void;
    captureRichText: boolean;
    setCaptureRichText: (val: boolean) => void;
    richTextSnapshotPreview: boolean;
    setRichTextSnapshotPreview: (val: boolean) => void;
    richTextSnapshotCacheLimit: number;
    setRichTextSnapshotCacheLimit: (val: number) => void;
    richPasteHotkey: string;
    isRecordingRich: boolean;
    setIsRecordingRich: (val: boolean) => void;
    updateRichPasteHotkey: SettingsPanelProps["updateRichPasteHotkey"];
    searchHotkey: string;
    isRecordingSearch: boolean;
    setIsRecordingSearch: (val: boolean) => void;
    updateSearchHotkey: SettingsPanelProps["updateSearchHotkey"];
    deleteAfterPaste: boolean;
    setDeleteAfterPaste: (val: boolean) => void;
    moveToTopAfterPaste: boolean;
    setMoveToTopAfterPaste: (val: boolean) => void;
    pasteMethod: string;
    setPasteMethod: (val: string) => void;
    sequentialMode: boolean;
    visible: boolean;
    setSequentialModeState: (val: boolean) => void;
    sequentialHotkey: string;
    isRecordingSequential: boolean;
    setIsRecordingSequential: (val: boolean) => void;
    updateSequentialHotkey: SettingsPanelProps["updateSequentialHotkey"];
    checkHotkeyConflict: (newHotkey: string, mode: 'main' | 'sequential' | 'rich' | 'search') => boolean;
    registryWinVEnabled: boolean;
    setRegistryWinVEnabled: (val: boolean) => void;
    isRecording: boolean;
    setIsRecording: (val: boolean) => void;
    mainHotkeys: string[];
    updateHotkey: (key: string) => void;
    addMainHotkey: (key: string, options?: { skipAvailabilityCheck?: boolean }) => Promise<boolean>;
    removeMainHotkey: (key: string) => Promise<boolean>;
    hotkey: string;
    appSettings: Record<string, string>;
    theme: string;
    colorMode: string;
}

const ClipboardSettingsGroup = (props: ClipboardSettingsGroupProps) => {
    const { report, desktopInteractions, portalShortcuts, pending, failed } = usePlatformCapabilities();
    const shortcutRecorderSupported = desktopInteractions || portalShortcuts;
    const windows = report?.operating_system === "windows";
    const automaticPaste = report?.auto_paste?.availability.status === "available";
    const waylandQueue = report?.native_wayland === true;
    const sequentialPaste = automaticPaste || waylandQueue;
    const recordSequentialShortcut = automaticPaste || (waylandQueue && portalShortcuts);
    const queue = usePasteQueue(sequentialPaste && props.sequentialMode && props.visible && !props.collapsed);
    const modeWriting = useRef(false);
    const [modeSaving, setModeSaving] = useState(false);
    const [modeFailed, setModeFailed] = useState(false);
    const saveSequentialMode = async (enabled: boolean) => {
        const stamp = getMainPageStamp();
        if (!stamp || modeWriting.current) return;
        modeWriting.current = true;
        setModeSaving(true);
        setModeFailed(false);
        try {
            await invoke("set_sequential_mode_owned", {
                enabled, expectedHostInstanceId: stamp.instanceId, expectedEpoch: stamp.epoch,
            });
            if (getMainSettingsInstance() !== stamp.instanceId) return;
            props.setSequentialModeState(enabled);
            const current = getMainPageStamp();
            if (enabled && recordSequentialShortcut && current?.epoch === stamp.epoch && props.checkHotkeyConflict(props.sequentialHotkey, "sequential")) {
                void props.updateSequentialHotkey("");
            }
        } catch {
            setModeFailed(true);
        } finally {
            modeWriting.current = false;
            setModeSaving(false);
        }
    };
    const helpLabel = props.t("settings_help");
    const pasteMethodOptions = [
        { value: "shift_insert", label: props.t("paste_method_shift_insert") },
        { value: "ctrl_v", label: props.t("paste_method_ctrl_v") },
    ];
    if (windows) pasteMethodOptions.push({ value: "game_mode", label: props.t("paste_method_game_mode") });
    const pasteMethod = !windows && props.pasteMethod === "game_mode" ? "shift_insert" : props.pasteMethod;

    const pasteMethodBusy = useRef(false);
    const [pasteToggleSaving, setPasteToggleSaving] = useState(false);
    const savePasteToggle = async (key: "delete_after_paste" | "move_to_top_after_paste", enabled: boolean) => {
        setPasteToggleSaving(true);
        try {
            if (await props.saveAppSetting(key, String(enabled)) === false) return;
            if (key === "delete_after_paste") props.setDeleteAfterPaste(enabled);
            else props.setMoveToTopAfterPaste(enabled);
        } finally {
            setPasteToggleSaving(false);
        }
    };
    const [pasteMethodError, setPasteMethodError] = useState(false);
    const applyPasteMethod = async (val: string) => {
        if (pasteMethodBusy.current) return;
        pasteMethodBusy.current = true;
        setPasteMethodError(false);
        let staged = false;
        try {
            if (val === 'game_mode') {
                const isAdmin = await invoke<boolean>("check_is_admin");
                if (!isAdmin) {
                    const confirmed = await ask(
                        props.t('game_mode_admin_required') || "Game Mode requires Administrator privileges to work correctly with games (especially for IME/Input handling). Restart as Admin now?",
                        {
                            title: props.t('admin_required') || "Administrator Required",
                            kind: 'warning'
                        }
                    );

                    if (confirmed) {
                        await desktopSettings.save({ key: 'app.paste_method', value: 'game_mode' }, captureSettingsAccess());
                        staged = true;
                        await invoke("restart_as_admin");
                        return;
                    } else {
                        return;
                    }
                }
            }
            await desktopSettings.save({ key: 'app.paste_method', value: val }, captureSettingsAccess());
            props.setPasteMethod(val);
        } catch (err) {
            if (staged) {
                await desktopSettings.save({ key: 'app.paste_method', value: props.pasteMethod }, captureSettingsAccess()).catch(console.error);
            }
            console.error("Failed to change paste method:", err);
            setPasteMethodError(true);
        } finally {
            pasteMethodBusy.current = false;
        }
    };
    const [registryWinVChanging, setRegistryWinVChanging] = useState(false);
    const [persistentLimitDraft, setPersistentLimitDraft] = useState(
        props.persistentLimit.toString()
    );
    const [snapshotCacheLimitDraft, setSnapshotCacheLimitDraft] = useState(
        props.richTextSnapshotCacheLimit.toString()
    );
    const isWinVHotkey = (value: string) => {
        const parts = value
            .split('+')
            .map((item) => item.trim().toUpperCase())
            .filter((item) => !!item);
        if (parts.length !== 2) return false;
        const hasWin = parts.includes('WIN') || parts.includes('SUPER') || parts.includes('META') || parts.includes('COMMAND');
        const hasV = parts.includes('V');
        return hasWin && hasV;
    };

    useEffect(() => {
        setPersistentLimitDraft(props.persistentLimit.toString());
    }, [props.persistentLimit, props.persistentLimitEnabled]);

    useEffect(() => {
        setSnapshotCacheLimitDraft(props.richTextSnapshotCacheLimit.toString());
    }, [props.richTextSnapshotCacheLimit]);

    // Blank or non-numeric input reverts instead of committing, so a
    // half-typed number never lands as 0 -- which would read as "caching
    // disabled" and quietly cost the memory the user meant to keep.
    const commitSnapshotCacheLimit = (rawValue?: string) => {
        const source = rawValue ?? snapshotCacheLimitDraft;
        if (!/^\d+$/.test(source)) {
            setSnapshotCacheLimitDraft(props.richTextSnapshotCacheLimit.toString());
            return;
        }
        const clamped = resolveRichTextSnapshotCacheLimit(source);
        setSnapshotCacheLimitDraft(clamped.toString());
        if (clamped !== props.richTextSnapshotCacheLimit) {
            props.setRichTextSnapshotCacheLimit(clamped);
            props.saveAppSetting('rich_text_snapshot_cache_limit', String(clamped));
            // The module owns the Map as well as the number, and only this
            // call reaches it -- React state and the settings row do not. Without
            // it the setting would not take effect until something else happened
            // to reload every setting, which for a user means "the number moved
            // and nothing did". Lowering it this way also hands the memory back
            // straight away, since the setter trims.
            applySnapshotCacheLimit(clamped);
        }
    };

    const [limitSaving, setLimitSaving] = useState(false);
    const [limitError, setLimitError] = useState("");
    const saveLimit = async (key: typeof persistentLimitSetting.key | typeof persistentLimitEnabledSetting.key, value: string) => {
        setLimitSaving(true);
        setLimitError("");
        try {
            await desktopSettings.save({ key, value }, captureSettingsAccess());
            if (key === persistentLimitEnabledSetting.key) props.setPersistentLimitEnabled(value === "true");
            else {
                props.setPersistentLimit(Number(value));
                setPersistentLimitDraft(value);
            }
        } catch (error) {
            setLimitError(String(error));
            setPersistentLimitDraft(String(props.persistentLimit));
        } finally {
            setLimitSaving(false);
        }
    };
    const commitPersistentLimit = () => {
        const parsed = Number.parseInt(persistentLimitDraft, 10);
        if (!Number.isFinite(parsed)) {
            setPersistentLimitDraft(String(props.persistentLimit));
            return;
        }
        const value = Math.max(persistentLimitSetting.minimum, Math.min(persistentLimitSetting.maximum, parsed));
        if (value === props.persistentLimit) setPersistentLimitDraft(String(value));
        else void saveLimit(persistentLimitSetting.key, String(value));
    };

    return (
        <div className={`settings-group ${props.collapsed ? 'collapsed' : ''}`}>
            <div className="group-header" onClick={props.onToggle}>
                <h3 style={{ margin: 0 }}>{props.t('clipboard_settings')}</h3>
                {props.collapsed ? <ChevronRight size={16} /> : <ChevronDown size={16} />}
            </div>
            {!props.collapsed && (
                <div className="group-content">
                    <SettingsToggleField label={props.t("persistent_storage")} helpLabel={helpLabel}
                        description={props.t("persistent_storage_hint")} checked={props.persistent}
                        onChange={(e) => props.setPersistent(e.target.checked)} />
                    {props.persistent && (
                        <>
                            <SettingsToggleField label={props.t(persistentLimitEnabledSetting.labelKey)} helpLabel={helpLabel}
                                description={props.t("persistent_limit_enabled_hint")} checked={props.persistentLimitEnabled}
                                disabled={limitSaving}
                                onChange={(e) => void saveLimit(persistentLimitEnabledSetting.key, String(e.target.checked))} />
                            {limitError && <span role="alert">{props.t("common_error")} · {limitError}</span>}
                            {props.persistentLimitEnabled && (
                                <SettingsField>
                                    <props.LabelWithHint
                                        label={props.t(persistentLimitSetting.labelKey)}
                                        hintKey={persistentLimitSetting.labelKey}
                                    />
                                    <NumberField
                                        aria-label={props.t(persistentLimitSetting.labelKey)}
                                        disabled={limitSaving}
                                        value={persistentLimitDraft}
                                        onFocus={(e) => {
                                            e.target.select();
                                            invoke("focus_clipboard_window").catch(console.error);
                                        }}
                                        onChange={(e) => {
                                            const next = e.target.value;
                                            if (next === "") {
                                                setPersistentLimitDraft("");
                                                return;
                                            }
                                            if (!/^\d+$/.test(next)) return;
                                            setPersistentLimitDraft(next);
                                        }}
                                        onBlur={() => {
                                            commitPersistentLimit();
                                        }}
                                        onKeyDown={(e) => {
                                            if (e.key === 'Enter') {
                                                e.currentTarget.blur();
                                            }
                                        }}
                                    />
                                </SettingsField>
                            )}
                        </>
                    )}
                    <SettingsToggleField label={props.t("merge_duplicates")} helpLabel={helpLabel}
                        description={props.t("merge_duplicates_hint")} checked={props.deduplicate}
                        onChange={(e) => props.setDeduplicate(e.target.checked)} />
                    <div className="setting-item">
                        <div className="item-label-group">
                            <span className="item-label">{props.t(captureFilesSetting.labelKey)}</span>
                        </div>
                        <SettingsToggle checked={props.captureFiles}
                                onChange={(e) => props.setCaptureFiles(e.target.checked)} />
                    </div>
                    <SettingsToggleField label={props.t("capture_rich_text") || "捕获富文本"} helpLabel={helpLabel}
                        description={props.t("capture_rich_text_hint")} checked={props.captureRichText}
                        onChange={(e) => props.setCaptureRichText(e.target.checked)} />
                    <div className="setting-item">
                        <props.LabelWithHint
                            label={props.t('rich_text_snapshot_preview') || '富文本快照预览'}
                            hintKey="rich_text_snapshot_preview"
                        />
                        <SettingsToggle checked={props.richTextSnapshotPreview}
                                aria-label={props.t('rich_text_snapshot_preview')}
                                onChange={(e) => {
                                    const val = e.target.checked;
                                    props.setRichTextSnapshotPreview(val);
                                    props.saveAppSetting('rich_text_snapshot_preview', String(val));
                                }} />
                    </div>

                    {props.richTextSnapshotPreview && (
                        <div className="setting-item setting-item--detail">
                            <props.LabelWithHint
                                label={props.t('rich_text_snapshot_cache_limit')}
                                hintKey="rich_text_snapshot_cache_limit"
                            />
                            <NumberField
                                value={snapshotCacheLimitDraft}
                                aria-label={props.t('rich_text_snapshot_cache_limit')}
                                onFocus={(e) => e.target.select()}
                                onChange={(e) => {
                                    const next = e.target.value;
                                    if (next === "" || /^\d+$/.test(next)) {
                                        setSnapshotCacheLimitDraft(next);
                                    }
                                }}
                                onBlur={(e) => commitSnapshotCacheLimit(e.target.value)}
                                onKeyDown={(e) => {
                                    if (e.key === 'Enter') {
                                        commitSnapshotCacheLimit(e.currentTarget.value);
                                        e.currentTarget.blur();
                                    }
                                }}
                            />
                        </div>
                    )}


                    {shortcutRecorderSupported && <HotkeyRecorder t={props.t} labelKey="search_hotkey_label" hotkey={props.searchHotkey}
                        recording={props.isRecordingSearch} setRecording={props.setIsRecordingSearch}
                        onHotkeyChange={props.updateSearchHotkey} allowMiddleMouse={false} />}
                    {report?.native_wayland && !automaticPaste &&
                        <p className="settings-description">{props.t("wayland_manual_paste_hint")}</p>}
                    {automaticPaste && <>
                    <HotkeyRecorder t={props.t} labelKey="rich_paste_hotkey_label" hotkey={props.richPasteHotkey}
                        recording={props.isRecordingRich} setRecording={props.setIsRecordingRich}
                        onHotkeyChange={props.updateRichPasteHotkey} allowMiddleMouse={false} />
                    <SettingsToggleField label={props.t("delete_after_paste")} helpLabel={helpLabel}
                        description={undefined} checked={props.deleteAfterPaste} disabled={pasteToggleSaving}
                        onChange={(e) => { void savePasteToggle("delete_after_paste", e.target.checked); }} />
                    <SettingsToggleField label={props.t("move_to_top_after_paste")} helpLabel={helpLabel}
                        description={props.t("move_to_top_after_paste_hint")} checked={props.moveToTopAfterPaste} disabled={pasteToggleSaving}
                        onChange={(e) => { void savePasteToggle("move_to_top_after_paste", e.target.checked); }} />
                    <SettingsField>
                        <props.LabelWithHint
                            label={props.t('paste_method')}
                            hintKey="paste_method"
                        />
                        <ThemedSelect
                            ariaLabel={props.t('paste_method')}
                            options={pasteMethodOptions}
                            value={pasteMethod}
                            width="max(160px, 12em)"
                            onChange={applyPasteMethod}
                        />
                        {pasteMethodError && <span role="alert">{props.t('common_error')}</span>}
                    </SettingsField>
                    </>}
                    {sequentialPaste && <>
                    <SettingsToggleField label={props.t("sequential_paste_mode")} helpLabel={helpLabel}
                        description={props.t(waylandQueue ? "wayland_sequential_paste_hint" : "sequential_paste_mode_hint")} checked={props.sequentialMode}
                        disabled={modeSaving || queue.clearing || !getMainPageStamp()}
                        onChange={(e) => { void saveSequentialMode(e.target.checked); }} />
                    {modeFailed && <span role="alert">{props.t("common_error")}</span>}
                    {props.sequentialMode && queue.count > 0 && (
                        <div className="setting-item setting-item--detail">
                            <div className="item-label-group">
                                <span className="item-label">
                                    {props.t("sequential_paste_queue_count").replace("{count}", String(queue.count))}
                                </span>
                            </div>
                            <button type="button" className="btn-icon settings-action settings-action--compact"
                                disabled={!queue.canClear || modeSaving} onClick={() => void queue.clear()}>
                                {props.t("sequential_paste_clear_queue")}
                            </button>
                        </div>
                    )}
                    {props.sequentialMode && (queue.readFailed || queue.clearFailed) && (
                        <div className="setting-item setting-item--detail">
                            <span role="alert">{props.t(queue.readFailed ? "sequential_paste_queue_read_failed" : "sequential_paste_queue_clear_failed")}</span>
                            {queue.readFailed && <button type="button" className="btn-icon settings-action settings-action--compact"
                                onClick={queue.refresh}>{props.t("common_retry")}</button>}
                        </div>
                    )}

                    {props.sequentialMode && recordSequentialShortcut && (
                        <HotkeyRecorder t={props.t} labelKey="sequential_paste_hotkey_label" hotkey={props.sequentialHotkey}
                            recording={props.isRecordingSequential} setRecording={props.setIsRecordingSequential}
                            onHotkeyChange={props.updateSequentialHotkey} allowMiddleMouse={false} />
                    )}
                    {props.sequentialMode && !recordSequentialShortcut && (
                        <p className="settings-description">
                            {props.t("wayland_sequential_paste_launcher").replace("{command}", "dezirclip --paste-next")}
                        </p>
                    )}

                    </>}
                    {report?.native_wayland && !portalShortcuts && <p className="settings-description">
                        {props.t("wayland_main_shortcut_launchers").replace("{show}", "dezirclip --show").replace("{search}", "dezirclip --search")}
                    </p>}
                    {(pending || failed) && <p className="settings-description">
                        {props.t(pending ? "platform_capabilities_checking" : "platform_capabilities_unavailable")}
                    </p>}
                    {shortcutRecorderSupported && <>
                    <HotkeyListEditor t={props.t} labelKey="global_hotkey" hotkeys={props.mainHotkeys}
                        recording={props.isRecording} setRecording={props.setIsRecording}
                        allowMiddleMouse={desktopInteractions}
                        onAdd={props.addMainHotkey} onRemove={props.removeMainHotkey}
                        canRemove={item => !windows || !isWinVHotkey(item) || !props.registryWinVEnabled} />
                    {report?.native_wayland && props.mainHotkeys.some(key => /^(MouseMiddle|MButton)$/i.test(key.trim())) &&
                        <p className="settings-description">{props.t("wayland_middle_shortcut_unavailable")}</p>}

                    {windows && <SettingsToggleField label={props.t("use_win_v_shortcut")} helpLabel={helpLabel}
                        description={props.t("use_win_v_shortcut_hint")} checked={props.registryWinVEnabled}
                                disabled={registryWinVChanging}
                                onChange={async (e) => {
                                    if (registryWinVChanging) return;
                                    setRegistryWinVChanging(true);
                                    let rollbackToken: string | undefined;
                                    let explorerRestarted = false;
                                    const enabled = e.target.checked;
                                    const previousEnabled = props.registryWinVEnabled;
                                    const matchedWinV = props.mainHotkeys.find((item) => isWinVHotkey(item));
                                    const hasWinV = !!matchedWinV;
                                    props.setRegistryWinVEnabled(enabled);
                                    try {
                                        if (!enabled && matchedWinV) {
                                            const removed = await props.removeMainHotkey(matchedWinV);
                                            if (!removed) {
                                                props.setRegistryWinVEnabled(previousEnabled);
                                                setRegistryWinVChanging(false);
                                                return;
                                            }
                                        }

                                        await desktopSettings.save({ key: 'app.use_win_v_shortcut', value: String(enabled) }, captureSettingsAccess());
                                        const [changed, token] = await invoke<[boolean, string]>("begin_registry_win_v_change", { enable: enabled });
                                        rollbackToken = token;

                                        if (changed) {
                                            const confirmed = await ask(
                                                props.t('restart_explorer_confirm'),
                                                { title: props.t('restart_explorer_title'), kind: 'warning' }
                                            );
                                            if (confirmed) {
                                                await invoke("restart_explorer");
                                                explorerRestarted = true;
                                            } else {
                                                if (enabled && !hasWinV) {
                                                    await props.removeMainHotkey("Win+V");
                                                }
                                                if (!enabled && matchedWinV) {
                                                    await props.addMainHotkey(matchedWinV, { skipAvailabilityCheck: true });
                                                }
                                                await desktopSettings.save({ key: 'app.use_win_v_shortcut', value: String(previousEnabled) }, captureSettingsAccess());
                                                await invoke("finish_registry_win_v_change", { token: rollbackToken, rollback: true });
                                                rollbackToken = undefined;
                                                props.setRegistryWinVEnabled(previousEnabled);
                                            }
                                        }
                                        if (rollbackToken !== undefined) {
                                            // Explorer must release its system claim before MyGo can
                                            // acquire the same Windows shortcut. Keep the receipt until
                                            // registration succeeds so failures restore the original state.
                                            if (enabled && !hasWinV) {
                                                const added = await props.addMainHotkey("Win+V", { skipAvailabilityCheck: true });
                                                if (!added) throw new Error("Win+V registration was not completed");
                                            } else if (enabled) {
                                                await invoke("register_hotkey", { hotkey: props.mainHotkeys.join("\n") });
                                            }
                                            await invoke("finish_registry_win_v_change", { token: rollbackToken, rollback: false });
                                            rollbackToken = undefined;
                                            if (explorerRestarted) {
                                                setTimeout(async () => {
                                                    try {
                                                        await invoke("set_theme", {
                                                            theme: props.theme,
                                                            color_mode: props.colorMode,
                                                            show_app_border: props.appSettings["app.show_app_border"] !== "false"
                                                        });
                                                    } catch (e) {
                                                        console.error("Failed to restore theme:", e);
                                                    }
                                                }, 2500);
                                            }
                                        }
                                    } catch (err) {
                                        try {
                                            if (rollbackToken !== undefined) {
                                                await invoke("finish_registry_win_v_change", { token: rollbackToken, rollback: true });
                                                rollbackToken = undefined;
                                                if (explorerRestarted) await invoke("restart_explorer");
                                            }
                                        } catch (registryErr) {
                                            console.error("Rollback registry optimization failed:", registryErr);
                                        }
                                        try {
                                            if (enabled && !hasWinV) {
                                                await props.removeMainHotkey("Win+V");
                                            }
                                            if (!enabled && matchedWinV) {
                                                await props.addMainHotkey(matchedWinV, { skipAvailabilityCheck: true });
                                            }
                                        } catch (hotkeyErr) {
                                            console.error("Rollback Win+V hotkey failed:", hotkeyErr);
                                        }
                                        try {
                                            await desktopSettings.save({ key: 'app.use_win_v_shortcut', value: String(previousEnabled) }, captureSettingsAccess());
                                        } catch (saveErr) {
                                            console.error("Rollback save_setting failed:", saveErr);
                                        }
                                        props.setRegistryWinVEnabled(previousEnabled);
                                        console.error(err);
                                        message(props.t('error') + `: ${err}`, { kind: 'error' });
                                    } finally {
                                        setRegistryWinVChanging(false);
                                    }
                                }} />}
                    </>}
                </div>
            )}
        </div>
    );
};

export default ClipboardSettingsGroup;
