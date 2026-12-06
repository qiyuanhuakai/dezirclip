import { useEffect, useState } from "react";
import { restoreImportedThemeOrder } from "../lib/themeStylesheet";

export function createDeferredStyles(loadStyles: () => Promise<unknown>, label: string) {
  let ready = false;
  let request: Promise<boolean> | undefined;

  return {
    isReady: () => ready,
    load: () => {
      request ??= loadStyles().then(() => {
        restoreImportedThemeOrder();
        ready = true;
        return true;
      }, error => {
        // Vite remembers attempted stylesheets until a new document is created.
        // Keep the scoped fallback available for the current document.
        console.error(`[${label}] Could not load compatibility styles`, error);
        return false;
      });
      return request;
    },
  };
}

export function useDeferredStyles(styles: ReturnType<typeof createDeferredStyles>, required: boolean): boolean {
  const [ready, setReady] = useState(styles.isReady);
  useEffect(() => {
    if (!required || ready) return;
    let active = true;
    void styles.load().then(loaded => {
      if (active) setReady(loaded);
    });
    return () => { active = false; };
  }, [styles, required, ready]);
  return ready || styles.isReady();
}
