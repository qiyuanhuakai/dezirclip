import { createRef } from "react";
import { describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import HistorySearch, { type HistorySearchProps } from "./HistorySearch";

vi.mock("../../tag/components/TagFilterPicker", () => ({
  default: ({ id, tags, onSelect }: { id: string; tags: string[]; onSelect: (value: string) => void }) => (
    <div role="listbox" id={id}>
      {tags.map(tag => <button key={tag} role="option" onClick={() => onSelect(tag)}>{tag}</button>)}
    </div>
  ),
}));

function searchProps(): HistorySearchProps {
  return {
    t: key => key, allTags: ["资料", "Design review"], theme: "macos",
    search: "", setSearch: vi.fn(), isComposing: false, setIsComposing: vi.fn(),
    searchInputRef: createRef<HTMLInputElement>(), showTagFilter: false,
    setShowTagFilter: vi.fn(), searchIsFocused: false, setSearchIsFocused: vi.fn(),
    setEditingTagsId: vi.fn(), typeFilter: null, setTypeFilter: vi.fn(),
  };
}

describe.each([false, true])("HistorySearch portable=%s", portable => {
  it("keeps a single input and toggles the seven type filters without rewriting the query", () => {
    const props = searchProps();
    const view = render(<HistorySearch {...props} scoped={portable} portable={portable} />);
    expect(screen.getByRole("combobox", { name: "search_placeholder" })).toBe(props.searchInputRef.current);
    expect(screen.getAllByRole("button").map(button => button.textContent)).toEqual([
      "type_text", "type_image", "type_file", "type_url", "type_code", "type_video", "type_rich_text",
    ]);
    fireEvent.click(screen.getByRole("button", { name: "type_image" }));
    expect(props.setTypeFilter).toHaveBeenCalledWith("image");
    view.rerender(<HistorySearch {...props} scoped={portable} portable={portable} typeFilter="image" />);
    fireEvent.click(screen.getByRole("button", { name: "type_image", pressed: true }));
    expect(props.setTypeFilter).toHaveBeenLastCalledWith(null);
    expect(props.setSearch).not.toHaveBeenCalled();
  });

  it("finishes composition and applies tag syntax only when a suggestion is selected", async () => {
    const props = searchProps();
    const view = render(<HistorySearch {...props} scoped={portable} portable={portable} />);
    const input = screen.getByRole("combobox");
    fireEvent.focus(input);
    expect(props.setEditingTagsId).toHaveBeenCalledWith(null);
    expect(props.setSearchIsFocused).toHaveBeenCalledWith(true);
    expect(props.setShowTagFilter).toHaveBeenCalledWith(true);
    fireEvent.compositionStart(input);
    expect(props.setIsComposing).toHaveBeenCalledWith(true);
    fireEvent.change(input, { target: { value: "资料" } });
    expect(props.setSearch).toHaveBeenLastCalledWith("资料");
    view.rerender(<HistorySearch {...props} scoped={portable} portable={portable} search="资料" isComposing />);
    fireEvent.compositionEnd(input);
    expect(props.setIsComposing).toHaveBeenLastCalledWith(false);
    expect(props.setSearch).toHaveBeenLastCalledWith("资料");
    view.rerender(<HistorySearch {...props} scoped={portable} portable={portable} showTagFilter searchIsFocused />);
    const option = await screen.findByRole("option", { name: "Design review" });
    expect(input).toHaveAttribute("aria-controls", screen.getByRole("listbox").id);
    fireEvent.click(option);
    expect(props.setSearch).toHaveBeenLastCalledWith("tag:Design review");
    expect(props.setShowTagFilter).toHaveBeenLastCalledWith(false);
  });
});
