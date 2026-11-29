import type { ReactNode } from "react";
import { usePlatformCapabilities } from "../../../shared/hooks/usePlatformCapabilities";
import "@deziro/ui-react/styles/components/wayland.css";

export default function NativeFeatureBoundary({ t, children, available = false }: { t: (key: string) => string; children: ReactNode; available?: boolean }) {
  const { desktopInteractions, pending, failed } = usePlatformCapabilities();
  const enabled = desktopInteractions || available;
  return <>
    {!enabled && <p className="native-feature-reason">{t(pending ? "platform_capabilities_checking" : failed ? "platform_capabilities_unavailable" : "wayland_interaction_unavailable")}</p>}
    <fieldset className="native-feature-boundary" disabled={!enabled} inert={!enabled}>
      {children}
    </fieldset>
  </>;
}
