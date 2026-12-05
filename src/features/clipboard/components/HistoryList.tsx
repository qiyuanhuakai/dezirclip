import { forwardRef, useCallback, useEffect, useMemo, useRef, type ReactNode, type RefObject } from "react";
import { Reorder } from "framer-motion";
import type { ListProps, ListRange } from "react-virtuoso";
import { VirtualList, type VirtualListContext, type VirtualListHandle, type VirtualListPage } from "@deziro/ui-react/patterns";
import type { ClipboardEntry } from "../../../shared/types";

interface HistoryLayout {
  pinnedIds: number[];
  onReorder: (ids: number[]) => void;
  draggingPinned: boolean;
  footer: string | null;
}

interface HistoryListProps {
  listRef: RefObject<VirtualListHandle | null>;
  items: ClipboardEntry[];
  pinnedIds: number[];
  onReorder: (ids: number[]) => void;
  draggingPinned: boolean;
  compactMode: boolean;
  visible: boolean;
  layoutKey: string;
  selectedIndex: number;
  isKeyboardMode: boolean;
  renderItem: (item: ClipboardEntry, index: number, first: boolean) => ReactNode;
  page?: VirtualListPage;
  footer: string | null;
  onScroll: (offset: number) => void;
  onScrollFrame: (offset: number) => void;
}

const SortableList = forwardRef<HTMLDivElement, ListProps & { context?: VirtualListContext<HistoryLayout> }>(
  ({ context, children, ...props }, ref) => {
    const layout = context?.layout;
    return <Reorder.Group as="div" ref={ref} axis="y" values={layout?.pinnedIds ?? []}
      onReorder={ids => layout?.onReorder(ids)} {...props}
      className={layout?.draggingPinned ? "pinned-reorder dragging" : "pinned-reorder"}>
      {children}
    </Reorder.Group>;
  },
);

function HistoryFooter({ context }: { context?: VirtualListContext<HistoryLayout> }) {
  const label = context?.layout?.footer;
  return label ? <div className="history-virtual-footer">{label}</div> : null;
}

const slots = { List: SortableList, Footer: HistoryFooter };
const rowKey = (item: ClipboardEntry) => item.id;

export function HistoryList({
  listRef, items, pinnedIds, onReorder, draggingPinned, compactMode, visible, layoutKey, selectedIndex, isKeyboardMode,
  renderItem, page, footer, onScroll, onScrollFrame,
}: HistoryListProps) {
  const rangeRef = useRef<ListRange | null>(null);
  const updateRange = useCallback((range: ListRange) => {
    rangeRef.current = range;
  }, []);

  useEffect(() => {
    if (!isKeyboardMode || selectedIndex < 0) return;
    const range = rangeRef.current;
    if (!range) {
      listRef.current?.scrollToIndex({ index: selectedIndex, behavior: "auto", align: "center" });
    } else if (selectedIndex < range.startIndex + 1) {
      listRef.current?.scrollToIndex({ index: selectedIndex, behavior: "auto", align: "start" });
    } else if (selectedIndex > range.endIndex - 1) {
      listRef.current?.scrollToIndex({ index: selectedIndex, behavior: "auto", align: "end" });
    }
  }, [isKeyboardMode, listRef, selectedIndex]);

  const content = useCallback((item: ClipboardEntry, index: number) => (
    <div className={compactMode ? "history-virtual-row history-virtual-row--compact" : "history-virtual-row"}>
      {renderItem(item, index, index === 0)}
    </div>
  ), [compactMode, renderItem]);
  const layout = useMemo(() => ({ pinnedIds, onReorder, draggingPinned, footer }),
    [draggingPinned, footer, onReorder, pinnedIds]);

  return <VirtualList ref={listRef} className="virtual-list-wrapper" items={items} itemKey={rowKey}
    renderItem={content} components={slots} layout={layout} layoutKey={layoutKey} visible={visible}
    page={page} onRangeChange={updateRange}
    onScroll={onScroll} onScrollFrame={onScrollFrame} increaseViewportBy={320} overscan={120} />;
}
