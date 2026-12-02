/** @vitest-environment node */
import { expect, it } from "vitest";
import type { ClipboardEntry } from "../../../shared/types";
import { reconcileMainHistorySelection } from "./mainHistorySelection";

const row = (id: number, host_instance_id = "host"): ClipboardEntry => ({
  id, host_instance_id, timestamp: id, content: "", content_type: "text",
  tags: [], is_pinned: false, source_app: "", preview: "",
});

it("keeps the same row selected after paging, insertion and reflow", () => {
  const first = row(1);
  const selected = row(2);
  expect(reconcileMainHistorySelection([first, selected], [first, { ...selected }, row(3)], 1)).toBe(1);
  expect(reconcileMainHistorySelection([first, selected], [row(3), first, selected], 1)).toBe(2);
  expect(reconcileMainHistorySelection([first, selected], [selected, first], 1)).toBe(0);
});

it("does not carry selection to another Host with the same entry identifier", () => {
  const first = row(1);
  expect(reconcileMainHistorySelection([first, row(2)], [first, row(2, "new-host")], 1)).toBe(0);
});
