import { SettingsToggle } from "../SettingsFields";
import { SettingHelp } from "../SettingHelp";
import { useEffect, useState, useSyncExternalStore } from "react";
import { invoke } from "../../../../shared/lib/desktopInvoke";
import { emit } from "@tauri-apps/api/event";
import { usePrivacySession } from "../../../../shared/hooks/usePrivacySession";
import { usePlatformCapabilities } from "../../../../shared/hooks/usePlatformCapabilities";
import { getMainSettingsInstance, refreshPrivacyState, setPrivacySession } from "../../../../shared/lib/privacySession";
import { captureSettingsAccess } from "../../../../shared/desktop/settings";
import { createPrivacySessionShortcut } from "../../controller/privacySessionShortcut";
import "../../styles/privacy.css";
import HotkeyRecorder from "../HotkeyRecorder";
import { WaylandShortcutStatus } from "../WaylandShortcutStatus";

export function PrivacySessionSection({ t, appSettings }: {
  t: (key: string) => string; appSettings: Record<string, string>;
}) {
  const state = usePrivacySession();
  const { report, desktopInteractions, portalShortcuts } = usePlatformCapabilities();
  const [sessionError, setSessionError] = useState<string | null>(null);
  const savedHotkey = appSettings["app.privacy_session_hotkey"] || "";
  const [shortcut] = useState(() => createPrivacySessionShortcut(savedHotkey));
  const { hotkey, saving, failure } = useSyncExternalStore(shortcut.subscribe, shortcut.getSnapshot);
  const [recording, setRecording] = useState(false);
  const ready = state.phase === "ready";
  const disabled = !ready || state.pending || saving;
  const active = state.snapshot?.session.active === true && ready;
  const failureReason = failure === "PrivacyHotkeyBusy" ? t("privacy_hotkey_busy")
    : failure === "PrivacyHotkeyUnavailable" ? t("hotkey_unavailable") : failure;
  const error = failureReason === null ? sessionError : t("hotkey_register_failed") + failureReason;

  useEffect(() => shortcut.sync(savedHotkey), [savedHotkey, shortcut]);
  useEffect(() => () => shortcut.retire(), [shortcut]);


  const changeSession = async (enabled: boolean) => {
    if (disabled) return;
    setSessionError(null);
    shortcut.clearFailure();
    try { await setPrivacySession(enabled, null); }
    catch { setSessionError(t("privacy_action_failed")); }
  };
  const saveHotkey = async (value: string): Promise<boolean> => {
    if (disabled) return false;
    const host = getMainSettingsInstance();
    const access = captureSettingsAccess();
    if (!host || !access) return false;
    setSessionError(null);
    const isOriginalHost = () => getMainSettingsInstance() === host;
    return shortcut.save(value, {
      isCurrent: () => isOriginalHost() && access.isCurrent(),
      isOriginalHost,
      write: hotkey => invoke<string>("set_privacy_session_hotkey", { hotkey }),
      changed: () => { void emit("settings-changed").catch(console.error); },
    });
  };


  return <section className="privacy-session-section" aria-labelledby="privacy-session-heading">
    <div className="setting-item settings-section-title">
      <div className="item-label-group"><div className="settings-label-line">
        <label className="item-label" id="privacy-session-heading" htmlFor="privacy-session-enabled">{t("privacy_session_title")}</label>
        <SettingHelp label={t("privacy_session_title")}>{t("privacy_session_hint")}</SettingHelp>
      </div></div>
      <SettingsToggle id="privacy-session-enabled" aria-labelledby="privacy-session-heading" checked={active} disabled={disabled}
          onChange={event => { void changeSession(event.target.checked); }} />
    </div>
    {active && state.snapshot?.session.expires_at_ms !== null && state.snapshot?.session.expires_at_ms !== undefined
      && <p>{t("privacy_session_until")} {new Date(state.snapshot.session.expires_at_ms).toLocaleString()}</p>}
    {!ready && <div className="setting-item">
      <span className="settings-inline-note" role="status">{t(state.phase === "loading" ? "privacy_state_loading" : "privacy_state_unavailable")}</span>
      <button type="button" className="btn-icon settings-action" disabled={state.phase === "loading"}
        onClick={() => { void refreshPrivacyState(); }}>{t("privacy_retry")}</button>
    </div>}
    {(desktopInteractions || portalShortcuts) && <HotkeyRecorder t={t} labelKey="privacy_session_hotkey" hotkey={hotkey}
      recording={recording} setRecording={setRecording} disabled={disabled}
      description={t(portalShortcuts ? "wayland_privacy_session_hotkey_hint" : "privacy_session_hotkey_hint")}
      clearLabel={t("privacy_session_hotkey_clear")}
      onHotkeyChange={value => { void saveHotkey(value); }} onClear={() => { void saveHotkey(""); }} />}
    {portalShortcuts && <WaylandShortcutStatus t={t} chords={[hotkey]} />}
    {report?.native_wayland && !portalShortcuts && <p className="settings-description">
      {t("wayland_privacy_session_launcher").replace("{command}", "dezirclip --toggle-privacy")}
    </p>}

    {error && <p role="alert" className="privacy-action-error">{error}</p>}
  </section>;
}
