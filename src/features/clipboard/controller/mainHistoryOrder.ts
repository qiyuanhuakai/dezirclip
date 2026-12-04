import type { ClipboardEntry } from "../../../shared/types";
import { compareForList } from "../../../shared/lib/searchPlan";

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

export function proposePinnedOrder(rows: ClipboardEntry[], ids: readonly number[]) {
  const pinned = new Set(rows.filter(row => row.is_pinned).map(row => row.id));
  const known = [...new Set(ids)].filter(id => pinned.has(id));
  if (known.length === 0) return null;
  const orders: [number, number][] = known.map((id, index) => [id, known.length - index]);
  const byId = new Map(orders);
  const updated = rows.map(row => {
    const order = byId.get(row.id);
    return order === undefined || order === row.pinned_order ? row : { ...row, pinned_order: order };
  });
  updated.sort(compareForList);
  return { orders, rows: updated };
}
