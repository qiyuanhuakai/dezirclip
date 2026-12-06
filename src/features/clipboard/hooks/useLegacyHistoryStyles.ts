import { useEffect, useState } from "react";
import { restoreImportedThemeOrder } from "../../../shared/lib/themeStylesheet";

let loaded = false;
let request: Promise<boolean> | undefined;

export function loadLegacyHistoryStyles(): Promise<boolean> {
  request ??= import("../../../styles/legacy-history.css").then(() => {
    restoreImportedThemeOrder();
    loaded = true;
    return true;
  }, error => {
    request = undefined;
    console.error("[history] Could not load compatibility styles", error);
    return false;
  });
  return request;
}

export function useLegacyHistoryStyles(required: boolean): boolean {
  const [ready, setReady] = useState(() => loaded);
  useEffect(() => {
    if (!required || ready) return;
    let active = true;
    void loadLegacyHistoryStyles().then(result => {
      if (active) setReady(result);
    });
    return () => { active = false; };
  }, [required, ready]);
  return ready || loaded;
}
