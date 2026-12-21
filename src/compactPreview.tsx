import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { ThemeRoot } from "@deziro/ui-react/theme";
import CompactPreviewWindow from "./features/clipboard/components/CompactPreviewWindow";
import { useScopedFloatingAppearance } from "./shared/hooks/useScopedFloatingAppearance";
import { installPrivacyNativeCopyGuard } from "./shared/lib/privacyNativeCopy";
import "./styles/privacy-native-copy.css";
import "./styles/floating-window-material.css";
import "./styles/desktop-toolbar.css";
import "./features/clipboard/components/compact-preview-scoped.css";

function ScopedCompactPreview() {
  const { recipe, style, diffuse, overrides, windows11, wayland, ready } = useScopedFloatingAppearance();
  return (
    <div className="scoped-floating-document compact-preview-document" data-diffuse={diffuse || undefined} data-windows11={windows11 || undefined} data-wayland={wayland || undefined} style={style}>
      <ThemeRoot theme={recipe} className="scoped-floating-theme compact-preview-theme desktop-toolbar-theme"
        density={overrides.compact ? "compact" : "comfortable"} surfaceOpacity={overrides.surfaceOpacity}>
        <CompactPreviewWindow appearanceReady={ready} />
      </ThemeRoot>
    </div>
  );
}

installPrivacyNativeCopyGuard();
createRoot(document.getElementById("root")!).render(<StrictMode><ScopedCompactPreview /></StrictMode>);
