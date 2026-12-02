import { useCallback } from "react";
import type { Dispatch, SetStateAction, MouseEvent, ReactNode } from "react";
import type { DragControls } from "framer-motion";
import type { EntryEditTarget } from "../../features/clipboard/controller/entryEdit";
import type { QrTarget } from "../../features/clipboard/controller/qrPreview";
import ClipboardItemRenderer from "../../features/clipboard/components/ClipboardItemRenderer";
import type { ClipboardEntry } from "../types";
import type { Locale } from "../types";
import { isSensitiveEntry } from "../lib/privacyRuntime";
import type { PrivacyMetadataIntent } from "../lib/privacyMetadataIntent";

interface UseClipboardItemRendererOptions {
  privacyProtection: boolean;
  revealedIds: Set<number>;
  isKeyboardMode: boolean;
  previewKeyboardEnabled?: boolean;
  selectedIndex: number;
  isWindowPinned: boolean;
  editingTagsId: number | null;
  tagInput: string;
  tagColors: Record<string, string>;
  theme: string;
  language: Locale;
  t: (key: string) => string;
  compactMode: boolean;
  richTextSnapshotPreview: boolean;
  copyToClipboard: (
    id: number,
    content: string,
    contentType: string,
    pasteWithFormat?: boolean,
    pasteImageAsBase64?: boolean,
    expectedPrivacyEpoch?: number,
    derivedFromId?: number,
    hostInstanceId?: string
  ) => Promise<void>;
  setSelectedIndex: Dispatch<SetStateAction<number>>;
  setRevealedIds: Dispatch<SetStateAction<Set<number>>>;
  openContent: (item: ClipboardEntry, expectedPrivacyEpoch?: number) => void;
  togglePin: (event: MouseEvent, id: number, isPinned: boolean, hostInstanceId?: string, intent?: PrivacyMetadataIntent) => void | Promise<void>;
  deleteEntry: (event: MouseEvent, id: number, hostInstanceId?: string) => void;
  setEditingTagsId: Dispatch<SetStateAction<number | null>>;
  setTagInput: Dispatch<SetStateAction<string>>;
  handleUpdateTags: (id: number, tags: string[], hostInstanceId?: string, intent?: PrivacyMetadataIntent) => void | Promise<void>;
  onEditEntry: (target: EntryEditTarget) => void;
  onQRCode: (target: QrTarget) => void;
  onTransformError: (item: ClipboardEntry, kind: string, message: string) => void;
  onTransformSuccess: (item: ClipboardEntry, kind: string) => void;
}

type RenderItemContent = (
  item: ClipboardEntry,
  index: number,
  dragControls?: DragControls,
  disableLayout?: boolean
) => ReactNode;

export const useClipboardItemRenderer = ({
  revealedIds,
  isKeyboardMode,
  previewKeyboardEnabled = false,
  selectedIndex,
  isWindowPinned,
  editingTagsId,
  tagInput,
  tagColors,
  theme,
  language,
  t,
  compactMode,
  richTextSnapshotPreview,
  copyToClipboard,
  setSelectedIndex,
  setRevealedIds,
  openContent,
  togglePin,
  deleteEntry,
  setEditingTagsId,
  setTagInput,
  handleUpdateTags,
  onEditEntry,
  onQRCode,
  onTransformError,
  onTransformSuccess
}: UseClipboardItemRendererOptions): { renderItemContent: RenderItemContent } => {
  const renderItemContent = useCallback(
    (item: ClipboardEntry, index: number, dragControls?: DragControls, disableLayout?: boolean) => {
      const isSensitiveHidden =
        isSensitiveEntry(item) &&
        !revealedIds.has(item.id);
      const isEditingTags = editingTagsId === item.id;

      return (
        <ClipboardItemRenderer
          item={item}
          index={index}
          isSelected={isKeyboardMode && index === selectedIndex}
          previewFromKeyboard={previewKeyboardEnabled && isKeyboardMode && index === selectedIndex}
          windowPinned={isWindowPinned}
          isSensitiveHidden={!!isSensitiveHidden}
          isRevealed={revealedIds.has(item.id)}
          isEditingTags={isEditingTags}
          tagInput={isEditingTags ? tagInput : ""}
          tagColors={tagColors}
          theme={theme}
          language={language}
          t={t}
          compactMode={compactMode}
          richTextSnapshotPreview={richTextSnapshotPreview}
          dragControls={dragControls}
          disableLayout={disableLayout}
          setSelectedIndex={setSelectedIndex}
          copyToClipboard={copyToClipboard}
          setRevealedIds={setRevealedIds}
          openContent={openContent}
          togglePin={togglePin}
          deleteEntry={deleteEntry}
          setEditingTagsId={setEditingTagsId}
          setTagInput={setTagInput}
          handleUpdateTags={handleUpdateTags}
          onEditEntry={onEditEntry}
          onQRCode={onQRCode}
          onTransformError={onTransformError}
          onTransformSuccess={onTransformSuccess}
        />
      );
    },
    [
      revealedIds,
      isKeyboardMode,
      previewKeyboardEnabled,
      selectedIndex,
      isWindowPinned,
      editingTagsId,
      tagInput,
      tagColors,
      theme,
      language,
      t,
      compactMode,
      richTextSnapshotPreview,
      copyToClipboard,
      setSelectedIndex,
      setRevealedIds,
      openContent,
      togglePin,
      deleteEntry,
      setEditingTagsId,
      setTagInput,
      handleUpdateTags,
      onEditEntry,
      onQRCode,
      onTransformError,
      onTransformSuccess
    ]
  );

  return { renderItemContent };
};

