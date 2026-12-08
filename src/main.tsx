import React, { Suspense, lazy } from "react";
import ReactDOM from "react-dom/client";
import "./index.css";
import { applyBootAppearance } from "./shared/lib/themeRuntime";
import { restoreImportedThemeOrder } from "./shared/lib/themeStylesheet";
import { installPrivacyNativeCopyGuard } from "./shared/lib/privacyNativeCopy";
import { loadLegacyHistoryStyles } from "./features/clipboard/hooks/useLegacyHistoryStyles";

function loadWindow(windowKind: string | null) {
  switch (windowKind) {
    case "compact-preview": return import("./features/clipboard/components/LegacyCompactPreviewWindow");
    case "quick-paste": return import("./features/clipboard/components/LegacyQuickPasteWindow");
    case "region-select": return import("./features/clipboard/components/LegacyRegionSelectWindow");
    default: return import("./App");
  }
}

// Start the selected view's stylesheet requests before the boot theme CSS.
const windowKind = new URLSearchParams(window.location.search).get("window");
const imports = loadWindow(windowKind);
const WindowContent = lazy(async () => {
  const windowContent = await imports;
  restoreImportedThemeOrder();
  return windowContent;
});

// Apply the saved theme and mode before React renders. The Tauri main shell
// can paint immediately while compatibility widget styles load in parallel.
applyBootAppearance(!windowKind && import.meta.env.MODE !== "mygo");
if (!windowKind && (import.meta.env.MODE === "mygo" || document.body.classList.contains("theme-custom"))) {
  void loadLegacyHistoryStyles();
}
installPrivacyNativeCopyGuard();

ReactDOM.createRoot(document.getElementById("root") as HTMLElement).render(
  <React.StrictMode>
    <Suspense fallback={null}>
      <WindowContent />
    </Suspense>
  </React.StrictMode>,
);
