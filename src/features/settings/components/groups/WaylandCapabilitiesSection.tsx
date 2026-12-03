import { usePlatformCapabilities } from "../../../../shared/hooks/usePlatformCapabilities";
import "@deziro/ui-react/styles/components/wayland.css";

export default function WaylandCapabilitiesSection({ t }: { t: (key: string) => string }) {
  const { report, failed, foregroundClipboard } = usePlatformCapabilities();
  if (!report?.native_wayland && !failed) return null;
  const backend = report?.wayland?.connection;
  const canWrite = report?.write.availability.status === "available";
  const clipboardAccess = canWrite && report?.read.availability.status === "available"
    ? "wayland_data_control_access"
    : foregroundClipboard ? "wayland_foreground_access" : "wayland_unavailable";
  const clipboardReason = report?.read.availability.reason;
  const clipboardNote = clipboardReason === "extension_unavailable" ? "wayland_data_control_missing"
    : clipboardReason === "permission_denied" ? "wayland_data_control_denied"
    : clipboardReason === "disabled_by_configuration" ? "wayland_data_control_disabled" : null;
  const inputAdapterMissing = report?.auto_paste.availability.reason === "adapter_unavailable";
  const screenshotRequestable = report?.window_interactions?.screenshot_requestable ||
    report?.window_interactions?.screenshot.availability.status === "available";
  return <section className="wayland-capabilities" role="status">
    <strong>{t(failed ? "platform_capabilities_unavailable" : "wayland_support_title")}</strong>
    {report?.native_wayland && <>
      <dl>
        {backend && <>
          <dt>{t("wayland_clipboard_backend")}</dt>
          <dd>{`${backend.protocol} v${backend.bound_version}`}</dd>
        </>}
        <dt>{t("wayland_read_write")}</dt>
        <dd>{t(clipboardAccess)}</dd>
        {report.resolve_source.availability.reason === "protocol_limit" && <>
          <dt>{t("wayland_source_identity")}</dt>
          <dd>{t("wayland_source_unavailable")}</dd>
        </>}
      </dl>
      {clipboardNote && <p>{t(clipboardNote)}</p>}
      {inputAdapterMissing && <p>{t("wayland_remote_desktop_not_integrated")}</p>}
      {screenshotRequestable && <p>{t("wayland_portal_scope")}</p>}
    </>}
  </section>;
}
