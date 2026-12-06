import { createDeferredStyles, useDeferredStyles } from "../../../shared/hooks/useDeferredStyles";

const historyStyles = createDeferredStyles(() => import("../../../styles/legacy-history.css"), "history");
export const loadLegacyHistoryStyles = historyStyles.load;

export function useLegacyHistoryStyles(required: boolean): boolean {
  return useDeferredStyles(historyStyles, required);
}
