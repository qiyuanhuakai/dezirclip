import type { ClipboardEntry } from "../../../shared/types";
import { createCapturedEntryReader } from "../../../shared/lib/capturedEntryReader";

interface MainHistoryEventPorts {
  readSummary(id: number, hostInstanceId?: string): Promise<ClipboardEntry>;
  onUpdated(entry: ClipboardEntry): void;
  onRemoved(ids: readonly number[]): void;
  onChanged(): void;
}

export function createMainHistoryEvents(ports: MainHistoryEventPorts) {
  const captured = createCapturedEntryReader(ports.readSummary, ports.onUpdated, ports.onChanged);
  let disposed = false;

  function refreshOrRemove(ids: unknown) {
    if (disposed) return;
    const interrupted = captured.invalidate();
    if (Array.isArray(ids) && ids.length > 0 && ids.every(Number.isSafeInteger)) {
      ports.onRemoved(ids);
      if (interrupted) ports.onChanged();
    } else {
      ports.onChanged();
    }
  }

  return {
    capture: captured.capture,
    remove: (id: number) => refreshOrRemove([id]),
    changed: refreshOrRemove,
    privacyInvalidated(scope: "reveal" | "all") {
      if (scope === "all") captured.invalidate();
    },
    listenerFailed() {
      if (!disposed) ports.onChanged();
    },
    dispose() {
      disposed = true;
      captured.dispose();
    },
  };
}
