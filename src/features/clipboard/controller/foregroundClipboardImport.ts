type ImportAccess = {
  epoch: number;
  isCurrent(): boolean;
};

export type ForegroundClipboardImportView = {
  pending: boolean;
  notice: "wayland_import_clipboard_saved" | "wayland_import_clipboard_empty"
    | "wayland_import_clipboard_protected" | "wayland_import_clipboard_failed" | "native_drop_saved" | null;
};

export const idleClipboardImport: ForegroundClipboardImportView = { pending: false, notice: null };

export function createForegroundClipboardImport() {
  let active: symbol | null = null;

  return {
    async save(
      access: ImportAccess,
      importClipboard: (epoch: number) => Promise<boolean>,
      show: (view: ForegroundClipboardImportView) => void,
    ) {
      if (active || !access.isCurrent()) return;
      const request = Symbol();
      active = request;
      show({ pending: true, notice: null });
      let notice: ForegroundClipboardImportView["notice"];
      try {
        const stored = await importClipboard(access.epoch);
        notice = stored ? "wayland_import_clipboard_saved" : "wayland_import_clipboard_empty";
      } catch (error) {
        notice = (error instanceof Error ? error.message : String(error)) === "SensitiveAccessDenied"
          ? "wayland_import_clipboard_protected" : "wayland_import_clipboard_failed";
      }
      if (active !== request) return;
      active = null;
      show(access.isCurrent() ? { pending: false, notice } : idleClipboardImport);
    },

    retire() {
      active = null;
    },
  };
}
