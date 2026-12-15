import type { useGnomeClipboard } from "../../clipboard/hooks/useGnomeClipboard";
import type { CSSProperties } from "react";
import { Button } from "@deziro/ui-react/controls";
import { StatusActions } from "@deziro/ui-react/patterns";
import { PrivacyStatusBanner } from "../../../shared/components/PrivacyStatusBanner";
import { quoteFamily } from "../../../shared/lib/appearanceRuntime";
import { isBuiltinTheme } from "../../../shared/lib/themePackage";
import "../../../styles/main-status-bars.css";

interface MainStatusBarsProps {
  t: (key: string) => string;
  theme: string;
  mode?: "light" | "dark";
  fontMain: string;
  surfaceOpacity: number;
  sourcePaused?: boolean;
  clipboardImport?: {
    notice: string;
    disabled: boolean;
    onSave: () => void;
    gnomeClipboard: ReturnType<typeof useGnomeClipboard>;
  };
}

export default function MainStatusBars({ t, theme, mode, fontMain, surfaceOpacity, sourcePaused, clipboardImport }: MainStatusBarsProps) {
  const scoped = mode !== undefined && isBuiltinTheme(theme);
  const label = clipboardImport ? t("wayland_import_clipboard") : "";

  const hint = clipboardImport ? t("wayland_import_clipboard_hint") : undefined;

  const setup = clipboardImport?.gnomeClipboard;
  const enable = setup && <Button title={setup.hint} disabled={setup.busy} onClick={setup.start}>{setup.shortcut}</Button>;

  if (!scoped) {
    return <>
      <PrivacyStatusBanner t={t} />
      {sourcePaused && <div className="clipboard-import-bar" role="status">{t("source_filters_paused")}</div>}
      {clipboardImport && <div className="clipboard-import-bar">
        <button type="button" className="btn-icon" title={hint} disabled={clipboardImport.disabled} onClick={clipboardImport.onSave}>
          {label}
        </button>
        {enable}
        <span role="status">{clipboardImport.notice}</span>
      </div>}
    </>;
  }

  const style = {
    "--main-status-font-override": fontMain.trim() ? quoteFamily(fontMain) : undefined,
    "--main-status-layer-scale": Number.isFinite(surfaceOpacity)
      ? Math.min(100, Math.max(0, surfaceOpacity)) / 65 : undefined,
  } as CSSProperties;
  return <div className="main-status-bars" data-status-theme={theme} data-mode={mode}
    data-action-theme={theme} data-action-mode={mode} style={style}>
    <PrivacyStatusBanner t={t} scoped />
    {sourcePaused && <StatusActions variant="message" className="main-clipboard-import" status={t("source_filters_paused")} />}
    {clipboardImport && <StatusActions variant="message" className="main-clipboard-import" status={clipboardImport.notice}
      leading={<>
        <Button title={hint} disabled={clipboardImport.disabled} onClick={clipboardImport.onSave}>{label}</Button>
        {enable}
      </>} />}
  </div>;
}
