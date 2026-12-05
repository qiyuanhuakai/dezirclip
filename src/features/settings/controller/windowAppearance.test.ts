/** @vitest-environment node */
import { expect, it, vi } from "vitest";
import { createWindowAppearance, readWindowAppearance } from "./windowAppearance";

function hold<T>() {
  let resolve!: (value: T) => void;
  const done = new Promise<T>(finish => { resolve = finish; });
  return { done, resolve };
}

function fixture(material = true) {
  const ports = {
    applyOverrides: vi.fn(),
    loadStyles: vi.fn(async (_theme: string) => {}),
    applyTheme: vi.fn(),
    applyMode: vi.fn(),
    readSystemIsDark: vi.fn(async () => false),
    canApplyMaterial: Promise.resolve(material),
    applyMaterial: vi.fn(async (_selection: { theme: string; colorMode: string }) => {}),
    failed: vi.fn(),
  };
  return { ports, appearance: createWindowAppearance(ports) };
}

it("keeps a live theme while independently refreshing older settings values", async () => {
  const { appearance, ports } = fixture();
  appearance.acceptTheme("scifi", "dark");
  await vi.waitFor(() => expect(ports.applyTheme).toHaveBeenCalledWith("scifi"));

  appearance.acceptSettings(readWindowAppearance({
    "app.theme": "macos", "app.color_mode": "light", "app.font_main": "Updated font",
    "app.surface_opacity": "42", "app.rich_text_snapshot_cache_limit": "64",
  }));
  expect(ports.applyOverrides).toHaveBeenCalledWith(expect.objectContaining({
    fontMain: "Updated font", surfaceOpacity: 42, snapshotCacheLimit: 64,
  }));
  expect(ports.loadStyles.mock.calls).toEqual([["scifi"]]);
  expect(ports.applyMode.mock.calls).toEqual([["dark"]]);
  expect(ports.readSystemIsDark).not.toHaveBeenCalled();

  appearance.acceptSettings(readWindowAppearance({ "app.theme": "scifi", "app.color_mode": "dark" }));
  appearance.acceptSettings(readWindowAppearance({ "app.theme": "macos", "app.color_mode": "light" }));
  await vi.waitFor(() => expect(ports.applyTheme).toHaveBeenLastCalledWith("macos"));
});

it("ignores a slower stylesheet or system mode after a different theme takes over", async () => {
  const { appearance, ports } = fixture(false);
  const css = hold<void>();
  const system = hold<boolean>();
  ports.loadStyles.mockReturnValueOnce(css.done);
  ports.readSystemIsDark.mockReturnValueOnce(system.done);
  appearance.acceptTheme("old-css", "light");
  await vi.waitFor(() => expect(ports.loadStyles).toHaveBeenCalledWith("old-css"));
  appearance.acceptTheme("old-system", "system");
  appearance.acceptTheme("new", "dark");
  await vi.waitFor(() => expect(ports.applyTheme).toHaveBeenCalledExactlyOnceWith("new"));
  system.resolve(false);
  css.resolve();
  await Promise.resolve();
  await Promise.resolve();
  expect(ports.applyTheme).toHaveBeenCalledExactlyOnceWith("new");
  expect(ports.applyMode.mock.calls).toEqual([["light"], ["dark"]]);
  expect(ports.applyMaterial).not.toHaveBeenCalled();
});

it("applies native materials in order and refreshes them for ring layout changes", async () => {
  const { appearance, ports } = fixture();
  const old = hold<void>();
  ports.applyMaterial.mockReturnValueOnce(old.done);
  appearance.acceptTheme("mica", "light");
  await vi.waitFor(() => expect(ports.applyMaterial).toHaveBeenCalledTimes(1));

  appearance.acceptTheme("acrylic", "dark");
  await vi.waitFor(() => expect(ports.applyTheme).toHaveBeenLastCalledWith("acrylic"));
  appearance.setRingLayout(true);
  expect(ports.applyMaterial.mock.calls).toEqual([[{ theme: "mica", colorMode: "light" }]]);
  old.resolve();
  await vi.waitFor(() => expect(ports.applyMaterial).toHaveBeenCalledTimes(2));
  appearance.setRingLayout(false);
  await vi.waitFor(() => expect(ports.applyMaterial).toHaveBeenCalledTimes(3));
  expect(ports.applyMaterial.mock.calls).toEqual([
    [{ theme: "mica", colorMode: "light" }], [{ theme: "acrylic", colorMode: "dark" }],
    [{ theme: "acrylic", colorMode: "dark" }],
  ]);
});

it("discards appearance effects after the window stops", async () => {
  const { appearance, ports } = fixture();
  const css = hold<void>();
  ports.loadStyles.mockReturnValueOnce(css.done);
  appearance.acceptTheme("mica", "light");
  await vi.waitFor(() => expect(ports.loadStyles).toHaveBeenCalledTimes(1));
  appearance.stop();
  css.resolve();
  appearance.acceptTheme("scifi", "dark");
  appearance.acceptSettings(readWindowAppearance({}));
  await Promise.resolve();
  expect(ports.applyOverrides).not.toHaveBeenCalled();
  expect(ports.applyTheme).not.toHaveBeenCalled();
  expect(ports.applyMaterial).not.toHaveBeenCalled();
});
