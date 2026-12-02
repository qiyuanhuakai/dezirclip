import { forwardRef, useEffect, useState, useSyncExternalStore } from "react";
import { translations } from "../../../locales";
import type { Locale } from "../../../shared/types";
import { beginPrivacyAccess, invokePrivacyBound, subscribePrivacyInvalidation } from "../../../shared/lib/privacySession";
import { createQrController, type QrTarget } from "../controller/qrPreview";

interface QrCodeDialogProps {
  target: QrTarget;
  language?: Locale;
  onClose: () => void;
}

const requestArgs = (target: QrTarget) => ({
  itemId: target.id,
  expectedHostInstanceId: target.host,
  expectedPrivacyEpoch: target.access.epoch,
  allowSensitive: target.protected,
});

const QrCodeDialog = forwardRef<HTMLDivElement, QrCodeDialogProps>(
  ({ target, language = "zh", onClose }, ref) => {
    const text = translations[language];
    const [controller] = useState(() => createQrController({
      read: entry => invokePrivacyBound("get_history_qr", requestArgs(entry)),
      copyAccess: () => beginPrivacyAccess("reveal"),
      copy: (entry, digest) => invokePrivacyBound("copy_history_qr", { ...requestArgs(entry), contentSha256: digest }),
    }));
    const snapshot = useSyncExternalStore(controller.subscribe, controller.getSnapshot);
    const state = controller.displays(target) ? snapshot : { phase: "idle" } as const;

    useEffect(() => {
      if (!target.access.isCurrent()) { onClose(); return; }
      const stop = subscribePrivacyInvalidation(scope => {
        if (scope === "all" || target.protected) {
          controller.close();
          onClose();
        }
      });
      void controller.load(target);
      const escape = (event: KeyboardEvent) => {
        if (event.key === "Escape") onClose();
      };
      document.addEventListener("keydown", escape);
      return () => {
        stop();
        controller.close();
        document.removeEventListener("keydown", escape);
      };
    }, [controller, target, onClose]);

    const ready = state.phase === "ready" ? state : null;
    const feedback = ready?.feedback;
    return (
      <div className="qr-dialog-overlay" role="presentation" onClick={event => {
        if (event.target === event.currentTarget) onClose();
      }}>
        <div
          ref={ref}
          className="qr-dialog"
          role="dialog"
          aria-modal="true"
          aria-label={text.native_qr_code}
          data-privacy-protected={target.protected ? "true" : undefined}
          onDragStart={event => { if (target.protected) event.preventDefault(); }}
        >
          <div className="qr-dialog__title">{text.native_qr_code}</div>

          {(state.phase === "idle" || state.phase === "loading") && (
            <div className="qr-dialog__loading" role="status">{text.common_loading}</div>
          )}
          {state.phase === "unavailable" && <div className="qr-dialog__error" role="alert">{text.native_qr_unavailable}</div>}

          {ready && <>
            <div className="qr-dialog__image"><img src={ready.image} alt={text.native_qr_code} width={256} height={256} /></div>
            <div className="qr-dialog__content">{ready.summary}</div>
          </>}

          {(feedback === "changed" || feedback === "copyFailed") && (
            <div className="qr-dialog__error" role="alert">{text.native_qr_copy_failed}</div>
          )}
          {feedback === "copied" && <div role="status">{text.tag_copied}</div>}

          <div className="qr-dialog__actions">
            <button className="qr-dialog__btn" onClick={onClose} type="button">{text.common_close}</button>
            <button className="qr-dialog__btn qr-dialog__btn--primary"
              disabled={!ready || ready.copying || feedback === "changed"} onClick={() => void controller.copy()} type="button">
              {text.native_qr_copy_svg}
            </button>
          </div>
        </div>
      </div>
    );
  }
);

QrCodeDialog.displayName = "QrCodeDialog";

export default QrCodeDialog;
