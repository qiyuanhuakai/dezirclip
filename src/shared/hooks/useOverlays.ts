import { useCallback, useRef, useState } from "react";
import type { ConfirmDialogState, ToastItem } from "../types";

const emptyConfirm: ConfirmDialogState = {
  show: false,
  title: "",
  message: "",
  onConfirm: () => {}
};

export const useOverlays = () => {
  const [toasts, setToasts] = useState<ToastItem[]>([]);
  const nextToastId = useRef(0);
  const [confirmDialog, setConfirmDialog] = useState<ConfirmDialogState>(emptyConfirm);
  const cancelConfirmation = useRef<(() => void) | null>(null);

  const pushToast = useCallback((msg: string, duration = 3000) => {
    const id = ++nextToastId.current;
    setToasts((prev) => [...prev, { id, msg }]);
    if (duration > 0) {
      window.setTimeout(() => {
        setToasts((prev) => prev.filter((t) => t.id !== id));
      }, duration);
    }
    return id;
  }, []);

  const openConfirm = useCallback(
    (opts: { title: string; message: string; confirmLabel?: string; onConfirm: () => void; onCancel?: () => void }) => {
      cancelConfirmation.current?.();
      cancelConfirmation.current = opts.onCancel ?? null;
      setConfirmDialog({
        show: true,
        title: opts.title,
        message: opts.message,
        confirmLabel: opts.confirmLabel,
        onConfirm: opts.onConfirm
      });
    },
    []
  );

  const closeConfirm = useCallback(() => {
    const cancel = cancelConfirmation.current;
    cancelConfirmation.current = null;
    cancel?.();
    setConfirmDialog((prev) => ({ ...prev, show: false }));
  }, []);

  return {
    toasts,
    pushToast,
    confirmDialog,
    openConfirm,
    closeConfirm
  };
};
