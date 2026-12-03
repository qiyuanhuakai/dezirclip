import {
  ask as systemAsk,
  message as systemMessage,
  open as systemOpen,
  save as systemSave,
  type OpenDialogOptions,
} from "@tauri-apps/plugin-dialog";
import { invoke } from "../lib/desktopInvoke";

async function showDialog<T>(show: () => Promise<T>): Promise<T> {
  if (import.meta.env.MODE === "mygo" || !("__TAURI_INTERNALS__" in window)) {
    return show();
  }
  const dialog = await invoke<number | null>("begin_native_dialog");
  try {
    return await show();
  } finally {
    if (dialog != null) {
      await invoke("end_native_dialog", { dialog }).catch(error => {
        console.error("Could not restore the native dialog owner", error);
      });
    }
  }
}

export function open<T extends OpenDialogOptions>(options?: T) {
  return showDialog(() => systemOpen(options));
}

export function save(...args: Parameters<typeof systemSave>) {
  return showDialog(() => systemSave(...args));
}

export function ask(...args: Parameters<typeof systemAsk>) {
  return showDialog(() => systemAsk(...args));
}

export function message(...args: Parameters<typeof systemMessage>) {
  return showDialog(() => systemMessage(...args));
}
