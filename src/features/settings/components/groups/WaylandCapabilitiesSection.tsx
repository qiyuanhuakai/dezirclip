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
  return <section className="wayland-capabilities" role="status">
    <strong>{t(failed ? "platform_capabilities_unavailable" : "wayland_support_title")}</strong>
    {report?.native_wayland && <>
      <dl>
        <dt>{t("wayland_clipboard_backend")}</dt>
        <dd>{backend ? `${backend.protocol} v${backend.bound_version}` : t("wayland_protocol_unavailable")}</dd>
        <dt>{t("wayland_read_write")}</dt>
        <dd>{t(clipboardAccess)}</dd>
        <dt>{t("wayland_source_identity")}</dt><dd>{t("wayland_source_unavailable")}</dd>
      </dl>
      {(canWrite || foregroundClipboard) && <p>{t("wayland_manual_paste_hint")}</p>}
      {report.window_interactions?.screenshot.availability.status === "available" && <p>{t("wayland_portal_scope")}</p>}
    </>}
  </section>;
}
