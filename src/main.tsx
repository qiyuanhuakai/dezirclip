import React, { Suspense, lazy } from "react";
import ReactDOM from "react-dom/client";
import "./index.css";
import { applyBootAppearance } from "./shared/lib/themeRuntime";
import { restoreImportedThemeOrder } from "./shared/lib/themeStylesheet";
import { installPrivacyNativeCopyGuard } from "./shared/lib/privacyNativeCopy";

const App = lazy(() => import("./App"));
const CompactPreviewWindow = lazy(async () => {
  const preview = await import("./features/clipboard/components/LegacyCompactPreviewWindow");
  restoreImportedThemeOrder();
  return preview;
});
const QuickPasteWindow = lazy(() => import("./features/clipboard/components/LegacyQuickPasteWindow"));
const RegionSelectWindow = lazy(() => import("./features/clipboard/components/LegacyRegionSelectWindow"));

// Theme and colour mode go on <html>/<body> before React renders, so the first
// paint is already in the user's theme rather than the base stylesheet. The
// stylesheet itself is still fetched in parallel and not awaited.
applyBootAppearance();
installPrivacyNativeCopyGuard();

const params = new URLSearchParams(window.location.search);
const isCompactPreview = params.get("window") === "compact-preview";
const isQuickPaste = params.get("window") === "quick-paste";
const isRegionSelect = params.get("window") === "region-select";

ReactDOM.createRoot(document.getElementById("root") as HTMLElement).render(
  <React.StrictMode>
    <Suspense fallback={null}>
      {isRegionSelect ? (
        <RegionSelectWindow />
      ) : isQuickPaste ? (
        <QuickPasteWindow />
      ) : isCompactPreview ? (
        <CompactPreviewWindow />
      ) : (
        <App />
      )}
    </Suspense>
  </React.StrictMode>,
);
