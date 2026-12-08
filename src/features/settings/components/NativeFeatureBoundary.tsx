import type { ReactNode } from "react";
import { usePlatformCapabilities } from "../../../shared/hooks/usePlatformCapabilities";
import "@deziro/ui-react/styles/capability-status.css";

export default function NativeFeatureBoundary({ t, children, available = false }: { t: (key: string) => string; children: ReactNode; available?: boolean }) {
  const { desktopInteractions, pending, failed } = usePlatformCapabilities();
  const enabled = desktopInteractions || available;
  return <>
    {!enabled && <p className="native-feature-reason" data-deziro-capability-reason="">{t(pending ? "platform_capabilities_checking" : failed ? "platform_capabilities_unavailable" : "wayland_interaction_unavailable")}</p>}
    <fieldset className="native-feature-boundary" data-deziro-capability-boundary="" disabled={!enabled} inert={!enabled}>
      {children}
    </fieldset>
  </>;
}
