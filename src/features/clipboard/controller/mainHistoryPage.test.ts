// @vitest-environment node
import { describe, expect, it, vi } from "vitest";
import type { ClipboardEntry } from "../../../shared/types";
import { mergeMainHistoryPage, readMainHistoryPage } from "./mainHistoryPage";

const row = (id: number, host_instance_id?: string): ClipboardEntry => ({
  id, host_instance_id, content_type: "text", content: "", source_app: "", timestamp: 0,
  preview: "", is_pinned: false, tags: [],
});

const failedRead = async () => { throw new Error("unexpected history source"); };
const query = { search: "", pageSize: 3, offset: 0, reset: true };

describe("main history pages", () => {
  it("counts persistent rows and excludes the lookahead item", async () => {
    const page = vi.fn(async () => [row(0), row(-2), row(3), row(4)]);
    expect(await readMainHistoryPage({ ...query, kind: "text" }, {
      page, search: failedRead, tagPage: failedRead,
    })).toEqual({ items: [row(0), row(-2), row(3)], merge: "replace", offset: 1, hasMore: true });
    expect(page).toHaveBeenCalledWith({ limit: 4, offset: 0, kind: "text" });
  });

  it("uses the Tag Host cursor and includes an empty tag as an explicit read intent", async () => {
    const tagPage = vi.fn(async () => ({ items: [row(7)], has_more: true, next_offset: 13 }));
    expect(await readMainHistoryPage({ ...query, search: " TaG: work ", pageSize: 120, reset: false, offset: 8 }, {
      page: failedRead, search: failedRead, tagPage,
    })).toEqual({ items: [row(7)], merge: "tag", offset: 13, hasMore: true });
    expect(tagPage).toHaveBeenCalledWith({ tag: "work", limit: 100, offset: 8 });
    await readMainHistoryPage({ ...query, search: "tag:" }, { page: failedRead, search: failedRead, tagPage });
    expect(tagPage).toHaveBeenLastCalledWith({ tag: "", limit: 3, offset: 0 });
  });

  it("replaces the list on a plain search without offering another page", async () => {
    const search = vi.fn(async () => [row(3)]);
    expect(await readMainHistoryPage({ ...query, search: "needle", reset: false }, {
      page: failedRead, search, tagPage: failedRead,
    })).toEqual({ items: [row(3)], merge: "replace", offset: 1, hasMore: false });
    expect(search).toHaveBeenCalledOnce();
  });

  it("keeps tag identities scoped to the Host and reuses the array for duplicate-only pages", () => {
    const previous = [row(7, "host-a"), row(8)];
    const result = { merge: "tag" as const, offset: 4, hasMore: true };
    expect(mergeMainHistoryPage(previous, { ...result, items: [row(7, "host-a"), row(8)] })).toBe(previous);
    const nextHost = row(7, "host-b");
    expect(mergeMainHistoryPage(previous, { ...result, items: [row(7, "host-a"), nextHost] })).toEqual([...previous, nextHost]);
  });

  it("preserves session rows and keeps pagination metadata when append hits an existing row", () => {
    const previous = [row(0), row(7)];
    const result = { merge: "history" as const, offset: 1, hasMore: true };
    expect(mergeMainHistoryPage(previous, { ...result, items: [row(7)] })).toBe(previous);
    expect(mergeMainHistoryPage(previous, { ...result, items: [row(0), row(7)] })).toEqual([...previous, row(0)]);
  });
});
