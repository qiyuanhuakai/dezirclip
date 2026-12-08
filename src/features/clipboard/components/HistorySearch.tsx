import { lazy, type RefObject } from "react";
import { FilterGroup, SearchField } from "@deziro/ui-react/patterns";
import { getClipboardTypeName } from "../../../shared/lib/clipboardTypeName";
import { invoke } from "../../../shared/lib/desktopInvoke";
import "./history-search.css";

const TagFilterPicker = lazy(() => import("../../tag/components/TagFilterPicker"));
const contentTypeIds = ["text", "image", "file", "url", "code", "video", "rich_text"];
const activate = () => { void invoke("activate_window_focus").catch(console.error); };

export interface HistorySearchProps {
  scoped?: boolean;
  t: (key: string) => string;
  allTags: string[];
  tagColors?: Record<string, string>;
  theme: string;
  search: string;
  setSearch: (value: string) => void;
  isComposing: boolean;
  setIsComposing: (composing: boolean) => void;
  searchInputRef: RefObject<HTMLInputElement | null>;
  showTagFilter: boolean;
  setShowTagFilter: (open: boolean) => void;
  searchIsFocused: boolean;
  setSearchIsFocused: (focused: boolean) => void;
  setEditingTagsId: (id: number | null) => void;
  typeFilter: string | null;
  setTypeFilter: (id: string | null) => void;
}

export default function HistorySearch({ t, allTags, tagColors = {}, theme, search, setSearch, isComposing,
  setIsComposing, searchInputRef, showTagFilter, setShowTagFilter, searchIsFocused, setSearchIsFocused,
  setEditingTagsId, typeFilter, setTypeFilter, scoped = false, portable = false,
}: HistorySearchProps & { portable?: boolean }) {
  const selectTag = (tag: string) => {
    setSearch(`tag:${tag}`);
    setShowTagFilter(false);
  };
  const inputClassName = !scoped ? "search-input"
    : portable ? "deziro-field-input deziro-search-input deziro-field-paint" : undefined;
  return <div className={scoped ? "dezirclip-search" : "search-container"} data-clipboard-search>
    <SearchField label={t("search_placeholder")} query={search} onQueryChange={setSearch}
      inputRef={searchInputRef} onActivate={activate} onInteract={() => setEditingTagsId(null)}
      onCompositionChange={setIsComposing} className={scoped ? "deziro-search-field" : "clipboard-search-field"}
      inputClassName={inputClassName} iconClassName={scoped ? undefined : "search-icon"}
      suggestions={{
        open: showTagFilter && searchIsFocused,
        onOpenChange: setShowTagFilter,
        onFocusChange: setSearchIsFocused,
        pending: id => <div className="dc-tag-filter-picker" id={id} role="listbox" aria-label={t("tags")}>
          <div className="dc-tag-filter-empty">{t("common_loading")}</div>
        </div>,
        render: ({ id, ref, inputRef, close }) => <TagFilterPicker id={id} ref={ref} inputRef={inputRef}
          tags={allTags} colors={tagColors} theme={theme} t={t} query={search} isComposing={isComposing}
          onSelect={selectTag} onClose={close} />,
      }} />
    <FilterGroup options={contentTypeIds.map(id => ({ id, label: getClipboardTypeName(id, t) }))}
      selected={typeFilter} onSelectionChange={setTypeFilter}
      className={scoped ? "clipboard-search-types deziro-filter-group" : "hide-scrollbar clipboard-search-types"}
      buttonClassName={scoped ? undefined : "btn-icon"} />
  </div>;
}
