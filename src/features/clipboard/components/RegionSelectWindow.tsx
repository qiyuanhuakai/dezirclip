import { useState, useEffect, useLayoutEffect, useCallback, useRef } from "react";
import { invoke } from "@tauri-apps/api/core";
import { listen, type UnlistenFn } from "@tauri-apps/api/event";
import { getCurrentWindow } from "@tauri-apps/api/window";
import { useBackendAppearance } from "../../../shared/hooks/useBackendAppearance";
import { useAuxiliaryWindowReady } from "../../../shared/hooks/useAuxiliaryWindowReady";
import { canDecodeRegionFrame, matchesRegionFrameLayout } from "../../../shared/lib/regionFrameLayout";
import { createRegionCapture, type CaptureRect, type RegionCaptureSession, type RegionSessionChange } from "../controller/regionCapture";
import "@deziro/ui-react/styles/components/RegionSelectWindow.css";
import "./RegionSelectWindow.css";

type Selection = {
  startX: number;
  startY: number;
  endX: number;
  endY: number;
};

type RegionSelectWindowProps = {
  onSelect?: (result: { x: number; y: number; width: number; height: number }) => void;
  onCancel?: () => void;
};

type RegionBackdrop = { url: string; session: RegionCaptureSession; revision: number };

const frameLayout = (session: RegionCaptureSession) => ({
  frameWidth: session.width, frameHeight: session.height, scale: session.scale,
  viewportWidth: window.innerWidth, viewportHeight: window.innerHeight,
  fitImage: session.fit_image,
});
const matchesFrameLayout = (session: RegionCaptureSession) => matchesRegionFrameLayout(frameLayout(session));
const canDecodeFrame = (session: RegionCaptureSession) => canDecodeRegionFrame(frameLayout(session), session.presented);

const MIN_SELECTION_SIZE = 10;
const normalizeRect = (sel: Selection) => {
  const x = Math.min(sel.startX, sel.endX);
  const y = Math.min(sel.startY, sel.endY);
  const width = Math.abs(sel.endX - sel.startX);
  const height = Math.abs(sel.endY - sel.startY);
  return { x, y, width, height };
};

const meetsMinimum = (rect: CaptureRect) =>
  rect.width >= MIN_SELECTION_SIZE && rect.height >= MIN_SELECTION_SIZE;

export const toPhysicalCaptureRect = (
  rect: CaptureRect,
  origin: { x: number; y: number },
  scale: number | { x: number; y: number }
): CaptureRect => {
  const scaleX = typeof scale === "number" ? scale : scale.x;
  const scaleY = typeof scale === "number" ? scale : scale.y;
  const x = Math.round(origin.x + rect.x * scaleX);
  const y = Math.round(origin.y + rect.y * scaleY);
  return {
    x,
    y,
    width: Math.round(origin.x + (rect.x + rect.width) * scaleX) - x,
    height: Math.round(origin.y + (rect.y + rect.height) * scaleY) - y,
  };
};

const RegionSelectWindow = ({ onSelect, onCancel }: RegionSelectWindowProps) => {
  const [selection, setSelection] = useState<Selection | null>(null);
  const [dragging, setDragging] = useState(false);
  const [boxVisible, setBoxVisible] = useState(false);
  const [backdrop, setBackdrop] = useState<RegionBackdrop | null>(null);
  const [backdropReady, setBackdropReady] = useState(false);
  const [listenersReady, setListenersReady] = useState(false);

  const boxRef = useRef<HTMLDivElement | null>(null);
  const dimsRef = useRef<HTMLDivElement | null>(null);
  /**
   * The drag is the one genuinely per-frame interaction in this window, and a
   * 1000 Hz mouse delivers a thousand `mousemove` events a second. Routing each
   * one through setSelection meant a thousand full re-renders of this overlay
   * a second, each rebuilding the selection object, the normalised rect and the
   * inline style. The live geometry now lives in refs and reaches the screen
   * as direct style writes inside a single animation frame, so React is only
   * involved at the transitions it actually owns: the box crossing the minimum
   * size, and the capture finishing. That is at most two renders per drag.
   */
  const live = useRef<Selection | null>(null);
  const frameRef = useRef<number | null>(null);
  const framePending = useRef(false);
  const pendingRef = useRef<{ x: number; y: number } | null>(null);
  const visibleRef = useRef(false);
  const activeSession = useRef<RegionCaptureSession | null>(null);
  const fittedDragBounds = useRef<DOMRect | null>(null);
  const objectUrl = useRef<string | null>(null);
  const decodingImage = useRef<HTMLImageElement | null>(null);
  const displayedImage = useRef<HTMLImageElement | null>(null);

  // The capture overlay is usually opened straight from a hotkey, long before
  // the main window has ever rendered, so theme and colour mode come from the
  // backend rather than from the main window's local state.
  useBackendAppearance();

  useEffect(() => {
    document.body.classList.add("region-select");
  }, []);

  const paint = useCallback((sel: Selection) => {
    const rect = normalizeRect(sel);
    const box = boxRef.current;
    if (box) {
      box.style.left = `${rect.x}px`;
      box.style.top = `${rect.y}px`;
      box.style.width = `${rect.width}px`;
      box.style.height = `${rect.height}px`;
    }
    const dims = dimsRef.current;
    if (dims) {
      const source = activeSession.current;
      const image = fittedDragBounds.current;
      const size = source && image
        ? toPhysicalCaptureRect({ ...rect, x: rect.x - image.left, y: rect.y - image.top }, source, {
          x: source.width / image.width,
          y: source.height / image.height,
        })
        : rect;
      dims.textContent = `${size.width} × ${size.height}`;
    }
    // Only this one transition is worth a render: the box appearing once the
    // rectangle is big enough. Everything below the threshold stays unrendered
    // exactly as before, so the minimum-size behaviour is unchanged.
    if (visibleRef.current !== meetsMinimum(rect)) {
      visibleRef.current = meetsMinimum(rect);
      setBoxVisible(visibleRef.current);
    }
  }, []);

  const cancelFrame = useCallback(() => {
    if (frameRef.current !== null) {
      cancelAnimationFrame(frameRef.current);
      frameRef.current = null;
    }
    framePending.current = false;
  }, []);

  const schedulePaint = useCallback(() => {
    if (framePending.current) return;
    // The guard is raised before requesting the frame, not after: storing the
    // handle in the same statement would let a callback that runs first clear
    // the handle and leave a stale one behind, re-arming the guard forever.
    framePending.current = true;
    frameRef.current = requestAnimationFrame(() => {
      framePending.current = false;
      frameRef.current = null;
      const sel = live.current;
      const point = pendingRef.current;
      if (!sel || !point) return;
      live.current = { ...sel, endX: point.x, endY: point.y };
      paint(live.current);
    });
  }, [paint]);

  useEffect(() => cancelFrame, [cancelFrame]);

  // The box only exists once the rectangle clears the minimum size, which is
  // the same frame that first tries to write into it. Replaying the current
  // geometry on mount is what makes the very first visible box carry the right
  // position and dimensions instead of a frame of empty content.
  useLayoutEffect(() => {
    if (boxVisible && live.current) {
      paint(live.current);
    }
  }, [boxVisible, paint]);

  const clearSelection = useCallback(() => {
    cancelFrame();
    live.current = null;
    fittedDragBounds.current = null;
    pendingRef.current = null;
    visibleRef.current = false;
    setBoxVisible(false);
    setSelection(null);
  }, [cancelFrame]);

  const clearBackdrop = useCallback(() => {
    activeSession.current = null;
    if (decodingImage.current) decodingImage.current.src = "";
    decodingImage.current = null;
    displayedImage.current?.removeAttribute("src");
    if (objectUrl.current) URL.revokeObjectURL(objectUrl.current);
    objectUrl.current = null;
    setBackdrop(null);
    setBackdropReady(false);
    setDragging(false);
    clearSelection();
  }, [clearSelection]);

  const [controller] = useState(() => createRegionCapture<string>({
    readSession: () => invoke("get_region_capture_session"),
    readFrame: sessionToken => invoke("get_region_capture_frame", { sessionToken }),
    isVisible: () => getCurrentWindow().isVisible(),
    canDecode: canDecodeFrame,
    matchesLayout: matchesFrameLayout,
    async decode(bytes, session, current) {
      const data = bytes instanceof ArrayBuffer ? bytes : new Uint8Array(bytes).buffer;
      const url = URL.createObjectURL(new Blob([data], { type: "image/png" }));
      const image = new Image();
      decodingImage.current = image;
      image.src = url;
      let accepted = false;
      try {
        await image.decode();
        accepted = current() && image.naturalWidth === session.width && image.naturalHeight === session.height;
        return accepted ? url : null;
      } finally {
        if (decodingImage.current === image) decodingImage.current = null;
        if (!accepted) URL.revokeObjectURL(url);
      }
    },
    showFrame(url, session, revision) {
      objectUrl.current = url;
      setBackdrop({ url, session, revision });
    },
    releaseFrame: url => URL.revokeObjectURL(url),
    resetFrame: clearBackdrop,
    present: session => invoke("present_region_capture", { sessionToken: session.token, generation: session.generation }),
    park: sessionToken => invoke("hide_region_select", { sessionToken }),
    crop: (sessionToken, rect) => invoke("capture_region", { ...rect, sessionToken }),
    report: error => console.warn("Region capture operation failed", error),
  }));

  useEffect(() => {
    if (!backdrop || !controller.isCurrent(backdrop.revision) || !canDecodeFrame(backdrop.session)) return;
    let cancelled = false;
    const image = displayedImage.current;
    if (!image) return;
    void image.decode().then(() => {
      if (!cancelled && controller.decoded(backdrop.session, backdrop.revision)) setBackdropReady(true);
    }).catch(error => {
      if (!cancelled) controller.fail(backdrop.session, backdrop.revision, error);
    });
    return () => { cancelled = true; };
  }, [backdrop, controller]);

  useEffect(() => {
    let disposed = false;
    const cleanups: UnlistenFn[] = [];
    const resize = () => {
      controller.visibilityChanged();
      const session = controller.ready();
      if (session) {
        if (matchesFrameLayout(session)) {
          if (fittedDragBounds.current) {
            clearSelection();
            setDragging(false);
          }
          return;
        }
        // Hold the decoded pixels until the obsolete native surface is hidden.
        clearSelection();
        setDragging(false);
        controller.cancelLayout(session);
        return;
      }
      controller.reset();
      controller.sync();
    };
    const visibility = () => {
      controller.visibilityChanged();
      if (document.hidden) controller.reset();
      else controller.sync();
    };
    const focus = () => {
      controller.visibilityChanged();
      if (!document.hidden) controller.sync();
    };
    const hide = () => controller.reset();
    const nativeFocus = (focused: boolean) => {
      if (focused) { focus(); return; }
      controller.visibilityChanged();
      void getCurrentWindow().isVisible().then(visible => {
        if (!disposed && !visible) controller.sync();
      }).catch(() => { if (!disposed) controller.sync(); });
    };
    window.addEventListener("resize", resize);
    window.addEventListener("focus", focus);
    window.addEventListener("pagehide", hide);
    document.addEventListener("visibilitychange", visibility);
    void (async () => {
      const registrations = [
        () => listen<RegionSessionChange>("region-capture-session-changed", event => { controller.sync(event.payload); }),
        () => getCurrentWindow().onFocusChanged(event => nativeFocus(event.payload)),
        () => getCurrentWindow().onScaleChanged(resize),
      ];
      try {
        for (const register of registrations) {
          const unlisten = await register();
          if (disposed) { unlisten(); return; }
          cleanups.push(unlisten);
        }
        setListenersReady(true);
        controller.sync();
      } catch (error) { if (!disposed) console.warn("Region capture preview listeners unavailable", error); }
    })();
    return () => {
      disposed = true;
      for (const cleanup of cleanups) cleanup();
      window.removeEventListener("resize", resize);
      window.removeEventListener("focus", focus);
      window.removeEventListener("pagehide", hide);
      document.removeEventListener("visibilitychange", visibility);
      controller.stop();
    };
  }, [controller, clearSelection]);

  const handleMouseDown = useCallback(
    (e: React.MouseEvent) => {
      const session = controller.ready();
      if (e.button !== 0 || !session || !controller.canStart()) return;
      if (session.fit_image) {
        const image = displayedImage.current?.getBoundingClientRect();
        if (!image || e.clientX < image.left || e.clientX >= image.right || e.clientY < image.top || e.clientY >= image.bottom) return;
        fittedDragBounds.current = image;
      }
      activeSession.current = session;
      e.preventDefault();
      const start = {
        startX: e.clientX,
        startY: e.clientY,
        endX: e.clientX,
        endY: e.clientY,
      };
      live.current = start;
      pendingRef.current = null;
      visibleRef.current = false;
      setBoxVisible(false);
      setSelection(start);
      setDragging(true);
    },
    [controller]
  );

  const handleMouseMove = useCallback(
    (e: React.MouseEvent) => {
      if (!dragging) return;
      const image = fittedDragBounds.current;
      pendingRef.current = image ? {
        x: Math.min(image.right, Math.max(image.left, e.clientX)),
        y: Math.min(image.bottom, Math.max(image.top, e.clientY)),
      } : { x: e.clientX, y: e.clientY };
      schedulePaint();
    },
    [dragging, schedulePaint]
  );

  const handleMouseUp = useCallback(async (event: React.MouseEvent) => {
    if (!dragging || event.button !== 0) return;
    setDragging(false);
    const start = live.current;
    const session = activeSession.current;
    const image = fittedDragBounds.current ?? displayedImage.current?.getBoundingClientRect();
    clearSelection();
    if (!start || !session || !image || image.width <= 0 || image.height <= 0) return;
    const rect = normalizeRect({
      ...start,
      endX: Math.min(image.right, Math.max(image.left, event.clientX)),
      endY: Math.min(image.bottom, Math.max(image.top, event.clientY)),
    });
    if (!meetsMinimum(rect)) return;
    const captureRect = toPhysicalCaptureRect({ ...rect, x: rect.x - image.left, y: rect.y - image.top }, session, {
      x: session.width / image.width,
      y: session.height / image.height,
    });
    if (await controller.submit(session, captureRect)) onSelect?.(captureRect);
  }, [dragging, onSelect, clearSelection, controller]);

  useEffect(() => {
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape" && controller.cancel()) {
        clearSelection();
        setDragging(false);
        onCancel?.();
      }
    };
    window.addEventListener("keydown", handleKeyDown);
    return () => window.removeEventListener("keydown", handleKeyDown);
  }, [onCancel, controller, clearSelection]);

  useAuxiliaryWindowReady(listenersReady);

  return (
    <div
      className={`region-select-window${backdropReady ? " is-ready" : ""}`}
      data-testid="region-select-overlay"
      data-ready={backdropReady}
      onMouseDown={handleMouseDown}
      onMouseMove={handleMouseMove}
      onMouseUp={handleMouseUp}
    >
      {backdrop && <img
        ref={displayedImage}
        className="region-select-window__backdrop"
        data-fit-image={backdrop.session.fit_image || undefined}
        style={backdrop.session.fit_image ? { width: `min(100vw, ${100 * backdrop.session.width / backdrop.session.height}vh)` } : undefined}
        src={backdrop.url}
        alt=""
        draggable={false}
      />}
      {selection && boxVisible && (
        <div
          className="region-select-window__selection"
          data-testid="region-select-box"
          ref={boxRef}
        >
          <div
            className="region-select-window__dimensions"
            data-testid="region-select-dimensions"
            ref={dimsRef}
          />
        </div>
      )}
    </div>
  );
};

export default RegionSelectWindow;
