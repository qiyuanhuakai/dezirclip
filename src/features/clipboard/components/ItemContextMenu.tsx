import { LegacyContextMenu, type ContextMenuProps, type MenuOption } from "@deziro/ui-react/components/ContextMenu";
import { emit } from "@tauri-apps/api/event";
import type { ClipboardEntry } from "../../../shared/types";
import type { PrivacyFeedbackAction } from "../../../shared/lib/privacySession";
import { translations } from "../../../locales";
import { usesEmailSharePortal } from "../../../shared/lib/desktopInvoke";
import { PRIVACY_RULES_DESTINATION } from "../../../shared/lib/settingsNavigation";

const privacyActions = ["not_sensitive", "exact_exception", "ignore_source", "protect_source"] as const satisfies readonly PrivacyFeedbackAction[];

export interface TransformKindDto {
  id: string;
  label_zh: string;
  label_en: string;
}

export interface ItemContextMenuProps {
  anchor: HTMLElement;
  point?: ContextMenuProps["point"];
  entry?: ClipboardEntry | null;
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

export function ItemContextMenu({
  anchor, point, entry, onClose, onCopy, onEdit, editLabel = "编辑内容", onEditTags, onQRCode, onDelete,
  onPin, onShare, onImageBase64, onTransform, onOcr, onPasteOcr, transformKinds = [], language = "zh",
  ocrRunning = false, ocrReady, onPrivacyFeedback,
}: ItemContextMenuProps) {
  const labels = translations[language];
  const contentType = entry?.content_type;
  const binary = contentType === "image" || contentType === "video" || contentType === "file" || contentType === "files";
  const actions = new Map<string, () => void>();
  const items: MenuOption[] = [];
  const action = (id: string, label: string, invoke?: () => void, behavior?: Pick<MenuOption, "disabled" | "keepOpen">) => {
    if (invoke) actions.set(id, invoke);
    return { id, label, ...behavior };
  };

  items.push(action("copy", "复制", () => onCopy?.(false)));
  if (onEdit && (contentType === "text" || contentType === "code")) {
    items.push(action("editContent", editLabel, onEdit));
  }
  items.push(action("editTags", "编辑标签", onEditTags));
  if (contentType === "rich_text") {
    items.push(action("pasteRichText", "以富文本格式粘贴", () => onCopy?.(true)));
  }
  if (!binary) items.push(action("qrCode", labels.native_qr_code, onQRCode));
  if (contentType === "image") {
    if (entry && entry.id > 0) {
      items.push(action("ocr", ocrRunning ? labels.context_ocr_running : labels.native_ocr_recognize,
        onOcr, { keepOpen: true, disabled: ocrRunning }));
    }
    if (ocrReady) items.push(action("pasteOcr", labels.native_ocr_copy, onPasteOcr));
    items.push(action("imageBase64", "转为 Base64", onImageBase64));
  }
  items.push(
    action("delete", "删除", onDelete),
    action("pin", entry?.is_pinned ? "取消固定" : "固定", onPin),
    action("share", entry?.host_instance_id && usesEmailSharePortal() ? labels.native_share_email : labels.native_share, onShare),
  );
  if (!binary) {
    items.push({
      id: "transforms", label: labels.native_transformations,
      children: transformKinds.map(kind => action(`transform:${kind.id}`,
        language === "en" ? kind.label_en : kind.label_zh, () => onTransform?.(kind.id))),
    });
  }
  if (entry && entry.id !== 0 && onPrivacyFeedback) {
    items.push({
      id: "privacy", label: labels.privacy_management,
      children: [
        ...privacyActions.map(id => action(`privacy:${id}`, labels[`privacy_feedback_${id}`], () => onPrivacyFeedback(id))),
        action("privacyManage", labels.privacy_rules_manage, () => {
          void emit("open-settings-panel", { destination: PRIVACY_RULES_DESTINATION }).catch(console.error);
        }),
      ],
    });
  }
  return <LegacyContextMenu anchor={anchor} point={point} label={labels.native_clipboard_history}
    options={items} onPick={id => actions.get(id)?.()} onDismiss={onClose} />;
}
