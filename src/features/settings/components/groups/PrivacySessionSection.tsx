import { SettingsToggle } from "@deziro/ui-react/components/SettingsToggle";
import { SettingHelp } from "../SettingHelp";
import { useEffect, useState } from "react";
import { invoke } from "../../../../shared/lib/desktopInvoke";
import { emit } from "@tauri-apps/api/event";
import { usePrivacySession } from "../../../../shared/hooks/usePrivacySession";
import { usePlatformCapabilities } from "../../../../shared/hooks/usePlatformCapabilities";
import { refreshPrivacyState, setPrivacySession } from "../../../../shared/lib/privacySession";
import "@deziro/ui-react/styles/components/privacy.css";
import HotkeyRecorder from "../HotkeyRecorder";

export function PrivacySessionSection({ t, appSettings }: {
  t: (key: string) => string; appSettings: Record<string, string>;
}) {
  const state = usePrivacySession();
  const { report, desktopInteractions, portalShortcuts } = usePlatformCapabilities();
  const [error, setError] = useState<string | null>(null);
  const [savingHotkey, setSavingHotkey] = useState(false);
  const [hotkey, setHotkey] = useState(appSettings["app.privacy_session_hotkey"] || "");
  const [recording, setRecording] = useState(false);
  const ready = state.phase === "ready";
  const disabled = !ready || state.pending || savingHotkey;
  const active = state.snapshot?.session.active === true && ready;

  useEffect(() => { setHotkey(appSettings["app.privacy_session_hotkey"] || ""); }, [appSettings["app.privacy_session_hotkey"]]);


  const changeSession = async (enabled: boolean) => {
    if (disabled) return;
    setError(null);
    try { await setPrivacySession(enabled, null); }
    catch { setError(t("privacy_action_failed")); }
  };
  const saveHotkey = async (value: string): Promise<boolean> => {
    if (disabled) return false;
    setError(null);
    setSavingHotkey(true);
    try {
      const persisted = await invoke<string>("set_privacy_session_hotkey", { hotkey: value });
      setHotkey(persisted);
      void emit("settings-changed").catch(console.error);
      return true;
    }
    catch (failure) {
      const detail = failure instanceof Error ? failure.message : String(failure ?? t("hotkey_unavailable"));
      const reason = detail === "PrivacyHotkeyBusy" ? t("privacy_hotkey_busy")
        : detail === "PrivacyHotkeyUnavailable" ? t("hotkey_unavailable") : detail;
      setError(t("hotkey_register_failed") + reason);
      return false;
    }
    finally { setSavingHotkey(false); }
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
    {report?.native_wayland && !portalShortcuts && <p className="settings-description">
      {t("wayland_privacy_session_launcher").replace("{command}", "dezirclip --toggle-privacy")}
    </p>}

    {error && <p role="alert" className="privacy-action-error">{error}</p>}
  </section>;
}
