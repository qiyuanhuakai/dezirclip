import { forwardRef, useEffect, useState, useCallback, useRef, useMemo } from "react";
import { createPortal } from "react-dom";
import { ContextMenuSurface, ContextMenuItem } from "@deziro/ui-react/components/ContextMenu";
import type { ClipboardEntry } from "../../../shared/types";
import type { PrivacyFeedbackAction } from "../../../shared/lib/privacySession";
import { translations } from "../../../locales";
import { emit } from "@tauri-apps/api/event";
import { usesEmailSharePortal } from "../../../shared/lib/desktopInvoke";
import { PRIVACY_RULES_DESTINATION } from "../../../shared/lib/settingsNavigation";
const privacyActions: PrivacyFeedbackAction[] = ["not_sensitive", "exact_exception", "ignore_source", "protect_source"];

const SUBMENU_CLOSE_DELAY_MS = 120;

export interface TransformKindDto {
  id: string;
  label_zh: string;
  label_en: string;
}

export interface ItemContextMenuProps {
  x: number;
  y: number;
  entry?: ClipboardEntry | null;
  onSelect: (key: string) => void;
  onClose: () => void;
  onCopy?: (withFormat?: boolean) => void;
  onEdit?: () => void;
  editLabel?: string;
  onEditTags?: () => void;
  onQRCode?: () => void;
  onDelete?: () => void;
  onPin?: () => void;
  onShare?: () => void;
  onImageBase64?: () => void;
  onTransform?: (kind: string) => void;
  onOcr?: () => void;
  onPasteOcr?: () => void;
  transformKinds?: TransformKindDto[];
  language?: "zh" | "en" | "tw";
  ocrRunning?: boolean;
  ocrReady?: boolean;
  onPrivacyFeedback?: (action: PrivacyFeedbackAction) => void;
}

const MENU_WIDTH = 180;
const MENU_ITEM_HEIGHT = 36;
const MENU_PADDING = 4;
const SUBMENU_MAX_HEIGHT = 320;
const SUBMENU_WIDTH = 168;
const SUBMENU_GAP = 4;

function clampPosition(
  x: number,
  y: number,
  menuWidth: number,
  menuHeight: number
): { left: number; top: number } {
  const viewW = window.innerWidth;
  const viewH = window.innerHeight;
  let left = x;
  let top = y;
  if (left + menuWidth > viewW) left = viewW - menuWidth - 8;
  if (top + menuHeight > viewH) top = viewH - menuHeight - 8;
  if (left < 0) left = 8;
  if (top < 0) top = 8;
  return { left, top };
}

function submenuPosition(
  menuLeft: number,
  menuTop: number,
  itemIndex: number,
  itemCount: number
): { left: number; top: number } {
  const submenuHeight = Math.min(
    SUBMENU_MAX_HEIGHT,
    itemCount * MENU_ITEM_HEIGHT + MENU_PADDING * 2
  );
  const itemTop = menuTop + MENU_PADDING + itemIndex * MENU_ITEM_HEIGHT - MENU_PADDING;
  const rightLeft = menuLeft + MENU_WIDTH + SUBMENU_GAP;
  const leftLeft = menuLeft - SUBMENU_WIDTH - SUBMENU_GAP;
  const left = rightLeft + SUBMENU_WIDTH <= window.innerWidth - 8 ? rightLeft : Math.max(8, leftLeft);
  return clampPosition(left, itemTop, SUBMENU_WIDTH, submenuHeight);
}

const ItemContextMenu = forwardRef<HTMLDivElement, ItemContextMenuProps>(
  (
    {
      x,
      y,
      entry,
      onSelect,
      onClose,
      onCopy,
      onEdit,
      editLabel = "编辑内容",
      onEditTags,
      onQRCode,
      onDelete,
      onPin,
      onShare,
      onImageBase64,
      onTransform,
      onOcr,
      onPasteOcr,
      transformKinds = [],
      language = "zh",
      ocrRunning = false,
      ocrReady,
      onPrivacyFeedback,
    },
    ref
  ) => {
    const [activeIndex, setActiveIndex] = useState(0);
    const [submenuOpen, setSubmenuOpen] = useState(false);
    const [submenuActiveIndex, setSubmenuActiveIndex] = useState(0);
    const internalRef = useRef<HTMLDivElement>(null);
    const resolvedRef = ref || internalRef;
    const submenuCloseTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);

    const clearSubmenuCloseTimer = useCallback(() => {
      if (submenuCloseTimerRef.current) {
        clearTimeout(submenuCloseTimerRef.current);
        submenuCloseTimerRef.current = null;
      }
    }, []);

    useEffect(() => {
      return () => {
        if (submenuCloseTimerRef.current) clearTimeout(submenuCloseTimerRef.current);
      };
    }, []);

    const menuItems = useMemo(() => {
      const ct = entry?.content_type;
      const isBinary = ct === "image" || ct === "video" || ct === "file" || ct === "files";
      const isImage = ct === "image";
      const isRichText = ct === "rich_text";
      const isTransformable = !isBinary;
      const items: { key: string; label: string; hasSubmenu?: boolean }[] = [
        { key: "copy", label: "复制" },
        { key: "editTags", label: "编辑标签" },
      ];
      if (onEdit && (ct === "text" || ct === "code")) {
        items.splice(1, 0, { key: "editContent", label: editLabel });
      }
      if (isRichText) {
        items.push({ key: "pasteRichText", label: "以富文本格式粘贴" });
      }
      if (!isBinary) {
        items.push({ key: "qrCode", label: translations[language].native_qr_code });
      }
      if (isImage) {
        if (entry && entry.id > 0) {
          items.push({ key: "ocr", label: translations[language][ocrRunning ? "context_ocr_running" : "native_ocr_recognize"] });
        }
        if (ocrReady) {
          items.push({ key: "pasteOcr", label: translations[language].native_ocr_copy });
        }
        items.push({ key: "imageBase64", label: "转为 Base64" });
      }
      items.push({ key: "delete", label: "删除" });
      items.push({ key: "pin", label: entry?.is_pinned ? "取消固定" : "固定" });
      const shareLabel = entry?.host_instance_id && usesEmailSharePortal() ? "native_share_email" : "native_share";
      items.push({ key: "share", label: translations[language][shareLabel] });
      if (isTransformable) {
        items.push({ key: "transforms", label: "文本转换 →", hasSubmenu: true });
      }
      if (entry && entry.id !== 0 && onPrivacyFeedback) {
        items.push({ key: "privacy", label: translations[language].privacy_management, hasSubmenu: true });
      }
      return items;
    }, [entry?.is_pinned, entry?.content_type, entry?.id, entry?.host_instance_id, ocrRunning, ocrReady, onEdit, editLabel, onPrivacyFeedback, language]);

	    const totalItems = menuItems.length;
	    const menuHeight = totalItems * MENU_ITEM_HEIGHT + MENU_PADDING * 2;
	    const pos = clampPosition(x, y, MENU_WIDTH, menuHeight);
	    const privacySubmenu = menuItems[activeIndex]?.key === "privacy";
        const submenuItems = privacySubmenu ? [
          ...privacyActions.map(action => ({ id: `privacy:${action}`, label: translations[language][`privacy_feedback_${action}` as keyof typeof translations.zh] })),
          { id: "privacyManage", label: translations[language].privacy_rules_manage }
        ] : transformKinds.map(kind => ({ id: kind.id, label: language === "en" ? kind.label_en : kind.label_zh }));
	    const submenuPos = menuItems[activeIndex]?.hasSubmenu
	      ? submenuPosition(pos.left, pos.top, activeIndex, submenuItems.length)
	      : { left: pos.left + MENU_WIDTH + SUBMENU_GAP, top: pos.top };

    const handleAction = useCallback(
      (key: string) => {
        const privacyAction = privacyActions.find(action => key === `privacy:${action}`);
        if (privacyAction) onPrivacyFeedback?.(privacyAction);
        switch (key) {
          case "privacyManage":
            void emit("open-settings-panel", { destination: PRIVACY_RULES_DESTINATION }).catch(console.error);
            break;
          case "copy":
            onCopy?.(false);
            break;
          case "pasteRichText":
            onCopy?.(true);
            break;
          case "editTags":
            onEditTags?.();
            break;
          case "editContent":
            onEdit?.();
            break;
          case "qrCode":
            onQRCode?.();
            break;
          case "delete":
            onDelete?.();
            break;
          case "pin":
            onPin?.();
            break;
          case "share":
            onShare?.();
            break;
          case "imageBase64":
            onImageBase64?.();
            break;
          case "ocr":
            onOcr?.();
            break;
          case "pasteOcr":
            onPasteOcr?.();
            break;
        }
        if (key !== "ocr") {
          onClose();
        }
      },
      [onCopy, onEdit, onEditTags, onQRCode, onDelete, onPin, onShare, onImageBase64, onOcr, onPasteOcr, onClose, onPrivacyFeedback]
    );

    const handleTransformSelect = useCallback(
      (kind: string) => {
        if (privacySubmenu) handleAction(kind);
        else onTransform?.(kind);
        onClose();
      },
      [onTransform, onClose, privacySubmenu, handleAction]
    );

    const handleKeyDown = useCallback(
      (e: KeyboardEvent) => {
        switch (e.key) {
          case "ArrowDown":
            e.preventDefault();
            if (submenuOpen) {
              setSubmenuActiveIndex(
                (prev) => (prev + 1) % Math.max(submenuItems.length, 1)
              );
            } else {
              setActiveIndex((prev) => (prev + 1) % totalItems);
            }
            break;
          case "ArrowUp":
            e.preventDefault();
            if (submenuOpen) {
              setSubmenuActiveIndex(
                (prev) =>
                  (prev - 1 + Math.max(submenuItems.length, 1)) %
                  Math.max(submenuItems.length, 1)
              );
            } else {
              setActiveIndex(
                (prev) => (prev - 1 + totalItems) % totalItems
              );
            }
            break;
          case "ArrowRight":
            e.preventDefault();
            if (!submenuOpen && menuItems[activeIndex]?.hasSubmenu) {
              setSubmenuOpen(true);
              setSubmenuActiveIndex(0);
            }
            break;
          case "ArrowLeft":
            e.preventDefault();
            if (submenuOpen) {
              setSubmenuOpen(false);
            }
            break;
          case "Enter":
            e.preventDefault();
            if (submenuOpen && submenuItems.length > 0) {
              handleTransformSelect(
                submenuItems[submenuActiveIndex]?.id ?? ""
              );
            } else if (menuItems[activeIndex]?.hasSubmenu) {
              setSubmenuOpen(true);
              setSubmenuActiveIndex(0);
            } else {
              onSelect(menuItems[activeIndex]?.key ?? "");
              handleAction(menuItems[activeIndex]?.key ?? "");
            }
            break;
          case "Escape":
            e.preventDefault();
            onClose();
            break;
        }
      },
      [
        activeIndex,
        submenuOpen,
        submenuActiveIndex,
        totalItems,
        submenuItems,
        menuItems,
        handleAction,
        handleTransformSelect,
        onClose,
        onSelect,
      ]
    );

    useEffect(() => {
      const el =
        typeof resolvedRef === "object" ? resolvedRef.current : null;
      el?.focus();
    }, [resolvedRef]);

    useEffect(() => {
      const el =
        typeof resolvedRef === "object" ? resolvedRef.current : null;
      if (!el) return;
      el.addEventListener("keydown", handleKeyDown);
      return () => el.removeEventListener("keydown", handleKeyDown);
    }, [handleKeyDown, resolvedRef]);

    useEffect(() => {
      if (!onEdit || submenuOpen) return;
      const el = typeof resolvedRef === "object" ? resolvedRef.current : null;
      el?.querySelector<HTMLElement>(`[data-test-context-menu-item]:nth-child(${activeIndex + 1})`)
        ?.scrollIntoView?.({ block: "nearest" });
    }, [activeIndex, onEdit, resolvedRef, submenuOpen]);

return createPortal(
	      <>
	        <ContextMenuSurface
	          ref={resolvedRef}
	          tabIndex={0}
	          data-test-item-context-menu
	          style={{
	            left: pos.left,
	            top: pos.top,
	            width: MENU_WIDTH,
                maxHeight: onEdit ? "calc(100vh - 16px)" : undefined,
	          }}
	        >
	          {menuItems.map((item, index) => (
	            <ContextMenuItem
	              key={item.key}
	              data-test-context-menu-item
	              data-test-action={item.key}
	              active={index === activeIndex}
	              hasSubmenu={item.hasSubmenu}
	              onMouseEnter={(e) => {
                e.stopPropagation();
                clearSubmenuCloseTimer();
                setActiveIndex(index);
                if (item.hasSubmenu) {
                  setSubmenuOpen(true);
                  setSubmenuActiveIndex(0);
                } else {
                  setSubmenuOpen(false);
                }
              }}
	              onClick={(e) => {
                e.stopPropagation();
                e.preventDefault();
                setActiveIndex(index);
                if (item.hasSubmenu) {
                  setSubmenuOpen(true);
                  setSubmenuActiveIndex(0);
                } else {
                  handleAction(item.key);
                }
              }}
	            >
	              <span className="item-context-menu__item-label" title={item.label}>{item.label}</span>
	            </ContextMenuItem>
	          ))}
	        </ContextMenuSurface>
	        {submenuOpen && submenuItems.length > 0 && (
	          <ContextMenuSurface
	            submenu
	            style={{
	              left: submenuPos.left,
	              top: submenuPos.top,
	              width: SUBMENU_WIDTH,
	              maxHeight: SUBMENU_MAX_HEIGHT,
	            }}
	            data-testid={privacySubmenu ? "privacy-submenu" : "transform-submenu"}
	            onMouseEnter={() => {
	              clearSubmenuCloseTimer();
	              setSubmenuOpen(true);
	            }}
	            onMouseLeave={() => {
	              submenuCloseTimerRef.current = setTimeout(() => {
	                setSubmenuOpen(false);
	              }, SUBMENU_CLOSE_DELAY_MS);
	            }}
	            onWheel={(e) => {
	              e.stopPropagation();
	            }}
	            onScroll={(e) => {
	              e.stopPropagation();
	            }}
	          >
	            {submenuItems.map((kind, tIdx) => (
	              <ContextMenuItem
	                key={kind.id}
	                submenu
	                data-testid="transform-item"
	                data-test-transform-kind={kind.id}
	                active={tIdx === submenuActiveIndex}
	                onMouseEnter={() => setSubmenuActiveIndex(tIdx)}
	                onClick={(e) => {
	                  e.stopPropagation();
	                  handleTransformSelect(kind.id);
	                }}
	              >
	                {kind.label}
	              </ContextMenuItem>
	            ))}
	          </ContextMenuSurface>
	        )}
	      </>,
	      document.body
	    );
  }
);

ItemContextMenu.displayName = "ItemContextMenu";

export { ItemContextMenu };
