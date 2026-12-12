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
import { createQrController, type QrTarget } from "../controller/qrPreview";
import "@deziro/ui-react/styles/core.css";
import "@deziro/ui-react/styles/components/QrCodeDialog.css";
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
              <img src={ready.image} alt={text.native_qr_code} width={256} height={256} />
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
