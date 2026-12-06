// SPDX-License-Identifier: GPL-3.0-only
import { AttachmentGallery, attachmentKind } from "@deziro/ui-react/patterns";
import { useMemo } from "react";
import { attachmentTiles } from "../../../shared/lib/attachmentPreview";
import "../../../styles/clipboard-attachments.css";

export function ClipboardAttachments({
  html, names, fileLabel, video = false, expanded = false, compact = false, legacyThumbnail = false,
}: {
  html?: string | null;
  names: string;
  fileLabel: string;
  video?: boolean;
  expanded?: boolean;
  compact?: boolean;
  legacyThumbnail?: boolean;
}) {
  const attachments = useMemo(() => attachmentTiles(html, names).map(file =>
    !expanded && file.src && (video || attachmentKind(file.name) === "video") ? { ...file, src: null } : file
  ), [html, names, video, expanded]);
  return <AttachmentGallery
    attachments={attachments}
    label={`${fileLabel} × ${attachments.length}`}
    expanded={expanded}
    compact={compact}
    className="clipboard-attachment-gallery"
    thumbnailClassName={legacyThumbnail ? "image-preview" : undefined}
  />;
}
