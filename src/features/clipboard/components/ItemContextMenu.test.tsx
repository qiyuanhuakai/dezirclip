import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, within } from "@testing-library/react";
import { OverlayHost } from "@deziro/ui-react/theme";
import { ItemContextMenu, type ItemContextMenuProps } from "./ItemContextMenu";
import type { ClipboardEntry } from "../../../shared/types";

const transformKinds = [
  { id: "to_uppercase", label_zh: "转大写", label_en: "To Uppercase" },
  { id: "to_lowercase", label_zh: "转小写", label_en: "To Lowercase" },
  { id: "title_case", label_zh: "首字母大写", label_en: "Title Case" },
  { id: "sentence_case", label_zh: "句首大写", label_en: "Sentence Case" },
  { id: "trim", label_zh: "去除空格", label_en: "Trim" },
  { id: "collapse_spaces", label_zh: "合并连续空格", label_en: "Collapse Spaces" },
  { id: "remove_newlines", label_zh: "移除换行", label_en: "Remove Newlines" },
  { id: "sort_asc", label_zh: "升序排序", label_en: "Sort Asc" },
  { id: "sort_desc", label_zh: "降序排序", label_en: "Sort Desc" },
  { id: "dedupe", label_zh: "去重行", label_en: "Dedupe" },
  { id: "reverse_lines", label_zh: "反转行序", label_en: "Reverse Lines" },
  { id: "reverse_text", label_zh: "反转文本", label_en: "Reverse Text" },
  { id: "line_numbers", label_zh: "添加行号", label_en: "Line Numbers" },
  { id: "url_encode", label_zh: "URL 编码", label_en: "URL Encode" },
  { id: "url_decode", label_zh: "URL 解码", label_en: "URL Decode" },
  { id: "base64_encode", label_zh: "Base64 编码", label_en: "Base64 Encode" },
  { id: "base64_decode", label_zh: "Base64 解码", label_en: "Base64 Decode" },
];

function entry(contentType = "text", pinned = false): ClipboardEntry {
  return {
    id: 1, content_type: contentType, content: "sample", source_app: "test",
    timestamp: 1, preview: "sample", is_pinned: pinned, tags: [],
  };
}

let anchor: HTMLButtonElement | undefined;
const showPopover = Object.getOwnPropertyDescriptor(HTMLElement.prototype, "showPopover");
beforeAll(() => {
  Object.defineProperty(HTMLElement.prototype, "showPopover", {
    configurable: true,
    value(this: HTMLElement) { this.style.display = "block"; },
  });
});
afterAll(() => {
  if (showPopover) Object.defineProperty(HTMLElement.prototype, "showPopover", showPopover);
  else Reflect.deleteProperty(HTMLElement.prototype, "showPopover");
});
afterEach(() => {
  anchor?.remove();
  anchor = undefined;
});

function renderMenu(
  props: Partial<ItemContextMenuProps> = {},
  listeners?: { onWheel?: () => void; onClick?: () => void },
) {
  anchor = document.createElement("button");
  document.body.append(anchor);
  render(
    <OverlayHost>
      <div {...listeners}><ItemContextMenu anchor={anchor} point={{ x: 100, y: 100 }}
        onClose={vi.fn()} {...props} /></div>
    </OverlayHost>
  );
  return anchor;
}

function item(name: string) {
  return screen.getByRole("menuitem", { name });
}

function press(key: string) {
  fireEvent.keyDown(document.activeElement ?? document.body, { key });
}

function transformMenu() {
  return screen.getByRole("menu", { name: "文本转换" });
}

describe("ItemContextMenu", () => {
  it("renders the clipboard actions in order", () => {
    renderMenu();
    const names = ["复制", "编辑标签", "二维码", "删除", "固定", "分享", "文本转换"];
    expect(screen.getAllByRole("menuitem")).toEqual(names.map(item));
  });

  it("moves keyboard focus through the visible actions", () => {
    renderMenu();
    expect(item("复制")).toHaveFocus();
    press("ArrowDown");
    expect(item("编辑标签")).toHaveFocus();
    press("ArrowUp");
    expect(item("复制")).toHaveFocus();
  });

  it("dismisses on Escape and returns focus to the card", () => {
    const onClose = vi.fn();
    const card = renderMenu({ onClose });
    press("Escape");
    expect(onClose).toHaveBeenCalledTimes(1);
    expect(card).toHaveFocus();
  });

  it("copies from the main menu without clicking the underlying card", () => {
    const onCopy = vi.fn();
    const onClose = vi.fn();
    const parentClick = vi.fn();
    renderMenu({ onCopy, onClose }, { onClick: parentClick });
    fireEvent.click(item("复制"));
    expect(onCopy).toHaveBeenCalledExactlyOnceWith(false);
    expect(onClose).toHaveBeenCalledTimes(1);
    expect(parentClick).not.toHaveBeenCalled();
  });

  it("runs the focused QR action", () => {
    const onQRCode = vi.fn();
    const onClose = vi.fn();
    renderMenu({ onQRCode, onClose });
    press("ArrowDown");
    press("ArrowDown");
    expect(item("二维码")).toHaveFocus();
    fireEvent.click(item("二维码"));
    expect(onQRCode).toHaveBeenCalledTimes(1);
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it("opens the transform submenu from the keyboard and exposes all actions", () => {
    renderMenu({ transformKinds });
    press("End");
    press("ArrowRight");
    const actions = within(transformMenu()).getAllByRole("menuitem");
    expect(actions).toHaveLength(transformKinds.length);
    expect(actions[0]).toHaveAccessibleName("转大写");
    expect(actions[1]).toHaveAccessibleName("转小写");
    expect(actions[0]).toHaveFocus();
  });

  it("dispatches the chosen transform ID and dismisses the menu", () => {
    const onTransform = vi.fn();
    const onClose = vi.fn();
    renderMenu({ transformKinds, onTransform, onClose });
    press("End");
    press("ArrowRight");
    fireEvent.click(within(transformMenu()).getByRole("menuitem", { name: "转大写" }));
    expect(onTransform).toHaveBeenCalledExactlyOnceWith("to_uppercase");
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it("shows the unpin action for a pinned item", () => {
    renderMenu({ entry: entry("text", true) });
    expect(item("取消固定")).toBeVisible();
  });

  it("pastes rich text with formatting", () => {
    const onCopy = vi.fn();
    renderMenu({ entry: entry("rich_text"), onCopy });
    fireEvent.click(item("以富文本格式粘贴"));
    expect(onCopy).toHaveBeenCalledWith(true);
  });

  it("keeps the transform branch active as the pointer reaches an action", () => {
    renderMenu({ transformKinds });
    const branch = item("文本转换");
    fireEvent.pointerMove(branch);
    fireEvent.pointerMove(within(transformMenu()).getByRole("menuitem", { name: "转大写" }));
    expect(branch).toHaveAttribute("aria-expanded", "true");
    expect(branch).toHaveClass("item-context-menu__item--active");
  });

  it("consumes transform submenu wheel events", () => {
    const onWheel = vi.fn();
    renderMenu({ transformKinds }, { onWheel });
    fireEvent.pointerMove(item("文本转换"));
    fireEvent.wheel(transformMenu(), { deltaY: 120 });
    expect(onWheel).not.toHaveBeenCalled();
  });

  it("returns from the submenu to its parent before dismissing the whole menu", () => {
    const onClose = vi.fn();
    renderMenu({ transformKinds, onClose });
    press("End");
    press("ArrowRight");
    press("Escape");
    expect(screen.queryByRole("menu", { name: "文本转换" })).toBeNull();
    expect(item("文本转换")).toHaveFocus();
    expect(onClose).not.toHaveBeenCalled();
  });
});
