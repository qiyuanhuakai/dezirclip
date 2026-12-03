// @vitest-environment node
import { expect, test, vi } from "vitest";
import { createMaintenanceConfirmations } from "./maintenanceConfirmations";

function action() {
  return {
    canDispatch: vi.fn(() => true),
    dispatch: vi.fn(async () => {}),
    canReport: vi.fn(() => true),
    succeeded: vi.fn(),
    failed: vi.fn(),
  };
}

test("a replaced confirmation cannot dispatch or consume the current request", async () => {
  const controller = createMaintenanceConfirmations();
  const oldAction = action();
  const old = controller.request(oldAction);
  const nextAction = action();
  const next = controller.request(nextAction);
  old?.cancel();
  expect(old?.confirm()).toBeNull();
  expect(oldAction.dispatch).not.toHaveBeenCalled();
  await next?.confirm();
  expect(nextAction.dispatch).toHaveBeenCalledTimes(1);
  expect(next?.confirm()).toBeNull();
});

test("confirmation rechecks the captured authorization before dispatch", async () => {
  const controller = createMaintenanceConfirmations();
  const request = action();
  const confirm = controller.request(request);
  request.canDispatch.mockReturnValue(false);
  await confirm?.confirm();
  expect(request.dispatch).not.toHaveBeenCalled();
});

test("retiring a presentation suppresses an already dispatched result", async () => {
  const controller = createMaintenanceConfirmations();
  const request = action();
  let finish!: () => void;
  request.dispatch.mockReturnValue(new Promise<void>(resolve => { finish = resolve; }));
  const pending = controller.request(request)?.confirm();
  controller.retire();
  expect(controller.request(action())).toBeNull();
  finish();
  await pending;
  expect(request.succeeded).not.toHaveBeenCalled();
  expect(controller.request(action())).not.toBeNull();
});
