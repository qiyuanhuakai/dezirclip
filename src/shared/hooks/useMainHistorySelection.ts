import { useLayoutEffect, useRef, type Dispatch, type SetStateAction } from "react";
import { reconcileMainHistorySelection } from "../../features/clipboard/controller/mainHistorySelection";
import type { ClipboardEntry } from "../types";

interface MainHistorySelectionOptions {
  rows: ClipboardEntry[];
  search: string;
  kind: string | null;
  generation: number;
  setSelectedIndex: Dispatch<SetStateAction<number>>;
}

export function useMainHistorySelection({ rows, search, kind, generation, setSelectedIndex }: MainHistorySelectionOptions) {
  const last = useRef({ rows, search, kind, generation });
  useLayoutEffect(() => {
    const previous = last.current;
    last.current = { rows, search, kind, generation };
    if (previous.search !== search || previous.kind !== kind || previous.generation !== generation) {
      setSelectedIndex(0);
    } else if (previous.rows !== rows) {
      setSelectedIndex(index => reconcileMainHistorySelection(previous.rows, rows, index));
    }
  }, [rows, search, kind, generation, setSelectedIndex]);
}
