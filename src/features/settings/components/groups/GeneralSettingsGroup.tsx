import { createGeneralPreferences } from "../../controller/generalPreferences";
import { getMainSettingsInstance } from "../../../../shared/lib/privacySession";
import { arrowKeySelectionSetting } from "../../../../shared/protocol/settings";
import { SettingsField, SettingsToggle } from "../SettingsFields";
import { Button, Slider } from "@deziro/ui-react/controls";
import { useEffect, useState, useSyncExternalStore } from "react";
import type { ComponentType, ReactNode } from "react";
import { invoke } from "../../../../shared/lib/desktopInvoke";
import { desktopSettings, captureSettingsAccess } from "../../../../shared/desktop/settings";
import { SettingsSectionCard } from "../SettingsSectionCard";
import { usePlatformCapabilities } from "../../../../shared/hooks/usePlatformCapabilities";
import KeyboardPreviewSetting from "./KeyboardPreviewSetting";

interface LabelWithHintProps {
    label: string;
    hint?: string | ReactNode;
    hintKey: string;
}

interface GeneralSettingsGroupProps {
    t: (key: string) => string;
    collapsed: boolean;
    onToggle?: () => void;
    LabelWithHint: ComponentType<LabelWithHintProps>;
    autoStart: boolean;
    setAutoStart: (val: boolean) => void;
    silentStart: boolean;
    setSilentStart: (val: boolean) => void;
    hideTrayIcon: boolean;
    setHideTrayIcon: (val: boolean) => void;
    edgeDocking: boolean;
    setEdgeDocking: (val: boolean) => void;
    followMouse: boolean;
    setFollowMouse: (val: boolean) => void;
    disableWebviewGpu: boolean;
    setDisableWebviewGpu: (val: boolean) => void;
    idleDestroyEnabled: boolean;
    setIdleDestroyEnabled: (val: boolean) => void;
    idleDestroySeconds: number;
    setIdleDestroySeconds: (val: number) => void;
    soundEnabled: boolean;
    setSoundEnabled: (val: boolean) => void;
    soundVolume: number;
    pasteSoundEnabled: boolean;
    setPasteSoundEnabled: (val: boolean) => void;
    showSearchBox: boolean;
    setShowSearchBox: (val: boolean) => void;
    scrollTopButtonEnabled: boolean;
    setScrollTopButtonEnabled: (val: boolean) => void;
    emojiPanelEnabled: boolean;
    setEmojiPanelEnabled: (val: boolean) => void;
    tagManagerEnabled: boolean;
    setTagManagerEnabled: (val: boolean) => void;
    arrowKeySelection: boolean;
    saveAppSetting: (key: string, val: string) => void;
}

const GeneralSettingsGroup = ({
    t,
    collapsed,
    onToggle,
    LabelWithHint,
    autoStart,
    setAutoStart,
    silentStart,
    setSilentStart,
    hideTrayIcon,
    setHideTrayIcon,
    edgeDocking,
    setEdgeDocking,
    followMouse,
    setFollowMouse,
    disableWebviewGpu,
    setDisableWebviewGpu,
    idleDestroyEnabled,
    setIdleDestroyEnabled,
    idleDestroySeconds,
    setIdleDestroySeconds,
    soundEnabled,
    setSoundEnabled,
    soundVolume,
    pasteSoundEnabled,
    setPasteSoundEnabled,
    showSearchBox,
    setShowSearchBox,
    scrollTopButtonEnabled,
    setScrollTopButtonEnabled,
    emojiPanelEnabled,
    setEmojiPanelEnabled,
    tagManagerEnabled,
    setTagManagerEnabled,
    arrowKeySelection,
    saveAppSetting
}: GeneralSettingsGroupProps) => {
    const { report, desktopInteractions } = usePlatformCapabilities();
    const [quit, setQuit] = useState<"idle" | "pending" | "failed">("idle");
    const canDock = desktopInteractions || report?.window_interactions?.edge_docking?.availability.status === "available";
    const [preferences] = useState(() => createGeneralPreferences(idleDestroySeconds));
    const { activity, idleDraft: idleDestroyDraft } = useSyncExternalStore(preferences.subscribe, preferences.getSnapshot);
    const { login, tray, dock, idle, gpu, sound, follow, silent } = activity;
    useEffect(() => preferences.syncIdle(idleDestroySeconds), [preferences, idleDestroySeconds]);
    useEffect(() => () => preferences.retire(), [preferences]);

    const currentSettingsScope = () => {
        const host = getMainSettingsInstance();
        const access = captureSettingsAccess();
        return {
            access,
            isCurrent: () => getMainSettingsInstance() === host && (!access || access.isCurrent()),
        };
    };
    const changeGeneral = (key: Parameters<typeof preferences.toggle>[0], enabled: boolean, apply: (value: boolean) => void) => {
        const scope = currentSettingsScope();
        const commands = {
            autoStart: (value: boolean) => invoke<void>("toggle_autostart", { enabled: value }),
            hideTrayIcon: (value: boolean) => invoke<void>("set_tray_visible", { visible: !value }),
            edgeDocking: (value: boolean) => invoke<void>("set_edge_docking", { enabled: value }),
            followMouse: (value: boolean) => invoke<void>("set_follow_mouse", { enabled: value }),
            disableWebviewGpu: (value: boolean) => desktopSettings.save({ key: "app.disable_webview_gpu", value: String(value) }, scope.access),
            idleDestroyEnabled: (value: boolean) => invoke<void>("set_idle_destroy_enabled", { enabled: value }),
            soundEnabled: (value: boolean) => invoke<void>("set_sound_enabled", { enabled: value }),
            pasteSoundEnabled: (value: boolean) => desktopSettings.save({ key: "app.sound_paste_enabled", value: String(value) }, scope.access),
            silentStart: (value: boolean) => invoke<void>("set_silent_start", { enabled: value }),
        };
        void preferences.toggle(key, enabled, {
            isCurrent: scope.isCurrent,
            write: (setting, value) => commands[setting](value),
            readAutoStart: () => invoke<boolean>("is_autostart_enabled"),
            publish: (_, value) => apply(value),
        });
    };
    const commitSound = (enabled: boolean, pasteOnly: boolean) => {
        changeGeneral(pasteOnly ? "pasteSoundEnabled" : "soundEnabled", enabled,
            pasteOnly ? setPasteSoundEnabled : setSoundEnabled);
    };
    const commitIdleDestroy = (rawValue?: string) => {
        void preferences.commitIdle(rawValue ?? idleDestroyDraft, {
            isCurrent: currentSettingsScope().isCurrent,
            write: seconds => invoke<void>("set_idle_destroy_seconds", { seconds }),
            publish: setIdleDestroySeconds,
        });
    };

    return (
    <SettingsSectionCard title={t('general_settings')} collapsed={collapsed} onToggle={onToggle}>
                <div className="setting-item">
                    <div className="item-label-group">
                        <span className="item-label">{t('autostart')}</span>
                    </div>
                    <SettingsToggle aria-label={t("autostart")}
                            checked={autoStart}
                            disabled={login.saving}
                            onChange={(e) => changeGeneral("autoStart", e.target.checked, setAutoStart)} />
                    {login.error && <span role="alert">{t("common_error")} · {login.error}</span>}
                </div>

                <div className="setting-item">
                    <div className="item-label-group">
                        <span className="item-label">{t('hide_tray_icon')}</span>
                    </div>
                    <SettingsToggle checked={hideTrayIcon}
                            aria-label={t('hide_tray_icon')}
                            disabled={tray.saving}
                            onChange={(e) => changeGeneral("hideTrayIcon", e.target.checked, setHideTrayIcon)} />
                    {tray.error && <span role="alert">{tray.error}</span>}
                </div>

                {report?.native_wayland && <SettingsField>
                    <LabelWithHint label={t("wayland_background")} hintKey="wayland_background" />
                    <Button className="btn-icon settings-action" disabled={quit === "pending"} onClick={() => {
                        setQuit("pending");
                        void invoke<void>("quit_wayland_desktop").catch(() => setQuit("failed"));
                    }}>{t("wayland_quit")}</Button>
                    {quit === "failed" && <span role="alert">{t("wayland_quit_failed")}</span>}
                </SettingsField>}

                {report?.native_wayland && <>
                    <p className="settings-description">{t("wayland_startup_hint")}</p>
                    {!canDock && <p className="settings-description">{t("wayland_dock_unavailable")}</p>}
                    {!report.main_follow_mouse && <p className="settings-description">{t("wayland_follow_unavailable")}</p>}
                </>}
                {canDock && <div className="setting-item">
                    <LabelWithHint
                        label={t('edge_docking')}
                        hintKey="edge_docking"
                    />
                    <SettingsToggle checked={edgeDocking}
                            aria-label={t('edge_docking')}
                            disabled={dock.saving}
                            onChange={(e) => changeGeneral("edgeDocking", e.target.checked, setEdgeDocking)} />
                    {dock.error && <span role="alert">{dock.error}</span>}
                </div>}

                {(desktopInteractions || report?.main_follow_mouse === true) && <div className="setting-item">
                    <div className="item-label-group">
                        <span className="item-label">{t('follow_mouse')}</span>
                    </div>
                    <SettingsToggle checked={followMouse}
                            aria-label={t('follow_mouse')}
                            disabled={follow.saving}
                            onChange={(e) => changeGeneral("followMouse", e.target.checked, setFollowMouse)} />
                    {follow.error && <span role="alert">{t("common_error")} · {follow.error}</span>}
                </div>}
                <div className="setting-item">
                    <LabelWithHint
                        label={t('disable_webview_gpu')}
                        hintKey="disable_webview_gpu"
                    />
                    <SettingsToggle checked={disableWebviewGpu}
                            aria-label={t('disable_webview_gpu')}
                            disabled={gpu.saving}
                            onChange={(e) => changeGeneral("disableWebviewGpu", e.target.checked, setDisableWebviewGpu)} />
                    {gpu.error && <span role="alert">{t("common_error")} · {gpu.error}</span>}
                </div>

                <div className="setting-item">
                    <LabelWithHint
                        label={t('idle_destroy_enabled')}
                        hintKey="idle_destroy_enabled"
                    />
                    <SettingsToggle aria-label={t('idle_destroy_enabled')}
                            checked={idleDestroyEnabled}
                            disabled={idle.saving}
                            onChange={(e) => changeGeneral("idleDestroyEnabled", e.target.checked, setIdleDestroyEnabled)} />
                </div>
                {idle.error && <span role="alert">{t("common_error")} · {idle.error}</span>}
                {idleDestroyEnabled && (
                    <SettingsField detail>
                        <LabelWithHint
                            label={t('idle_destroy_seconds')}
                            hintKey="idle_destroy_seconds"
                        />
                        <input className="deziro-text-field numeric-input" type="text" inputMode="numeric" pattern="[0-9]*"
                            aria-label={t('idle_destroy_seconds')}
                            disabled={idle.saving}
                            value={idleDestroyDraft}
                            onFocus={event => event.currentTarget.select()}
                            onChange={(e) => preferences.editIdle(e.target.value)}
                            onBlur={(e) => commitIdleDestroy(e.target.value)}
                            onKeyDown={(e) => {
                                if (e.key === 'Enter') {
                                    e.currentTarget.blur();
                                }
                            }}
                        />
                    </SettingsField>
                )}

                <div className="setting-item">
                    <div className="item-label-group">
                        <span className="item-label">{t('sound_effects') || "Sound Effects"}</span>
                    </div>
                    <SettingsToggle checked={soundEnabled}
                            aria-label={t('sound_effects')}
                            disabled={sound.saving}
                            onChange={(e) => void commitSound(e.target.checked, false)} />
                    {sound.error && <span role="alert">{t("common_error")} · {sound.error}</span>}
                </div>
                {soundEnabled && (
                    <div className="setting-item setting-item--detail">
                        <div className="item-label-group" style={{ flex: 1 }}>
                            <span className="item-label">{t('sound_volume') || "Sound Volume"}</span>
                            <span className="item-desc">{soundVolume}%</span>
                        </div>
                        <Slider
                            min={0}
                            max={100}
                            step="1"
                            aria-label={t("sound_volume")}
                            aria-valuetext={`${soundVolume}%`}
                            value={soundVolume}
                            onChange={(e) => {
                                const volume = Number(e.target.value);
                                saveAppSetting("sound_volume", String(volume));
                            }}
                            style={{ width: '140px' }}
                        />
                    </div>
                )}
                {soundEnabled && (
                    <div className="setting-item setting-item--detail">
                        <div className="item-label-group">
                            <span className="item-label">{t('paste_sound') || "Paste Sound"}</span>
                        </div>
                        <SettingsToggle checked={pasteSoundEnabled}
                                aria-label={t('paste_sound')}
                                disabled={sound.saving}
                                onChange={(e) => void commitSound(e.target.checked, true)} />
                    </div>
                )}


                {desktopInteractions && <div className="setting-item">
                    <LabelWithHint
                        label={t('silent_start')}
                        hintKey="silent_start"
                    />
                    <SettingsToggle checked={silentStart}
                            aria-label={t('silent_start')}
                            disabled={silent.saving}
                            onChange={(e) => changeGeneral("silentStart", e.target.checked, setSilentStart)} />
                    {silent.error && <span role="alert">{silent.error}</span>}
                </div>}
                <div className="setting-item">
                    <LabelWithHint
                        label={t('show_search_box')}
                        hintKey="show_search_box"
                    />
                    <SettingsToggle aria-label={t('show_search_box')} checked={showSearchBox}
                            onChange={(e) => {
                                const enabled = e.target.checked;
                                setShowSearchBox(enabled);
                                saveAppSetting('show_search_box', String(enabled));
                            }} />
                </div>
                <div className="setting-item">
                    <LabelWithHint
                        label={t('scroll_top_button')}
                        hintKey="scroll_top_button"
                    />
                    <SettingsToggle aria-label={t('scroll_top_button')} checked={scrollTopButtonEnabled}
                            onChange={(e) => {
                                const enabled = e.target.checked;
                                setScrollTopButtonEnabled(enabled);
                                saveAppSetting('show_scroll_top_button', String(enabled));
                            }} />
                </div>
                <div className="setting-item">
                    <LabelWithHint
                        label={t('emoji_panel_enabled') || '表情包开关'}
                        hintKey="emoji_panel_enabled"
                    />
                    <SettingsToggle aria-label={t('emoji_panel_enabled') || '表情包开关'} checked={emojiPanelEnabled}
                            onChange={(e) => {
                                const enabled = e.target.checked;
                                setEmojiPanelEnabled(enabled);
                                saveAppSetting('emoji_panel_enabled', String(enabled));
                            }} />
                </div>
                <div className="setting-item">
                    <LabelWithHint
                        label={t('tag_manager_enabled') || '标签管理页开关'}
                        hintKey="tag_manager_enabled"
                    />
                    <SettingsToggle checked={tagManagerEnabled}
                            aria-label={t('tag_manager_enabled')}
                            onChange={(e) => {
                                const enabled = e.target.checked;
                                setTagManagerEnabled(enabled);
                                saveAppSetting('tag_manager_enabled', String(enabled));
                            }} />
                </div>
                <div className="setting-item">
                    <LabelWithHint
                        label={t(arrowKeySelectionSetting.labelKey)}
                        hintKey={arrowKeySelectionSetting.labelKey}
                    />
                    <SettingsToggle aria-label={t(arrowKeySelectionSetting.labelKey)} checked={arrowKeySelection}
                            onChange={(e) => {
                                const enabled = e.target.checked;
                                saveAppSetting(arrowKeySelectionSetting.key.slice("app.".length), String(enabled));
                            }} />
                </div>

                <KeyboardPreviewSetting t={t} arrowKeySelection={arrowKeySelection} />

                {report?.operating_system === "windows" && <div className="setting-item">
                    <LabelWithHint
                        label={t('restart_as_admin') || "Restart as Admin"}
                        hintKey="restart_as_admin"
                    />
                    <button
                        className="btn-icon settings-action"
                        onClick={() => {
                            void preferences.restart({
                                isCurrent: currentSettingsScope().isCurrent,
                                launch: () => invoke<void>("restart_as_admin"),
                                onError: err => {
                                    console.error("Failed to restart as admin:", err);
                                },
                            });
                        }}
                    >
                        {t('restart') || "Restart"}
                    </button>
                </div>}
    </SettingsSectionCard>
    );
};

export default GeneralSettingsGroup;
