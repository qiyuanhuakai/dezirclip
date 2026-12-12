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

// Restore the user's stylesheet after the selected view loads its layout.
const windowKind = new URLSearchParams(window.location.search).get("window");
const imports = loadWindow(windowKind);
const WindowContent = lazy(async () => {
  const windowContent = await imports;
  restoreImportedThemeOrder();
  return windowContent;
});

// The entry stylesheet supplies the built-in palette before React renders.
applyBootAppearance(!windowKind);
if (!windowKind && document.body.classList.contains("theme-custom")) {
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
