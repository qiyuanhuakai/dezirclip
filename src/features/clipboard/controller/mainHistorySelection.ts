import { matchesEntryIdentity } from "../../../shared/lib/historyIdentity";
import type { ClipboardEntry } from "../../../shared/types";

export function reconcileMainHistorySelection(
  previous: readonly ClipboardEntry[],
  next: readonly ClipboardEntry[],
  index: number,
): number {
  const selected = previous[index];
  if (!selected || next.length === 0) return 0;
  const atIndex = next[index];
  if (atIndex && matchesEntryIdentity(atIndex, selected.id, selected.host_instance_id)) return index;
  return Math.max(0, next.findIndex(entry => matchesEntryIdentity(entry, selected.id, selected.host_instance_id)));
}
