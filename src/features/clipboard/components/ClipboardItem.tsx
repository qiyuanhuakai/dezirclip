import {
    ItemCard, ItemCardAction, ItemCardBadge, ItemCardBadges, ItemCardContent, ItemCardImage, ItemCardMeta, ItemCardPlaceholder,
} from "@deziro/ui-react/patterns";
import { Button, Field } from "@deziro/ui-react/controls";
import { ClipboardAttachments } from "./ClipboardAttachments";
import { HistoryCardThemeScope } from "./historyCardThemeScope";
import { isBuiltinTheme } from "../../../shared/lib/themePackage";
import { PreviewOpacityContext } from "../../../shared/hooks/usePreviewPreferences";
import { lazy, Suspense, useContext, useRef, useEffect, useState, useMemo, useCallback, memo } from "react";
import { motion } from "framer-motion";
import { derivedCopySource, invoke } from "../../../shared/lib/desktopInvoke";
import { startNativeFileDrag } from "../../../shared/lib/nativeFileDrag";
import { getCurrentWindow } from "../../../shared/lib/desktopWindow";
import { useOcrRow } from "../hooks/useOcrRow";
import {
    Pin,
    PinOff,
    Eye,
    EyeOff,
    ExternalLink,
    Tag,
    X,
    Plus,
    GripVertical,
    Edit2,
    FileText
} from "lucide-react";
import type { ClipboardItemProps } from "../types";
import type { ClipboardEntry } from "../../../shared/types";
import { getConciseTime, getTagColor } from "../../../shared/lib/utils";
import HtmlContent from "../../../shared/components/HtmlContent";
import { isSensitiveEntry } from "../../../shared/lib/privacyRuntime";
import { hasHistoryPreviewText, type HistoryPreviewContent, type HistoryPreviewPhase } from "../../../shared/lib/historyPreview";
import { useImagePreview } from "../../../shared/hooks/useImagePreview";
import { extractRichImageFallback, resolveRichImageSrc } from "../../../shared/lib/richPreview";
import { getHistorySourceAppIcon, getSourceAppIcon, peekSourceAppIcon } from "../../../shared/lib/sourceAppIcon";
import { getContentTypeIcon } from "../../../shared/lib/contentTypeIcon";
import { createFrameThrottle } from "../../../shared/lib/frameThrottle";
import { sameListById } from "../../../shared/lib/sameListById";
import { ClipboardOcrResult } from "./ClipboardOcrResult";
import type { TransformKindDto } from "./ItemContextMenu";
import { claimHistoryContextMenu } from "./historyContextMenuSession";
import type { CompactPreviewRect } from "./compactPreviewPosition";
import { COMPACT_PREVIEW_LABEL, hideCompactPreviewGlobal, leaveCompactPreview, showCompactPreview as requestCompactPreview,
    holdNativeDialogBlur, setIgnoreBlurSafe, ownsCompactPreview, previewScrollIdle, subscribePreviewScroll, type CompactPreviewAnchor } from "./compactPreviewController";
export { hideCompactPreviewGlobal } from "./compactPreviewController";
import { resolveContextMenuPoint } from "./contextMenuPosition";
import { beginPrivacyAccess, captureHistoryEntryAccess, getPrivacyViewState, invokePrivacyBound, refreshPrivacyAfterConfirmation, submitPrivacyFeedback, subscribePrivacyInvalidation } from "../../../shared/lib/privacySession";
import { createPrivacyFeedback } from "../../../shared/lib/privacyFeedback";
import type { PrivacyFeedbackAction } from "../../../shared/lib/privacySession";
import { ask } from "../../../shared/desktop/dialog";
import { capturePrivacyMetadataIntent } from "../../../shared/lib/privacyMetadataIntent";
import type { PrivacyMetadataIntent } from "../../../shared/lib/privacyMetadataIntent";

import { compactPreviewLog, richPreviewFailureLog } from "../../../shared/lib/compactPreviewLog";

const toCompactPreviewRect = (rect: DOMRect): CompactPreviewRect => ({
    left: rect.left, top: rect.top, right: rect.right, bottom: rect.bottom
});

// `list_transform_kinds` answers from a compile-time table, so one fetch for
// the whole app is enough. Every mounted row used to ask for its own copy.
let transformKindsRequest: Promise<TransformKindDto[]> | null = null;
// The resolved list is kept next to the request. A row that mounts after the
// first row has already fetched starts with the answer, instead of holding an
// empty list until a promise it did not need hands it the same data back.
let transformKindsCache: TransformKindDto[] | null = null;

const fetchTransformKinds = (): Promise<TransformKindDto[]> => {
    if (!transformKindsRequest) {
        transformKindsRequest = invoke<TransformKindDto[]>("list_transform_kinds")
            .then((kinds) => {
                transformKindsCache = Array.isArray(kinds) ? kinds : [];
                return transformKindsCache;
            })
            .catch((err) => {
                transformKindsRequest = null;
                throw err;
            });
    }
    return transformKindsRequest;
};

const getIcon = (type: string) => getContentTypeIcon(type);

const renderSourceAppIcon = (iconSrc: string | null, contentType: string, sourceApp: string, scoped: boolean) => {
    if (!iconSrc) {
        return getIcon(contentType);
    }

    return (
        <img
            src={iconSrc}
            alt={`${sourceApp} icon`}
            className={scoped ? "history-source-icon" : "source-app-icon"}
            loading="lazy"
        />
    );
};


const AnimatedItemCard = motion.create(ItemCard);
const ItemContextMenu = lazy(async () => ({ default: (await import("./ItemContextMenu")).ItemContextMenu }));

const ClipboardItem = ({
    item,
    isSelected,
    previewFromKeyboard = false,
    windowPinned,
    isSensitiveHidden,
    isRevealed,
    previewState,
    previewContent,
    showSensitiveVisibilityControl = true,
    isEditingTags,
    tagInput,
    theme,
    language,
    t,
    onSelect,
    onCopy,
    onToggleReveal,
    onOpen,
    onTogglePin,
    onDelete,
    onToggleTagEditor,
    onTagInput,
    onTagAdd,
    onTagDelete,
    tagColors,
    richTextSnapshotPreview = false,
    dragControls,
    id,
    compactMode,
    className,
    disableLayout,
    hideActions,
    onQRCode,
    onTransformItem,
    onTransformItemError,
    onTransformItemSuccess,
    loadFullItem,
    onEdit,
}: ClipboardItemProps & {
    showSensitiveVisibilityControl?: boolean;
    previewState?: HistoryPreviewPhase;
    previewContent?: HistoryPreviewContent;
    compactMode?: boolean;
    className?: string;
    hideActions?: boolean;
    onQRCode?: () => void;
    onTransformItem?: (kind: string) => void;
    onTransformItemError?: (kind: string, message: string) => void;
    onTransformItemSuccess?: (kind: string) => void;
    loadFullItem?: () => Promise<ClipboardEntry>;
    onEdit?: () => void;
}) => {
    const scopedCard = useContext(HistoryCardThemeScope);
    const displayPreview = previewContent?.preview ?? item.preview;
    const displayHtml = previewContent?.html_content ?? item.html_content;
    const imageMissing = item.is_external && item.file_preview_exists === false;
    const tagInputRef = useRef<HTMLInputElement>(null);
    const itemRootRef = useRef<HTMLDivElement>(null);
    const fileDragGesture = useRef(false);
    const keyboardPreviewRef = useRef(previewFromKeyboard);
    keyboardPreviewRef.current = previewFromKeyboard;
    const hiddenRef = useRef(isSensitiveHidden);
    hiddenRef.current = isSensitiveHidden;
    const contentIdentity = useRef({ item, hidden: isSensitiveHidden, generation: 0 });
    if (contentIdentity.current.item !== item || contentIdentity.current.hidden !== isSensitiveHidden) {
        contentIdentity.current = { item, hidden: isSensitiveHidden, generation: contentIdentity.current.generation + 1 };
    }
    const [localTagInput, setLocalTagInput] = useState(tagInput);
    const [snapshotFailed, setSnapshotFailed] = useState(false);
    const [richImageFallbackFailed, setRichImageFallbackFailed] = useState(false);
    const [richTextSnapshotSrc, setRichTextSnapshotSrc] = useState<string | null>(null);
    const [sourceAppIcon, setSourceAppIcon] = useState<string | null>(() => peekSourceAppIcon(item.source_app_path) ?? null);
    type MenuRequest = { anchor: HTMLDivElement; point?: { x: number; y: number } };
    const [contextMenuState, setMenuRequest] = useState<MenuRequest | null>(null);
    const currentMenu = useRef<MenuRequest | null>(null);
    const releaseMenu = useRef<(() => void) | null>(null);
    const closeContextMenu = useCallback(() => {
        currentMenu.current = null;
        setMenuRequest(null);
        releaseMenu.current?.();
        releaseMenu.current = null;
    }, []);
    const openContextMenu = (request: MenuRequest) => {
        if (!currentMenu.current) releaseMenu.current = claimHistoryContextMenu(closeContextMenu);
        currentMenu.current = request;
        setMenuRequest(request);
    };
    useEffect(() => {
        if (currentMenu.current) closeContextMenu();
    }, [closeContextMenu, item.id, item.host_instance_id]);
    useEffect(() => () => {
        currentMenu.current = null;
        releaseMenu.current?.();
        releaseMenu.current = null;
    }, []);
    const [privacyFeedbackPending, setPrivacyFeedbackPending] = useState(false);
    const [privacyFeedback] = useState(createPrivacyFeedback);
    useEffect(() => {
        setPrivacyFeedbackPending(false);
        return privacyFeedback.cancel;
    }, [privacyFeedback, item.id, item.host_instance_id]);
    const [metadataActionPending, setMetadataActionPending] = useState(false);
    const metadataActionRunning = useRef(false);
    const metadataMounted = useRef(true);
    useEffect(() => { metadataMounted.current = true; return () => { metadataMounted.current = false; }; }, []);
    const runMetadataAction = useCallback(async (action: (intent: PrivacyMetadataIntent) => void | Promise<void>) => {
        if (metadataActionRunning.current) return;
        const intent = capturePrivacyMetadataIntent(getPrivacyViewState());
        if (!intent) { onTransformItemError?.("privacy_metadata", t("privacy_action_failed")); return; }
        metadataActionRunning.current = true;
        setMetadataActionPending(true);
        let release: (() => void) | undefined;
        try {
            release = await holdNativeDialogBlur();
            if (!metadataMounted.current) return;
            await action(intent);
        } catch {
            if (metadataMounted.current) onTransformItemError?.("privacy_metadata", t("privacy_action_failed"));
        } finally {
            release?.();
            metadataActionRunning.current = false;
            if (metadataMounted.current) setMetadataActionPending(false);
        }
    }, [onTransformItemError, t]);
    const [transformKinds, setTransformKinds] = useState<TransformKindDto[]>(
        () => transformKindsCache ?? []
    );
    const { state: ocr, controller: ocrController } = useOcrRow(item, isSensitiveHidden);
    const ocrStatus = ocr.status;
    const sensitiveContent = isSensitiveEntry(item);
    useEffect(() => subscribePrivacyInvalidation(scope => {
        if (scope === "reveal" && !sensitiveContent) return;
        contentIdentity.current.generation += 1;
        setRichTextSnapshotSrc(null);
        closeContextMenu();
    }), [closeContextMenu, sensitiveContent]);
    const imagePreview = useImagePreview(
        item,
        item.content_type === "image" && !isSensitiveHidden && !(item.is_external && item.file_preview_exists === false)
    );
    const imageGeneration = contentIdentity.current.generation;
    const [imageFailure, setImageFailure] = useState<{ source: string; generation: number } | null>(null);
    const imageFailed = !!imagePreview.src && imageFailure?.source === imagePreview.src && imageFailure.generation === imageGeneration;
    const emptyPreviewLabel = t(previewState === "loading" ? "clipboard_preview_loading"
        : previewState === "error" ? "clipboard_preview_unavailable" : "clipboard_preview_empty");
    const isComposing = useRef(false);
    const richSnapshotImgRef = useRef<HTMLImageElement | null>(null);
    const richSnapshotFallbackTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
    const hoverTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
    const hoverAnchorRef = useRef<CompactPreviewAnchor | null>(null);
    // One measurement per frame at most, applied inside the frame callback so
    // the layout is read after the frame's own writes rather than forcing one
    // on every pointer event.
    const hoverAnchorThrottle = useMemo(
        () =>
            createFrameThrottle<{
                clientX: number;
                clientY: number;
                screenX: number;
                screenY: number;
                element: HTMLElement;
            }>(
                ({ clientX, clientY, screenX, screenY, element }) => {
                    if (!element.isConnected) return;
                    hoverAnchorRef.current = {
                        clientX,
                        clientY,
                        screenX,
                        screenY,
                        itemRect: toCompactPreviewRect(element.getBoundingClientRect())
                    };
                },
                (cb) => requestAnimationFrame(cb),
                (handle) => cancelAnimationFrame(handle)
            ),
        []
    );
    const windowLabelRef = useRef<string>(getCurrentWindow().label);
    const richTextFallback = useMemo(() => {
        if (item.content_type !== "rich_text" || !displayHtml) return null;
        const { cleanHtml, imagePayload } = extractRichImageFallback(displayHtml);
        return {
            cleanHtml: cleanHtml || displayHtml,
            imageSrc: resolveRichImageSrc(imagePayload)
        };
    }, [item.content_type, displayHtml]);
    const richTextCleanHtml = richTextFallback?.cleanHtml || displayHtml || "";
    const richTextSnapshotDisplayMaxHeight = compactMode ? 40 : 64;
    const richTextSnapshotRenderMaxHeight = compactMode ? 100 : 200;
    const snapshotPreviewEnabled = !!richTextSnapshotPreview;
    const useRichImageFallback = snapshotPreviewEnabled && !richImageFallbackFailed && !!richTextFallback?.imageSrc;
    const shouldGenerateSnapshot =
        snapshotPreviewEnabled &&
        !snapshotFailed &&
        item.content_type === "rich_text" &&
        !!displayHtml &&
        !!richTextCleanHtml &&
        !useRichImageFallback;
    useEffect(() => {
        if (!shouldGenerateSnapshot) {
            setRichTextSnapshotSrc(null);
            return;
        }
        let cancelled = false;
        import("../../../shared/lib/richTextSnapshot")
            .then(({ getRichTextSnapshotDataUrl }) => {
                if (cancelled) return;
                const snapshot = getRichTextSnapshotDataUrl(richTextCleanHtml, {
                    width: compactMode ? 360 : 560,
                    maxHeight: richTextSnapshotRenderMaxHeight
                });
                if (!cancelled) {
                    setRichTextSnapshotSrc(snapshot);
                }
            })
            .catch(() => {
                if (!cancelled) {
                    setRichTextSnapshotSrc(null);
                }
            });
        return () => {
            cancelled = true;
        };
    }, [shouldGenerateSnapshot, richTextCleanHtml, compactMode, richTextSnapshotRenderMaxHeight]);
    const effectiveRichTextSnapshotSrc = shouldGenerateSnapshot ? richTextSnapshotSrc : null;
    const richTextPreviewSrc = useRichImageFallback
        ? (richTextFallback?.imageSrc || null)
        : effectiveRichTextSnapshotSrc;
    const useSnapshotPreviewImage = shouldGenerateSnapshot && !!effectiveRichTextSnapshotSrc;

    useEffect(() => {
        let cancelled = false;
        if (item.host_instance_id) {
            setSourceAppIcon(null);
            void getHistorySourceAppIcon(item).then(icon => {
                if (!cancelled) setSourceAppIcon(icon);
            });
            return () => { cancelled = true; };
        }
        const sourceAppPath = item.source_app_path?.trim();
        const cachedIcon = peekSourceAppIcon(sourceAppPath);

        if (cachedIcon !== undefined) {
            setSourceAppIcon(cachedIcon ?? null);
            return () => {
                cancelled = true;
            };
        }

        setSourceAppIcon(null);
        if (!sourceAppPath) {
            return () => {
                cancelled = true;
            };
        }

        getSourceAppIcon(sourceAppPath).then((icon) => {
            if (!cancelled) {
                setSourceAppIcon(icon);
            }
        });

        return () => {
            cancelled = true;
        };
    }, [item.source_app_path, item.host_instance_id, item.id, item.timestamp]);

    const previewOpacity = useContext(PreviewOpacityContext);
    const previewOwner = useRef({});
    const hideCompactPreview = () => hideCompactPreviewGlobal(previewOwner.current);
    const showCompactPreview = (anchor: CompactPreviewAnchor, fromKeyboard = false) => {
        const generation = contentIdentity.current.generation;
        const rootStyle = getComputedStyle(document.documentElement);
        const fontSize = (name: string) => {
            const value = parseInt(rootStyle.getPropertyValue(name));
            return Number.isFinite(value) ? value : undefined;
        };
        return requestCompactPreview(previewOwner.current, anchor, {
            id: item.id, expectedHostInstanceId: item.host_instance_id,
            allowSensitive: isSensitiveEntry(item) && isRevealed,
            language, theme, richTextSnapshotPreview, previewOpacity,
            colorMode: document.documentElement.classList.contains("dark-mode") ? "dark" : "light",
            clipboardItemFontSize: fontSize("--clipboard-item-font-size"),
            clipboardTagFontSize: fontSize("--clipboard-tag-font-size")
        }, () => fromKeyboard ? keyboardPreviewRef.current : hoverAnchorRef.current !== null,
            () => !hiddenRef.current && contentIdentity.current.generation === generation
                && (!fromKeyboard || keyboardPreviewRef.current), fromKeyboard);
    };

    const scheduleHover = () => {
        if (hoverTimerRef.current !== null || isSensitiveHidden || currentMenu.current || ownsCompactPreview(previewOwner.current)) return;
        previewScrollIdle();
        hoverTimerRef.current = setTimeout(() => {
            hoverTimerRef.current = null;
            const anchor = hoverAnchorRef.current;
            const node = itemRootRef.current;
            if (!currentMenu.current && anchor && node?.isConnected && node.matches(":hover")) {
                if (!previewScrollIdle()) { scheduleHover(); return; }
                void showCompactPreview({ ...anchor, itemRect: toCompactPreviewRect(node.getBoundingClientRect()) });
            }
        }, 300);
    };
    const trackHover = (event: React.MouseEvent<HTMLElement>) => {
        if (isSensitiveHidden || currentMenu.current) return;
        hoverAnchorThrottle.schedule({
            clientX: event.clientX, clientY: event.clientY, screenX: event.screenX, screenY: event.screenY,
            element: event.currentTarget
        });
        scheduleHover();
    };
    useEffect(() => {
        void hideCompactPreviewGlobal(previewOwner.current);
        if (hoverTimerRef.current !== null) clearTimeout(hoverTimerRef.current);
        hoverTimerRef.current = null;
        const resumeHover = () => {
            if (hoverTimerRef.current !== null) clearTimeout(hoverTimerRef.current);
            hoverTimerRef.current = null;
            // A refreshed or scrolled row under a stationary pointer may not
            // receive another enter event after the previous preview is hidden.
            if (hoverAnchorRef.current && itemRootRef.current?.matches(":hover")) scheduleHover();
        };
        resumeHover();
        const stop = subscribePreviewScroll(resumeHover);
        return () => {
            stop();
            if (hoverTimerRef.current !== null) clearTimeout(hoverTimerRef.current);
            hoverTimerRef.current = null;
        };
    }, [item, isSensitiveHidden]);
    useEffect(() => {
        if (!previewFromKeyboard || isSensitiveHidden) return;
        let timer: ReturnType<typeof setTimeout>;
        const present = () => {
            const node = itemRootRef.current;
            if (!node?.isConnected || !keyboardPreviewRef.current) return;
            if (!previewScrollIdle()) { timer = setTimeout(present, 100); return; }
            const rect = node.getBoundingClientRect();
            const clientX = rect.right - 16;
            const clientY = Math.max(0, Math.min(window.innerHeight, rect.top + rect.height / 2));
            void showCompactPreview({ clientX, clientY, screenX: window.screenX + clientX,
                screenY: window.screenY + clientY, itemRect: toCompactPreviewRect(rect) }, true);
        };
        const stop = subscribePreviewScroll(() => { clearTimeout(timer); timer = setTimeout(present, 300); });
        timer = setTimeout(present, 200);
        return () => { stop(); clearTimeout(timer); void hideCompactPreviewGlobal(previewOwner.current); };
    }, [previewFromKeyboard, isSensitiveHidden, item]);

    // Sync local state when prop changes (e.g. when editor opens)
    useEffect(() => {
        setLocalTagInput(tagInput);
    }, [tagInput]);

    useEffect(() => {
        setSnapshotFailed(false);
        setRichImageFallbackFailed(false);
    }, [item.id, displayHtml, richTextSnapshotPreview, compactMode]);

    useEffect(() => {
        if (richSnapshotFallbackTimerRef.current) {
            clearTimeout(richSnapshotFallbackTimerRef.current);
            richSnapshotFallbackTimerRef.current = null;
        }
        if (!useSnapshotPreviewImage) return;

        // Safety net: some WebView failures do not reliably fire <img onError>.
        richSnapshotFallbackTimerRef.current = setTimeout(() => {
            const img = richSnapshotImgRef.current;
            if (!img || !img.complete || img.naturalWidth <= 0 || img.naturalHeight <= 0) {
                richPreviewFailureLog("snapshot image timeout -> fallback to html", {
                    itemId: item.id,
                    hasImageElement: !!img,
                    complete: img?.complete ?? false,
                    naturalWidth: img?.naturalWidth ?? 0,
                    naturalHeight: img?.naturalHeight ?? 0
                });
                setSnapshotFailed(true);
            }
        }, 700);

        return () => {
            if (richSnapshotFallbackTimerRef.current) {
                clearTimeout(richSnapshotFallbackTimerRef.current);
                richSnapshotFallbackTimerRef.current = null;
            }
        };
    }, [useSnapshotPreviewImage, effectiveRichTextSnapshotSrc, item.id]);

    useEffect(() => {
        if (isEditingTags && tagInputRef.current) {
            tagInputRef.current.focus();
        }
    }, [isEditingTags]);

    useEffect(() => {
        if (isSensitiveHidden) {
            hideCompactPreview();
        }
    }, [isSensitiveHidden]);

    useEffect(() => {
        return () => {
            if (hoverTimerRef.current) clearTimeout(hoverTimerRef.current);
            hoverAnchorRef.current = null;
            void hideCompactPreviewGlobal(previewOwner.current);
        };
    }, []);

    useEffect(() => {
        fetchTransformKinds()
            .then((kinds) => {
                if (kinds && Array.isArray(kinds)) {
                    // The answer is the same for every row and is usually already
                    // in hand by the time this resolves. A freshly allocated array
                    // with identical contents is still a new value to a state
                    // setter, and it arrives after mount, so it re-rendered the
                    // whole row a second time for every row that scrolled into
                    // view. Handing back the previous list settles for "no
                    // change" and skips that render.
                    setTransformKinds((prev) => (sameListById(prev, kinds) ? prev : kinds));
                }
            })
            .catch(() => {});
    }, []);

    const shareInFlightRef = useRef(false);

    const handleOcr = useCallback(() => {
        void ocrController.recognize().catch(() => onTransformItemError?.("privacy_read", t("privacy_reveal_first")));
    }, [ocrController, onTransformItemError, t]);

    const handleTransform = useCallback((kind: string) => {
        const access = beginPrivacyAccess();
        if (!access || isSensitiveHidden) { onTransformItemError?.(kind, t("privacy_reveal_first")); return; }
        const generation = contentIdentity.current.generation;
        const proceed = (text: string) => {
            if (!access.isCurrent() || generation !== contentIdentity.current.generation || hiddenRef.current) return;
            invoke("copy_to_clipboard", {
                content: text,
                contentType: "text",
                paste: false,
                id: 0,
                deleteAfterUse: false,
                pasteWithFormat: false,
                moveToTop: false,
                pasteImageAsBase64: false,
                ...derivedCopySource(item, isSensitiveEntry(item), access.epoch),
            })
                .then(() => onTransformItemSuccess?.(kind))
                .catch((err) => {
                    const msg = err instanceof Error ? err.message : String(err);
                    onTransformItemError?.(kind, msg);
                });
        };
        onTransformItem?.(kind);
        const transform = (entry: ClipboardEntry) => {
            if (!access.isCurrent() || generation !== contentIdentity.current.generation || hiddenRef.current) return;
            return invoke<string>("transform_text", { text: entry.content, kind })
            .then((result) => {
                if (!access.isCurrent() || generation !== contentIdentity.current.generation || hiddenRef.current) return;
                if (result) {
                    proceed(result);
                } else {
                    onTransformItemError?.(kind, "transform returned empty result");
                }
            })
            .catch((err) => {
                const msg = err instanceof Error ? err.message : String(err);
                onTransformItemError?.(kind, msg);
            });
        };
        if (loadFullItem) {
            void loadFullItem().then(transform).catch((error: unknown) => {
                onTransformItemError?.(kind, error instanceof Error ? error.message : String(error));
            });
        } else {
            void transform(item);
        }
    }, [item, loadFullItem, onTransformItem, onTransformItemError, onTransformItemSuccess, isSensitiveHidden, t]);

    const handleImageBase64Copy = useCallback(async () => {
        if (item.content_type !== "image") return;
        const access = beginPrivacyAccess();
        if (!access || isSensitiveHidden) { onTransformItemError?.("privacy_read", t("privacy_reveal_first")); return; }
        try {
            await invoke("copy_to_clipboard", {
                content: item.content,
                contentType: "image",
                paste: false,
                id: item.id,
                deleteAfterUse: false,
                pasteWithFormat: false,
                moveToTop: false,
                pasteImageAsBase64: true,
                expectedHostInstanceId: item.host_instance_id,
                expectedPrivacyEpoch: isSensitiveEntry(item) ? access.epoch : undefined,
                ...(import.meta.env.MODE === "mygo" ? { viewEpoch: access.epoch } : {})
            });
            onTransformItemSuccess?.("image_base64");
        } catch (err) {
            const msg = err instanceof Error ? err.message : String(err);
            onTransformItemError?.("image_base64", msg);
        }
    }, [item, onTransformItemError, onTransformItemSuccess, isSensitiveHidden, t]);

    const handlePasteOcr = useCallback(async () => {
        try {
            if (await ocrController.copy()) onTransformItemSuccess?.("paste_ocr");
        } catch {
            onTransformItemError?.("privacy_read", t("native_ocr_copy_failed"));
        }
    }, [ocrController, onTransformItemError, onTransformItemSuccess, t]);

    const handleShare = useCallback(async () => {
        if (shareInFlightRef.current) {
            onTransformItemError?.("share", t("share_in_progress"));
            return;
        }
        shareInFlightRef.current = true;
        try {
            const access = beginPrivacyAccess();
            if (!access || isSensitiveHidden) { onTransformItemError?.("privacy_read", t("privacy_reveal_first")); return; }
            const generation = contentIdentity.current.generation;
            if (item.host_instance_id && item.id !== 0 && import.meta.env.MODE !== "mygo") {
                try {
                    await invoke<boolean>("share_history_entry", {
                        id: item.id,
                        expectedHostInstanceId: item.host_instance_id,
                        expectedPrivacyEpoch: access.epoch,
                        allowSensitive: isSensitiveEntry(item),
                    });
                } catch {
                    if (access.isCurrent() && generation === contentIdentity.current.generation) {
                        onTransformItemError?.("share", t("native_share_unavailable"));
                    }
                }
                return;
            }
            if (navigator.share && !["image", "video", "file", "files"].includes(item.content_type)) {
                const content = loadFullItem ? (await loadFullItem()).content : item.content;
                if (!access.isCurrent() || generation !== contentIdentity.current.generation || hiddenRef.current) return;
                await navigator.share({ text: content });
                return;
            }
            onTransformItemError?.("share", t("native_share_unavailable"));
        } catch (err) {
            if (err instanceof DOMException && err.name === "AbortError") return;
            const msg = err instanceof Error ? err.message : String(err);
            onTransformItemError?.("share", msg);
        } finally {
            shareInFlightRef.current = false;
        }
    }, [item, loadFullItem, onTransformItemError, t, isSensitiveHidden]);

    const handleContextMenuAction = useCallback((action: string) => {
        switch (action) {
            case "copy":
                onCopy(false, false);
                break;
            case "editTags":
                onToggleTagEditor(new MouseEvent("contextmenu") as never);
                break;
            case "qrCode":
                onQRCode?.();
                break;
            case "delete":
                onDelete(new MouseEvent("contextmenu") as never);
                break;
            case "pin":
                void runMetadataAction(intent => onTogglePin(new MouseEvent("contextmenu") as never, intent));
                break;
            case "share":
                void handleShare();
                break;
            case "imageBase64":
                void handleImageBase64Copy();
                break;
        }
    }, [onCopy, onToggleTagEditor, onQRCode, onDelete, onTogglePin, handleShare, handleImageBase64Copy, runMetadataAction]);
    const handlePrivacyFeedback = useCallback((action: PrivacyFeedbackAction) => {
        const id = item.id;
        const access = captureHistoryEntryAccess(id, item.host_instance_id);
        if (!access) return;
        void privacyFeedback.run(access, {
            hold: holdNativeDialogBlur,
            read: () => invokePrivacyBound("get_privacy_decision", {
                id, expectedHostInstanceId: access.hostInstanceId, expectedEpoch: access.epoch,
            }),
            confirm: decision => {
                const hint = decision.reason === "scan_incomplete" ? t("privacy_scan_incomplete")
                    : decision.reason === "suspected_sensitive" ? t("privacy_scan_suspected") : "";
                const prompt = t(action === "not_sensitive" ? "privacy_feedback_unprotect_confirm"
                    : action === "exact_exception" ? "privacy_feedback_exact_confirm"
                    : action === "ignore_source" ? "privacy_feedback_ignore_confirm" : "privacy_feedback_protect_confirm")
                    .replace("{source}", decision.source_app?.trim() || t("privacy_source_unknown"));
                return ask(hint ? `${hint}\n\n${prompt}` : prompt, { title: t("privacy_feedback_title"), kind: "warning" });
            },
            restoreFocus: confirmed => refreshPrivacyAfterConfirmation(confirmed ? access.epoch : undefined),
            submit: token => submitPrivacyFeedback(id, action, access, token),
            pending: setPrivacyFeedbackPending,
            done: () => onTransformItemSuccess?.("privacy_feedback"),
            failed: () => onTransformItemError?.("privacy_feedback", t("privacy_action_failed")),
        });
    }, [item.id, item.host_instance_id, privacyFeedback, onTransformItemError, onTransformItemSuccess, t]);

    const menuOpen = contextMenuState !== null;
    useEffect(() => {
        if (!menuOpen && !privacyFeedbackPending && !metadataActionPending) return;
        setIgnoreBlurSafe(true);
        return () => setIgnoreBlurSafe(false);
    }, [menuOpen, privacyFeedbackPending, metadataActionPending]);
    useEffect(() => {
        if (menuOpen && !document.hasFocus() && import.meta.env.MODE !== "mygo") {
            void invoke("activate_window_focus").catch(() => undefined);
        }
    }, [menuOpen]);

    const cardPartAppearance = scopedCard ? "default" : "desktop";
    const actionClassName = scopedCard ? "history-card-action" : undefined;
    const TagInput = scopedCard ? Field : "input";
    const TagButton = scopedCard ? Button : "button";
    const addTagLabel = t("native_add_tag");

    return (
        <AnimatedItemCard appearance={cardPartAppearance} data-test-clipboard-item
            ref={itemRootRef}
            id={id}
            tabIndex={-1}
            onKeyDown={event => {
                if (event.target !== event.currentTarget || event.defaultPrevented) return;
                if (event.key !== "ContextMenu" && !(event.shiftKey && event.key === "F10")) return;
                event.preventDefault();
                event.stopPropagation();
                void hideCompactPreviewGlobal();
                openContextMenu({ anchor: event.currentTarget });
            }}
            draggable={!isSensitiveHidden && ["image", "file", "files", "video"].includes(item.content_type)}
            onDragStartCapture={event => {
                if (!["image", "file", "files", "video"].includes(item.content_type)) return;
                event.preventDefault();
                event.stopPropagation();
                // A cancelled HTML drag has no browser dragend. End its bridge
                // bookkeeping before handing the gesture to the native source.
                window.dispatchEvent(new DragEvent("dragend"));
                if (isSensitiveHidden || !(event.target instanceof Element)
                    || event.target.closest("button, input, textarea, [data-history-reorder]")
                    || !["image", "file", "files", "video"].includes(item.content_type)) return;
                const access = beginPrivacyAccess();
                if (!access || !item.host_instance_id) return;
                fileDragGesture.current = true;
                void hideCompactPreviewGlobal();
                void startNativeFileDrag({ id: item.id, expectedHostInstanceId: item.host_instance_id,
                    expectedPrivacyEpoch: access.epoch, allowSensitive: isSensitiveEntry(item) })
                    .catch(error => onTransformItemError?.("file_drag", String(error)));
            }}
            selected={isSelected}
            compact={compactMode}
            layout={!disableLayout}
            initial={false}
            animate={disableLayout ? undefined : { marginBottom: 0 }}
            exit={disableLayout ? undefined : { opacity: 0, scale: 0.95 }}
            transition={disableLayout ? undefined : { duration: 0.1 }}
            className={[item.is_pinned && "pinned", className].filter(Boolean).join(" ")}
            onMouseDown={(e) => {
                fileDragGesture.current = false;
                if (!windowPinned) return;
                const target = e.target as HTMLElement;
                if (target.closest('button, input, textarea, [role="button"], [data-history-reorder]')) {
                    return;
                }
                if (target.closest('a')) {
                    return;
                }
                // Removed e.preventDefault() to allow blur of search box
            }}
            onClick={(e) => {
                if (fileDragGesture.current) { e.preventDefault(); e.stopPropagation(); return; }
                const target = e.target as HTMLElement;
                if (target.closest('button') || target.closest('input') || target.closest('textarea')) {
                    return;
                }
                void hideCompactPreviewGlobal();
                // Prevent link navigation - we want to copy, not open links
                if (target.closest('a')) {
                    e.preventDefault();
                }
                onCopy(false, false);
                onSelect();
            }}
            onContextMenu={(e) => {
                const target = e.target as HTMLElement;
                if (target.closest('button') || target.closest('input') || target.closest('textarea')) {
                    return;
                }
                if (hoverTimerRef.current) {
                    clearTimeout(hoverTimerRef.current);
                    hoverTimerRef.current = null;
                }
                void hideCompactPreviewGlobal();
                e.preventDefault();
                e.stopPropagation();
                const anchorRect = toCompactPreviewRect(e.currentTarget.getBoundingClientRect());
                const viewport = {
                    width: window.innerWidth,
                    height: window.innerHeight,
                    scale: window.devicePixelRatio || 1
                };
                const input = { clientX: e.clientX, clientY: e.clientY, anchorRect, viewport,
                    currentWindowLabel: windowLabelRef.current };
                const initial = { anchor: e.currentTarget, point: resolveContextMenuPoint({ ...input, isCompactPreviewOnTop: false }) };
                openContextMenu(initial);
                void invoke<boolean>("is_window_topmost", { label: COMPACT_PREVIEW_LABEL }).then(onTop => {
                    if (onTop && currentMenu.current === initial) {
                        openContextMenu({ anchor: initial.anchor, point: resolveContextMenuPoint({ ...input, isCompactPreviewOnTop: true }) });
                    }
                }).catch(() => undefined);
            }}
            onMouseEnter={trackHover}
            onMouseMove={trackHover}
            onMouseLeave={() => {
                if (hoverTimerRef.current !== null) clearTimeout(hoverTimerRef.current);
                hoverTimerRef.current = null;
                // Drop a frame that is still queued: applying it after the
                // pointer has already left would resurrect an anchor for an
                // item the user is no longer on.
                hoverAnchorThrottle.cancel();
                hoverAnchorRef.current = null;
                compactPreviewLog("mouseleave hide preview", { itemId: item.id });
                leaveCompactPreview(previewOwner.current);
            }}
        >
            {compactMode && item.is_pinned && <span className={scopedCard ? "history-pin-marker" : "compact-pinned-indicator"}
                title={t("pinned")} aria-hidden="true" />}
            <ItemCardMeta appearance={cardPartAppearance}
                heading={item.source_app}
                leading={dragControls && (
                        <div
                            className={scopedCard ? "history-reorder-grip" : "drag-handle"}
                            data-history-reorder
                            onPointerDown={(e) => dragControls.start(e)}
                            onClick={(e) => e.stopPropagation()}
                            style={scopedCard ? undefined : {
                                cursor: 'grab',
                                opacity: 0.5,
                                display: 'flex',
                                alignItems: 'center',
                                touchAction: 'none'
                            }}
                        >
                            <GripVertical size={14} />
                        </div>
                    )}
                icon={<>{item.is_pinned && !dragControls && <Pin size={10} className={scopedCard ? "history-source-pin" : undefined}
                            style={scopedCard ? undefined : { color: 'var(--accent-color)', marginRight: '-2px' }} />}
                        {renderSourceAppIcon(sourceAppIcon, item.content_type, item.source_app, scopedCard)}</>}
                actions={!hideActions && <>{onEdit && !isSensitiveHidden && (item.content_type === "text" || item.content_type === "code") && (
                            <ItemCardAction appearance={cardPartAppearance} className={actionClassName} title={t('common_edit')} onClick={(event) => {
                                event.stopPropagation();
                                onEdit();
                            }}><Edit2 size={12} /></ItemCardAction>
                        )}
                        {showSensitiveVisibilityControl && isSensitiveEntry(item) && (
                            <ItemCardAction appearance={cardPartAppearance} className={actionClassName}
                                active={isRevealed}
                                onClick={onToggleReveal}
                                title={isRevealed ? t('hide') : t('reveal')}
                            >
                                {isRevealed ? <EyeOff size={12} /> : <Eye size={12} />}
                            </ItemCardAction>
                        )}
                        <ItemCardAction appearance={cardPartAppearance} className={actionClassName}
                            onClick={onOpen}
                            aria-label={t('open')}
                            title={t('open')}
                        >
                            <ExternalLink size={12} />
                        </ItemCardAction>
                        <ItemCardAction appearance={cardPartAppearance} className={actionClassName}
                            active={item.is_pinned}
                            onClick={event => { event.stopPropagation(); void runMetadataAction(intent => onTogglePin(event, intent)); }}
                            disabled={metadataActionPending}
                            title={item.is_pinned ? t('unpin') : t('pin')}
                        >
                            {item.is_pinned ? <PinOff size={12} /> : <Pin size={12} />}
                        </ItemCardAction>
                        <ItemCardAction appearance={cardPartAppearance} className={actionClassName}
                            active={Boolean(item.tags?.length)}
                            onClick={onToggleTagEditor}
                            title="Tags"
                        >
                            <Tag size={12} />
                        </ItemCardAction>
                        <ItemCardAction appearance={cardPartAppearance} className={actionClassName} onClick={onDelete} title={t('delete')}>
                            <X size={12} />
                        </ItemCardAction></>}
                status={ocrStatus && ocrStatus !== "pending" && (
                    <span className={scopedCard ? "history-ocr-status" : "ocr-badge"} data-testid="ocr-badge"
                        data-status={ocrStatus === "processing" || ocrStatus === "done" || ocrStatus === "failed" ? ocrStatus : "unsupported"}>
                        {t(ocrStatus === "processing" ? "ocr_processing" : ocrStatus === "done" ? "ocr_done_label"
                            : ocrStatus === "failed" ? "ocr_failed_label" : "ocr_unsupported_label")}
                    </span>
                )}
                detail={getConciseTime(item.timestamp, language)}
            />

            <ItemCardContent appearance={cardPartAppearance} className={[item.content_type === "rich_text" && "rich-text",
                isSensitiveHidden && "privacy-concealed"].filter(Boolean).join(" ")}
                data-history-content={scopedCard ? item.content_type : undefined}
                data-image-missing={scopedCard && item.content_type === "image" && imageMissing ? true : undefined}
                data-privacy-protected={isSensitiveEntry(item) ? "true" : undefined}
                onDragStart={event => { if (isSensitiveEntry(item)) event.preventDefault(); }}>
                {isSensitiveHidden ? <div className="privacy-hidden-content">{t("privacy_sensitive_hidden")}</div>
                    : ["file", "files", "video"].includes(item.content_type) ? <ClipboardAttachments
                        compact={compactMode} fileLabel={t("type_file")} html={displayHtml} names={displayPreview || item.content}
                        video={item.content_type === "video"} legacyThumbnail={!scopedCard && !isBuiltinTheme(theme)} />
                    : item.content_type === "image" ? (
                    <ItemCardImage appearance={cardPartAppearance} key={imageGeneration} alt={t("image_preview")}
                        missing={imageMissing ? t("image_deleted") || "Image Deleted" : undefined}
                        pending={imagePreview.pending} source={imageFailed ? null : imagePreview.src}
                        unavailable={t("clipboard_image_preview_unavailable")}
                        onError={() => {
                            if (imagePreview.src) setImageFailure({ source: imagePreview.src, generation: imageGeneration });
                        }} />
                ) : item.content_type === "rich_text" && displayHtml && !isSensitiveHidden ? (
                    richTextPreviewSrc ? (
                        <img
                            ref={richSnapshotImgRef}
                            src={richTextPreviewSrc}
                            alt="rich text preview"
                            onLoad={() => {
                                if (useSnapshotPreviewImage && richSnapshotFallbackTimerRef.current) {
                                    clearTimeout(richSnapshotFallbackTimerRef.current);
                                    richSnapshotFallbackTimerRef.current = null;
                                }
                            }}
                            onError={() => {
                                if (useRichImageFallback) {
                                    richPreviewFailureLog("fallback image load error -> switch to snapshot", {
                                        itemId: item.id,
                                        srcLength: (richTextPreviewSrc || "").length
                                    });
                                    setRichImageFallbackFailed(true);
                                    return;
                                }
                                if (richSnapshotFallbackTimerRef.current) {
                                    clearTimeout(richSnapshotFallbackTimerRef.current);
                                    richSnapshotFallbackTimerRef.current = null;
                                }
                                if (effectiveRichTextSnapshotSrc) {
                                    richPreviewFailureLog("snapshot image load error -> fallback to html", {
                                        itemId: item.id,
                                        srcLength: (richTextPreviewSrc || "").length
                                    });
                                    setSnapshotFailed(true);
                                }
                            }}
                            style={{
                                width: 'auto',
                                maxWidth: '100%',
                                maxHeight: `${richTextSnapshotDisplayMaxHeight}px`,
                                display: 'block',
                                marginRight: 'auto',
                                pointerEvents: 'none',
                                borderRadius: '4px',
                                maskImage: 'linear-gradient(to bottom, black 78%, transparent 100%)',
                                WebkitMaskImage: 'linear-gradient(to bottom, black 78%, transparent 100%)'
                            }}
                        />
                    ) : (
                        <div className={compactMode ? "history-rich-preview history-rich-preview--compact" : "history-rich-preview"}>
                            <HtmlContent
                                className="rich-text-preview"
                                htmlContent={richTextCleanHtml || displayHtml}
                                fallbackText={hasHistoryPreviewText(displayPreview) ? displayPreview : emptyPreviewLabel}
                                preview
                            />
                        </div>
                    )
                ) : hasHistoryPreviewText(displayPreview) ? displayPreview : (
                    <ItemCardPlaceholder appearance={cardPartAppearance} icon={<FileText size={14} aria-hidden="true" />}>
                        {emptyPreviewLabel}
                    </ItemCardPlaceholder>
                )}
            </ItemCardContent>

            {ocrStatus === "done" && (
                <ClipboardOcrResult scoped={scopedCard} label={t("ocr_done_label")} toggleLabel={t("ocr_toggle_label")}
                    text={ocr.body === "loading" ? t("common_loading") : ocr.body === "failed" ? t("ocr_failed_label")
                        : ocr.text?.trim() ? ocr.text : t("native_ocr_empty")}
                    expanded={ocr.expanded} protectedContent={sensitiveContent} onToggle={ocrController.toggle} />
            )}

            {(item.tags?.length > 0 || isEditingTags) && (
                <ItemCardBadges appearance={cardPartAppearance}>
                    {item.tags?.map(tag => (
                        <ItemCardBadge appearance={cardPartAppearance} key={tag} color={tagColors?.[tag] || getTagColor(tag, theme)}>
                            {tag}
                            {isEditingTags && (
                                <TagButton type="button" className={scopedCard ? "history-tag-remove" : undefined}
                                    aria-label={`${t("tag_remove")} · ${tag}`}
                                    onClick={(e) => {
                                        e.stopPropagation();
                                        void runMetadataAction(intent => onTagDelete(tag, intent));
                                    }}
                                    style={scopedCard ? undefined : { background: 'none', border: 'none', padding: 0, color: 'rgba(255,255,255,0.7)', cursor: 'pointer', display: 'flex' }}
                                >
                                    <X size={8} />
                                </TagButton>
                            )}
                        </ItemCardBadge>
                    ))}

                    {isEditingTags && (
                        <div className={scopedCard ? "history-tag-editor" : undefined}
                            onClick={scopedCard ? event => event.stopPropagation() : undefined}
                            style={scopedCard ? undefined : { display: 'flex', alignItems: 'center', gap: '4px' }}>
                            <TagInput
                                label={scopedCard ? addTagLabel : undefined}
                                ref={tagInputRef}
                                type="text"
                                value={localTagInput}
                                onCompositionStart={() => {
                                    isComposing.current = true;
                                }}
                                onCompositionEnd={(e) => {
                                    isComposing.current = false;
                                    const val = (e.target as HTMLInputElement).value;
                                    setLocalTagInput(val);
                                    onTagInput(val);
                                }}
                                onMouseDown={() => {
                                    invoke('activate_window_focus').catch(console.error);
                                }}
                                onFocus={() => {
                                    invoke('activate_window_focus').catch(console.error);
                                }}
                                onChange={(e) => {
                                    const val = e.target.value;
                                    setLocalTagInput(val);
                                    if (!isComposing.current) {
                                        onTagInput(val);
                                    }
                                }}
                                onKeyDown={(e) => {
                                    if (e.key === 'Enter' && !isComposing.current) {
                                        void runMetadataAction(intent => onTagAdd(intent));
                                    }
                                }}
                                className={scopedCard ? undefined : "tag-input"}
                                placeholder={scopedCard ? undefined : "New tag..."}
                                style={scopedCard ? undefined : {
                                    background: 'var(--bg-input)',
                                    border: 'none',
                                    borderRadius: '0',
                                    padding: '2px 4px',
                                    fontSize: '10px',
                                    color: 'var(--text-primary)',
                                    width: '60px',
                                    outline: 'none'
                                }}
                                onClick={e => e.stopPropagation()}
                            />
                            <TagButton type="button" aria-label={addTagLabel}
                                onClick={(e) => {
                                    e.stopPropagation();
                                    void runMetadataAction(intent => onTagAdd(intent));
                                }}
                                className={scopedCard ? "history-tag-add" : "btn-icon"}
                                style={scopedCard ? undefined : { padding: '2px', height: '16px', width: '16px' }}
                            >
                                <Plus size={10} />
                            </TagButton>
                        </div>
                    )}
                </ItemCardBadges>
            )}
            {contextMenuState && <Suspense fallback={null}>
                <ItemContextMenu
                    anchor={contextMenuState.anchor}
                    point={contextMenuState.point}
                    theme={scopedCard && isBuiltinTheme(theme) ? theme : undefined}
                    entry={item}
                    onClose={closeContextMenu}
                    onCopy={(withFormat) => onCopy(!!withFormat, false)}
                    onEdit={isSensitiveHidden ? undefined : onEdit}
                    editLabel={t('common_edit')}
                    onEditTags={() => handleContextMenuAction("editTags")}
                    onQRCode={() => handleContextMenuAction("qrCode")}
                    onDelete={() => handleContextMenuAction("delete")}
                    onPin={() => handleContextMenuAction("pin")}
                    onShare={() => handleContextMenuAction("share")}
                    onImageBase64={() => handleContextMenuAction("imageBase64")}
                    onTransform={handleTransform}
                    onOcr={handleOcr}
                    onPasteOcr={() => handlePasteOcr()}
                    onPrivacyFeedback={action => { void handlePrivacyFeedback(action); }}
                    transformKinds={transformKinds}
                    language={language}
                    ocrRunning={ocr.recognizing || ocrStatus === "processing"}
                    ocrReady={ocrStatus === "done" && (ocr.body !== "loaded" || !!ocr.text?.trim())}
                />
            </Suspense>}
        </AnimatedItemCard>
    );
};

export default memo(ClipboardItem);
