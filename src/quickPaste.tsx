import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { ThemeRoot } from "@deziro/ui-react/theme";
import QuickPasteWindow from "./features/clipboard/components/QuickPasteWindow";
import { useScopedFloatingAppearance } from "./shared/hooks/useScopedFloatingAppearance";
import { installPrivacyNativeCopyGuard } from "./shared/lib/privacyNativeCopy";
import "./styles/privacy-native-copy.css";
import "./styles/floating-window-material.css";
import "./features/clipboard/components/quick-paste-scoped.css";

function ScopedQuickPaste() {
  const { recipe, style, diffuse, overrides, windows11, ready, setRingLayout } = useScopedFloatingAppearance();
  return (
    <div className="scoped-floating-document quick-paste-document" data-diffuse={diffuse || undefined} data-windows11={windows11 || undefined} style={style}>
      <ThemeRoot theme={recipe} className="scoped-floating-theme quick-paste-theme"
        density={overrides.compact ? "compact" : "comfortable"} surfaceOpacity={overrides.surfaceOpacity}>
        <QuickPasteWindow appearanceReady={ready} scoped setRingLayout={setRingLayout} />
      </ThemeRoot>
    </div>
  );
}

installPrivacyNativeCopyGuard();
createRoot(document.getElementById("root")!).render(<StrictMode><ScopedQuickPaste /></StrictMode>);
