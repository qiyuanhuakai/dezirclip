import type { Window as TauriWindow } from "@tauri-apps/api/window";
import { Blend, Pin, X } from "lucide-react";
import { ViewerAction, ViewerMagnification, ViewerPercentage, ViewerToolbar, type ViewerZoom } from "@deziro/ui-react/patterns";
import { translations } from "../../../locales";
import type { Locale } from "../../../shared/types";

export type PreviewZoom = ViewerZoom;
export type PreviewResizeDirection = Parameters<TauriWindow["startResizeDragging"]>[0];
const resizeDirections = ["North", "NorthEast", "East", "SouthEast", "South", "SouthWest", "West", "NorthWest"] as const;

interface PreviewToolbarProps {
    language: Locale;
    pinned: boolean;
    pinPending: boolean;
    opacity: number;
    image: boolean;
    zoom: PreviewZoom;
    fitZoom: number;
    onPin: () => void;
    onClose: () => void;
    onOpacityChange: (opacity: number) => void;
    onZoomChange: (zoom: PreviewZoom) => void;
    onDrag: () => void;
}

export function PreviewToolbar({ language, pinned, pinPending, opacity, image, zoom, fitZoom, onPin, onClose,
    onOpacityChange, onZoomChange, onDrag }: PreviewToolbarProps) {
    const text = translations[language];
    return <ViewerToolbar label={text.preview_toolbar_title} draggable={pinned}
        titleProps={pinned ? { title: text.preview_toolbar_drag, onPointerDown: event => {
            if (event.button !== 0) return;
            event.preventDefault();
            onDrag();
        } } : undefined}
        actions={pinned
            ? <ViewerAction label={text.preview_toolbar_close} pressed disabled={pinPending} onClick={onClose}><Pin size={14} /></ViewerAction>
            : <>
                <ViewerAction label={text.preview_toolbar_pin} pressed={false} disabled={pinPending} onClick={onPin}><Pin size={14} /></ViewerAction>
                <ViewerAction label={text.preview_toolbar_close} onClick={onClose}><X size={14} /></ViewerAction>
            </>}>
        <ViewerPercentage label={text.preview_toolbar_opacity} icon={<Blend size={14} aria-hidden="true" />} value={opacity} onChange={onOpacityChange} />
        {image && <ViewerMagnification label={text.preview_toolbar_zoom} labels={{ decrease: text.preview_toolbar_zoom_out,
            increase: text.preview_toolbar_zoom_in, fit: text.preview_toolbar_fit, fitValue: text.preview_toolbar_fit_label,
            actual: text.preview_toolbar_actual }} value={zoom} fitScale={fitZoom} onChange={onZoomChange} />}
    </ViewerToolbar>;
}

export function PreviewResizeHandles({ language, onResize }: { language: Locale; onResize: (direction: PreviewResizeDirection) => void }) {
    const label = translations[language].preview_toolbar_resize;
    return <div className="preview-resize-handles" aria-hidden="true">
        {resizeDirections.map(direction => <div key={direction} className={`preview-resize-handle preview-resize-${direction.toLowerCase()}`}
            title={label} onPointerDown={event => {
                if (event.button !== 0) return;
                event.preventDefault();
                event.stopPropagation();
                onResize(direction);
            }} />)}
    </div>;
}
