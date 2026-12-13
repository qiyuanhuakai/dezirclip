import { invoke as tauriInvoke } from "@tauri-apps/api/core";

export function usesEmailSharePortal() {
  return import.meta.env.MODE !== "mygo" && /Linux/i.test(navigator.userAgent);
}

export async function invoke<T>(command: string, args?: Record<string, unknown>): Promise<T> {
  if (import.meta.env.MODE === "mygo") {
    const { invokeMyGo } = await import("../mygo/commands");
    return invokeMyGo<T>(command, args);
  }
  return args === undefined ? tauriInvoke<T>(command) : tauriInvoke<T>(command, args);
}
