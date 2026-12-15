import { Button } from "@deziro/ui-react/controls";
import { GnomeClipboardContext } from "../../../clipboard/hooks/useGnomeClipboard";
import PasteSettings from "../PasteSettings";
import { createClipboardModes } from "../../controller/clipboardModes";
import { createClipboardLimits } from "../../controller/clipboardLimits";
import { captureFilesSetting, persistentLimitEnabledSetting, persistentLimitSetting } from "../../../../shared/protocol/settings";
import { SettingsField, SettingsToggle, SettingsToggleField } from "../SettingsFields";
import { usePlatformCapabilities } from "../../../../shared/hooks/usePlatformCapabilities";
import { useContext, useEffect, useState, useSyncExternalStore } from "react";
import { createWinVChange } from "../../controller/winVChange";
import type { ComponentType, CSSProperties, ReactNode } from "react";
import { invoke } from "../../../../shared/lib/desktopInvoke";
import { getMainPageStamp, getMainSettingsInstance, subscribePrivacyInvalidation } from "../../../../shared/lib/privacySession";
import { usePasteQueue } from "../../hooks/usePasteQueue";
import { desktopSettings, captureSettingsAccess } from "../../../../shared/desktop/settings";
import { ask, message } from "../../../../shared/desktop/dialog";
import { SettingsSectionCard } from "../SettingsSectionCard";
import { setRichTextSnapshotCacheLimit as applySnapshotCacheLimit } from "../../../../shared/lib/richTextSnapshot";
import HotkeyListEditor from "../HotkeyListEditor";
import HotkeyRecorder from "../HotkeyRecorder";
import { WaylandShortcutStatus } from "../WaylandShortcutStatus";
import type { SettingsPanelProps } from "../SettingsPanel.types";

interface LabelWithHintProps {
    label: string;
    hint?: string | ReactNode;
    hintKey: string;
    labelStyle?: CSSProperties;
}

interface ClipboardSettingsGroupProps {
    t: (key: string) => string;
    collapsed: boolean;
    onToggle?: () => void;
    LabelWithHint: ComponentType<LabelWithHintProps>;
    persistent: boolean;
    persistentLimitEnabled: boolean;
    setPersistentLimitEnabled: (val: boolean) => void;
    persistentLimit: number;
    setPersistentLimit: (val: number) => void;
    saveAppSetting: (key: string, val: string) => void | Promise<boolean | void>;
    deduplicate: boolean;
    captureFiles: boolean;
    captureRichText: boolean;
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

function captureClipboardSettingsScope() {
    const host = getMainSettingsInstance();
    const access = captureSettingsAccess();
    if (!host || !access) return null;
    const onOriginalHost = () => getMainSettingsInstance() === host;
    return { access, onOriginalHost, isCurrent: () => access.isCurrent() && onOriginalHost() };
}

const ClipboardSettingsGroup = (props: ClipboardSettingsGroupProps) => {
    const gnome = useContext(GnomeClipboardContext);
    const { report, desktopInteractions, portalShortcuts, pending, failed } = usePlatformCapabilities();
    const shortcutRecorderSupported = desktopInteractions || portalShortcuts;
    const windows = report?.operating_system === "windows";
    const automaticPaste = report?.auto_paste?.availability.status === "available";
    const waylandQueue = report?.native_wayland === true;
    const sequentialPaste = automaticPaste || waylandQueue;
    const recordSequentialShortcut = automaticPaste || (waylandQueue && portalShortcuts);
    const queue = usePasteQueue(sequentialPaste && props.sequentialMode && props.visible && !props.collapsed);
    const [clipboardModes] = useState(createClipboardModes);
    const modes = useSyncExternalStore(clipboardModes.subscribe, clipboardModes.getSnapshot);
    const { persistentLimit, persistentLimitEnabled, richTextSnapshotCacheLimit } = props;
    const [clipboardLimits] = useState(() => createClipboardLimits({
        persistentLimit, persistentLimitEnabled, cacheLimit: richTextSnapshotCacheLimit,
    }));
    const limits = useSyncExternalStore(clipboardLimits.subscribe, clipboardLimits.getSnapshot);
    useEffect(() => {
        clipboardLimits.sync({ persistentLimit, persistentLimitEnabled, cacheLimit: richTextSnapshotCacheLimit });
    }, [clipboardLimits, persistentLimit, persistentLimitEnabled, richTextSnapshotCacheLimit]);
    const modeSaving = modes.sequential === "saving";
    const modeFailed = modes.sequential === "failed";
    useEffect(() => {
        const retire = () => {
            clipboardModes.retire();
            clipboardLimits.retire();
        };
        const unsubscribe = subscribePrivacyInvalidation(scope => { if (scope === "all") retire(); });
        return () => {
            unsubscribe();
            retire();
        };
    }, [clipboardModes, clipboardLimits]);
    const saveSequentialMode = (enabled: boolean) => {
        const stamp = getMainPageStamp();
        if (!stamp) return;
        void clipboardModes.setSequential(enabled, {
            isCurrent() {
                const current = getMainPageStamp();
                return current?.instanceId === stamp.instanceId && current.epoch === stamp.epoch &&
                    getMainSettingsInstance() === stamp.instanceId;
            },
            write: value => invoke<void>("set_sequential_mode_owned", {
                enabled: value, expectedHostInstanceId: stamp.instanceId, expectedEpoch: stamp.epoch,
            }),
            publish: props.setSequentialModeState,
            hasShortcutConflict: () => recordSequentialShortcut && props.checkHotkeyConflict(props.sequentialHotkey, "sequential"),
            clearShortcut: () => { void props.updateSequentialHotkey(""); },
        });
    };
    const helpLabel = props.t("settings_help");
    const pasteToggleSaving = modes.pasteBehavior === "saving";
    const savePasteToggle = (key: "delete_after_paste" | "move_to_top_after_paste", enabled: boolean) => {
        const scope = captureClipboardSettingsScope();
        if (!scope) return;
        void clipboardModes.setPasteBehavior(key, enabled, {
            isCurrent: scope.isCurrent,
            write: (setting, value) => props.saveAppSetting(setting, String(value)),
            publish(setting, value) {
                const setter = setting === "delete_after_paste" ? props.setDeleteAfterPaste : props.setMoveToTopAfterPaste;
                setter(value);
            },
        });
    };
    const pasteMethodError = modes.method === "failed";
    const applyPasteMethod = (value: string) => {
        const scope = captureClipboardSettingsScope();
        if (!scope) return;
        const key = "app.paste_method";
        void clipboardModes.setPasteMethod(value, {
            isCurrent: scope.isCurrent,
            write: next => desktopSettings.save({ key, value: next }, scope.access),
            publish: props.setPasteMethod,
            report: error => console.error("Failed to change paste method:", error),
        });
    };
    const [winV] = useState(createWinVChange);
    const registryWinVChanging = useSyncExternalStore(winV.subscribe, winV.isBusy);
    const changeRegistryWinV = async (enabled: boolean) => {
        const access = captureSettingsAccess();
        const host = getMainSettingsInstance();
        if (!access || !host) return;
        const isCurrent = () => access.isCurrent() && getMainSettingsInstance() === host;
        const onOriginalHost = async <T,>(effect: () => Promise<T>) => {
            if (getMainSettingsInstance() !== host) throw new Error("Win+V settings Host changed");
            return effect();
        };
        const outcome = await winV.change({
            enabled,
            previousEnabled: props.registryWinVEnabled,
            hotkeys: props.mainHotkeys,
            matchedBinding: props.mainHotkeys.find(isWinVHotkey),
        }, {
            isCurrent,
            display: props.setRegistryWinVEnabled,
            save: next => onOriginalHost(() =>
                desktopSettings.save({ key: "app.use_win_v_shortcut", value: String(next) }, access)),
            begin: next => invoke<[boolean, string]>("begin_registry_win_v_change", { enable: next }),
            finish: (token, rollback) => invoke<void>("finish_registry_win_v_change", { token, rollback }),
            confirmRestart: () => ask(props.t("restart_explorer_confirm"), {
                title: props.t("restart_explorer_title"), kind: "warning",
            }),
            restartExplorer: () => invoke<void>("restart_explorer"),
            addBinding: binding => onOriginalHost(() => props.addMainHotkey(binding, { skipAvailabilityCheck: true })),
            removeBinding: binding => onOriginalHost(() => props.removeMainHotkey(binding)),
            registerBindings: bindings => onOriginalHost(() =>
                invoke<void>("register_hotkey", { hotkey: bindings.join("\n") })),
        });
        if (outcome?.status === "failed") {
            console.error("Win+V setting change failed", ...outcome.errors);
            if (isCurrent()) void message(props.t("error") + `: ${outcome.errors[0]}`, { kind: "error" });
        }
        if (outcome?.status === "applied" && outcome.restarted) {
            setTimeout(() => {
                if (getMainSettingsInstance() !== host) return;
                void invoke("set_theme", {
                    theme: props.theme, color_mode: props.colorMode,
                    show_app_border: props.appSettings["app.show_app_border"] !== "false",
                }).catch(error => console.error("Failed to restore theme:", error));
            }, 2500);
        }
    };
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

    const commitSnapshotCacheLimit = (raw: string) => {
        const scope = captureClipboardSettingsScope();
        if (!scope) return;
        void clipboardLimits.commitCache(raw, {
            isCurrent: scope.isCurrent,
            save: value => props.saveAppSetting("rich_text_snapshot_cache_limit", String(value)),
            read: async () => (await desktopSettings.read())["app.rich_text_snapshot_cache_limit"],
            apply(value) {
                props.setRichTextSnapshotCacheLimit(value);
                applySnapshotCacheLimit(value);
            },
        });
    };
    const savePersistentLimit = (enabled?: boolean) => {
        const scope = captureClipboardSettingsScope();
        if (!scope) return;
        const ports: Parameters<typeof clipboardLimits.togglePersistent>[1] = {
            isCurrent: scope.isCurrent,
            save: (key, value) => desktopSettings.save({ key, value }, scope.access),
            publish(change) {
                if ("enabled" in change) props.setPersistentLimitEnabled(change.enabled);
                else props.setPersistentLimit(change.limit);
            },
        };
        if (enabled === undefined) void clipboardLimits.commitPersistent(ports);
        else void clipboardLimits.togglePersistent(enabled, ports);
    };

    return (
        <SettingsSectionCard title={props.t("clipboard_settings")} collapsed={props.collapsed} onToggle={props.onToggle}>
            {gnome && <SettingsField stacked>
                <div className="settings-range-header">
                    <span className="item-label">{props.t("wayland_gnome_title")}</span>
                    <Button className="btn-icon settings-action" disabled={gnome.busy} onClick={gnome.change}>{gnome.label}</Button>
                </div>
                <p className="settings-description" role="status">{gnome.hint}</p>
            </SettingsField>}
            <SettingsToggleField label={props.t("persistent_storage")} helpLabel={helpLabel}
                description={props.t("persistent_storage_hint")} checked={props.persistent}
                onChange={(e) => props.saveAppSetting("persistent", String(e.target.checked))} />
            {props.persistent && (
                <>
                    <SettingsToggleField label={props.t(persistentLimitEnabledSetting.labelKey)} helpLabel={helpLabel}
                        description={props.t("persistent_limit_enabled_hint")} checked={props.persistentLimitEnabled}
                        disabled={limits.persistentSaving}
                        onChange={(e) => savePersistentLimit(e.target.checked)} />
                    {limits.persistentError && <span role="alert">{props.t("common_error")} · {limits.persistentError}</span>}
                    {props.persistentLimitEnabled && (
                        <SettingsField>
                            <props.LabelWithHint
                                label={props.t(persistentLimitSetting.labelKey)}
                                hintKey={persistentLimitSetting.labelKey}
                            />
                            <input className="deziro-text-field numeric-input" type="text" inputMode="numeric" pattern="[0-9]*"
                                aria-label={props.t(persistentLimitSetting.labelKey)}
                                disabled={limits.persistentSaving}
                                value={limits.persistentDraft}
                                onFocus={event => event.currentTarget.select()}
                                onChange={(e) => clipboardLimits.editPersistent(e.target.value)}
                                onBlur={() => savePersistentLimit()}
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
                onChange={(e) => props.saveAppSetting("deduplicate", String(e.target.checked))} />
            <div className="setting-item">
                <div className="item-label-group">
                    <span className="item-label">{props.t(captureFilesSetting.labelKey)}</span>
                </div>
                <SettingsToggle aria-label={props.t(captureFilesSetting.labelKey)} checked={props.captureFiles}
                        onChange={(e) => props.saveAppSetting(captureFilesSetting.key.slice("app.".length), String(e.target.checked))} />
            </div>
            <SettingsToggleField label={props.t("capture_rich_text") || "捕获富文本"} helpLabel={helpLabel}
                description={props.t("capture_rich_text_hint")} checked={props.captureRichText}
                onChange={(e) => props.saveAppSetting("capture_rich_text", String(e.target.checked))} />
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
                    <input className="deziro-text-field numeric-input" type="text" inputMode="numeric" pattern="[0-9]*"
                        value={limits.cacheDraft}
                        disabled={limits.cacheSaving}
                        aria-label={props.t('rich_text_snapshot_cache_limit')}
                        onFocus={(e) => e.target.select()}
                        onChange={(e) => clipboardLimits.editCache(e.target.value)}
                        onBlur={(e) => commitSnapshotCacheLimit(e.target.value)}
                        onKeyDown={(e) => {
                            if (e.key === 'Enter') {
                                e.currentTarget.blur();
                            }
                        }}
                    />
                </div>
            )}


            {shortcutRecorderSupported && <HotkeyRecorder t={props.t} labelKey="search_hotkey_label" hotkey={props.searchHotkey}
                recording={props.isRecordingSearch} setRecording={props.setIsRecordingSearch}
                onHotkeyChange={props.updateSearchHotkey} allowMiddleMouse={false} />}
            {portalShortcuts && <WaylandShortcutStatus t={props.t} chords={[props.searchHotkey]} />}
            {report?.native_wayland && !automaticPaste && <>
                <p className="settings-description">{props.t("wayland_manual_paste_hint")}</p>
                <p className="settings-description">{props.t("wayland_paste_limits")}</p>
            </>}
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
            </>}
            <PasteSettings t={props.t} value={props.pasteMethod} busy={modes.method === "saving"}
                save={applyPasteMethod} />
            {pasteMethodError && <span role="alert">{props.t('common_error')}</span>}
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
            {props.sequentialMode && portalShortcuts && recordSequentialShortcut && <WaylandShortcutStatus t={props.t} chords={[props.sequentialHotkey]} />}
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
            {portalShortcuts && <WaylandShortcutStatus t={props.t} chords={props.mainHotkeys} />}
            {report?.native_wayland && props.mainHotkeys.some(key => /^(MouseMiddle|MButton)$/i.test(key.trim())) &&
                <p className="settings-description">{props.t("wayland_middle_shortcut_unavailable")}</p>}

            {windows && <SettingsToggleField label={props.t("use_win_v_shortcut")} helpLabel={helpLabel}
                description={props.t("use_win_v_shortcut_hint")} checked={props.registryWinVEnabled}
                        disabled={registryWinVChanging}
                        onChange={e => void changeRegistryWinV(e.target.checked)} />}
            </>}
        </SettingsSectionCard>
    );
};

export default ClipboardSettingsGroup;
