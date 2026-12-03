// @vitest-environment node
import { expect, test, vi } from "vitest";
import { createForegroundClipboardImport, idleClipboardImport } from "./foregroundClipboardImport";

function deferredImport() {
  let resolve!: (stored: boolean) => void;
  let reject!: (error: Error) => void;
  const promise = new Promise<boolean>((accept, deny) => {
    resolve = accept;
    reject = deny;
  });
  return { promise, resolve, reject };
}

test("ignores a completed save after its authorization expires", async () => {
  const controller = createForegroundClipboardImport();
  let current = true;
  const access = { epoch: 17, isCurrent: () => current };
  const show = vi.fn();
  const pending = deferredImport();
  const write = vi.fn(() => pending.promise);
  const save = controller.save(access, write, show);
  await controller.save(access, write, show);
  expect(write).toHaveBeenCalledExactlyOnceWith(17);
  expect(show).toHaveBeenLastCalledWith({ pending: true, notice: null });

  current = false;
  pending.resolve(true);
  await save;
  expect(show).toHaveBeenLastCalledWith(idleClipboardImport);
});

test("retiring an import cannot settle a replacement import", async () => {
  const controller = createForegroundClipboardImport();
  const access = { epoch: 17, isCurrent: () => true };
  const show = vi.fn();
  const pending = deferredImport();
  const old = controller.save(access, () => pending.promise, show);
  controller.retire();

  const replacement = deferredImport();
  const save = controller.save(access, () => replacement.promise, show);
  pending.resolve(true);
  await old;
  expect(show).toHaveBeenCalledTimes(2);
  replacement.reject(new Error("SensitiveAccessDenied"));
  await save;
  expect(show).toHaveBeenLastCalledWith({ pending: false, notice: "wayland_import_clipboard_protected" });
});
