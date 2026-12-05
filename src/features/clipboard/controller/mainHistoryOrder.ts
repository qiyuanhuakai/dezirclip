import type { ClipboardEntry } from "../../../shared/types";
import { sameIdOrder } from "../../../shared/lib/idOrder";

export interface PinnedMove {
  id: number;
  anchorId: number;
  before: boolean;
}

export function groupMainHistory(rows: ClipboardEntry[]) {
  const pinnedItems: ClipboardEntry[] = [];
  const unpinnedItems: ClipboardEntry[] = [];
  let alreadyGrouped = true;
  for (const row of rows) {
    if (row.is_pinned) {
      if (unpinnedItems.length) alreadyGrouped = false;
      pinnedItems.push(row);
    } else {
      unpinnedItems.push(row);
    }
  }
  return { pinnedItems, unpinnedItems, orderedHistory: alreadyGrouped ? rows : [...pinnedItems, ...unpinnedItems] };
}

export function describePinnedMove(id: number, original: readonly number[], final: readonly number[]): PinnedMove | null {
  const from = original.indexOf(id);
  const to = final.indexOf(id);
  if (from === -1 || to === -1 || from === to || original.length !== final.length ||
      !sameIdOrder(original.filter(value => value !== id), final.filter(value => value !== id))) return null;
  const before = to < from;
  return { id, anchorId: final[to + (before ? 1 : -1)], before };
}

export function applyPinnedMove(rows: ClipboardEntry[], move: PinnedMove, instanceId: string): ClipboardEntry[] {
  const sameHostPin = (row: ClipboardEntry) => row.is_pinned && row.host_instance_id === instanceId;
  const pinned = rows.filter(sameHostPin);
  const source = pinned.findIndex(row => row.id === move.id);
  if (source < 0 || !pinned.some(row => row.id === move.anchorId)) return rows;
  const [dragged] = pinned.splice(source, 1);
  const anchor = pinned.findIndex(row => row.id === move.anchorId);
  pinned.splice(anchor + Number(!move.before), 0, dragged);
  let index = 0;
  return rows.map(row => {
    if (!sameHostPin(row)) return row;
    const ordered = pinned[index++];
    const rank = pinned.length - index + 1;
    return rank === ordered.pinned_order ? ordered : { ...ordered, pinned_order: rank };
  });
}
