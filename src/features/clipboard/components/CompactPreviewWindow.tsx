import { ClipboardAttachments } from "./ClipboardAttachments";
import { attachmentTiles } from "../../../shared/lib/attachmentPreview";
import { useEffect, useLayoutEffect, useMemo, useState, useRef, useSyncExternalStore } from "react";
import { emitTo, listen } from "@tauri-apps/api/event";
import { getCurrentWindow } from "@tauri-apps/api/window";
import {
    AppWindow,
    Clock
} from "lucide-react";
import HtmlContent from "../../../shared/components/HtmlContent";
import { getConciseTime } from "../../../shared/lib/utils";
import { previewMount, type PreviewRequest } from "./compactPreviewProtocol";
import { createPreviewPresentation } from "../controller/previewPresentation";
import { isRamImageSource } from "../../../shared/lib/privacyRuntime";
import { getRichTextSnapshotDataUrl } from "../../../shared/lib/richTextSnapshot";
import { getRichPreviewData } from "../../../shared/lib/richPreviewState";
import { richPreviewPresentation } from "../../../shared/lib/richPreviewPresentation";
import { getHistorySourceAppIcon } from "../../../shared/lib/sourceAppIcon";
import type { PreviewPayload } from "../controller/previewContent";
import { getContentTypeIcon } from "../../../shared/lib/contentTypeIcon";
import { usePrivacySession } from "../../../shared/hooks/usePrivacySession";
import { prepareOwnedPreview, invokePrivacyBound, subscribePrivacyInvalidation } from "../../../shared/lib/privacySession";
import { clearRichTextSnapshots } from "../../../shared/lib/richTextSnapshot";
import type { ClipboardEntry } from "../../../shared/types";
import { isPinnedPreviewLabel } from "../../../shared/lib/previewWindowLabels";
import { usePreviewPreferences } from "../../../shared/hooks/usePreviewPreferences";
import { savePreviewPreference } from "../../../shared/lib/previewPreferenceClient";
import { PreviewToolbar, PreviewResizeHandles, type PreviewZoom } from "./PreviewToolbar";
import { ImageViewer } from "@deziro/ui-react/patterns";
import { PinnedVideoPreview } from "./PinnedVideoPreview";
import { translations } from "../../../locales";

import { compactPreviewLog, richPreviewFailureLog } from "../../../shared/lib/compactPreviewLog";

const getIcon = (type: string) => getContentTypeIcon(type);

function PreviewSourceIcon({ entry }: { entry: PreviewPayload }) {
    const [icon, setIcon] = useState<string | null>(null);
    useEffect(() => {
        let current = true;
        void getHistorySourceAppIcon({
            id: entry.id, host_instance_id: entry.expectedHostInstanceId, timestamp: entry.timestamp ?? 0,
        }).then(src => { if (current) setIcon(src); });
        return () => { current = false; };
    }, [entry]);
    return icon ? <img src={icon} alt="" width={14} height={14} draggable={false} onError={() => setIcon(null)} />
        : <AppWindow size={14} aria-hidden="true" />;
}

const CompactPreviewWindow = ({ appearanceReady = true }: { appearanceReady?: boolean }) => {
    const pinned = isPinnedPreviewLabel(getCurrentWindow().label);
    const privacyState = usePrivacySession();
    const [preview] = useState(() => createPreviewPresentation(pinned, {
        prepare: (request, current) => prepareOwnedPreview(request.privacyEpoch, current, request.allowSensitive),
        read: (request, full) => invokePrivacyBound<ClipboardEntry>(
            full ? "get_privacy_entry" : "get_history_resource_preview",
            { id: request.id, expectedHostInstanceId: request.expectedHostInstanceId, expectedEpoch: request.privacyEpoch,
                ...(full ? { reveal: request.allowSensitive } : { maxDimension: 560, includeVideoFrame: true }) }),
        unavailable: request => {
            void emitTo("main", "compact-preview-failed", { requestId: request.requestId }).catch(() => undefined);
        },
        pin: requestId => emitTo("main", "compact-preview-pin", { requestId }),
    }));
    const { request, payload: loaded, concealed, presented, pinPending, actionFailed } =
        useSyncExternalStore(preview.subscribe, preview.getSnapshot);
    const privacyEpoch = privacyState.phase === "ready" ? privacyState.snapshot?.privacy_epoch : undefined;
    const payload = loaded?.privacyEpoch === privacyEpoch ? loaded : null;
    const { preferences, reload: reloadPreferences } = usePreviewPreferences();
    const [opacityDraft, setOpacityDraft] = useState<number | null>(null);
    const opacityRevision = useRef(0);
    const opacity = opacityDraft ?? preferences.opacity;
    const [zoom, setZoom] = useState<PreviewZoom>("fit");
    const [fitZoom, setFitZoom] = useState(1);
    useLayoutEffect(() => { if (payload) setZoom("fit"); }, [payload]);
    useEffect(() => { document.documentElement.style.setProperty("--preview-surface-opacity", String(opacity / 100)); }, [opacity]);
    const saveOpacity = (value: number) => {
        const revision = ++opacityRevision.current;
        const report = preview.captureActionStatus();
        setOpacityDraft(value);
        const finish = (failed: boolean) => {
            if (revision !== opacityRevision.current) return;
            setOpacityDraft(null);
            report(failed);
        };
        void savePreviewPreference("opacity", value).then(reloadPreferences).then(() => finish(false), () => finish(true));
    };
    const runWindowAction = (action: () => Promise<void>) => {
        const report = preview.captureActionStatus();
        void action().catch(() => report(true));
    };
    const [previewListenerReady, setPreviewListenerReady] = useState(false);
    useEffect(() => subscribePrivacyInvalidation(scope => {
        if (preview.invalidatePrivacy(scope)) clearRichTextSnapshots();
    }), [preview]);
    useEffect(() => {
        if (!previewListenerReady || !appearanceReady) return;
        const window = getCurrentWindow();
        const mounted = () => emitTo("main", "compact-preview-mounted", {
            label: window.label, ...previewMount(location),
        });
        const stop = window.listen("compact-preview-probe", () => { void mounted().catch(() => undefined); });
        void stop.then(mounted).catch(() => undefined);
        return () => { void stop.then(unlisten => unlisten()).catch(() => undefined); };
    }, [previewListenerReady, appearanceReady]);
    const [snapshotFailed, setSnapshotFailed] = useState(false);
    const [richImageFallbackFailed, setRichImageFallbackFailed] = useState(false);
    const richSnapshotImgRef = useRef<HTMLImageElement | null>(null);
    const richSnapshotFallbackTimerRef = useRef<number | null>(null);
    const containerRef = useRef<HTMLDivElement | null>(null);
    const metaRef = useRef<HTMLDivElement | null>(null);
    const contentRef = useRef<HTMLDivElement | null>(null);
    const dividerRef = useRef<HTMLDivElement | null>(null);
    const requestResizeRef = useRef<(() => void) | null>(null);
    const previewBoundsRef = useRef({ width: 560, height: 560, mediaWidth: 520, mediaHeight: 360 });
    const lastSentSizeRef = useRef<{ requestId: string; width: number; height: number } | null>(null);
    const singleMediaSource = useMemo(() => {
        if (!payload) return null;
        if (payload.contentType === "image") return isRamImageSource(payload.content) ? payload.content : null;
        if (!["file", "files", "video"].includes(payload.contentType)) return null;
        const files = attachmentTiles(payload.htmlContent, payload.preview || payload.content);
        return files.length === 1 ? files[0].src : null;
    }, [payload]);
    const playable = useMemo(() => {
        if (!pinned || !payload || payload.protectedContent || payload.allowSensitive
            || !["file", "files", "video"].includes(payload.contentType)) return false;
        const files = attachmentTiles(payload.htmlContent, payload.preview || payload.content);
        return files.length === 1 && /\.(mp4|m4v|mov|webm|mkv|avi|wmv)$/i.test(files[0].name);
    }, [payload, pinned]);
    useEffect(() => {
        if (!pinned) return;
        const invalidate = preview.invalidateEntry;
        const subscriptions = [
            listen<number>("clipboard-removed", event => invalidate(event.payload)),
            listen<{ id: number }>("clipboard-captured", event => invalidate(event.payload.id)),
        ];
        return () => subscriptions.forEach(subscription => { void subscription.then(stop => stop(), () => undefined); });
    }, [pinned, preview]);
    const richPreviewData = useMemo(() => getRichPreviewData(payload), [payload?.contentType, payload?.htmlContent]);
    const richImageFallbackSrc = richPreviewData.imageSrc;
    const effectiveRichImageFallbackSrc = richImageFallbackFailed ? null : richImageFallbackSrc;
    const richPresentation = useMemo(() => richPreviewPresentation(richPreviewData.cleanHtml, effectiveRichImageFallbackSrc),
        [richPreviewData.cleanHtml, effectiveRichImageFallbackSrc]);
    const richTextSnapshotHtml = richPreviewData.cleanHtml || payload?.htmlContent || "";
    const richTextSnapshotSrc = useMemo(() => {
        if (!payload || payload.contentType !== "rich_text" || !payload.htmlContent) return null;
        if (!payload.richTextSnapshotPreview) return null;
        if (richPresentation.containsImages) return null;
        return getRichTextSnapshotDataUrl(richTextSnapshotHtml, {
            width: 560,
            maxHeight: 1200
        });
    }, [payload?.contentType, payload?.htmlContent, payload?.richTextSnapshotPreview, richTextSnapshotHtml, richPresentation.containsImages]);
    const effectiveRichTextSnapshotSrc = snapshotFailed ? null : richTextSnapshotSrc;
    const useSnapshotPreviewImage = !(effectiveRichImageFallbackSrc && !richPresentation.html) && !!effectiveRichTextSnapshotSrc;

    useEffect(() => {
        document.body.classList.add("compact-preview");
        document.body.classList.toggle("pinned-preview", pinned);
        compactPreviewLog("window mounted", { label: getCurrentWindow().label });
        let disposed = false;
        const unlisten = getCurrentWindow().listen<PreviewRequest>("compact-preview-update", (event) => {
            const request = event.payload;
            if (disposed || !preview.accept(request)) return;
            lastSentSizeRef.current = null;
            const mediaWidth = Math.max(1, Math.min(520, request.maxWidth - 32));
            const mediaHeight = Math.max(1, request.maxHeight - (pinned ? 120 : 90));
            previewBoundsRef.current = { width: request.maxWidth, height: request.maxHeight, mediaWidth, mediaHeight };
            const root = document.documentElement;
            root.style.setProperty("--preview-max-width", `${request.maxWidth}px`);
            root.style.setProperty("--preview-max-height", `${request.maxHeight}px`);
            root.style.setProperty("--preview-media-max-width", `${mediaWidth}px`);
            root.style.setProperty("--preview-media-max-height", `${mediaHeight}px`);
            root.style.setProperty("--preview-min-width", `${Math.min(320, request.maxWidth)}px`);
        });
        const clear = () => {
            preview.clear();
            lastSentSizeRef.current = null;
            clearRichTextSnapshots();
        };
        const unlistenClear = getCurrentWindow().listen("compact-preview-clear", clear);
        const unlistenPresented = getCurrentWindow().listen<{ requestId: string }>("compact-preview-presented", event => {
            preview.markPresented(event.payload?.requestId);
        });
        const unlistenPinFailure = getCurrentWindow().listen<{ requestId: string }>("compact-preview-pin-failed", event => {
            preview.pinFailed(event.payload?.requestId);
        });
        const subscriptions = [unlisten, unlistenClear, unlistenPresented, unlistenPinFailure];
        void Promise.all(subscriptions).then(() => { if (!disposed) setPreviewListenerReady(true); }).catch(() => undefined);
        return () => {
            disposed = true;
            preview.dispose();
            subscriptions.forEach(subscription => { void subscription.then(stop => stop(), () => undefined); });
        };
    }, [pinned, preview]);

    useLayoutEffect(() => {
        if (!payload || (pinned && presented)) {
            if (containerRef.current) containerRef.current.style.width = "";
            requestResizeRef.current = null; return;
        }
        let disposed = false;
        const updateSize = () => {
            if (disposed) return;
            const container = containerRef.current;
            if (!container) return;
            // Decode media before the first presentation. Hidden WebViews may suspend animation frames.
            if (Array.from(container.querySelectorAll("img")).some(image => !image.complete)) return;
            if (container.querySelector('.preview-image-viewport[data-ready="false"]')) return;
            if (Array.from(container.querySelectorAll("video")).some(video => video.readyState < 1 && !video.error)) return;
            const bounds = previewBoundsRef.current;
            const minimumWidth = Math.min(playable ? 420 : 320, bounds.width);
            const viewport = container.querySelector<HTMLElement>(".preview-image-viewport");
            const gallery = container.querySelector<HTMLElement>(".attachment-gallery");
            if (viewport || gallery || playable) {
                const style = getComputedStyle(container);
                const bodyStyle = contentRef.current && getComputedStyle(contentRef.current);
                const horizontal = [style.paddingLeft, style.paddingRight, style.borderLeftWidth, style.borderRightWidth,
                    bodyStyle?.paddingLeft, bodyStyle?.paddingRight].reduce((sum, value) => sum + (parseFloat(value || "0") || 0), 0);
                const contentWidth = viewport?.offsetWidth ?? (gallery?.querySelector("img") ? bounds.mediaWidth :
                    Math.max(0, ...Array.from(gallery?.querySelectorAll<HTMLElement>("figcaption > span, .attachment-name > span") ?? [])
                        .map(name => name.scrollWidth + 24)));
                container.style.width = `${Math.min(bounds.width, Math.max(minimumWidth, contentWidth + horizontal))}px`;
            } else {
                const fitText = !pinned && ["text", "code", "url"].includes(payload.contentType);
                container.style.width = fitText ? "max-content" : "";
            }
            const width = Math.min(Math.max(Math.ceil(container.getBoundingClientRect().width), minimumWidth), bounds.width);
            const height = Math.min(Math.max(Math.ceil(container.offsetHeight), playable ? 310 : 80), bounds.height);
            const last = lastSentSizeRef.current;
            if (last?.requestId === payload.requestId && last.width === width && last.height === height) return;
            lastSentSizeRef.current = { requestId: payload.requestId, width, height };
            void emitTo("main", "compact-preview-layout", { requestId: payload.requestId, width, height }).catch(() => undefined);
        };
        requestResizeRef.current = updateSize;
        const measureOnMedia = () => updateSize();
        const root = containerRef.current;
        root?.addEventListener("load", measureOnMedia, true);
        root?.addEventListener("error", measureOnMedia, true);
        updateSize();
        const observer = new ResizeObserver(updateSize);
        if (containerRef.current) observer.observe(containerRef.current);
        if (contentRef.current) observer.observe(contentRef.current);
        void document.fonts.ready.then(updateSize);
        return () => {
            disposed = true;
            requestResizeRef.current = null;
            root?.removeEventListener("load", measureOnMedia, true);
            root?.removeEventListener("error", measureOnMedia, true);
            observer.disconnect();
        };
    }, [payload, effectiveRichImageFallbackSrc, effectiveRichTextSnapshotSrc, pinned, playable, presented, singleMediaSource]);

    useEffect(() => {
        setSnapshotFailed(false);
        setRichImageFallbackFailed(false);
    }, [payload?.content, payload?.htmlContent, payload?.richTextSnapshotPreview]);

    useEffect(() => {
        if (richSnapshotFallbackTimerRef.current) {
            window.clearTimeout(richSnapshotFallbackTimerRef.current);
            richSnapshotFallbackTimerRef.current = null;
        }
        if (!useSnapshotPreviewImage) return;

        // Safety net: in some environments broken SVG data urls don't always emit onError.
        richSnapshotFallbackTimerRef.current = window.setTimeout(() => {
            const img = richSnapshotImgRef.current;
            if (!img || !img.complete || img.naturalWidth <= 0 || img.naturalHeight <= 0) {
                richPreviewFailureLog("snapshot image timeout -> fallback to html", {
                    hasImageElement: !!img,
                    complete: img?.complete ?? false,
                    naturalWidth: img?.naturalWidth ?? 0,
                    naturalHeight: img?.naturalHeight ?? 0,
                    sourceApp: payload?.sourceApp || ""
                });
                setSnapshotFailed(true);
            }
        }, 700);

        return () => {
            if (richSnapshotFallbackTimerRef.current) {
                window.clearTimeout(richSnapshotFallbackTimerRef.current);
                richSnapshotFallbackTimerRef.current = null;
            }
        };
    }, [useSnapshotPreviewImage, effectiveRichTextSnapshotSrc, payload?.content, payload?.htmlContent]);

    const content = useMemo(() => {
        if (!payload) return null;
        if (playable) {
            const poster = singleMediaSource ?? undefined;
            return <PinnedVideoPreview key={`${payload.requestId}:${payload.privacyEpoch}`} request={payload} poster={poster}>
                <ClipboardAttachments fileLabel={translations[payload.language ?? "zh"].type_file}
                    expanded={presented && !poster} html={presented && !poster ? payload.htmlContent : undefined}
                    names={payload.preview || payload.content} video />
            </PinnedVideoPreview>;
        }
        if (singleMediaSource) {
            const bounds = previewBoundsRef.current;
            return <ImageViewer src={singleMediaSource} alt="" appearance="desktop" zoom={pinned ? zoom : "fit"} onZoomChange={setZoom}
                viewportBounds={pinned && presented ? undefined : { width: bounds.mediaWidth, height: bounds.mediaHeight }}
                onFitZoom={setFitZoom} onReady={() => requestResizeRef.current?.()} />;
        }
        if (["file", "files", "video"].includes(payload.contentType)) {
            return <ClipboardAttachments fileLabel={translations[payload.language ?? "zh"].type_file}
                expanded html={payload.htmlContent} names={payload.content} video={payload.contentType === "video"} />;
        }

        if (payload.contentType === "rich_text" && payload.htmlContent) {
            if (effectiveRichImageFallbackSrc && !richPresentation.html) {
                compactPreviewLog("render rich_text as fallback image");
                return (
                    <img
                        src={effectiveRichImageFallbackSrc}
                        alt="rich text preview"
                        onLoad={() => {
                            compactPreviewLog("rich fallback image loaded, request resize");
                            requestResizeRef.current?.();
                        }}
                        onError={() => {
                            richPreviewFailureLog("fallback image load error -> switch to snapshot", {
                                srcLength: (effectiveRichImageFallbackSrc || "").length,
                                sourceApp: payload.sourceApp || ""
                            });
                            setRichImageFallbackFailed(true);
                        }}
                        style={{
                            width: "auto",
                            height: "auto",
                            borderRadius: "4px"
                        }}
                    />
                );
            }
            if (effectiveRichTextSnapshotSrc) {
                compactPreviewLog("render rich_text as html snapshot image");
                return (
                    <img
                        ref={richSnapshotImgRef}
                        src={effectiveRichTextSnapshotSrc}
                        alt="rich text snapshot preview"
                        onLoad={() => {
                            if (richSnapshotFallbackTimerRef.current) {
                                window.clearTimeout(richSnapshotFallbackTimerRef.current);
                                richSnapshotFallbackTimerRef.current = null;
                            }
                            compactPreviewLog("rich snapshot image loaded, request resize");
                            requestResizeRef.current?.();
                        }}
                        onError={() => {
                            if (richSnapshotFallbackTimerRef.current) {
                                window.clearTimeout(richSnapshotFallbackTimerRef.current);
                                richSnapshotFallbackTimerRef.current = null;
                            }
                            richPreviewFailureLog("snapshot image load error -> fallback to html", {
                                srcLength: (effectiveRichTextSnapshotSrc || "").length,
                                sourceApp: payload.sourceApp || ""
                            });
                            setSnapshotFailed(true);
                        }}
                        style={{
                            width: "100%",
                            maxWidth: "100%",
                            height: "auto",
                            display: "block",
                            borderRadius: "4px"
                        }}
                    />
                );
            }
            return (
                <><HtmlContent
                    className="rich-text-preview"
                    htmlContent={richPreviewData.cleanHtml || payload.htmlContent}
                    fallbackText={payload.preview || payload.content}
                    preview={false}
                    eager
                    style={{
                        // Keep a single scrollbar on .popover-content to avoid nested scrollbars.
                        maxHeight: "none",
                        overflow: "visible",
                        fontSize: "var(--clipboard-item-font-size)",
                        lineHeight: "1.5"
                    }}
                />{richPresentation.appendFallback && effectiveRichImageFallbackSrc && <img
                    className="rich-text-fallback-image" src={effectiveRichImageFallbackSrc} alt=""
                    onLoad={() => requestResizeRef.current?.()} onError={() => setRichImageFallbackFailed(true)} />}</>
            );
        }
        return <div className="preview-text">{payload.content || payload.preview || ""}</div>;
    }, [payload, effectiveRichImageFallbackSrc, effectiveRichTextSnapshotSrc, richPreviewData.cleanHtml, richPresentation, pinned, playable, zoom, presented, singleMediaSource]);

    const language = request?.language ?? "zh";
    const text = translations[language];
    const close = () => {
        if (pinned) runWindowAction(() => getCurrentWindow().close());
        else if (request) runWindowAction(() => emitTo("main", "compact-preview-failed", { requestId: request.requestId }));
    };
    const restore = () => {
        if (privacyEpoch !== undefined) preview.restore(privacyEpoch);
    };
    const pointer = (inside: boolean) => {
        if (!pinned && request) void emitTo("main", "compact-preview-pointer", { requestId: request.requestId, inside }).catch(() => undefined);
    };
    if (!payload && (!pinned || !concealed)) return null;
    return (
        <div className={`compact-preview-root${pinned && !presented ? " preview-measuring" : ""}`} onMouseEnter={() => pointer(true)} onMouseLeave={() => pointer(false)}>
            <div
                ref={containerRef}
                className={`compact-popover-portal compact-preview-window ${singleMediaSource ? "compact-preview-image" : ""} ${singleMediaSource || playable || payload?.contentType === "video" || (!!effectiveRichImageFallbackSrc && !richPresentation.html) ? "compact-preview-media" : ""}`}
            >
                <PreviewToolbar pinned={pinned} pinPending={pinPending} opacity={opacity} image={pinned && !!singleMediaSource && !playable}
                    zoom={zoom} fitZoom={fitZoom} language={language} onOpacityChange={saveOpacity} onZoomChange={setZoom}
                    onClose={close} onPin={() => { if (payload) void preview.pin(payload); }}
                    onDrag={() => { if (pinned) runWindowAction(() => getCurrentWindow().startDragging()); }} />
                {actionFailed && <div className="preview-action-status" role="status">{text.privacy_action_failed}</div>}
                {payload && <div ref={metaRef} className="popover-meta">
                    <div className="meta-row">
                        {getIcon(payload?.contentType || "text")}
                        <span>{payload?.contentType || "text"}</span>
                    </div>
                    <div className="meta-dot">•</div>
                    <div className="meta-row">
                        <PreviewSourceIcon key={payload.requestId} entry={payload} />
                        <span>{payload?.sourceApp || "Unknown"}</span>
                    </div>
                    <div className="meta-dot">•</div>
                    <div className="meta-row">
                        <Clock size={14} />
                        <span>
                            {payload?.timestamp && payload?.language
                                ? getConciseTime(payload.timestamp, payload.language)
                                : "-"}
                        </span>
                    </div>
                </div>}
                <div ref={dividerRef} className="popover-divider" />
                <div ref={contentRef} className={`popover-content${playable ? " pinned-video-content" : pinned && presented && singleMediaSource ? " pinned-image-content" : ""}`} data-privacy-protected={payload?.protectedContent ? "true" : undefined}
                    onDragStart={event => { if (payload?.protectedContent) event.preventDefault(); }}>
                    {payload ? content : <div className="preview-concealed"><p>{text.privacy_sensitive_hidden}</p>
                        <button type="button" className="btn-secondary" onClick={restore} disabled={privacyState.phase !== "ready"}>{text.privacy_retry}</button></div>}
                </div>
                {pinned && <PreviewResizeHandles language={language} onResize={direction => {
                    runWindowAction(() => getCurrentWindow().startResizeDragging(direction));
                }} />}
            </div>
        </div>
    );
};

export default CompactPreviewWindow;
