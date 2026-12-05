import { fontMainSetting, fontMonoSetting } from "../../../shared/protocol/settings";
import { resolveRichTextSnapshotCacheLimit } from "../../../shared/lib/richTextSnapshotCache";
import { normalizeColorMode, resolveThemeMode, type ThemeColorMode, type ThemeMode } from "../../../shared/lib/themePreference";

type ThemeSelection = { theme: string; colorMode: ThemeColorMode };

const number = (value: string | undefined, fallback: number) => {
  const parsed = Number.parseInt(value ?? "", 10);
  return Number.isFinite(parsed) ? parsed : fallback;
};

export function readWindowAppearance(settings: Record<string, string>) {
  return {
    selection: { theme: settings["app.theme"] || "mica", colorMode: normalizeColorMode(settings["app.color_mode"] || "system") },
    overrides: {
      fontMain: settings[fontMainSetting.key] ?? fontMainSetting.seedDefault,
      fontMono: settings[fontMonoSetting.key] ?? fontMonoSetting.seedDefault,
      surfaceOpacity: number(settings["app.surface_opacity"], 65),
      clipboardItemSize: number(settings["app.clipboard_item_font_size"], 13),
      clipboardTagSize: number(settings["app.clipboard_tag_font_size"], 10),
      snapshotCacheLimit: resolveRichTextSnapshotCacheLimit(settings["app.rich_text_snapshot_cache_limit"]),
      hideBorder: settings["app.show_app_border"] === "false",
      compact: settings["app.compact_mode"] === "true",
    },
  };
}

type AppearanceSettings = ReturnType<typeof readWindowAppearance>;
type ThemeRequest = { selection: ThemeSelection; stylesApplied: boolean; failed: boolean };

export interface WindowAppearancePorts {
  applyOverrides(settings: AppearanceSettings["overrides"]): void;
  loadStyles(theme: string): Promise<unknown>;
  applyTheme(theme: string): void;
  applyMode(mode: ThemeMode): void;
  readSystemIsDark(): Promise<boolean>;
  canApplyMaterial: Promise<boolean>;
  applyMaterial(selection: ThemeSelection): Promise<void>;
  failed(error: unknown): void;
}

const sameSelection = (left: ThemeSelection | undefined, right: ThemeSelection) =>
  left?.theme === right.theme && left.colorMode === right.colorMode;

export function createWindowAppearance(ports: WindowAppearancePorts) {
  let active = true;
  let liveTheme: ThemeSelection | undefined;
  let current: ThemeRequest | undefined;
  let modeRevision = 0;
  let ring = false;
  let materialQueue = Promise.resolve();
  let appliedMaterial: { selection: ThemeSelection; ring: boolean } | undefined;
  const isCurrent = (request: ThemeRequest) => active && current === request;

  async function applyMode(request: ThemeRequest) {
    const revision = ++modeRevision;
    const colorMode = request.selection.colorMode;
    const systemIsDark = colorMode === "system" && await ports.readSystemIsDark();
    if (isCurrent(request) && revision === modeRevision) {
      ports.applyMode(resolveThemeMode(colorMode, systemIsDark));
    }
  }

  function applyMaterial(request: ThemeRequest) {
    const apply = materialQueue.then(async () => {
      if (!await ports.canApplyMaterial || !isCurrent(request)) return;
      const layout = ring;
      const selection = request.selection;
      if (appliedMaterial?.ring === layout && sameSelection(appliedMaterial.selection, selection)) return;
      await ports.applyMaterial(selection);
      appliedMaterial = { selection, ring: layout };
    });
    materialQueue = apply.catch(() => undefined);
    return apply;
  }

  const report = (request: ThemeRequest, error: unknown) => {
    if (!isCurrent(request)) return;
    request.failed = true;
    ports.failed(error);
  };

  const select = (selection: ThemeSelection) => {
    if (!active || (sameSelection(current?.selection, selection) && !current?.failed)) return;
    const request: ThemeRequest = { selection, stylesApplied: false, failed: false };
    current = request;
    void (async () => {
      await applyMode(request);
      if (!isCurrent(request)) return;
      await ports.loadStyles(selection.theme);
      if (!isCurrent(request)) return;
      ports.applyTheme(selection.theme);
      request.stylesApplied = true;
      await applyMaterial(request);
    })().catch(error => report(request, error));
  };

  return {
    acceptSettings(snapshot: AppearanceSettings) {
      if (!active) return;
      ports.applyOverrides(snapshot.overrides);
      const selection = liveTheme ?? snapshot.selection;
      if (sameSelection(liveTheme, snapshot.selection)) liveTheme = undefined;
      select(selection);
    },
    acceptTheme(theme: string, colorMode: string) {
      if (!active) return;
      liveTheme = { theme, colorMode: normalizeColorMode(colorMode) };
      select(liveTheme);
    },
    systemChanged() {
      const request = current;
      if (active && request?.selection.colorMode === "system") {
        void applyMode(request).catch(error => report(request, error));
      }
    },
    setRingLayout(next: boolean) {
      if (!active || next === ring) return;
      ring = next;
      const request = current;
      if (request?.stylesApplied) void applyMaterial(request).catch(error => report(request, error));
    },
    stop() {
      active = false;
    },
  };
}
