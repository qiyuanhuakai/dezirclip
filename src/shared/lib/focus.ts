import { invoke } from "./desktopInvoke";

let activationPending = false;

export function requestMainEditorFocus() {
  // WebView2 may report document focus while an external HWND still owns input.
  // Let the native window decide whether activation is necessary.
  if (activationPending) return;
  activationPending = true;
  void invoke("activate_window_focus").catch(console.error).finally(() => { activationPending = false; });
}
