import { useEffect, useLayoutEffect, useRef, useState, useSyncExternalStore } from "react";
import { Button } from "@deziro/ui-react/controls";
import { DialogView } from "@deziro/ui-react/dialog";
import { ThemeRoot } from "@deziro/ui-react/theme";
import { translations } from "../../../locales";
import type { Locale } from "../../../shared/types";
import { beginPrivacyAccess, invokePrivacyBound, subscribePrivacyInvalidation } from "../../../shared/lib/privacySession";
import { selectedThemeRecipe } from "../../../shared/lib/builtinThemeRecipe";
import { getAppliedColorMode, subscribeAppliedColorMode } from "../../../shared/lib/themeRuntime";
import { restoreImportedThemeOrder } from "../../../shared/lib/themeStylesheet";
import { requestMainEditorFocus } from "../../../shared/lib/focus";
import { invoke } from "../../../shared/lib/desktopInvoke";
import { createQrController, type QrTarget } from "../controller/qrPreview";
import "@deziro/ui-react/styles/core.css";
import "../styles/qr-code-dialog.css";
import "./qr-dialog.css";

interface QrCodeDialogProps {
  target: QrTarget;
  language?: Locale;
  theme?: string;
  onClose: () => void;
}

const requestArgs = (target: QrTarget) => ({
  itemId: target.id,
  expectedHostInstanceId: target.host,
  expectedPrivacyEpoch: target.access.epoch,
  allowSensitive: target.protected,
});

const scopedClasses = {
  surface: "qr-panel",
  content: "deziro-dialog-content qr-panel-content",
  title: "qr-panel-title",
  status: "qr-panel-status",
  error: "qr-panel-error",
  image: "qr-panel-image",
  summary: "qr-panel-summary",
  actions: "qr-panel-actions",
  close: undefined,
  copy: undefined,
};

const legacyClasses = {
  surface: "qr-dialog-overlay",
  content: "qr-dialog",
  title: "qr-dialog__title",
  status: "qr-dialog__loading",
  error: "qr-dialog__error",
  image: "qr-dialog__image",
  summary: "qr-dialog__content",
  actions: "qr-dialog__actions",
  close: "qr-dialog__btn",
  copy: "qr-dialog__btn qr-dialog__btn--primary",
};

function QrGrid({ image, title, label, onClick }: {
  image: string; title: string; label: string; onClick: (modules: number) => void;
}) {
  const bitmap = useRef<HTMLImageElement>(null);
  useLayoutEffect(() => {
    const img = bitmap.current!;
    const box = img.parentElement!;
    // Each source pixel is one module, including the four-module quiet zone.
    // Fractional resampling makes dense codes unreadable even with pixelated CSS.
    function fit() {
      const grid = img.naturalWidth;
      if (!grid) return;
      const { x, y, width, height } = box.getBoundingClientRect();
      const scale = window.devicePixelRatio || 1;
      const available = Math.round(Math.min(width, height) * scale);
      const side = Math.floor(available / grid) * grid || available;
      // Snap the origin too. At 125%, centering a 111 px grid in CSS can
      // round its opposite edges inward and drop an entire pixel column.
      const offset = (start: number, size: number) =>
        `${Math.round((start + size / 2) * scale - side / 2) / scale - start}px`;
      img.style.width = img.style.height = `${side / scale}px`;
      img.style.left = offset(x, width);
      img.style.top = offset(y, height);
    }
    const observer = typeof ResizeObserver === "undefined" ? null : new ResizeObserver(fit);
    observer?.observe(box);
    window.addEventListener("resize", fit);
    img.addEventListener("load", fit);
    fit();
    return () => {
      observer?.disconnect();
      window.removeEventListener("resize", fit);
      img.removeEventListener("load", fit);
    };
  }, [image]);
  return <button className="qr-grid" type="button" aria-label={label} title={label}
    onClick={() => onClick(bitmap.current?.naturalWidth ?? 0)}>
    <img src={image} alt={title} ref={bitmap} draggable={false} />
  </button>;
}

function QrImage({ image, language }: { image: string; language: Locale }) {
  const text = translations[language];
  const [modules, setModules] = useState(0);
  const back = () => setModules(0);
  useLayoutEffect(() => {
    if (!modules || modules * 3 <= Math.min(innerWidth, innerHeight) * devicePixelRatio) return;
    // In-place enlargement remains available if the compositor cannot resize.
    const zoom = (modules: number) => void invoke("set_history_qr_zoom", { modules }).catch(() => {});
    zoom(modules);
    return () => zoom(0);
  }, [modules]);
  return <>
    <QrGrid image={image} title={text.native_qr_code} label={text.preview_toolbar_zoom_in} onClick={setModules} />
    {modules > 0 && <DialogView className="qr-enlarged" dismissOnBackdrop onDismiss={back}>
      {titleId => <div>
        <span id={titleId} hidden>{text.native_qr_code}</span>
        <QrGrid image={image} title={text.native_qr_code} label={text.preview_toolbar_zoom_out} onClick={back} />
      </div>}
    </DialogView>}
  </>;
}

export default function QrCodeDialog({ target, language = "zh", theme, onClose }: QrCodeDialogProps) {
  const text = translations[language];
  const mode = useSyncExternalStore(subscribeAppliedColorMode, getAppliedColorMode);
  const recipe = theme ? selectedThemeRecipe(theme, mode) : undefined;
  const closeButton = useRef<HTMLButtonElement>(null);
  const [controller] = useState(() => createQrController({
    read: entry => invokePrivacyBound("get_history_qr", requestArgs(entry)),
    copyAccess: () => beginPrivacyAccess("reveal"),
    copy: (entry, digest) => invokePrivacyBound("copy_history_qr", { ...requestArgs(entry), contentSha256: digest }),
  }));
  const snapshot = useSyncExternalStore(controller.subscribe, controller.getSnapshot);
  const state = controller.displays(target) ? snapshot : { phase: "idle" } as const;
  useLayoutEffect(restoreImportedThemeOrder, []);

  useEffect(() => {
    if (!target.access.isCurrent()) { onClose(); return; }
    requestMainEditorFocus();
    const stop = subscribePrivacyInvalidation(scope => {
      if (scope === "all" || target.protected) {
        controller.close();
        onClose();
      }
    });
    void controller.load(target);
    return () => {
      stop();
      controller.close();
    };
  }, [controller, target, onClose]);

  const ready = state.phase === "ready" ? state : null;
  const feedback = ready?.feedback;
  const Action = recipe ? Button : "button";
  const classes = recipe ? scopedClasses : legacyClasses;
  const dialog = (
    <DialogView scoped={recipe !== null} className={classes.surface}
      initialFocus={closeButton} onDismiss={onClose} dismissOnBackdrop>
      {titleId => (
        <div
          className={classes.content}
          data-privacy-protected={target.protected ? "true" : undefined}
          onDragStart={event => { if (target.protected) event.preventDefault(); }}
        >
          <h2 id={titleId} className={classes.title}>{text.native_qr_code}</h2>

          {(state.phase === "idle" || state.phase === "loading") && (
            <div className={classes.status} role="status">{text.common_loading}</div>
          )}
          {state.phase === "unavailable" && <div className={classes.error} role="alert">
            {text.native_qr_unavailable}
          </div>}

          {ready && <>
            <div className={classes.image}>
              <QrImage image={ready.image} language={language} />
            </div>
            <div className={classes.summary}>{ready.summary}</div>
          </>}

          {(feedback === "changed" || feedback === "copyFailed") && (
            <div className={classes.error} role="alert">{text.native_qr_copy_failed}</div>
          )}
          {feedback === "copied" && <div role="status">{text.tag_copied}</div>}

          <div className={classes.actions}>
            <Action className={classes.close} ref={closeButton} onClick={onClose} type="button">
              {text.common_close}
            </Action>
            <Action className={classes.copy} tone={recipe ? "primary" : undefined}
              disabled={!ready || ready.copying || feedback === "changed"} onClick={() => void controller.copy()} type="button">
              {text.native_qr_copy_svg}
            </Action>
          </div>
        </div>
      )}
    </DialogView>
  );
  return recipe ? <ThemeRoot theme={recipe}>{dialog}</ThemeRoot> : dialog;
}
