import { invoke } from "./desktopInvoke";
import { getPrivacyViewState, refreshPrivacyAfterConfirmation } from "./privacySession";

export interface CopyRequest {
  id: number;
  expectedHostInstanceId?: string;
  content: string;
  contentType: string;
  paste: boolean;
  deleteAfterUse: boolean;
  pasteWithFormat: boolean;
  pasteImageAsBase64: boolean;
  expectedPrivacyEpoch?: number;
  derivedFromId?: number;
  moveToTop?: boolean;
  foreground?: boolean;
}

export async function copyHistorySelection(request: CopyRequest, _t: (key: string) => string,
  mygoCommand: "copy_to_clipboard" | "send_emoji" = "copy_to_clipboard", isCurrent?: () => boolean) {
  if (isCurrent && !isCurrent()) throw new Error("HistoryCopySuperseded");
  if (import.meta.env.MODE !== "mygo") {
    await invoke(request.foreground ? "copy_foreground_clipboard_entry" : "copy_to_clipboard", { ...request });
    return "completed";
  }
  const view = getPrivacyViewState();
  if (view.phase !== "ready" || view.pending || !view.snapshot) throw new Error("PrivacyStateUnavailable");
  const args = { ...request, viewEpoch: view.snapshot.privacy_epoch };
  const outcome = await invoke<string>(mygoCommand, args);
  if (outcome === "completed") return "completed";
  if (outcome !== "target_required" || !request.paste) throw new Error("UnexpectedCopyResult");
  await refreshPrivacyAfterConfirmation(request.expectedPrivacyEpoch ?? args.viewEpoch);
  if (isCurrent && !isCurrent()) throw new Error("HistoryCopySuperseded");
  const copied = await invoke<string>(mygoCommand, { ...args, paste: false, deleteAfterUse: false, moveToTop: false });
  if (copied !== "completed") throw new Error("UnexpectedCopyResult");
  return "copied";
}

let waylandTransferPending = false;

/** Keep the clipboard write and original-target handoff together within this window. */
export async function transferWaylandHistorySelection(
  request: CopyRequest,
  t: (key: string) => string,
  viewEpoch: number,
  isCurrent: () => boolean,
): Promise<"completed" | "copied" | "superseded"> {
  if (waylandTransferPending || !isCurrent()) return "superseded";
  waylandTransferPending = true;
  try {
    await copyHistorySelection({ ...request, paste: false, deleteAfterUse: false, moveToTop: false }, t);
    if (!isCurrent()) return "superseded";
    const pasted = await invoke<boolean>("paste_wayland_history_clipboard", {
      expectedPrivacyEpoch: viewEpoch,
      expectedHostInstanceId: request.expectedHostInstanceId,
    });
    return pasted ? "completed" : "copied";
  } finally {
    waylandTransferPending = false;
  }
}
