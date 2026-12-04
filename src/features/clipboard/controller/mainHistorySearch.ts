import type { ClipboardEntry } from "../../../shared/types";
import { FuzzyIndex } from "../../../shared/lib/fuzzy";
import { compareForList, compareForScore, planSearch } from "../../../shared/lib/searchPlan";

const searchFields = (entry: ClipboardEntry) => ({
  content: entry.content ?? "",
  sourceApp: entry.source_app ?? "",
  tagText: entry.tags?.join(" ") ?? "",
});

export function indexMainHistory(rows: ClipboardEntry[]) {
  const items = rows.map(searchFields);
  const rowByItem = new Map(items.map((item, index) => [item, rows[index]]));
  const fuzzy = new FuzzyIndex(items, {
    keys: [{ name: "content", weight: 1 }, { name: "sourceApp", weight: 0.6 }, { name: "tagText", weight: 0.8 }],
    threshold: 0.4,
    minMatchCharLength: 1,
  });
  return { fuzzy, rowByItem, count: items.length };
}

export function filterMainHistory(rows: ClipboardEntry[], type: string | null) {
  return type ? rows.filter(entry => entry.content_type === type) : rows;
}

export function orderMainHistory(rows: ClipboardEntry[]) {
  return [...rows].sort(compareForList);
}

export function projectMainHistory(
  plan: ReturnType<typeof planSearch>,
  matchingType: ClipboardEntry[],
  ordered: ClipboardEntry[],
  index: ReturnType<typeof indexMainHistory> | null,
) {
  switch (plan.kind) {
    case "server":
    case "plain":
      return ordered;
    case "unordered":
      return matchingType;
    case "tag":
      return matchingType
        .filter(row => row.tags?.some(tag => tag.toLowerCase().includes(plan.term)))
        .sort((a, b) => b.timestamp - a.timestamp);
    case "fuzzy": {
      if (!index) return matchingType;
      const scores = new Map<ClipboardEntry, number>();
      for (const term of plan.terms) {
        for (const match of index.fuzzy.search(term, index.count)) {
          const row = index.rowByItem.get(match.item);
          if (row) scores.set(row, (scores.get(row) ?? 0) + (1 - match.score));
        }
      }
      return matchingType
        .filter(row => scores.has(row))
        .map(row => ({ item: row, score: scores.get(row) ?? 0 }))
        .sort(compareForScore)
        .map(result => result.item);
    }
  }
}
