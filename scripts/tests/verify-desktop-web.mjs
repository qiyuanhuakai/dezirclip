import assert from "node:assert/strict";
import { existsSync, readFileSync } from "node:fs";
import { chromium } from "playwright";
import { preview } from "vite";

const themeCatalog = JSON.parse(readFileSync(new URL("../../design/themes.json", import.meta.url), "utf8"));
const desktopThemes = [...themeCatalog.themes, ...themeCatalog.nativeThemes].map(({ id }) => id);

const server = await preview({
  configFile: false,
  build: { outDir: process.argv[2] ?? "dist/web" },
  preview: { host: "127.0.0.1", port: 0 },
});
let browser;
const errors = [];
try {
  const channel = process.env.PLAYWRIGHT_CHROMIUM_CHANNEL ?? (existsSync("/usr/bin/google-chrome") ? "chrome" : undefined);
  browser = await chromium.launch({ channel });
  const page = await browser.newPage();
  const fullThemeRequests = [];
  const trackFullThemeRequest = request => {
    const path = new URL(request.url()).pathname;
    if (/\/assets\/(retro|mica|acrylic|macos|liquid-glass|scifi)-[\w-]+\.css$/.test(path)) fullThemeRequests.push(path);
  };
  page.on("request", trackFullThemeRequest);
  page.on("pageerror", (error) => errors.push(error.stack ?? error.message));
  await page.addInitScript(() => {
    const params = new URLSearchParams(location.search);
    if (params.has("use-theme-link")) Object.defineProperty(CSSStyleSheet.prototype, "replaceSync", { value: undefined });
    const customRegion = params.get("window") === "region-select";
    const region = customRegion || location.pathname.endsWith("/region-select.html");
    const customQuickPaste = params.get("window") === "quick-paste" && !location.pathname.endsWith("/quick-paste.html");
    const customPreview = params.has("custom-preview");
    const shellCase = params.get("main-shell");
    const holdShellSettings = params.has("hold-shell-settings");
    let releaseShellSettings;
    const shellSettingsGate = holdShellSettings ? new Promise(resolve => { releaseShellSettings = resolve; }) : null;
    const updateTheme = params.get("update-theme");
    const colorMode = params.get("update-mode") === "light" ? "light" : "dark";
    const activePortableTheme = params.has("active-portable-theme");
    const theme = activePortableTheme ? "custom:orchard-paper" : customRegion ? "custom:smoke-region" : customQuickPaste
      ? "custom:smoke-quick" : customPreview ? "custom:smoke-preview" : shellCase === "custom"
        ? "custom:smoke-main" : shellCase === "windows-mica" || params.has("drag") ? "mica" : updateTheme ?? "liquid-glass";
    localStorage.setItem("dezirclip_theme", theme);
    localStorage.setItem("dezirclip_color_mode", colorMode);
    const missingHistoryStyles = params.has("legacy-css-failure") ? new Promise(resolve => {
      localStorage.setItem("dezirclip_custom_themes_v1", JSON.stringify([{
        format: "dezirclip-theme", version: 1, id: "smoke-main", name: "Smoke main window", base: "mica",
        css: ".theme-custom .history-item { border-radius: 20px; }",
      }]));
      window.addEventListener("vite:preloadError", () => resolve(), { once: true });
    }) : null;
    const importedPreviewTheme = {
      format: "dezirclip-theme", version: 1, id: "smoke-preview", name: "Smoke preview", base: "mica",
      css: ".theme-custom .compact-preview-window { --floating-fill: rgb(32 54 76); }",
    };
    if (customPreview && params.has("use-theme-link")) {
      localStorage.setItem("dezirclip_custom_themes_v1", JSON.stringify([importedPreviewTheme]));
    }
    const row = (id, preview, is_pinned) => ({
      id, preview, content: preview, content_type: "text", content_kinds: ["text"], is_pinned,
      timestamp: 1_700_000_000 - id, source_app: "Smoke fixture", tags: [], host_instance_id: "web-smoke",
    });
    const thumbnails = params.has("thumbnails");
    const appearanceFixture = params.has("appearance-files") ? {
      theme: theme, color: colorMode, background: "", files: [], calls: [],
      importPending: null, rejectImport: false, backgroundSize: 4, inspections: [],
      pickerOpen: false, hideOnPick: false, revealInvalidations: 0,
    } : null;
    window.__dezirclipSmokeAppearanceFiles = appearanceFixture;
    const assertAppearanceDigest = value => {
      if (value !== "a".repeat(64)) throw new Error("Theme import did not preserve the preview digest");
    };
    const fixtureRecipeMode = (mode, background, text, accent) => {
      const colors = {
        background, surface: background, popup: background, text, muted: "#777777", accent,
        onAccent: "#ffffff", border: "#777777", focus: accent, selected: accent,
        success: "#008240", warning: "#a56500", danger: "#c83737",
      };
      return { id: "orchard-palette", mode,
        colors: { ...colors, notificationAccent: "#498abc", searchFill: "#1f4638", searchHover: "#31574a",
          searchText: "#e0ffcf", searchBorder: "#7ba189" },
        tokens: { ...colors, radius: 9, blur: 0, borderWidth: 1 },
        recipes: { field: {
          default: { fill: "searchFill", text: "searchText", border: "searchBorder", radius: 13,
            typography: { weight: 500, lineHeight: 1.5 } },
          hover: { fill: "searchHover" },
        } } };
    };
    const fixtureTheme = params.has("portable-theme-file") ? {
      format: "dezirclip-theme", version: 2, id: "orchard-paper", name: "Orchard Paper", base: "mica", css: "",
      recipe: {
        format: "deziro-compiled-theme", schemaVersion: 1, id: "orchard-palette",
        revision: "test", name: "Orchard palette", author: "Fixture", license: "NOASSERTION",
        modes: {
          light: fixtureRecipeMode("light", "#ffffff", "#161616", "#456789"),
          dark: fixtureRecipeMode("dark", "#17283b", "#ffffff", "#acdef1"),
        },
      },
    } : {
      format: "dezirclip-theme", version: 1, id: "orchard-paper", name: "Orchard Paper", base: "mica",
      css: "body.theme-custom .theme-manager-heading .btn-icon { border-radius: 17px !important; }",
    };
    if (params.has("late-portable-catalog")) {
      localStorage.removeItem("dezirclip_portable_themes_v2");
      window.__dezirclipSmokePublishRecipe = () => {
        appearanceFixture.files = [fixtureTheme];
        return window.__dezirclipSmokeDispatch("custom-themes-changed", { themes: appearanceFixture.files });
      };
    } else if (activePortableTheme && appearanceFixture) appearanceFixture.files = [fixtureTheme];
    const ocrHistory = params.has("ocr-history");
    const pagedHistory = params.has("paged-history");
    const pinReorder = params.has("pin-reorder");
    const tagLibrary = params.has("tag-library");
    const tagCatalog = params.has("late-tag-catalog") ? new Promise(resolve => {
      window.__dezirclipSmokeReleaseTagCatalog = resolve;
    }) : null;
    const quickPaste = params.get("window") === "quick-paste";
    const compactPreview = params.get("window") === "compact-preview";
    const pinnedPreview = compactPreview && params.has("pinned");
    const floatingAppearance = params.has("floating-appearance-race")
      ? { "app.theme": "macos", "app.color_mode": "light" } : null;
    let releaseFloatingAppearance;
    const windowLabel = region ? "region-select" : quickPaste ? "quick-paste" :
      pinnedPreview ? "pinned-preview-01234567-89ab-cdef-0123-456789abcdef" : compactPreview ? "compact-preview" : "main";
    window.__dezirclipPreviewCalls = [];
    const cliConflict = params.has("cli-path-conflict");
    let cliReady = false;
    const cliCalls = { reads: 0, registrations: 0, guides: [] };
    window.__dezirclipSmokeCliCalls = cliCalls;
    let searchRequested = params.has("main-search-launch");
    const initiallyHideSearch = searchRequested;
    let resumeRequest = null;
    if (params.has("resume-mask")) window.__dezirclipSmokeStartResume = request => {
      resumeRequest = request;
      emitNative("main-window-prepare-show", request);
    };
    window.__dezirclipSearchRequestsTaken = 0;
    let epoch = 0;
    let privacyActive = false;
    let privacyHostUnavailable = false;
    let foregroundImports = 0;
    let hostInstance = "web-smoke";
    let pinnedOrder = [503, 502, 501, 500];
    const fixturePins = () => pinnedOrder.map((id, index) => {
      const name = id % 2 === 0 ? "Outside filter" : "Anchored";
      const generation = hostInstance === "web-smoke" ? "" : "Replacement ";
      return { ...row(id, generation + name + " pin " + id, true), host_instance_id: hostInstance, pinned_order: 4 - index };
    });
    let personalTag = "personal";
    let tagRevealReads = 0;
    const privacyStatus = () => ({
      state: { service_instance_id: hostInstance, history_revision: 0, privacy_epoch: epoch },
      privacy: { privacy_epoch: epoch, active: privacyActive, expires_at_ms: null },
    });
    const image = id => ({
      ...row(id, `Image fixture ${id}`, false), content: "", content_type: "image", content_kinds: ["image"],
    });
    const attachmentEntry = id => {
      const tile = document.createElement("canvas");
      tile.width = 112;
      tile.height = 72;
      const drawing = tile.getContext("2d");
      drawing.fillStyle = "#327dc7";
      drawing.fillRect(0, 0, tile.width, tile.height);
      const names = "Survey & Plan.png\nReport.pdf\nEstimates.xlsx";
      return { ...row(id, names, false), content_type: "files", content_kinds: ["files"],
        html_content: `<figure><img src="${tile.toDataURL("image/png")}" alt="Plan"><figcaption>Survey &amp; Plan.png</figcaption></figure>`
          + "<figure><figcaption>Report.pdf</figcaption></figure><figure><figcaption>Estimates.xlsx</figcaption></figure>" };
    };
    const ocrImage = id => ({ ...image(id), ocr_status: "done", ocr_text: null, tags: id === 302 ? ["sensitive"] : [] });
    window.__dezirclipSmokeThumbnailReads = [];
    window.__dezirclipSmokeLayerDrops = [];
    window.__dezirclipSmokeCopies = [];
    window.__dezirclipSmokeQrCopies = [];
    window.__dezirclipSmokeClearHistory = [];
    window.__dezirclipSmokeAppendOffsets = [];
    window.__dezirclipSmokeQuickPastes = [];
    window.__dezirclipSmokePrivacyChanges = [];
    window.__dezirclipSmokePrivacyShortcuts = [];
    window.__dezirclipSmokePrivacyFeedback = [];
    window.__dezirclipSmokePrivacyText = [];
    const selectWrites = [];
    const selectSettings = {
      "app.paste_method": "shift_insert", "app.quick_paste_renderer": "tauri",
      "app.font_main": params.has("history-fonts") ? "Fixture UI" : "",
      "app.font_mono": params.has("history-fonts") ? "Fixture Mono" : "", "app.text": "",
    };
    window.__dezirclipSmokeSelectWrites = selectWrites;
    window.__dezirclipSmokeApplicationReads = 0;
    let releaseDefaultAppWrite;
    window.__dezirclipSmokeReleaseDefaultAppWrite = () => releaseDefaultAppWrite?.();
    const mainControls = params.has("main-controls") ? {
      "app.persistent": "true", "app.deduplicate": "true", "app.capture_files": "true",
      "app.capture_rich_text": "false", "app.arrow_key_selection": "true",
      "app.sound_enabled": "true", "app.sound_volume": "70",
      "app.hotkey": "Alt+C\nCtrl+Alt+K",
      "app.screenshot_enabled": "true", "app.quick_paste_enabled": "true", "app.ocr_enabled": "true",
      "app.screenshot_hotkey": "Ctrl+Shift+A", "app.screenshot_full_hotkey": "Ctrl+Shift+F",
      "app.quick_paste_hotkey": "Ctrl+Shift+V",
    } : null;
    const privacyControls = params.has("privacy-controls") ? {
      "app.privacy_protection": "false", "app.privacy_protection_kinds": "",
    } : null;
    const privacyControlWrites = [];
    window.__dezirclipSmokePrivacyControlWrites = privacyControlWrites;
    window.__dezirclipSmokeRefreshPrivacyControls = () => emitNative("settings-changed", null);
    window.__dezirclipSmokeControlWrites = [];
    window.__dezirclipSmokeControlReads = 0;
    window.__dezirclipSmokePublishControls = values => {
      Object.assign(mainControls, values);
      emitNative("settings-changed", null);
    };
    const fileDrops = { history: [], favorites: [] };
    window.__dezirclipSmokeFileDrops = fileDrops;
    const favoriteDataDrops = [];
    window.__dezirclipSmokeFavoriteData = favoriteDataDrops;
    const queueCalls = { reads: 0, clears: [], modes: [] };
    window.__dezirclipSmokeQueueCalls = queueCalls;
    window.__dezirclipSmokeQueueChange = () => emitNative("paste-queue-changed");
    let sequentialMode = false;
    let queueCount = 3, queueRevision = "56c4e037-eaeb-47cb-ac54-bb78ca3b1761";
    window.__dezirclipSmokeAppendQueue = () => {
      queueCount++;
      queueRevision = "4339b9c4-8fc7-4cb5-ad23-6cf4cef628b9";
    };

    const privacyText = {};
    window.__dezirclipSmokeSourceExclusions = value => {
      privacyText["app.excluded_source_apps"] = value;
      emitNative("settings-changed", null);
    };
    let privacyRules = params.has("privacy-rules-fixture") ? [
      { id: "fixture-rule-source", kind: "ignore_source", source_app: "Rule Fixture Editor", created_at_ms: 1_700_000_000_000 },
      { id: "fixture-rule-content", kind: "exact_exception", source_app: "Rule Fixture Viewer", created_at_ms: 1_700_000_000_000 },
    ] : [];
    window.__dezirclipSmokeRuleRemovals = [];
    let privacyShortcut = "";
    const layouts = [];
    let savedLayout = "list";
    window.__dezirclipSmokeLayouts = layouts;
    let savedOpacity = "65";
    window.__dezirclipSmokeOpacityWrites = [];
    const callbacks = new Map(), nativeEvents = new Map();
    let settingsAttachPaused = params.has("settings-attach-race");
    const pendingSettingsAttachments = [];
    window.__dezirclipSmokeSettingsAttachPending = () => pendingSettingsAttachments.length;
    window.__dezirclipSmokeReleaseSettingsAttach = () => {
      settingsAttachPaused = false;
      pendingSettingsAttachments.splice(0).forEach(attach => attach());
    };
    window.__dezirclipSmokePreviewPreferenceListeners = () => nativeEvents.get("preview-preferences-changed")?.length ?? 0;
    let listenerId = 0;
    const emitNative = (event, payload) => {
      for (const id of nativeEvents.get(event) ?? []) callbacks.get(id)?.({ event, id, payload });
    };
    window.__dezirclipSmokePrivacySession = enabled => {
      privacyActive = enabled;
      epoch++;
      emitNative("privacy-state-changed", null);
    };
    window.__dezirclipSmokePrivacyHostUnavailable = (unavailable, notify = true) => {
      privacyHostUnavailable = unavailable;
      if (notify) emitNative("privacy-state-changed", null);
    };
    window.__dezirclipSmokeFloatingAppearancePending = () => Boolean(releaseFloatingAppearance);
    window.__dezirclipSmokeCommitFloatingTheme = () => {
      Object.assign(floatingAppearance, { "app.theme": "scifi", "app.color_mode": "dark" });
      emitNative("theme-changed", { theme: "scifi", color_mode: "dark" });
      releaseFloatingAppearance();
    };
    window.__dezirclipSmokeChangeFloatingFont = (family = "Smoke Floating Font", monospace = "") => {
      floatingAppearance["app.font_main"] = family;
      floatingAppearance["app.font_mono"] = monospace;
      emitNative("appearance-changed", "app.font_main");
    };
    const regionCalls = { ready: [], present: [], crop: [], park: [] };
    window.__dezirclipSmokeRegion = regionCalls;
    window.__dezirclipSmokeRegionTheme = (theme, color_mode) => emitNative("theme-changed", { theme, color_mode });
    const regionSession = region ? {
      x: -100, y: 25, width: innerWidth, height: innerHeight, scale: 1,
      generation: 7, token: "region-smoke-session", presented: false, fit_image: false,
    } : null;
    window.__dezirclipSmokeTagWrites = [];
    window.__dezirclipSmokePinMoves = [];
    window.__dezirclipSmokePinSearches = 0;
    window.__dezirclipSmokeReplaceTagHost = () => {
      hostInstance = "replacement-host";
      emitNative("privacy-state-changed");
    };
    const updateSupport = { installation: "deb", canInstall: true, reason: "system_package_install",
      releasesUrl: "https://github.com/qiyuanhuakai/dezirclip/releases" };
    const updateResult = (id, channel = "stable") => ({
      currentVersion: "1.0.0", channel, channelVersion: "2.0.0", status: "available",
      support: updateSupport, unpublishedChannels: [],
      available: { id, version: "2.0.0", notes: "Release notes", releaseUrl: updateSupport.releasesUrl },
    });
    window.__dezirclipSmokeInstallRequests = [];
    window.__dezirclipSmokeReplaceUpdate = () => emitNative("update-check-completed", {
      channel: "stable", checkedAt: Date.now() + 1, result: { Ok: updateResult("replacement-update") },
    });
    window.__dezirclipSmokeDropFiles = paths => emitNative("tauri://drag-drop", { paths });
    window.__dezirclipSmokeShowSearch = () => {
      searchRequested = true;
      emitNative("focus-search-input");
    };
    window.__dezirclipSmokeShowQuickPaste = (layout, revision, dock = null) => {
      emitNative("quick-paste-placement", { layout, revision, locale: "en", dock, entry_slots: 5,
        copy_only: true, manual_paste: true });
      emitNative("quick-paste-shown", null);
    };
    window.__dezirclipSmokeNavigate = payload => {
      for (const id of nativeEvents.get("navigation-action") ?? []) callbacks.get(id)?.({ event: "navigation-action", id, payload });
    };
    window.__dezirclipSmokeMove = () => {
      for (const id of nativeEvents.get("tauri://move") ?? []) {
        callbacks.get(id)?.({ event: "tauri://move", id, payload: { x: 200, y: 120 } });
      }
    };
    window.__dezirclipSmokeRenewThumbnailEpoch = () => {
      epoch++;
      for (const id of nativeEvents.get("privacy-state-changed") ?? []) {
        callbacks.get(id)?.({ event: "privacy-state-changed", id, payload: null });
      }
    };
    window.__dezirclipSmokeDispatch = (event, payload) => {
      const ids = nativeEvents.get(event) ?? [];
      for (const id of ids) callbacks.get(id)?.({ event, id, payload });
      return ids.length;
    };
    window.__dezirclipMountPreview = () => {
      const name = "compact-preview-update";
      const ids = nativeEvents.get(name);
      if (!ids?.length) return false;
      const request = { requestId: "preview-smoke", id: 801, privacyEpoch: epoch, expectedHostInstanceId: "web-smoke",
        allowSensitive: false, language: "en", theme, colorMode: "dark", richTextSnapshotPreview: false,
        pinned: pinnedPreview, maxWidth: 540, maxHeight: 540 };
      for (const id of ids) callbacks.get(id)?.({ event: name, id, payload: request });
      return true;
    };
    window.__TAURI_INTERNALS__ = {
      metadata: {
        currentWindow: { label: windowLabel },
        currentWebview: { label: windowLabel, windowLabel },
      },
      transformCallback(callback) { callbacks.set(++listenerId, callback); return listenerId; },
      unregisterCallback(id) { callbacks.delete(id); },
      invoke: async (command, args) => {
        if (appearanceFixture) {
          const appearance = appearanceFixture;
          if (command === "get_custom_themes") return appearance.files;
          if (command === "plugin:window|is_focused") return !appearance.pickerOpen;
          if (command === "plugin:window|get_all_windows") return [windowLabel];
          if (command === "plugin:event|emit" && args.event === "privacy-application-blurred") {
            appearance.revealInvalidations++;
            return null;
          }
          if (command === "plugin:dialog|open") {
            appearance.pickerOpen = true;
            emitNative("tauri://blur", null);
            await new Promise(resolve => setTimeout(resolve, 40));
            if (appearance.hideOnPick) emitNative("privacy-view-hidden", null);
            appearance.pickerOpen = false;
            emitNative("tauri://focus", null);
            return args.options.filters[0].extensions.includes("json") ? "/fixture/orchard-paper.json" : "/fixture/wallpaper.png";
          }
          if (command === "plugin:dialog|save" && args.options.defaultPath === "orchard-paper.json") {
            return "/fixture/exported-orchard-paper.json";
          }
          if ((command === "plugin:dialog|message" || command === "plugin:dialog|ask") &&
            args.title === fixtureTheme.name) return "Yes";
          if (command === "inspect_custom_theme") {
            appearance.inspections.push(args.path);
            return { theme: fixtureTheme, sha256: "a".repeat(64) };
          }
          if (command === "import_custom_theme") {
            assertAppearanceDigest(args.expectedSha256);
            appearance.calls.push({ action: "import", path: args.path });
            if (appearance.rejectImport) throw new Error("Fixture theme rejected");
            await new Promise(resolve => { appearance.importPending = resolve; });
            appearance.files = [fixtureTheme];
            return fixtureTheme;
          }
          if (command === "export_custom_theme" || command === "delete_custom_theme") {
            appearance.calls.push({ action: command, ...args });
            if (command === "delete_custom_theme") appearance.files = [];
            return null;
          }
          if (command === "get_file_size" && args.path === "/fixture/wallpaper.png") {
            return { size: appearance.backgroundSize };
          }
          if (command === "save_setting") {
            const property = { "app.theme": "theme", "app.color_mode": "color", "app.custom_background": "background" }[args.key];
            if (property) {
              if (args.expectedHostInstanceId !== hostInstance || args.expectedPrivacyEpoch !== epoch) throw new Error("Wrong setting authority");
              appearance[property] = args.value;
              appearance.calls.push({ action: "save", key: args.key, value: args.value });
              return null;
            }
          }
        }
        if (command === "get_platform_info") {
          return { paste_options: ["shortcut","keyboard","direct","special"], is_windows_11: shellCase === "windows-mica", is_linux: shellCase !== "windows-mica" };
        }
        if (command === "get_custom_background_resource" && shellCase === "wallpaper") {
          const sample = document.createElement("canvas");
          sample.width = sample.height = 12;
          const paint = sample.getContext("2d");
          paint.fillStyle = "rgb(238, 64, 85)";
          paint.fillRect(0, 0, 12, 12);
          return sample.toDataURL("image/png");
        }
        if (compactPreview) {
          if (command === "plugin:window|get_all_windows") return ["main", windowLabel];
          if (command === "get_source_app_icon") {
            if (args.expectedHostInstanceId !== "web-smoke" || args.expectedEpoch !== epoch)
              throw new Error("Stale preview icon request");
            const icon = document.createElement("canvas");
            icon.width = icon.height = 14;
            icon.getContext("2d").fillRect(0, 0, 14, 14);
            return icon.toDataURL("image/png");
          }
          if (command === "get_history_resource_preview" || command === "get_privacy_entry") {
            if (args.expectedHostInstanceId !== "web-smoke" || args.expectedEpoch !== epoch)
              throw new Error("Stale window preview request");
            if (params.has("attachments")) return attachmentEntry(args.id);
            if (params.has("plain-preview")) return row(args.id, "Plain preview <b>literal</b>\nSecond line", false);
            const tile = document.createElement("canvas");
            tile.width = 32;
            tile.height = 24;
            tile.getContext("2d").fillRect(0, 0, 32, 24);
            return { ...image(args.id), content: tile.toDataURL("image/png"), source_app: "Synthetic drawing" };
          }
          if (command === "plugin:event|emit_to" || command === "plugin:window|close"
            || command === "plugin:window|start_dragging" || command === "plugin:window|start_resize_dragging") {
            window.__dezirclipPreviewCalls.push({ command, ...args });
            return null;
          }
        }
        if (regionSession) {
          if (command === "notify_auxiliary_window_ready") {
            regionCalls.ready.push(args.generation);
            return true;
          }
          if (command === "get_region_capture_session") return regionSession;
          if (command === "get_region_capture_frame") {
            assertRegionToken(args.sessionToken);
            const canvas = document.createElement("canvas");
            canvas.width = regionSession.width;
            canvas.height = regionSession.height;
            const context = canvas.getContext("2d");
            context.fillStyle = "#6688aa";
            context.fillRect(0, 0, canvas.width, canvas.height);
            return Array.from(atob(canvas.toDataURL().split(",")[1]), character => character.charCodeAt(0));
          }
          if (command === "present_region_capture") {
            assertRegionToken(args.sessionToken);
            regionCalls.present.push(args);
            return null;
          }
          if (command === "capture_region") {
            assertRegionToken(args.sessionToken);
            regionCalls.crop.push(args);
            return null;
          }
          if (command === "hide_region_select") {
            assertRegionToken(args.sessionToken);
            regionCalls.park.push(args.sessionToken);
            return null;
          }
        }
        if (command === "plugin:event|listen") {
          if (args.event === "settings-changed" && settingsAttachPaused) {
            await new Promise(resolve => pendingSettingsAttachments.push(resolve));
          }
          if (args.event === "theme-changed" && floatingAppearance) {
            await new Promise(resolve => { releaseFloatingAppearance = resolve; });
          }
          const ids = nativeEvents.get(args.event) ?? [];
          ids.push(args.handler);
          nativeEvents.set(args.event, ids);
          return args.handler;
        }
        if (command === "plugin:event|unlisten") {
          const ids = nativeEvents.get(args.event) ?? [];
          nativeEvents.set(args.event, ids.filter(id => id !== args.eventId));
          return null;
        }
        if (command === "set_navigation_mode") window.__dezirclipSmokeNavigationActive = args.active;
        if (command === "get_data_path") return "/fixture/data/clipboard/storage";
        if (command === "is_quick_paste_surface_helper_installed") return params.get("os") === "windows";
        if (command === "save_setting" && (args.expectedHostInstanceId !== hostInstance || args.expectedPrivacyEpoch !== epoch)) {
          throw new Error("Fixture rejected a preference write without the current Host and epoch");
        }
        if (command === "save_setting" && mainControls && Object.hasOwn(mainControls, args.key)) {
          window.__dezirclipSmokeControlWrites.push({ key: args.key, value: args.value });
          if (args.key === "app.sound_volume") await new Promise(resolve => { window.__dezirclipSmokeFinishVolume = resolve; });
          if (args.key === "app.ocr_enabled" && window.__dezirclipSmokeRejectOcr) {
            throw new Error("Fixture rejected OCR preference");
          }
          mainControls[args.key] = args.value;
          return null;
        }
        if (privacyControls && (command === "set_privacy_protection" || command === "set_privacy_protection_kinds")) {
          privacyControlWrites.push({ command, ...args });
          if (command === "set_privacy_protection") {
            privacyControls["app.privacy_protection"] = String(args.enabled);
          } else {
            if (privacyControlWrites.length === 1) {
              await new Promise(resolve => { window.__dezirclipSmokeReleasePrivacyKinds = resolve; });
            }
            privacyControls["app.privacy_protection_kinds"] = args.kinds.join(",");
          }
          emitNative("settings-changed", null);
          return null;
        }
        if (command === "save_setting" && Object.hasOwn(selectSettings, args.key)) {
          selectWrites.push({ key: args.key, value: args.value });
          if (args.key === "app.text" && args.value === "/fixture/orchard-editor") {
            await new Promise(resolve => { releaseDefaultAppWrite = resolve; });
            releaseDefaultAppWrite = undefined;
          }
          selectSettings[args.key] = args.value;
          return null;
        }
        if (command === "save_setting" && args.key === "app.quick_paste_layout") {
          layouts.push(args.value);
          if (args.value === "ring") {
            await new Promise(resolve => { window.__dezirclipSmokeFinishLayout = resolve; });
          }
          savedLayout = args.value;
          return null;
        }
        if (command === "save_setting" && args.key === "app.preview_opacity") {
          savedOpacity = args.value;
          window.__dezirclipSmokeOpacityWrites.push(args.value);
          return null;
        }
        if (command === "get_settings") {
          if (shellSettingsGate) {
            window.__dezirclipSmokeReleaseShellSettings = releaseShellSettings;
            await shellSettingsGate;
          }
          if (missingHistoryStyles) await missingHistoryStyles;
          if (mainControls) window.__dezirclipSmokeControlReads++;
          return {
            "app.language": "en", "app.update_auto_check": "false", "app.emoji_panel_enabled": "true",
            "app.theme": theme, "app.color_mode": colorMode, "app.arrow_key_selection": "true",
            "app.quick_paste_enabled": "true", "app.quick_paste_layout": savedLayout,
            "app.preview_opacity": savedOpacity,
            ...(params.has("history-compact") ? { "app.compact_mode": "true" } : {}),
            ...selectSettings,
            ...(region ? { "app.font_mono": "Smoke Mono" } : {}),
            ...(customRegion ? { "app.custom_themes": JSON.stringify([{
              format: "dezirclip-theme", version: 1, id: "smoke-region", name: "Smoke region", base: "mica",
              css: ":root, body { --surface-overlay-bg: rgba(0, 0, 0, 0.33); }",
            }]) } : {}),
            ...(customQuickPaste ? { "app.custom_themes": JSON.stringify([{
              format: "dezirclip-theme", version: 1, id: "smoke-quick", name: "Smoke quick paste", base: "mica",
              css: "body.theme-custom .quick-paste-window { --floating-fill: rgb(12 34 56); }",
            }]) } : {}),
            ...(customPreview ? { "app.custom_themes": JSON.stringify([importedPreviewTheme]) } : {}),
            ...(shellCase === "custom" ? { "app.custom_themes": JSON.stringify([{
              format: "dezirclip-theme", version: 1, id: "smoke-main", name: "Smoke main window", base: "mica",
              css: "body.theme-custom.linux #root { background: rgb(26, 40, 61) !important; border-radius: 18px !important; }" +
                "body.theme-custom .app-container > .toast-container > .toast-item { border-radius: 19px !important; }" +
                "body.theme-custom .app-container > .progress-toast-container .progress-toast { border-radius: 21px !important; }" +
                "body.theme-custom .clipboard-import-bar .btn-icon { border-radius: 17px !important; }" +
                "body.theme-custom .privacy-status-banner { background: rgb(23, 45, 67) !important; }" +
                "body.theme-custom header { background: rgb(43, 37, 58) !important; }" +
                "body.theme-custom .history-item { background: rgb(71, 64, 57) !important; }" +
                "body.theme-custom .content-preview { letter-spacing: 1px; }" +
                "body.theme-custom .settings-group { background: rgb(41, 52, 63) !important; }" +
                "body.theme-custom .hotkey-recorder .key-cap { border-radius: 13px !important; }" +
                ".modal-overlay > .confirm-dialog { border-radius: 25px; }" +
                ".item-context-menu { background: rgb(47, 59, 71); }" +
                ".data-modal-content { background: rgb(37, 57, 77); border-radius: 19px; }" +
                ".settings-update-dialog { border-radius: 23px !important; }" +
                ".emoji-btn { color: rgb(111, 22, 77); }" +
                ".dc-tag-filter-option[data-tag='work'] { background: rgb(39, 64, 81); }" +
                ".settings-rail-item { cursor: crosshair; }",
            }]) } : {}),
            ...(shellCase === "wallpaper" ? {
              "app.custom_background": "shell-sample.png", "app.custom_background_opacity": "100", "app.surface_opacity": "40",
            } : {}),
            ...(shellCase === "windows-mica" ? { "app.surface_opacity": "40" } : {}),
            ...(params.has("shell-borderless") ? { "app.show_app_border": "false" } : {}),
            ...(appearanceFixture ? {
              "app.theme": appearanceFixture.theme, "app.color_mode": appearanceFixture.color,
              "app.custom_background": appearanceFixture.background,
              "app.custom_themes": JSON.stringify(appearanceFixture.files.filter(theme => theme.version === 1)),
              "app.portable_themes": JSON.stringify(appearanceFixture.files.filter(theme => theme.version === 2)),
              "app.native_themes": JSON.stringify(appearanceFixture.files.filter(theme => theme.version === 3)),
            } : {}),
            ...(pagedHistory ? { "app.show_scroll_top_button": "true" } : {}),
            "app.privacy_session_hotkey": privacyShortcut,
            ...(tagLibrary ? { "app.tag_manager_enabled": "true" } : {}),
            ...(initiallyHideSearch ? { "app.show_search_box": "false" } : {}),
            ...(new URLSearchParams(location.search).get("os") === "wayland-portal" ? { "app.hotkey": "MouseMiddle\nCtrl+Alt+K" } : {}),
            "app.sequential_mode": String(sequentialMode), ...privacyText, ...mainControls, ...privacyControls, ...floatingAppearance,
          };
        }
        if (command === "list_system_fonts") return [
          { family: "Orchard Sans", is_mono: false, path: "" },
          { family: "Cinder Mono", is_mono: true, path: "" },
        ];
        if (command === "list_transform_kinds") return [
          { id: "to_uppercase", label_zh: "转大写", label_en: "To Uppercase" },
        ];
        if (command === "get_application_catalog") {
          window.__dezirclipSmokeApplicationReads++;
          const defaults = { text: "", rich_text: "", image: "System Viewer", video: "", code: "", url: "" };
          if (params.has("partial-application-catalog") && window.__dezirclipSmokeApplicationReads === 1) {
            return { installed: null, defaults };
          }
          return { defaults, installed: [
            { name: "果园编辑器", path: "/fixture/orchard-editor" },
            { name: "Fixture Viewer", path: "/fixture/viewer" },
          ] };
        }
        if (command === "get_cli_info") {
          cliCalls.reads++;
          if (cliReady && cliCalls.reads === 2) throw new Error("Fixture PATH status unavailable");
          return {
            cli_path: "/fixture/current/dzc", cli_version: "1.0.0", skill_path: "/fixture/skills/dzc-cli",
            theme_skill_path: null, cli_on_path: cliReady || cliConflict, cli_registered_for_user: cliReady,
            cli_path_conflict: cliConflict, path_cli_path: cliConflict ? "/fixture/other/dzc" : null,
            path_cli_version: cliConflict ? "0.9.0" : null,
          };
        }
        if (command === "add_cli_to_path") {
          cliCalls.registrations++;
          cliReady = true;
          return { path_entry: "/fixture/current", already_linked: false, requires_new_terminal: false };
        }
        if (command === "open_agent_skill_folder") {
          cliCalls.guides.push(args.skill);
          return null;
        }
        if (command === "plugin:app|version") return "1.0.0";
        if (command === "get_update_support") return updateSupport;
        if (command === "check_for_update") return updateResult("first-update", args.channel);
        if (command === "install_update") {
          window.__dezirclipSmokeInstallRequests.push(args.updateId);
          throw new Error("update_install_failed");
        }
        if (command === "main_uses_layer_shell") return new URLSearchParams(location.search).get("os") === "wayland";
        if (command === "move_wayland_main") {
          window.__dezirclipSmokeLayerDrops.push({ dx: args.dx, dy: args.dy });
          return true;
        }
        if (params.has("resume-mask")) {
          if (command === "get_main_window_resume_request") return resumeRequest;
          if (command === "complete_main_window_resume") return new Promise(resolve => {
            window.__dezirclipSmokeFinishResume = accepted => {
              window.__dezirclipSmokeFinishResume = undefined;
              if (accepted) resumeRequest = null;
              resolve(accepted);
            };
          });
        }
        if (command === "get_clipboard_host_status") {
          if (privacyHostUnavailable) throw new Error("Fixture Host unavailable");
          return {
            ...privacyStatus(),
            capture_unavailable_reason: params.get("os") === "wayland-no-data-control" ? "native_listener_unavailable" : null,
          };
        }
        if (command === "import_foreground_clipboard") {
          window.__dezirclipSmokeForegroundImportCount = ++foregroundImports;
          window.__dezirclipSmokeForegroundImport = args;
          if (params.has("defer-import")) return new Promise(resolve => {
            window.__dezirclipSmokeFinishForegroundImport = () => resolve(true);
          });
          return true;
        }
        if (command === "take_main_search_request") {
          const pending = searchRequested;
          searchRequested = false;
          if (pending) window.__dezirclipSearchRequestsTaken++;
          return pending;
        }
        if (command === "copy_dropped_files") {
          if (args.expectedHostInstanceId !== "web-smoke" || args.expectedPrivacyEpoch !== epoch) throw new Error("Stale file drop");
          fileDrops.history.push(args.paths);
          return true;
        }
        if (command === "save_emoji_favorite") {
          if (args.expectedHostInstanceId !== "web-smoke" || args.expectedEpoch !== epoch) throw new Error("Stale favorite drop");
          fileDrops.favorites.push(args.sourcePath);
          return args.sourcePath;
        }
        if (command === "save_emoji_favorite_data_url") {
          if (args.expectedHostInstanceId !== "web-smoke" || args.expectedEpoch !== epoch) throw new Error("Stale favorite data drop");
          favoriteDataDrops.push({ fileName: args.fileName, dataUrl: args.dataUrl });
          return "/fixture/browser-favorite.png";
        }
        if (command === "list_emoji_favorites") return fileDrops.favorites;
        if (command === "get_privacy_rules") return privacyRules;
        if (command === "remove_privacy_rule") {
          if (args.expectedHostInstanceId !== "web-smoke" || args.expectedEpoch !== epoch) throw new Error("Stale rule removal");
          window.__dezirclipSmokeRuleRemovals.push(args);
          privacyRules = privacyRules.filter(rule => rule.id !== args.ruleId);
          epoch++;
          return null;
        }
        if (command === "get_paste_queue_status_owned" || command === "clear_paste_queue_owned" || command === "set_sequential_mode_owned") {
          if (args.expectedHostInstanceId !== "web-smoke" || args.expectedEpoch !== epoch) throw new Error("Stale queue owner");
          if (command === "get_paste_queue_status_owned") {
            queueCalls.reads++;
            return { count: queueCount, revision: queueRevision };
          }
          if (command === "set_sequential_mode_owned") {
            queueCalls.modes.push(args.enabled);
            sequentialMode = args.enabled;
            if (!sequentialMode) queueCount = 0;
          } else {
            queueCalls.clears.push(args.expectedRevision);
            if (args.expectedRevision !== queueRevision) throw new Error("HistoryRevisionChanged");
            queueCount = 0;
          }
          emitNative("paste-queue-changed", queueCount);
          return null;
        }

        if (command === "save_privacy_text") {
          if (args.expectedHostInstanceId !== "web-smoke" || args.expectedEpoch !== epoch ||
              args.expectedValue !== (privacyText[args.key] ?? "")) throw new Error("Stale privacy text draft");
          window.__dezirclipSmokePrivacyText.push(args);
          privacyText[args.key] = args.value;
          epoch++;
          emitNative("privacy-state-changed", null);
          emitNative("settings-changed", null);
          return null;
        }
        if (command === "get_privacy_decision") {
          if (args.id !== 82 || args.expectedHostInstanceId !== "web-smoke" || args.expectedEpoch !== epoch) {
            throw new Error("PrivacyEpochChanged");
          }
          return { reason: "scan_incomplete", source_app: "Host-reported editor", feedback_token: "a".repeat(64) };
        }
        if (command === "plugin:dialog|message" && args.title === "Privacy feedback") {
          window.__dezirclipSmokePrivacyPrompt = args.message;
          return "Yes";
        }
        if (command === "plugin:dialog|save" && args.options.defaultPath === "clipboard-export.dzc") {
          return "/fixture/clipboard-export.dzc";
        }
        if (command === "privacy_feedback") {
          window.__dezirclipSmokePrivacyFeedback.push(args);
          epoch++;
          emitNative("privacy-state-changed", null);
          return null;
        }
        if (command === "set_privacy_session_owned") {
          if (args.expectedHostInstanceId !== "web-smoke" || args.expectedEpoch !== epoch) {
            throw new Error("PrivacyEpochChanged");
          }
          window.__dezirclipSmokePrivacyChanges.push(args);
          privacyActive = args.enabled;
          epoch++;
          emitNative("privacy-state-changed", null);
          return privacyStatus();
        }
        if (command === "set_privacy_session_hotkey") {
          window.__dezirclipSmokePrivacyShortcuts.push(args.hotkey);
          privacyShortcut = args.hotkey;
          return privacyShortcut;
        }
        if (command === "get_privacy_status") {
          return {
            history_revision: 0, privacy_epoch: epoch, host_instance_id: hostInstance,
            session: { active: privacyActive, expires_at_ms: null },
          };
        }
        if (command === "notify_auxiliary_window_ready" && quickPaste) {
          window.__dezirclipSmokeQuickReady = true;
          return true;
        }
        if (command === "tuck_quick_paste_ring" && quickPaste) return true;
        if (command === "paste_quick_paste_selection") {
          window.__dezirclipSmokeQuickPastes.push(args);
          return null;
        }
        if (command === "get_clipboard_history" && quickPaste) {
          return [
            row(90, "Quick paste text", false),
            { ...row(91, "Quick paste link", false), content: "https://example.invalid/needle", content_type: "url" },
            row(92, "Quick paste sample", false),
          ];
        }
        if (command === "get_clipboard_history" && pagedHistory) {
          if (!args.offset) {
            window.__dezirclipSmokeFirstPageLimit = args.limit;
            return Array.from({ length: args.limit }, (_, index) => row(index + 1, `Paging row ${index}`, false));
          }
          const offsets = window.__dezirclipSmokeAppendOffsets;
          offsets.push(args.offset);
          if (offsets.length === 1) {
            await new Promise(resolve => { window.__dezirclipSmokeRejectAppend = resolve; });
            throw new Error("Synthetic append failure");
          }
          return [row(args.offset + 1, "Retry appended a new row", false)];
        }
        if (command === "get_clipboard_history" && ocrHistory) return [ocrImage(301), ocrImage(302)];
        if (command === "get_clipboard_history" && pinReorder) return fixturePins();
        if (command === "move_pinned_entry" && pinReorder) {
          window.__dezirclipSmokePinMoves.push(args);
          if (args.expectedHostInstanceId !== hostInstance || args.expectedPrivacyEpoch !== epoch ||
              args.id === args.anchorId || !pinnedOrder.includes(args.id) || !pinnedOrder.includes(args.anchorId)) {
            throw new Error("Unexpected pin move authority or entry");
          }
          pinnedOrder = pinnedOrder.filter(id => id !== args.id);
          pinnedOrder.splice(pinnedOrder.indexOf(args.anchorId) + Number(!args.before), 0, args.id);
          emitNative("clipboard-changed");
          return null;
        }
        if (command === "clear_clipboard_history" && params.has("dialog-acceptance")) {
          if (args.expectedHostInstanceId !== hostInstance || args.expectedPrivacyEpoch !== epoch)
            throw new Error("Wrong clear-history authority");
          window.__dezirclipSmokeClearHistory.push(args);
          return null;
        }
        if (command === "set_history_qr_zoom") {
          window.__dezirclipSmokeQrZoom = args.modules;
          return null;
        }
        if ((command === "get_history_qr" || command === "copy_history_qr") && args.itemId === 82) {
          if (args.expectedHostInstanceId !== hostInstance || args.expectedPrivacyEpoch !== epoch || args.allowSensitive !== false)
            throw new Error("Wrong QR authority");
          const digest = "a".repeat(64);
          if (command === "copy_history_qr") {
            if (args.contentSha256 !== digest) throw new Error("QR copy used a different content digest");
            window.__dezirclipSmokeQrCopies.push(args.itemId);
            return null;
          }
          const tile = document.createElement("canvas");
          tile.width = tile.height = 185;
          return { image: tile.toDataURL("image/png"), summary: "Pinned row for keyboard check", content_sha256: digest };
        }
        if (command === "get_privacy_entry" && ocrHistory && args.id === 302) {
          if (args.expectedHostInstanceId !== hostInstance || args.expectedEpoch !== epoch) throw new Error("Stale OCR reveal");
          return ocrImage(302);
        }
        if (command === "get_ocr_status" && ocrHistory) {
          if (![301, 302].includes(args.itemId) || args.expectedHostInstanceId !== hostInstance || args.expectedEpoch !== epoch ||
              args.allowSensitive !== (args.itemId === 302)) throw new Error("Wrong OCR read authority");
          return { item_id: args.itemId, ocr_status: "done",
            ocr_text: args.itemId === 302 ? "Protected OCR fixture text" : "Ordinary OCR fixture text" };
        }
        if (command === "get_clipboard_history" && params.has("attachments")) return [attachmentEntry(83)];
        if (command === "get_clipboard_history") {
          if (thumbnails) return Array.from({ length: 36 }, (_, index) => image(2000 + index));
          const pinned = row(82, "Pinned row for keyboard check", true);
          if (tagCatalog) pinned.tags = ["work"];
          if (params.has("history-compact")) pinned.tags = ["Ideation for the next release", "Desktop interface", "待处理"];
          return [row(81, "Ordinary row for keyboard check", false), pinned];
        }
        if (command === "get_all_tags_info" && tagLibrary) {
          if (tagCatalog) await tagCatalog;
          return { work: 4, [personalTag]: 2 };
        }
        if (command === "get_tag_colors") return {};
        if (command === "get_privacy_entry" && tagLibrary && args.id === 82) {
          if (args.expectedHostInstanceId !== hostInstance || args.expectedEpoch !== epoch || args.reveal !== false)
            throw new Error("Wrong entry editor read authority");
          return row(82, "Pinned row for keyboard check", true);
        }
        if (command === "get_tag_items_page" && tagLibrary) {
          const tagged = (id, text) => ({ ...row(id, text, false), tags: [args.tag], host_instance_id: hostInstance });
          const response = (...items) => ({ items, total: items.length, has_more: false, next_offset: null });
          if (args.tag === "work" && args.query === "delayed") {
            return new Promise(resolve => {
              window.__dezirclipSmokeReleaseTagSearch = () => resolve(response(tagged(212, "Retired tag search result")));
            });
          }
          if (args.tag === "work" && args.query === "编译") {
            return response(tagged(214, "Committed tag search result"));
          }
          return args.tag === "work"
            ? response(tagged(210, "Work tag result"), { ...tagged(213, "••••••"), content: "", tags: ["work", "sensitive"] })
            : response(tagged(211, "Personal tag result"));
        }
        if (command === "get_privacy_entry" && tagLibrary && args.id === 213) {
          if (args.expectedHostInstanceId !== hostInstance || args.expectedEpoch !== epoch) throw new Error("Stale protected tag read");
          const entry = text => ({ ...row(213, text, false), tags: ["work", "sensitive"], host_instance_id: hostInstance });
          if (++tagRevealReads === 1) {
            return new Promise(resolve => {
              window.__dezirclipSmokeReleaseTagBody = () => resolve(entry("Retired protected tag body"));
            });
          }
          return entry("Visible protected tag body");
        }
        if (command === "rename_tag_globally" && tagLibrary) {
          window.__dezirclipSmokeTagWrites.push(args);
          if (args.expectedHostInstanceId !== hostInstance || args.expectedPrivacyEpoch !== epoch || args.oldName !== personalTag) {
            throw new Error("Stale tag mutation");
          }
          personalTag = args.newName;
          emitNative("clipboard-changed");
          return null;
        }
        if (command === "get_history_resource_preview" && thumbnails) {
          window.__dezirclipSmokeThumbnailReads.push({ id: args.id, epoch: args.expectedEpoch });
          return {
            ...image(args.id),
            content: "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jA7kAAAAASUVORK5CYII=",
          };
        }
        if (command === "plugin:window|is_visible" || command === "plugin:window|is_focused") return true;
        if (command === "check_ocr_engine_available") return { available: true, engine_name: "Windows.Media.Ocr" };
        if (command === "get_build_info") {
          return { component_version: "fixture", target: "fixture", source_state: "verified_checkout",
            protocol_version: { major: 1, minor: 0 }, database_schema_version: 1, linked_components: [] };
        }
        if (command === "wayland_shortcut_bindings") return { "Ctrl+Alt+K": "Super+K" };
        if (command === "get_platform_capabilities") {
          const supported = { availability: { status: "available" }, backend: "fixture", active: true };
          const unsupported = reason => ({ availability: { status: "unsupported", reason }, backend: "fixture", active: false });
          const params = new URLSearchParams(location.search);
          const os = params.get("os");
          const wayland = os?.startsWith("wayland") ?? false;
          const screenshotReason = params.get("screenshot-reason");
          const screenshotRequestable = !screenshotReason && os === "wayland-portal";
          const blockedClipboard = params.has("blocked-clipboard");
          const autoPaste = wayland ? unsupported("adapter_unavailable") : supported;
          const missingDataControl = os === "wayland-no-data-control";
          const clipboard = missingDataControl ? unsupported("extension_unavailable")
            : blockedClipboard ? unsupported("permission_denied") : supported;
          const waylandReport = missingDataControl ? { failure: "data_control_unavailable", portals: [] }
            : os === "wayland-portal" ? { portals: [{ interface: "org.freedesktop.portal.GlobalShortcuts", status: "interface_present" }] }
              : undefined;
          return { operating_system: os === "windows" ? "windows" : "linux", native_wayland: wayland,
            read: clipboard, write: clipboard, monitor: clipboard, auto_paste: autoPaste,
            global_shortcut: supported, resolve_source: wayland ? unsupported("protocol_limit") : supported, read_privacy_hints: supported,
            quick_paste_edge_docking: !wayland || params.has("layer-shell"),
            main_follow_mouse: !wayland || params.has("layer-shell"),
            window_interactions: wayland ? {
              screenshot: screenshotReason ? unsupported(screenshotReason)
                : screenshotRequestable ? unsupported("backend_unavailable") : supported,
              screenshot_requestable: screenshotRequestable,
            } : undefined,
            wayland: waylandReport };
        }
        if (command === "copy_to_clipboard") { window.__dezirclipSmokeCopies.push(args); return null; }
        if (command === "search_clipboard_history") {
          if (pinReorder && args.searchTerm === "anchored") {
            window.__dezirclipSmokePinSearches++;
            return fixturePins().filter(entry => entry.id % 2 === 1);
          }
          if (args.searchTerm !== "smoke-history-query") return [];
          return [{
            id: 71, content_type: "text", content: "Smoke history result", preview: "Smoke history result",
            timestamp: 1_700_000_000, source_app: "Smoke fixture", is_pinned: false, tags: [],
            host_instance_id: "web-smoke", content_kinds: ["text"],
          }];
        }
        return null;
      },
    };
    window.__TAURI_EVENT_PLUGIN_INTERNALS__ = { unregisterListener() {} };
    function assertRegionToken(token) {
      if (token !== regionSession.token) throw new Error("Wrong region capture session");
    }
  });

  await page.goto("http://127.0.0.1:" + server.httpServer.address().port);
  const settings = page.getByRole("button", { name: "Settings", exact: true });
  await settings.waitFor({ timeout: 5000 });
  const loadedSettingsStyles = () => page.evaluate(() => {
    const selectors = new Set(Array.from(document.styleSheets).flatMap(sheet =>
      Array.from(sheet.cssRules, rule => rule.selectorText)));
    return [selectors.has(".settings-view .settings-range-header"), selectors.has(".data-modal-overlay")];
  });
  assert.deepEqual(await loadedSettingsStyles(), [false, false]);
  const historySearch = page.getByPlaceholder("Search clipboard...");
  await page.getByText("Pinned row for keyboard check", { exact: true }).first().waitFor({ timeout: 5000 });
  const mainWindowStylesLoaded = () => page.evaluate(() => Array.from(document.styleSheets).some(sheet =>
    Array.from(sheet.cssRules).some(rule => rule.selectorText === ".history-virtual-row")));
  assert.equal(await mainWindowStylesLoaded(), true);
  const legacyWindowStyleMarkers = () => page.evaluate(() => {
    const markers = [".preview-resize-handles", ".compact-popover-portal", ".announcement-overlay", ".filter-chips",
      ".deziro-legacy-menu", ".confirm-dialog"];
    const selectors = new Set(Array.from(document.styleSheets).flatMap(sheet =>
      Array.from(sheet.cssRules, rule => rule.selectorText)));
    return markers.filter(selector => selectors.has(selector));
  });
  assert.deepEqual(await legacyWindowStyleMarkers(), [], "Main history must not load preview or retired control styles");
  const sharedPanelStylesCount = () => page.evaluate(() => Array.from(document.styleSheets).filter(sheet =>
    Array.from(sheet.cssRules).some(rule => rule.selectorText === ".deziro-virtual-picker")).length);
  assert.equal(await sharedPanelStylesCount(), 0, "Shared overlay controls should wait for the first consumer");
  const legacyHistoryStylesLoaded = () => page.evaluate(() => {
    const selectors = new Set(Array.from(document.styleSheets).flatMap(sheet => {
      try {
        return Array.from(sheet.cssRules, rule => rule.selectorText);
      } catch {
        return [];
      }
    }));
    const layout = selectors.has('.history-item[data-reordering="true"]');
    const content = selectors.has(".history-item.compact .item-actions");
    if (layout !== content || layout !== selectors.has(".item-context-menu__item--has-submenu")) {
      throw new Error("Legacy cards and context menus must load together");
    }
    return layout;
  });
  assert.equal(await legacyHistoryStylesLoaded(), false, "Built-in history should start without compatibility styles");
  await page.evaluate(() => window.__dezirclipSmokeNavigate("down"));
  await page.waitForFunction(() => window.__dezirclipSmokeNavigationActive === true, undefined, { timeout: 5000 });
  const selectedHistoryCard = page.locator(".deziro-item-card[data-selected]");
  await selectedHistoryCard.waitFor({ timeout: 5000 });
  assert.equal(await selectedHistoryCard.evaluate(card => getComputedStyle(card).zIndex), "10");
  await page.evaluate(() => window.__dezirclipSmokeNavigate("enter"));
  await page.waitForFunction(() => window.__dezirclipSmokeCopies.length > 0, undefined, { timeout: 5000 });

  await historySearch.focus();
  assert.equal(await historySearch.getAttribute("aria-expanded"), "true");
  await historySearch.dispatchEvent("compositionstart");
  assert.equal(await historySearch.evaluate(input => input.dispatchEvent(new KeyboardEvent("keydown", {
    key: "Escape", bubbles: true, cancelable: true,
  }))), true, "An open tag picker must leave Escape to the active IME");
  assert.equal(await historySearch.getAttribute("aria-expanded"), "true");
  await historySearch.dispatchEvent("compositionend");
  await historySearch.press("Escape");
  assert.equal(await historySearch.getAttribute("aria-expanded"), "false");
  assert.deepEqual(await historySearch.evaluate(input => {
    const accepted = input.dispatchEvent(new KeyboardEvent("keydown", {
      key: "Escape", keyCode: 229, bubbles: true, cancelable: true,
    }));
    return { accepted, focused: input === document.activeElement };
  }), { accepted: true, focused: true }, "The window must leave legacy IME Escape events to the search field");
  await historySearch.press("ArrowDown");
  await page.waitForFunction(() => window.__dezirclipSmokeNavigationActive === true, undefined, { timeout: 5000 });
  await historySearch.press("Enter");
  await page.waitForFunction(() => window.__dezirclipSmokeCopies.length === 2, undefined, { timeout: 5000 });
  const copies = await page.evaluate(() => window.__dezirclipSmokeCopies);
  assert.deepEqual(copies.map(({ id, expectedHostInstanceId }) => [id, expectedHostInstanceId]), [[82, "web-smoke"], [82, "web-smoke"]],
    "Native navigation and search-field keyboard paste must both use the visible pinned-first history order");
  const pinnedHistoryCard = page.locator(".deziro-item-card.pinned[data-test-clipboard-item]").filter({
    hasText: "Pinned row for keyboard check",
  }).first();
  assert.ok(await pinnedHistoryCard.locator(".deziro-item-card-label").getByText("Smoke fixture", { exact: true }).isVisible());
  assert.equal(await pinnedHistoryCard.evaluate(card =>
    card.matches(".history-item") || Boolean(card.querySelector(".item-meta, .item-actions"))), false);
  await pinnedHistoryCard.hover();
  const historyTagAction = pinnedHistoryCard.locator(".deziro-item-card-actions").getByRole("button", { name: "Tags", exact: true });
  const historyTagsInput = pinnedHistoryCard.locator(".deziro-item-card-badges input");
  await historyTagAction.click();
  await historyTagsInput.waitFor({ timeout: 5000 });
  await historyTagAction.click();
  await historyTagsInput.waitFor({ state: "hidden", timeout: 5000 });
  assert.equal(await page.evaluate(() => window.__dezirclipSmokeCopies.length), copies.length,
    "A card action must not trigger the card's paste handler");
  await page.getByText("Pinned row for keyboard check", { exact: true }).first().click({ button: "right", timeout: 5000 });
  const historyMenu = page.getByRole("menu", { name: "Clipboard history", exact: true });
  const privacyMenuItem = historyMenu.getByRole("menuitem", { name: "Privacy management", exact: true });
  await privacyMenuItem.focus({ timeout: 5000 });
  assert.ok(await historyMenu.evaluate(menu => menu.matches(".deziro-choice-popup") &&
    menu.closest('[data-deziro-theme="liquid-glass"]')?.parentElement?.matches(".history-menu-scope") &&
    menu.closest(".history-menu-scope")?.parentElement?.matches(".history-list-container > [data-deziro-overlay-host]")),
    "The scoped history menu must use the overlay host outside the virtual list");
  assert.ok(await historyMenu.evaluate(menu => {
    const paint = getComputedStyle(menu);
    const blur = paint.backdropFilter || paint.webkitBackdropFilter;
    const glass = (CSS.supports("backdrop-filter", "blur(1px)") || CSS.supports("-webkit-backdrop-filter", "blur(1px)")) &&
      !matchMedia("(prefers-reduced-transparency: reduce)").matches;
    return paint.borderRadius === "16px" && paint.boxShadow !== "none" &&
      (!glass || (blur && blur !== "none" && paint.backgroundImage.startsWith("linear-gradient(")));
  }), "The scoped Liquid Glass menu must preserve the layered tint, rounded border, and shadow");
  assert.equal(await sharedPanelStylesCount(), 1);
  await page.keyboard.press("ArrowRight");
  const feedbackMenu = page.getByRole("menu", { name: "Privacy management", exact: true });
  await feedbackMenu.waitFor({ timeout: 5000 });
  const [parent, child] = await Promise.all([historyMenu.boundingBox(), feedbackMenu.boundingBox()]);
  assert.ok(parent && child && (child.x >= parent.x + parent.width || child.x + child.width <= parent.x),
    "Privacy submenu must open beside the history menu");
  await page.keyboard.press("Escape");
  await feedbackMenu.waitFor({ state: "hidden", timeout: 5000 });
  assert.equal(await privacyMenuItem.evaluate(item => item === document.activeElement), true);
  await page.keyboard.press("ArrowRight");
  await feedbackMenu.getByText("Ignore future same-name sources…", { exact: true }).click({ timeout: 5000 });
  await page.waitForFunction(() => window.__dezirclipSmokePrivacyFeedback.length === 1, undefined, { timeout: 5000 });
  assert.match(await page.evaluate(() => window.__dezirclipSmokePrivacyPrompt), /Host-reported editor/);
  assert.deepEqual(await page.evaluate(() => window.__dezirclipSmokePrivacyFeedback), [
    { id: 82, action: "ignore_source", expectedEpoch: 0, expectedHostInstanceId: "web-smoke", feedbackToken: "a".repeat(64) },
  ]);
  assert.equal(await page.evaluate(() => window.__dezirclipSmokeCopies.length), copies.length,
    "Selecting a menu action must not activate the invoking card");
  const qr = page.getByRole("dialog", { name: "QR code", exact: true });
  const qrClose = qr.getByRole("button", { name: "Close", exact: true });
  const qrCopy = qr.getByRole("button", { name: "Copy SVG", exact: true });
  await historySearch.fill("smoke-history-query", { timeout: 5000 });
  await page.getByText("Smoke history result", { exact: true }).first().waitFor({ timeout: 5000 });
  await historySearch.fill("");
  await settings.click();
  await page.getByText("Settings", { exact: true }).waitFor({ timeout: 5000 });
  await page.locator(".settings-view .settings-layout").waitFor({ state: "attached", timeout: 5000 });
  assert.deepEqual(await loadedSettingsStyles(), [true, true]);
  await page.locator("html.theme-liquid-glass.dark-mode").waitFor({ state: "attached", timeout: 5000 });
  const general = page.getByRole("button", { name: "General Settings", exact: true });
  const silentStart = page.getByRole("checkbox", { name: "Silent Start", exact: true });
  const restartAsAdmin = page.getByText("Restart as Admin", { exact: true });
  await general.click({ timeout: 5000 });
  await silentStart.waitFor({ state: "attached", timeout: 5000 });
  assert.equal(await silentStart.isChecked(), false, "Silent Start must default to off on X11");
  assert.equal(await restartAsAdmin.count(), 0, "X11 must not expose the Windows elevation action");
  await page.getByRole("button", { name: "Clipboard", exact: true }).click({ timeout: 5000 });
  const pasteScheme = page.getByRole("button", { name: "Paste Scheme", exact: true });
  const shortcutMenu = page.getByRole("button", { name: "Paste shortcut", exact: true });
  const pasteOptions = page.getByRole("listbox", { name: "Paste shortcut", exact: true });
  await shortcutMenu.press("ArrowDown", { timeout: 5000 });
  await page.getByRole("option", { name: "Ctrl+V", exact: true }).waitFor({ timeout: 5000 });
  assert.ok(await pasteOptions.evaluate(menu => menu.parentElement?.matches(".settings-view [data-deziro-overlay-host]")));
  assert.equal(await page.getByRole("option", { name: "Game Mode", exact: true }).count(), 0);
  assert.equal(await page.getByText("Use Win+V Shortcut", { exact: true }).count(), 0);
  await page.keyboard.press("Home");
  await page.keyboard.press("ArrowDown");
  await page.keyboard.press("Enter");
  await shortcutMenu.getByText("Ctrl+V", { exact: true }).waitFor({ timeout: 5000 });
  await pasteOptions.waitFor({ state: "hidden" });
  assert.equal(await shortcutMenu.evaluate(element => element === document.activeElement), true);
  assert.deepEqual(await page.evaluate(() => window.__dezirclipSmokeSelectWrites), [
    { key: "app.paste_method", value: "ctrl_v" },
  ]);
  await shortcutMenu.press("ArrowDown");
  await pasteOptions.waitFor();
  await page.keyboard.press("Tab");
  await pasteOptions.waitFor({ state: "hidden" });
  await page.getByRole("button", { name: "Tools", exact: true }).click({ timeout: 5000 });
  const quickRenderer = page.getByRole("button", { name: "Quick Paste Interface", exact: true });
  const rendererOptions = page.getByRole("listbox", { name: "Quick Paste Interface", exact: true });
  await quickRenderer.press("ArrowDown", { timeout: 5000 });
  const unavailableRenderer = rendererOptions.getByRole("option", { name: "MyGo (Experimental, unavailable)", exact: true });
  await unavailableRenderer.waitFor();
  assert.equal(await unavailableRenderer.isDisabled(), true);
  await page.keyboard.press("End");
  assert.equal(await rendererOptions.getByRole("option", { name: "Tauri (Default)", exact: true })
    .evaluate(element => element === document.activeElement), true);
  await page.keyboard.press("Escape");
  assert.equal(await quickRenderer.evaluate(element => element === document.activeElement), true);
  const checkGlassActions = async selector => {
    const actions = page.locator(selector);
    await actions.first().waitFor({ timeout: 5000 });
    assert.ok(await actions.evaluateAll(nodes => nodes.length > 0 && nodes.every(button => {
      const style = getComputedStyle(button);
      return style.borderRadius === "9px" && style.borderWidth === "2px" && style.boxShadow.includes("inset") &&
        style.color === "rgb(245, 245, 247)" && style.backgroundColor === "rgba(40, 43, 54, 0.92)";
    })), selector);
  };
  const cliStatus = page.getByRole("status").filter({ hasText: /^dzc \(/ });
  await cliStatus.getByText("dzc (not on PATH)", { exact: true }).waitFor({ timeout: 5000 });
  await checkGlassActions(".tools-action-row button");
  await page.getByRole("button", { name: "Add to PATH", exact: true }).press("Enter");
  const retryCliStatus = page.locator(".tools-path-status-actions").getByRole("button", { name: "Retry", exact: true });
  await retryCliStatus.waitFor({ timeout: 5000 });
  assert.equal(await page.getByRole("button", { name: "Add to PATH", exact: true }).count(), 0);
  assert.deepEqual(await page.evaluate(() => window.__dezirclipSmokeCliCalls), { reads: 2, registrations: 1, guides: [] });
  await retryCliStatus.press("Enter");
  await cliStatus.getByText("dzc (available)", { exact: true }).waitFor({ timeout: 5000 });
  assert.equal(await page.getByRole("button", { name: "Add to PATH", exact: true }).count(), 0);
  await page.getByRole("button", { name: /Open Skill folder: CLI workflows/i }).click();
  assert.equal(await page.getByRole("button", { name: /Open Skill folder:.*theme/i }).isDisabled(), true);
  assert.deepEqual(await page.evaluate(() => window.__dezirclipSmokeCliCalls), { reads: 3, registrations: 1, guides: ["dzc-cli"] });
  const layout = page.getByRole("group", { name: "Quick Paste layout" });
  await layout.getByRole("button", { name: "Double ring", exact: true }).click({ timeout: 5000 });
  await page.waitForFunction(() => typeof window.__dezirclipSmokeFinishLayout === "function", undefined, { timeout: 5000 });
  assert.equal(await layout.getByRole("button", { name: "Double ring", exact: true }).getAttribute("aria-pressed"), "true");
  await layout.getByRole("button", { name: "List", exact: true }).click();
  assert.equal(await layout.getByRole("button", { name: "List", exact: true }).getAttribute("aria-pressed"), "true");
  assert.deepEqual(await page.evaluate(() => window.__dezirclipSmokeLayouts), ["ring"]);
  await page.evaluate(() => window.__dezirclipSmokeFinishLayout());
  await page.waitForFunction(() => window.__dezirclipSmokeLayouts.length === 2, undefined, { timeout: 5000 });
  assert.deepEqual(await page.evaluate(() => window.__dezirclipSmokeLayouts), ["ring", "list"]);
  await page.getByRole("button", { name: "Data Management", exact: true }).click({ timeout: 5000 });
  await checkGlassActions(".data-path-actions button");
  assert.deepEqual(await page.locator(".data-panel").first().evaluate(panel => {
    const style = getComputedStyle(panel);
    return [panel.textContent.includes("storage"), style.backgroundColor, style.borderRadius, style.borderWidth];
  }), [true, "rgba(25, 28, 38, 0.78)", "10px", "1px"]);
  await page.getByRole("button", { name: "Export Clipboard History", exact: true }).click({ timeout: 5000 });
  const backup = page.getByRole("dialog", { name: "Export Clipboard History" });
  assert.equal(await backup.getAttribute("data-backup-appearance"), "glass");
  const backupPaint = await backup.evaluate(dialog => {
    const panel = dialog.querySelector(".data-modal-content");
    const read = () => [getComputedStyle(panel).backgroundColor, getComputedStyle(panel).backdropFilter,
      getComputedStyle(dialog, "::backdrop").backgroundColor];
    const before = read();
    const root = dialog.ownerDocument.body;
    const name = "--lg-backdrop-filter";
    const previous = root.style.getPropertyValue(name);
    root.style.setProperty(name, "blur(50px)");
    const scoped = read();
    if (previous) root.style.setProperty(name, previous);
    else root.style.removeProperty(name);
    return { before, scoped };
  });
  assert.deepEqual(backupPaint.scoped, backupPaint.before);
  assert.equal(backupPaint.before[2], "rgba(0, 0, 0, 0)");
  const fonts = await backup.locator(".data-input").first().evaluate(input => ({
    field: getComputedStyle(input).fontFamily,
    shell: getComputedStyle(document.body).fontFamily,
  }));
  assert.equal(fonts.field, fonts.shell, "the backup field should use the settings interface font");
  await backup.getByRole("radio", { name: "Encrypted backup" }).check();
  const path = backup.getByRole("textbox", { name: "Backup file", exact: true });
  assert.equal(await path.evaluate(input => input.readOnly), true);
  await backup.getByRole("button", { name: "Browse File..." }).click();
  await page.waitForFunction(() => document.querySelector(".data-input-path")?.value === "/fixture/clipboard-export.dzc");
  const passphrase = backup.getByLabel("Encryption passphrase", { exact: true });
  assert.equal(await passphrase.getAttribute("type"), "password");
  await passphrase.fill("short");
  const backupViewport = page.viewportSize();
  const openDialog = await backup.elementHandle();
  assert.ok(openDialog);
  await page.setViewportSize({ width: 440, height: 720 });
  await page.locator('.settings-view[data-settings-theme] .settings-layout--stack').waitFor();
  assert.equal(await passphrase.inputValue(), "short");
  assert.equal(await openDialog.evaluate(node => node.open && node.isConnected), true);
  await page.setViewportSize(backupViewport);
  await page.locator('.settings-view[data-settings-theme] .settings-layout--split').waitFor();
  assert.equal(await passphrase.inputValue(), "short");
  assert.equal(await openDialog.evaluate(node => node.open && node.isConnected), true);
  await openDialog.dispose();
  await backup.getByRole("button", { name: "Export Clipboard History", exact: true }).click();
  assert.equal(await passphrase.getAttribute("aria-invalid"), "true");
  assert.equal(await passphrase.evaluate(input =>
    document.getElementById(input.getAttribute("aria-errormessage"))?.textContent),
    "Passphrase must be at least 12 characters");
  await page.keyboard.press("Escape");
  await backup.waitFor({ state: "detached", timeout: 5000 });
  await page.getByRole("button", { name: "Import Clipboard History", exact: true }).click({ timeout: 5000 });
  const restore = page.getByRole("dialog", { name: "Import Clipboard History" });
  const restorePath = restore.getByRole("textbox", { name: "Backup file", exact: true });
  assert.equal(await restorePath.evaluate(input => input.readOnly), true);
  await restore.getByRole("radio", { name: /Replace/ }).check();
  assert.equal(await restore.getByRole("checkbox").isDisabled(), true);
  assert.equal(await restore.locator(".data-replace-mark").evaluate(mark => getComputedStyle(mark).borderTopWidth), "1px");
  await page.keyboard.press("Escape");
  await restore.waitFor({ state: "detached", timeout: 5000 });
  await page.getByText("DB Path", { exact: true }).waitFor({ timeout: 5000 });
  await page.locator("header").getByRole("button", { name: "Close", exact: true }).click();
  const checkGlassTitle = async () => {
    const title = page.locator("header .header-title");
    assert.deepEqual(await title.evaluate(element => {
      const style = getComputedStyle(element);
      return [style.backgroundColor, style.textTransform, style.padding, style.color];
    }), ["rgba(0, 0, 0, 0)", "none", "0px", "rgb(245, 245, 247)"]);
  };
  await checkGlassTitle();
  const characterStylesLoaded = () => page.evaluate(() => Array.from(document.styleSheets).some(sheet =>
    Array.from(sheet.cssRules).some(rule => rule.selectorText === ".emoji-grid")));
  assert.equal(await characterStylesLoaded(), false, "history and Settings should defer character styles");
  assert.equal(await sharedPanelStylesCount(), 1);
  const [catalog] = await Promise.all([
    page.waitForResponse(response => /\/assets\/emoji-[^/]+\.json$/.test(response.url()), { timeout: 5000 }),
    page.getByTitle("Stickers", { exact: true }).click({ timeout: 5000 }),
  ]);
  assert.ok(catalog.ok(), "the packaged character catalog must load");
  const emoji = page.locator(".emoji-panel");
  assert.ok(await emoji.evaluate(panel => Boolean(panel.closest("body.theme-liquid-glass.dark-mode"))));
  await checkGlassTitle();
  assert.equal(await characterStylesLoaded(), true);
  assert.equal(await sharedPanelStylesCount(), 1);
  const emojiTab = emoji.getByRole("tab", { name: "Emoji", exact: true });
  const tabStyle = target => target.evaluate(tab => {
    const { backgroundColor, borderWidth, borderTopLeftRadius, boxShadow, color, cursor, fontSize, fontWeight } = getComputedStyle(tab);
    return { backgroundColor, borderWidth, borderTopLeftRadius, boxShadow, color, cursor, fontSize, fontWeight, width: tab.getBoundingClientRect().width };
  });
  const selectedTabStyle = await tabStyle(emojiTab);
  assert.equal(selectedTabStyle.backgroundColor, "rgb(10, 132, 255)");
  assert.equal(selectedTabStyle.borderWidth, "2px");
  assert.equal(selectedTabStyle.borderTopLeftRadius, "9px");
  assert.equal(selectedTabStyle.cursor, "pointer");
  assert.equal(selectedTabStyle.color, "rgb(255, 255, 255)");
  assert.equal(selectedTabStyle.fontSize, "11px");
  assert.equal(selectedTabStyle.fontWeight, "900");
  assert.match(selectedTabStyle.boxShadow, /inset/);
  await emojiTab.focus();
  await page.keyboard.press("ArrowRight");
  const symbolsTab = emoji.getByRole("tab", { name: "Symbols", exact: true });
  assert.equal(await symbolsTab.evaluate(tab => tab === document.activeElement), true);
  assert.equal(await symbolsTab.getAttribute("aria-selected"), "false");
  await page.keyboard.press("Enter");
  assert.equal(await symbolsTab.getAttribute("aria-selected"), "true");
  await page.waitForFunction(color => {
    const selected = document.querySelector('.emoji-panel [role="tab"][aria-selected="true"]');
    return selected && getComputedStyle(selected).backgroundColor === color;
  }, selectedTabStyle.backgroundColor, { timeout: 3000 });
  assert.equal((await tabStyle(symbolsTab)).backgroundColor, selectedTabStyle.backgroundColor);
  assert.ok(Math.abs((await tabStyle(symbolsTab)).width - selectedTabStyle.width) <= 1);
  const characterViewport = page.viewportSize();
  await page.setViewportSize({ width: 234, height: characterViewport.height });
  const wrappedLabels = await emoji.getByRole("tab").evaluateAll(tabs => tabs.filter(tab => {
    const label = document.createRange();
    label.selectNodeContents(tab);
    return label.getClientRects().length !== 1;
  }).map(tab => tab.textContent));
  assert.deepEqual(wrappedLabels, []);
  await page.setViewportSize(characterViewport);
  const characterSearch = emoji.getByRole("searchbox");
  assert.deepEqual(await characterSearch.evaluate(input => {
    const style = getComputedStyle(input);
    return [style.backgroundColor, style.borderRadius, style.padding, style.boxShadow.includes("inset")];
  }), ["rgba(45, 48, 58, 0.88)", "10px", "10px 10px 10px 36px", true]);
  await characterSearch.fill("slnted equal");
  await emoji.getByRole("button", { name: "⩽", exact: true }).first().waitFor({ timeout: 5000 });
  for (const [code, glyph, family] of [["300C", "「", "Basic"], ["300D", "」", "Basic"], ["1CC00", "\u{1CC00}", "Extended"]]) {
    await characterSearch.fill("U+" + code);
    const tile = emoji.getByRole("button", { name: glyph, exact: true });
    await tile.waitFor({ timeout: 5000 });
    assert.equal(await tile.textContent(), glyph);
    assert.equal(await tile.evaluate(async (button, expected) => {
      const span = button.querySelector("span[style]");
      if (!span || !getComputedStyle(span).fontFamily.includes(expected)) return false;
      const faces = await document.fonts.load('18px "' + expected + '"', span.textContent);
      return faces.length === 1 && faces[0].status === "loaded";
    }, "DezirClip " + family + " Preview"), true);
  }
  await emojiTab.click();
  await characterSearch.fill("中国国旗");
  const flagTile = emoji.getByRole("button", { name: "🇨🇳", exact: true });
  const flagSprite = flagTile.locator(".emoji-glyph-sprite");
  await flagSprite.waitFor();
  assert.match(await flagSprite.evaluate(sprite => getComputedStyle(sprite).backgroundImage), /flags-[^/]+\.png/);
  const url = new URL(page.url());
  url.searchParams.set("os", "windows");
  await page.goto(url.href);
  await settings.click({ timeout: 5000 });
  await page.getByRole("button", { name: "Clipboard", exact: true }).click({ timeout: 5000 });
  await page.getByText("Use Win+V Shortcut", { exact: true }).waitFor({ timeout: 5000 });
  const captureFilesToggle = page.getByRole("checkbox", { name: "Capture file copies", exact: true });
  await page.locator("label.switch").filter({ has: captureFilesToggle }).waitFor({ timeout: 5000 });
  await captureFilesToggle.focus();
  assert.equal(await captureFilesToggle.evaluate(input => input.ownerDocument.activeElement === input), true);
  assert.equal(await page.evaluate(() => window.__dezirclipSmokeQueueCalls.reads), 0);
  const sequential = page.locator("label.switch").filter({
    has: page.getByRole("checkbox", { name: "Sequential Paste Mode" }),
  });
  await sequential.click({ timeout: 5000 });
  const queueStatus = page.getByText("3 waiting", { exact: true });
  await queueStatus.waitFor({ timeout: 5000 });
  await page.getByRole("button", { name: "General Settings", exact: true }).click({ timeout: 5000 });
  await queueStatus.waitFor({ state: "hidden", timeout: 5000 });
  await silentStart.waitFor({ state: "attached", timeout: 5000 });
  assert.equal(await silentStart.isChecked(), false, "Silent Start must default to off on Windows");
  const settingsHelp = page.locator(".setting-help-button:visible").first();
  await settingsHelp.waitFor();
  const footerLink = page.locator(".settings-footer-link").first();
  assert.deepEqual(await footerLink.evaluate(link => {
    const style = getComputedStyle(link);
    return [style.fontSize, style.padding, style.borderRadius, parseFloat(style.height) < 26];
  }), ["11px", "2px 4px", "0px", true]);
  assert.deepEqual(await settingsHelp.evaluate(button => {
    const style = getComputedStyle(button);
    return [style.width, style.height, style.borderWidth, style.borderRadius,
      style.backgroundColor, button.querySelector("svg").getBoundingClientRect().width];
  }), ["24px", "24px", "0px", "50%", "rgba(0, 0, 0, 0)", 15]);
  await restartAsAdmin.waitFor({ state: "attached", timeout: 5000 });
  for (const name of ["Show Search Box", "Show Back-to-Top Button", "Stickers Toggle", "Arrow Key Selection"]) {
    await page.getByRole("checkbox", { name, exact: true }).waitFor({ state: "attached", timeout: 5000 });
  }
  const hiddenReads = await page.evaluate(() => {
    const before = window.__dezirclipSmokeQueueCalls.reads;
    window.__dezirclipSmokeQueueChange();
    return window.__dezirclipSmokeQueueCalls.reads - before;
  });
  assert.equal(hiddenReads, 0, "a hidden Clipboard section must not read the queue");
  await page.getByRole("button", { name: "Clipboard", exact: true }).click({ timeout: 5000 });
  await queueStatus.waitFor({ timeout: 5000 });
  const clearQueue = page.getByRole("button", { name: "Clear queue" });
  await page.evaluate(() => window.__dezirclipSmokeAppendQueue());
  await clearQueue.click();
  await page.getByText("4 waiting", { exact: true }).waitFor({ timeout: 5000 });
  await page.getByText("Could not clear the queue. Review the latest count and try again.", { exact: true }).waitFor({ timeout: 5000 });
  assert.deepEqual(await page.evaluate(() => window.__dezirclipSmokeQueueCalls.clears), ["56c4e037-eaeb-47cb-ac54-bb78ca3b1761"]);
  await clearQueue.click();
  await clearQueue.waitFor({ state: "hidden", timeout: 5000 });
  await sequential.click({ timeout: 5000 });
  await page.waitForFunction(() => window.__dezirclipSmokeQueueCalls.modes.length === 2);
  assert.deepEqual(await page.evaluate(() => window.__dezirclipSmokeQueueCalls.clears), [
    "56c4e037-eaeb-47cb-ac54-bb78ca3b1761", "4339b9c4-8fc7-4cb5-ad23-6cf4cef628b9",
  ]);
  await pasteScheme.press("ArrowDown", { timeout: 5000 });
  await page.getByRole("option", { name: "Text insertion", exact: true }).waitFor({ timeout: 5000 });
  assert.equal(await page.getByRole("option", { name: "Game Mode", exact: true }).count(), 0);
  await page.keyboard.press("Escape");
  await page.getByRole("button", { name: "Tools", exact: true }).click();
  await quickRenderer.press("ArrowDown", { timeout: 5000 });
  await rendererOptions.getByRole("option", { name: "MyGo (Experimental)", exact: true }).click();
  await quickRenderer.getByText("MyGo (Experimental)", { exact: true }).waitFor({ timeout: 5000 });
  assert.deepEqual(await page.evaluate(() => window.__dezirclipSmokeSelectWrites), [
    { key: "app.quick_paste_renderer", value: "mygo" },
  ]);
  url.searchParams.set("os", "wayland");
  url.searchParams.set("cli-path-conflict", "1");
  await page.goto(url.href);
  await settings.click({ timeout: 5000 });
  await page.getByRole("button", { name: "Clipboard", exact: true }).click({ timeout: 5000 });
  await page.getByText("Copy from DezirClip, then paste in the destination app.", { exact: true }).waitFor({ timeout: 5000 });
  const searchLaunchers = page.getByText("In your desktop’s custom shortcuts, bind dezirclip --show to open clipboard history or dezirclip --search to focus search.", { exact: true });
  await searchLaunchers.waitFor({ timeout: 5000 });
  assert.equal(await page.locator(".native-feature-boundary").count(), 0, "Wayland clipboard settings should omit unsupported recorders");
  const privacyLauncher = page.getByText("Bind dezirclip --toggle-privacy in your desktop’s custom shortcuts to toggle the privacy session without opening a window.", { exact: true });
  const privacyRecorder = page.getByRole("button", { name: "Toggle privacy session shortcut", exact: true });
  await page.getByRole("button", { name: "Privacy", exact: true }).click({ timeout: 5000 });
  await privacyLauncher.waitFor({ timeout: 5000 });
  await page.locator(".source-exclusion-setting p").filter({ hasText: "Wayland cannot identify the source app" }).waitFor({ timeout: 5000 });
  await page.getByRole("checkbox", { name: "Privacy Protection", exact: true }).waitFor({ state: "attached", timeout: 5000 });
  assert.equal(await privacyRecorder.count(), 0);
  await page.locator("header").getByRole("button", { name: "Close", exact: true }).click();
  await page.getByText("Ordinary row for keyboard check", { exact: true }).waitFor({ timeout: 5000 });
  const pausedBySource = page.getByText(/Auto-record is paused because app exclusions are set/);
  await page.evaluate(() => window.__dezirclipSmokeSourceExclusions("Example Editor"));
  await pausedBySource.waitFor({ timeout: 5000 });
  await page.evaluate(() => window.__dezirclipSmokeSourceExclusions(""));
  await pausedBySource.waitFor({ state: "hidden", timeout: 5000 });
  const droppedPath = "/fixture/收藏 sample.PNG";
  await page.getByTitle("Stickers", { exact: true }).click();
  await page.locator(".emoji-panel").getByRole("tab", { name: "Favorites", exact: true }).click();
  await page.evaluate(path => window.__dezirclipSmokeDropFiles([path, path]), droppedPath);
  await page.waitForFunction(() => window.__dezirclipSmokeFileDrops.favorites.length === 1, undefined, { timeout: 5000 });
  assert.deepEqual(await page.evaluate(() => window.__dezirclipSmokeFileDrops), { history: [], favorites: [droppedPath] });
  const dataUrl = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+/x1QAAAAASUVORK5CYII=";
  await page.locator(".emoji-fav-region").evaluate((panel, source) => {
    const bytes = Uint8Array.from(atob(source.split(",")[1]), value => value.charCodeAt(0));
    const transfer = new DataTransfer();
    transfer.items.add(new File([bytes], "browser-favorite.png", { type: "image/png" }));
    transfer.setData("text/plain", "https://example.test/should-not-load.png");
    panel.dispatchEvent(new DragEvent("drop", { bubbles: true, cancelable: true, dataTransfer: transfer }));
  }, dataUrl);
  await page.waitForFunction(() => window.__dezirclipSmokeFavoriteData.length >= 1, undefined, { timeout: 5000 });
  assert.deepEqual(await page.evaluate(() => window.__dezirclipSmokeFavoriteData), [
    { fileName: "browser-favorite.png", dataUrl },
  ]);
  console.log("Verified browser file drop imports image bytes through the authorized favorites path");
  await page.locator("header").getByRole("button", { name: "Close", exact: true }).click({ timeout: 5000 });
  await page.getByText("Ordinary row for keyboard check", { exact: true }).waitFor({ timeout: 5000 });
  await page.evaluate(path => window.__dezirclipSmokeDropFiles([path]), droppedPath);
  await page.waitForFunction(() => window.__dezirclipSmokeFileDrops.history.length === 1, undefined, { timeout: 5000 });
  assert.deepEqual(await page.evaluate(() => window.__dezirclipSmokeFileDrops), { history: [[droppedPath]], favorites: [droppedPath] });
  await settings.click({ timeout: 5000 });
  await page.getByRole("button", { name: "Clipboard", exact: true }).click({ timeout: 5000 });
  assert.equal(await pasteScheme.count(), 1);
  const waylandSequence = page.locator("label.switch").filter({
    has: page.getByRole("checkbox", { name: "Sequential Paste Mode" }),
  });
  await waylandSequence.click({ timeout: 5000 });
  await page.getByText("Bind dezirclip --paste-next in your desktop’s custom shortcuts to paste the next text item.",
                       { exact: true }).waitFor({ timeout: 5000 });
  assert.equal(await page.getByText("Sequential Paste Hotkey", { exact: true }).count(), 0);
  await page.getByRole("button", { name: "Tools", exact: true }).click({ timeout: 5000 });
  await cliStatus.getByText("dzc (another PATH copy)", { exact: true }).waitFor({ timeout: 5000 });
  await page.getByText("/fixture/other/dzc", { exact: true }).waitFor({ timeout: 5000 });
  assert.equal(await page.getByRole("button", { name: "Add to PATH", exact: true }).count(), 0);
  url.searchParams.delete("cli-path-conflict");
  console.log("Verified CLI PATH registration, conflict details and packaged guide actions in Tools");
  const quickPasteLauncher = page.getByText("Bind dezirclip --quick-paste in your desktop’s custom shortcuts to open Quick Paste.", { exact: true });
  await quickPasteLauncher.waitFor({ timeout: 5000 });
  const screenLaunchers = page.getByText("Bind dezirclip --screenshot and dezirclip --screenshot-region in your desktop’s custom shortcuts for full-screen and region capture.", { exact: true });
  await screenLaunchers.waitFor({ timeout: 5000 });
  assert.equal(await page.getByText("Screenshot Hotkey", { exact: true }).count(), 0);
  await layout.getByRole("button", { name: "Double ring", exact: true }).click({ timeout: 5000 });
  await page.getByRole("group", { name: "Full ring sectors" }).waitFor({ timeout: 5000 });
  assert.equal(await page.getByRole("group", { name: "Half ring sectors" }).count(), 0);
  for (const [reason, message] of [
    ["extension_unavailable", "This Wayland desktop does not provide a usable Screenshot portal."],
    ["adapter_unavailable", "This DezirClip build does not include the Wayland screenshot adapter."],
    ["", "The Screenshot portal is available, but screenshots cannot currently be saved to the clipboard or history."],
  ]) {
    const blockedScreenshot = new URL(url);
    blockedScreenshot.searchParams.set("os", "wayland");
    if (reason) blockedScreenshot.searchParams.set("screenshot-reason", reason);
    else blockedScreenshot.searchParams.set("blocked-clipboard", "1");
    await page.goto(blockedScreenshot.href);
    await settings.click({ timeout: 5000 });
    await page.getByRole("button", { name: "Tools", exact: true }).click({ timeout: 5000 });
    await page.getByText(message, { exact: true }).waitFor({ timeout: 5000 });
    assert.equal(await page.getByRole("checkbox", { name: "Screenshot", exact: true }).count(), 0);
    assert.equal(await page.getByText("Screenshot Hotkey", { exact: true }).count(), 0);
    assert.equal(await screenLaunchers.count(), 0);
  }
  url.searchParams.set("os", "wayland-portal");
  url.searchParams.set("privacy-rules-fixture", "1");
  url.searchParams.set("layer-shell", "1");
  await page.goto(url.href);
  await settings.click({ timeout: 5000 });
  await page.getByRole("button", { name: "Clipboard", exact: true }).click({ timeout: 5000 });
  await page.getByRole("checkbox", { name: "Sequential Paste Mode" }).waitFor({ state: "attached", timeout: 5000 });
  assert.equal(await searchLaunchers.count(), 0);
  await page.getByText("Your middle-click binding is saved.", { exact: false }).waitFor({ timeout: 5000 });
  const reassigned = page.getByText("For Ctrl+Alt+K, the desktop assigned Super+K.");
  await reassigned.waitFor({ timeout: 5000 });
  const sendKeys = actual => page.evaluate(value =>
    window.__dezirclipSmokeDispatch("wayland-shortcuts-changed", { "Ctrl+Alt+K": value }), actual);
  assert.equal(await sendKeys(""), 1);
  await reassigned.waitFor({ state: "detached", timeout: 5000 });
  const unconfirmed = page.getByText("The desktop has not confirmed Ctrl+Alt+K.", { exact: false });
  await unconfirmed.waitFor({ timeout: 5000 });
  await sendKeys("CTRL+ALT+k");
  await unconfirmed.waitFor({ state: "detached", timeout: 5000 });
  assert.equal(await pasteScheme.count(), 1);
  assert.equal(await page.getByText("Paste with Format Hotkey", { exact: true }).count(), 0);
  await page.getByRole("button", { name: "Tools", exact: true }).click({ timeout: 5000 });
  await page.getByText("Screenshot Hotkey", { exact: true }).waitFor({ timeout: 5000 });
  await page.getByRole("checkbox", { name: "OCR Text Recognition", exact: true }).waitFor({ state: "attached", timeout: 5000 });
  assert.equal(await screenLaunchers.count(), 0);
  await layout.getByRole("button", { name: "Double ring", exact: true }).click({ timeout: 5000 });
  await page.getByRole("group", { name: "Half ring sectors" }).waitFor({ timeout: 5000 });
  await page.getByRole("button", { name: "General Settings", exact: true }).click({ timeout: 5000 });
  const keyboardPreview = page.getByRole("checkbox", { name: "Preview with arrow keys" });
  await keyboardPreview.waitFor({ state: "attached", timeout: 5000 });
  const followMouse = page.getByRole("checkbox", { name: "Follow Mouse Position", exact: true });
  await followMouse.waitFor({ state: "attached", timeout: 5000 });
  assert.equal(await keyboardPreview.isEnabled(), true);
  assert.equal(await silentStart.count(), 0, "Wayland must omit the inactive silent startup preference");
  assert.equal(await restartAsAdmin.count(), 0, "Wayland must not expose the Windows elevation action");
  await page.getByRole("button", { name: "Appearance", exact: true }).click({ timeout: 5000 });
  const opacity = page.getByRole("slider", { name: "Preview opacity" });
  await opacity.waitFor({ timeout: 5000 });
  assert.equal(await opacity.isEnabled(), true);
  const opacityWriteOffset = await page.evaluate(() => window.__dezirclipSmokeOpacityWrites.length);
  const originalOpacity = await opacity.inputValue();
  assert.equal(await opacity.getAttribute("aria-valuetext"), originalOpacity + "%");
  await opacity.press("End");
  await page.waitForFunction(() => window.__dezirclipSmokeOpacityWrites.at(-1) === "100");
  assert.equal(await opacity.getAttribute("aria-valuetext"), "100%");
  await opacity.evaluate(input => { input.dir = "rtl"; });
  assert.equal(await opacity.evaluate(input => getComputedStyle(input).getPropertyValue("--settings-range-start").trim()), "right");
  await opacity.press("ArrowRight");
  await page.waitForFunction(() => window.__dezirclipSmokeOpacityWrites.at(-1) === "99");
  assert.equal(await opacity.getAttribute("aria-valuetext"), "99%");
  await opacity.press("ArrowLeft");
  await page.waitForFunction(() => window.__dezirclipSmokeOpacityWrites.at(-1) === "100");
  assert.equal(await opacity.getAttribute("aria-valuetext"), "100%");
  await opacity.press("ArrowLeft");
  await opacity.press("Home");
  await page.waitForFunction(() => window.__dezirclipSmokeOpacityWrites.at(-1) === "0");
  assert.equal(await opacity.getAttribute("aria-valuetext"), "0%");
  assert.deepEqual(await page.evaluate(offset => window.__dezirclipSmokeOpacityWrites.slice(offset), opacityWriteOffset),
    ["100", "99", "100", "0"]);
  await opacity.evaluate(input => input.removeAttribute("dir"));
  const fontSelect = page.getByRole("combobox", { name: "UI Font" });
  assert.ok(await fontSelect.evaluate(input => {
    const control = input.closest(".dezirclip-select__control");
    return control && getComputedStyle(control).getPropertyValue("--select-control-bg").trim();
  }), "Built-in settings must opt into the desktop select preset");
  await fontSelect.press("ArrowDown", { timeout: 5000 });
  const fontOptions = page.locator(".settings-view").getByRole("listbox");
  await fontOptions.waitFor({ timeout: 5000 });
  assert.equal(await fontOptions.evaluate(element =>
    Boolean(element.closest("[data-deziro-overlay-host]")?.closest(".settings-view"))), true);
  await fontSelect.press("Escape");
  await fontOptions.waitFor({ state: "detached", timeout: 5000 });
  assert.equal(await fontSelect.evaluate(input => input.ownerDocument.activeElement === input), true);
  await fontSelect.fill("orchrd");
  const mainFont = fontOptions.getByRole("option", { name: "Orchard Sans", exact: true });
  await mainFont.waitFor();
  assert.match(await mainFont.evaluate(option => getComputedStyle(option).fontFamily), /Orchard Sans/);
  await fontSelect.press("Enter");
  const monoSelect = page.getByRole("combobox", { name: "Monospace Font" });
  await monoSelect.fill("cinder");
  await fontOptions.getByRole("option", { name: "Cinder Mono", exact: true }).click();
  await page.waitForFunction(() => window.__dezirclipSmokeSelectWrites.some(write => write.key === "app.font_mono"));
  assert.deepEqual(await page.evaluate(() => window.__dezirclipSmokeSelectWrites.filter(write => write.key.startsWith("app.font_"))), [
    { key: "app.font_main", value: "Orchard Sans" },
    { key: "app.font_mono", value: "Cinder Mono" },
  ]);
  await page.waitForFunction(() => {
    const header = document.querySelector("header");
    return header && getComputedStyle(header).fontFamily.includes("Orchard Sans");
  }, undefined, { timeout: 5000 });
  assert.equal(await page.evaluate(() => window.__dezirclipSmokeApplicationReads), 0,
    "Other settings pages must leave the application scan idle");
  const defaultAppsGroup = page.getByRole("button", { name: "Default Applications", exact: true });
  await defaultAppsGroup.click();
  await page.waitForFunction(() => window.__dezirclipSmokeApplicationReads === 1);
  const textApplication = page.getByRole("combobox", { name: "Text", exact: true });
  await textApplication.fill("果园");
  const matchingApplication = page.locator(".settings-view").getByRole("option", { name: "果园编辑器", exact: true });
  await matchingApplication.waitFor();
  await textApplication.press("Enter");
  await page.waitForFunction(() => window.__dezirclipSmokeSelectWrites.some(write => write.key === "app.text"));
  assert.ok(await page.evaluate(() => document.activeElement?.matches('input[role="combobox"][aria-label="Text"]')),
    "Saving a default application must keep keyboard focus on its search field");
  assert.equal(await textApplication.evaluate(input => input.closest("[aria-busy]")?.getAttribute("aria-busy")), "true");
  await page.keyboard.press("ArrowDown");
  await page.keyboard.press("Enter");
  assert.equal(await textApplication.getAttribute("aria-expanded"), "false");
  assert.deepEqual(await page.evaluate(() => window.__dezirclipSmokeSelectWrites.filter(write => write.key === "app.text")), [
    { key: "app.text", value: "/fixture/orchard-editor" },
  ]);
  await page.evaluate(() => window.__dezirclipSmokeReleaseDefaultAppWrite());
  await page.locator('.settings-view [aria-busy="true"]').filter({ has: textApplication }).waitFor({ state: "hidden" });
  await page.locator(".settings-view").getByText("orchard-editor", { exact: true }).waitFor();
  assert.ok(await textApplication.evaluate(input => input === document.activeElement));
  await page.keyboard.press("ArrowDown");
  await matchingApplication.waitFor();
  assert.equal(await matchingApplication.getAttribute("aria-selected"), "true");
  await page.keyboard.press("Escape");
  if (await defaultAppsGroup.getAttribute("aria-current") !== null) {
    await page.getByRole("button", { name: "Appearance", exact: true }).click();
  } else {
    await defaultAppsGroup.click();
  }
  await textApplication.waitFor({ state: "hidden", timeout: 5000 });
  await defaultAppsGroup.click();
  await textApplication.waitFor();
  assert.equal(await page.evaluate(() => window.__dezirclipSmokeApplicationReads), 1);
  await page.getByRole("button", { name: "Privacy", exact: true }).click({ timeout: 5000 });
  await privacyRecorder.waitFor({ timeout: 5000 });
  assert.equal(await privacyLauncher.count(), 0);
  await privacyRecorder.click({ timeout: 5000 });
  await privacyRecorder.and(page.locator('[aria-pressed="true"][aria-busy="false"]')).waitFor({ timeout: 5000 });
  await privacyRecorder.press("Control+Alt+F11");
  await privacyRecorder.and(page.locator('[aria-description="Ctrl+Alt+F11"]')).waitFor({ timeout: 5000 });
  await page.getByRole("button", { name: "Setting help: Toggle privacy session shortcut", exact: true }).click();
  await page.getByRole("button", { name: "Clear shortcut", exact: true }).click();
  await page.waitForFunction(() => window.__dezirclipSmokePrivacyShortcuts.length === 2);
  assert.deepEqual(await page.evaluate(() => window.__dezirclipSmokePrivacyShortcuts), ["Ctrl+Alt+F11", ""]);
  await page.getByRole("checkbox", { name: "Privacy session", exact: true }).click({ timeout: 5000 });
  await page.getByRole("button", { name: "End privacy session", exact: true }).waitFor({ timeout: 5000 });
  await page.getByRole("button", { name: "Close", exact: true }).click({ timeout: 5000 });
  await page.getByRole("button", { name: "End privacy session", exact: true }).click({ timeout: 5000 });
  await page.getByRole("button", { name: "End privacy session", exact: true }).waitFor({ state: "hidden", timeout: 5000 });
  assert.deepEqual(await page.evaluate(() => window.__dezirclipSmokePrivacyChanges), [
    { enabled: true, durationMs: null, expectedHostInstanceId: "web-smoke", expectedEpoch: 0 },
    { enabled: false, durationMs: null, expectedHostInstanceId: "web-smoke", expectedEpoch: 1 },
  ]);

  await settings.click({ timeout: 5000 });
  await page.getByRole("button", { name: "Privacy", exact: true }).click({ timeout: 5000 });
  const exclusionEditor = page.getByRole("textbox", { name: "Do not record these apps" });
  await exclusionEditor.fill("Fixture Editor", { timeout: 5000 });
  await page.getByRole("button", { name: "Close", exact: true }).evaluate(button => button.click());
  await page.waitForFunction(() => window.__dezirclipSmokePrivacyText.length === 1, undefined, { timeout: 5000 });
  assert.deepEqual(await page.evaluate(() => window.__dezirclipSmokePrivacyText), [
    { key: "app.excluded_source_apps", value: "Fixture Editor", expectedValue: "",
      expectedHostInstanceId: "web-smoke", expectedEpoch: 2 },
  ]);

  await settings.click({ timeout: 5000 });
  await page.getByRole("button", { name: "Privacy", exact: true }).click({ timeout: 5000 });
  const ruleSource = page.locator(".privacy-rule-card").filter({ hasText: "Rule Fixture Editor" });
  const ruleOther = page.locator(".privacy-rule-card").filter({ hasText: "Rule Fixture Viewer" });
  const openRemoval = ruleSource.getByRole("button", { name: "Delete source rule…", exact: true });
  const removal = ruleSource.getByRole("group", { name: "Confirm privacy rule deletion" });
  await openRemoval.waitFor({ timeout: 5000 });
  await openRemoval.press("Enter");
  const safeAction = removal.getByRole("button", { name: "Cancel", exact: true });
  await safeAction.waitFor({ timeout: 5000 });
  assert.equal(await safeAction.evaluate(node => node === node.ownerDocument.activeElement), true);
  assert.match(await removal.evaluate(node => node.ownerDocument.getElementById(node.getAttribute("aria-describedby")).textContent),
    /Rule Fixture Editor/);
  assert.equal(await ruleOther.getByRole("button", { name: "Revoke this content exception…", exact: true }).isEnabled(), true);
  await safeAction.press("Escape");
  await removal.waitFor({ state: "detached", timeout: 5000 });
  assert.equal(await openRemoval.evaluate(node => node === node.ownerDocument.activeElement), true);
  assert.deepEqual(await page.evaluate(() => window.__dezirclipSmokeRuleRemovals), []);
  await openRemoval.press("Enter");
  await removal.getByRole("button", { name: "Delete source rule…", exact: true }).click();
  await ruleSource.waitFor({ state: "detached", timeout: 5000 });
  await ruleOther.waitFor({ timeout: 5000 });
  assert.deepEqual(await page.evaluate(() => window.__dezirclipSmokeRuleRemovals), [
    { ruleId: "fixture-rule-source", expectedHostInstanceId: "web-smoke", expectedEpoch: 3 },
  ]);
  url.searchParams.delete("privacy-rules-fixture");

  const resumeUrl = new URL("/?resume-mask", server.resolvedUrls.local[0]);
  await page.goto(resumeUrl.href);
  const historyViewport = page.locator(".main-resume-page .history-list-container");
  const resumeStatus = page.locator(".main-resume-status").getByRole("status");
  await historyViewport.waitFor({ timeout: 5000 });
  const viewportSize = await historyViewport.evaluate(node => [node.clientWidth, node.clientHeight]);
  assert.ok(viewportSize.every(size => size > 0));
  await page.evaluate(() => window.__dezirclipSmokeStartResume(7));
  const waitForResumeRequest = () => page.waitForFunction(() =>
    typeof window.__dezirclipSmokeFinishResume === "function", undefined, { timeout: 5000 });
  await waitForResumeRequest();
  await resumeStatus.getByText("Restoring clipboard…").waitFor({ timeout: 5000 });
  const resumePage = page.locator(".main-resume-page");
  assert.deepEqual(await resumePage.evaluate(node => ({
    inert: node.inert, opacity: getComputedStyle(node).opacity, visibility: getComputedStyle(node).visibility,
  })), { inert: true, opacity: "0", visibility: "hidden" }, "The committed history must stay masked until the native acknowledgement");
  assert.deepEqual(await historyViewport.evaluate(node => [node.clientWidth, node.clientHeight]), viewportSize,
    "The masked list must remain mounted and measurable");
  await page.evaluate(() => window.__dezirclipSmokeFinishResume(false));
  await resumeStatus.getByText("Clipboard history could not be restored and is not displayed. Please try again.")
    .waitFor({ timeout: 5000 });
  assert.equal(await resumePage.evaluate(node => getComputedStyle(node).opacity), "0");
  const resumeRetry = page.locator(".main-resume-status").getByRole("button", { name: "Refresh state", exact: true });
  assert.equal(await resumeRetry.evaluate(node => node.closest("[data-deziro-theme]") !== null), true);
  await resumeRetry.click();
  await waitForResumeRequest();
  await page.evaluate(() => window.__dezirclipSmokeFinishResume(true));
  await historyViewport.waitFor({ timeout: 5000 });
  await resumeStatus.waitFor({ state: "detached", timeout: 5000 });
  assert.equal(await resumePage.evaluate(node => node.inert), false);

  url.searchParams.set("main-search-launch", "1");
  await page.goto(url.href);
  const searchFocused = () => document.activeElement?.getAttribute("placeholder") === "Search clipboard...";
  await page.waitForFunction(searchFocused, undefined, { timeout: 5000 });
  assert.equal(await page.evaluate(() => window.__dezirclipSearchRequestsTaken), 1);
  await settings.click({ timeout: 5000 });
  await page.getByRole("button", { name: "Privacy", exact: true }).waitFor({ timeout: 5000 });
  await page.evaluate(() => window.__dezirclipSmokeShowSearch());
  await page.waitForFunction(searchFocused, undefined, { timeout: 5000 });
  assert.equal(await page.evaluate(() => window.__dezirclipSearchRequestsTaken), 2);
  url.searchParams.delete("main-search-launch");
  url.searchParams.delete("os");
  url.searchParams.set("drag", "1");
  await page.goto(url.href);
  await settings.waitFor({ timeout: 5000 });
  assert.equal(await page.locator(".header-top").getAttribute("data-tauri-drag-region"), "deep");
  await page.waitForFunction(() => document.body.classList.contains("theme-mica") &&
    getComputedStyle(document.querySelector("#root")).backdropFilter !== "none", undefined, { timeout: 5000 });
  const draggingFilter = await page.evaluate(() => {
    window.__dezirclipSmokeMove();
    return { active: document.documentElement.classList.contains("is-dragging"),
      filter: getComputedStyle(document.querySelector("#root")).backdropFilter };
  });
  assert.deepEqual(draggingFilter, { active: true, filter: "none" }, "native movement must remove the Mica shell blur");
  await page.waitForFunction(() => !document.documentElement.classList.contains("is-dragging") &&
    getComputedStyle(document.querySelector("#root")).backdropFilter !== "none", undefined, { timeout: 5000 });

  url.searchParams.set("os", "wayland");
  await page.goto(url.href);
  const managedTitleBar = page.locator(".header-top[data-wayland-main-drag]");
  await managedTitleBar.waitFor({ timeout: 5000 });
  const titleBarBounds = await managedTitleBar.boundingBox();
  const dragStart = { x: titleBarBounds.x + 12, y: titleBarBounds.y + titleBarBounds.height / 2 };
  await page.mouse.move(dragStart.x, dragStart.y);
  await page.mouse.down();
  try {
    await page.waitForFunction(() => document.documentElement.classList.contains("is-dragging") &&
      getComputedStyle(document.querySelector("#root")).backdropFilter === "none", undefined, { timeout: 5000 });
    await page.mouse.move(dragStart.x + 32, dragStart.y + 26);
    assert.equal(await page.evaluate(() => window.__dezirclipSmokeLayerDrops.length), 0);
  } finally {
    await page.mouse.up();
  }
  await page.waitForFunction(() => window.__dezirclipSmokeLayerDrops.length === 1, undefined, { timeout: 5000 });
  assert.deepEqual(await page.evaluate(() => window.__dezirclipSmokeLayerDrops), [{ dx: 32, dy: 26 }],
    "a compositor without relative pointer support must still honor the drop");

  url.searchParams.delete("os");
  url.searchParams.delete("drag");
  url.searchParams.set("thumbnails", "1");
  await page.goto(url.href);
  const firstThumbnail = page.locator("#clipboard-item-2000 img[src^='data:image/']");
  const firstCard = page.locator("#clipboard-item-2000");
  const scroller = page.getByTestId("virtuoso-scroller");
  const firstReads = () => page.evaluate(() => window.__dezirclipSmokeThumbnailReads.filter(read => read.id === 2000));
  await firstThumbnail.waitFor({ timeout: 5000 });
  const initialReads = await firstReads();
  assert.equal(initialReads.length, 1);
  await scroller.evaluate(element => { element.scrollTop = element.scrollHeight; });
  await firstCard.waitFor({ state: "detached", timeout: 5000 });
  await scroller.evaluate(element => { element.scrollTop = 0; });
  await firstThumbnail.waitFor({ timeout: 5000 });
  assert.deepEqual(await firstReads(), initialReads, "scrolling back must reuse the authorized image thumbnail");
  await page.evaluate(() => window.__dezirclipSmokeRenewThumbnailEpoch());
  await page.waitForFunction(() => window.__dezirclipSmokeThumbnailReads.some(read => read.id === 2000 && read.epoch === 1),
    undefined, { timeout: 5000 });
  await firstThumbnail.waitFor({ timeout: 5000 });
  url.searchParams.delete("thumbnails");
  {
    const attachmentsUrl = new URL(server.resolvedUrls.local[0]);
    attachmentsUrl.searchParams.set("attachments", "1");
    await page.goto(attachmentsUrl.href);
    const gallery = page.getByRole("group", { name: "File × 3" });
    const image = gallery.getByRole("img", { name: "Survey & Plan.png" });
    await image.waitFor();
    assert.equal(await gallery.getByText("Report.pdf").isVisible(), true);
    const paint = node => {
      const frame = getComputedStyle(node);
      return [frame.borderTopLeftRadius, frame.borderTopColor, getComputedStyle(node.parentElement).color];
    };
    const before = await image.evaluate(paint);
    assert.equal(before[0], "10px");
    await page.evaluate(() => {
      for (const element of [document.documentElement, document.body]) {
        element.classList.remove("theme-liquid-glass");
        element.style.setProperty("--text-primary", "rgb(210, 0, 20)");
      }
    });
    assert.deepEqual(await image.evaluate(paint), before, "The built-in thumbnail uses the history scope");
    const previewUrl = new URL("/compact-preview.html", attachmentsUrl);
    previewUrl.search = attachmentsUrl.search;
    previewUrl.searchParams.set("window", "compact-preview");
    await page.goto(previewUrl.href);
    await page.waitForFunction(() => window.__dezirclipMountPreview(), undefined, { timeout: 5000 });
    const expanded = page.getByRole("group", { name: "File × 3" });
    await expanded.getByRole("img", { name: "Survey & Plan.png" }).waitFor();
    assert.equal(await expanded.getByText("Estimates.xlsx").isVisible(), true);
    assert.equal(await expanded.evaluate(node => node.classList.contains("attachment-expanded")), true);
    console.log("Verified file galleries in scoped history and floating preview documents");
  }
  url.searchParams.set("window", "quick-paste");
  url.searchParams.set("instance", "1");
  const scopedQuickURL = new URL("/quick-paste.html", url);
  scopedQuickURL.search = url.search;
  await page.goto(scopedQuickURL.href);
  await page.waitForFunction(() => window.__dezirclipSmokeQuickReady === true, undefined, { timeout: 5000 });
  await page.evaluate(() => window.__dezirclipSmokeShowQuickPaste("list", "91"));
  const quickSearch = page.getByTestId("quick-paste-search");
  const quickRows = page.getByTestId("quick-paste-item");
  await quickRows.nth(2).waitFor({ timeout: 5000 });
  assert.equal(await quickRows.first().getAttribute("aria-current"), "true");
  await quickSearch.press("ArrowDown");
  assert.equal(await quickRows.nth(1).getAttribute("aria-current"), "true", "One key press must move exactly one result");
  assert.equal(await quickSearch.evaluate(input => input === input.ownerDocument.activeElement), true);
  await quickSearch.fill("needle");
  await quickRows.filter({ hasText: "Quick paste link" }).waitFor({ timeout: 5000 });
  assert.equal(await quickRows.count(), 1);
  await quickSearch.press("Enter");
  await page.waitForFunction(() => window.__dezirclipSmokeQuickPastes.length === 1, undefined, { timeout: 5000 });
  await page.evaluate(() => window.__dezirclipSmokeShowQuickPaste("ring", "92"));
  await page.getByRole("button", { name: "Link", exact: true }).waitFor({ timeout: 5000 });
  assert.equal(await quickSearch.count(), 0);
  await page.getByRole("button", { name: "Link", exact: true }).focus();
  await page.getByRole("button", { name: "Link", exact: true }).press("Enter");
  await page.getByRole("button", { name: "Quick paste link", exact: true }).click({ timeout: 5000 });
  await page.waitForFunction(() => window.__dezirclipSmokeQuickPastes.length === 2, undefined, { timeout: 5000 });
  assert.deepEqual(await page.evaluate(() => window.__dezirclipSmokeQuickPastes), [
    { entryId: 91, expectedHostInstanceId: "web-smoke", expectedPresentationRevision: "91" },
    { entryId: 91, expectedHostInstanceId: "web-smoke", expectedPresentationRevision: "92" },
  ], "list and ring selections must carry their original Host and presentation");
  const fullViewport = page.viewportSize();
  await page.setViewportSize({ width: 224, height: 440 });
  await page.mouse.move(12, 220);
  await page.evaluate(() => window.__dezirclipSmokeShowQuickPaste("ring", "93", "left"));
  const ringText = page.getByRole("button", { name: "Quick paste text", exact: true });
  const ringLink = page.getByRole("button", { name: "Link", exact: true });
  const ringEdge = page.getByRole("button", { name: "Collapse Quick Paste", exact: true });
  await ringText.waitFor({ timeout: 5000 });
  await ringEdge.evaluate(button => button.click());
  await page.getByRole("button", { name: "Expand Quick Paste", exact: true }).waitFor({ timeout: 5000 });
  await page.setViewportSize({ width: 24, height: 76 });
  await page.mouse.move(12, 38);
  await ringLink.waitFor({ timeout: 5000 });
  await page.setViewportSize({ width: 224, height: 440 });
  // The native window expands around the edge handle. The browser only resizes its viewport.
  await ringEdge.hover({ timeout: 5000 });
  await ringLink.dispatchEvent("pointerover", { pointerType: "mouse", bubbles: true });
  assert.equal(await ringLink.getAttribute("aria-pressed"), "false", "layout-only pointer entry must keep the selected category");
  await ringText.waitFor({ timeout: 5000 });
  const sectorPoint = sector => sector.evaluate(button => {
    const label = button.querySelector(".quick-paste-ring__label")?.getBoundingClientRect();
    if (!label) throw new Error("Quick Paste link sector has no label");
    const bounds = button.getBoundingClientRect();
    return {
      x: label.left + label.width / 2 - bounds.left - button.clientLeft,
      y: label.top + label.height / 2 - bounds.top - button.clientTop,
    };
  });
  await ringLink.hover({ position: await sectorPoint(ringLink), timeout: 5000 });
  const linkEntry = page.getByRole("button", { name: "Quick paste link", exact: true });
  await linkEntry.waitFor({ timeout: 5000 });

  await page.setViewportSize({ width: 440, height: 224 });
  await page.evaluate(() => window.__dezirclipSmokeShowQuickPaste("ring", "94", "top"));
  const topRing = page.locator('[data-radial-dock="top"]');
  await topRing.waitFor({ timeout: 5000 });
  await ringText.waitFor({ timeout: 5000 });
  await ringLink.hover({ position: await sectorPoint(ringLink), timeout: 5000 });
  await linkEntry.waitFor({ timeout: 5000 });
  await linkEntry.click({ position: await sectorPoint(linkEntry), timeout: 5000 });
  await page.waitForFunction(() => window.__dezirclipSmokeQuickPastes.length === 3, undefined, { timeout: 5000 });
  assert.deepEqual(await page.evaluate(() => window.__dezirclipSmokeQuickPastes.at(-1)),
    { entryId: 91, expectedHostInstanceId: "web-smoke", expectedPresentationRevision: "94" });
  await page.setViewportSize(fullViewport);
  const quickTheme = page.locator(".quick-paste-theme");
  const quickSurface = page.locator(".quick-paste-window");
  assert.equal(await quickTheme.getAttribute("data-deziro-theme"), "liquid-glass");
  assert.equal(await quickTheme.getAttribute("data-mode"), "dark");
  assert.deepEqual(await page.evaluate(() => ({
    html: document.documentElement.className,
    body: document.body.className,
    adopted: document.adoptedStyleSheets.length,
    mainStyles: Array.from(document.styleSheets).some(sheet =>
      Array.from(sheet.cssRules).some(rule => rule.selectorText?.includes(".history-virtual-row"))),
  })), { html: "", body: "quick-paste", adopted: 0, mainStyles: false });
  await page.evaluate(() => {
    window.__dezirclipSmokePrivacySession(true);
    window.__dezirclipSmokeShowQuickPaste("list", "97");
  });
  const quickPrivacy = quickTheme.locator(".window-privacy-status");
  await quickPrivacy.getByRole("status").filter({ hasText: "Privacy session on · automatic history paused" }).waitFor();
  assert.equal(await quickPrivacy.getByRole("button", { name: "End privacy session" }).count(), 1);
  assert.equal(await quickPrivacy.evaluate(element => {
    const fill = () => getComputedStyle(element).backgroundColor;
    const before = fill();
    document.body.style.setProperty("--bg-secondary", "red");
    const stable = fill() === before;
    document.body.style.removeProperty("--bg-secondary");
    return stable && before !== "rgba(0, 0, 0, 0)";
  }), true);
  await page.evaluate(() => window.__dezirclipSmokePrivacySession(false));
  await quickPrivacy.waitFor({ state: "detached" });
  for (const theme of desktopThemes) {
    for (const mode of ["light", "dark"]) {
      await page.evaluate(([theme, mode]) => window.__dezirclipSmokeRegionTheme(theme, mode), [theme, mode]);
      await page.locator(`.quick-paste-theme[data-deziro-theme="${theme}"][data-mode="${mode}"]`).waitFor();
      await page.evaluate(() => window.__dezirclipSmokeShowQuickPaste("list", "95"));
      await quickSearch.waitFor();
      const listFill = await quickSurface.evaluate(el => getComputedStyle(el).getPropertyValue("--floating-fill"));
      assert.ok(listFill.trim(), theme + " " + mode + " must have a list fill");
      if (theme === "cove") {
        assert.equal(await quickSurface.evaluate(el => getComputedStyle(el).borderRadius), "16px");
      }
      const listPaint = await quickSurface.evaluate(el => {
        const style = getComputedStyle(el);
        return [style.backgroundColor, style.backgroundImage];
      });
      assert.notEqual(listPaint[1], "none");
      await page.evaluate(() => window.__dezirclipSmokeShowQuickPaste("ring", "96"));
      const sector = page.locator(".quick-paste-ring__empty-sector").first();
      await sector.waitFor({ state: "attached" });
      assert.deepEqual(await sector.evaluate(el => {
        const style = getComputedStyle(el);
        return [style.backgroundColor, style.backgroundImage];
      }), listPaint);
      assert.deepEqual(await quickSurface.evaluate(el => {
        const style = getComputedStyle(el);
        return [style.backgroundColor, style.backgroundImage, style.boxShadow, style.backdropFilter];
      }), ["rgba(0, 0, 0, 0)", "none", "none", "none"]);
    }
  }
  const importedQuickURL = new URL(url);
  importedQuickURL.searchParams.set("hold-shell-settings", "1");
  await page.goto(importedQuickURL.href);
  await page.waitForFunction(() => !!window.__dezirclipSmokeReleaseShellSettings);
  assert.equal(await page.locator("html").getAttribute("data-deziro-preset-semantic"), "mica",
    "A missing custom theme must use the default palette while its catalog loads");
  await page.evaluate(() => window.__dezirclipSmokeReleaseShellSettings());
  await page.waitForFunction(() => window.__dezirclipSmokeQuickReady === true);
  await quickSearch.waitFor();
  await page.waitForFunction(() => document.body.classList.contains("theme-custom"));
  assert.equal(await quickSurface.evaluate(el => getComputedStyle(el).backgroundColor), "rgb(12, 34, 56)");
  assert.equal(await mainWindowStylesLoaded(), false, "Imported-theme Quick Paste must omit history layout");
  const preset = page.locator("html[data-deziro-preset-semantic], html[data-deziro-desktop-widgets]");
  assert.equal(await preset.count(), 0);
  await page.evaluate(() => window.__dezirclipSmokeRegionTheme("macos", "light"));
  await page.waitForFunction(() => document.documentElement.dataset.deziroPresetSemantic === "macos");
  assert.equal(await quickSurface.evaluate(el => getComputedStyle(el).borderRadius), "12px");
  await page.evaluate(() => window.__dezirclipSmokeRegionTheme("custom:smoke-quick", "dark"));
  await page.waitForFunction(() => document.body.classList.contains("theme-custom"));
  assert.equal(await preset.count(), 0);
  assert.equal(await quickSurface.evaluate(el => getComputedStyle(el).backgroundColor), "rgb(12, 34, 56)");
  console.log("Verified the isolated Quick Paste document in both modes of every built-in theme and the imported CSS route");
  const diagnosticURL = new URL(page.url());
  diagnosticURL.search = "?os=wayland-no-data-control&defer-import";
  await page.goto(diagnosticURL.href);
  const importForeground = page.getByRole("button", { name: "Save current clipboard", exact: true });
  await importForeground.waitFor({ timeout: 5000 });
  assert.deepEqual(await loadedSettingsStyles(), [false, false]);
  assert.equal(await importForeground.evaluate(button => getComputedStyle(button).paddingInlineStart), "12px");
  await importForeground.click();
  await page.waitForFunction(() => typeof window.__dezirclipSmokeFinishForegroundImport === "function");
  assert.equal(await importForeground.isDisabled(), true);
  await importForeground.evaluate(button => button.click());
  assert.equal(await page.evaluate(() => window.__dezirclipSmokeForegroundImportCount), 1);
  await page.evaluate(() => window.__dezirclipSmokeFinishForegroundImport());
  await page.getByText("Clipboard content saved to history", { exact: true }).waitFor({ timeout: 5000 });
  assert.deepEqual(await page.evaluate(() => window.__dezirclipSmokeForegroundImport), { expectedPrivacyEpoch: 0 });
  await page.evaluate(() => window.__dezirclipSmokePrivacySession(true));
  const mainPrivacy = page.locator(".main-status-bars .window-privacy-status");
  await mainPrivacy.getByRole("status").filter({ hasText: "Privacy session on · automatic history paused" }).waitFor();
  assert.equal(await importForeground.count(), 0);
  await mainPrivacy.getByRole("button", { name: "End privacy session" }).press("Enter");
  await mainPrivacy.waitFor({ state: "detached" });
  await importForeground.waitFor();
  const [sessionChange] = await page.evaluate(() => window.__dezirclipSmokePrivacyChanges);
  assert.equal(sessionChange.enabled, false);
  assert.equal(sessionChange.expectedEpoch, 1);
  assert.equal(sessionChange.expectedHostInstanceId, "web-smoke");
  await page.evaluate(() => window.__dezirclipSmokePrivacyHostUnavailable(true));
  const retryPrivacy = mainPrivacy.getByRole("button", { name: "Refresh state" });
  await retryPrivacy.waitFor();
  await page.evaluate(() => window.__dezirclipSmokePrivacyHostUnavailable(false, false));
  await retryPrivacy.press("Space");
  await mainPrivacy.waitFor({ state: "detached" });
  console.log("Verified pending clipboard import, privacy gating, epoch-owned dismissal and retry");
  await settings.click({ timeout: 5000 });
  await general.click({ timeout: 5000 });
  await page.getByRole("checkbox", { name: "Silent Start", exact: true }).waitFor({ state: "hidden", timeout: 5000 });
  assert.equal(await followMouse.count(), 0, "ordinary Wayland windows cannot follow the global pointer");
  await page.getByRole("button", { name: "About", exact: true }).click({ timeout: 5000 });
  await checkGlassActions(".update-actions button");
  const diagnostics = page.getByText("Native Wayland support", { exact: true });
  assert.equal(await diagnostics.isVisible(), false, "protocol diagnostics should stay inside build details");
  await page.getByRole("button", { name: "View build details", exact: true }).click({ timeout: 5000 });
  const waylandDetails = page.locator("[data-deziro-capability-report]");
  const reportPaint = await waylandDetails.evaluate(report => {
    const outside = document.createElement("section");
    outside.className = "wayland-capabilities";
    outside.setAttribute("aria-hidden", "true");
    document.body.append(outside);
    try {
      return [getComputedStyle(report).paddingTop, getComputedStyle(report).borderTopWidth,
        getComputedStyle(report.querySelector("dl")).display, getComputedStyle(outside).paddingTop];
    } finally {
      outside.remove();
    }
  });
  assert.deepEqual(reportPaint, ["12px", "1px", "grid", "0px"]);
  for (const text of [
    "Copy and save from the focused window",
    "The desktop does not provide the Data Control extension.",
    "Data Control does not identify the application that set the clipboard.",
    "DezirClip has not integrated RemoteDesktop input. Automatic paste can still work in editors with accessibility support.",
  ]) {
    await waylandDetails.getByText(text, { exact: true }).waitFor({ timeout: 5000 });
  }
  await page.getByRole("button", { name: "Check now", exact: true }).click({ timeout: 5000 });
  const installUpdate = page.getByRole("button", { name: "Install update…", exact: true });
  const updateConfirmation = page.getByRole("dialog", { name: "Install update v2.0.0" });
  await installUpdate.press("Enter", { timeout: 5000 });
  await updateConfirmation.waitFor({ timeout: 5000 });
  assert.equal(await updateConfirmation.getByRole("button", { name: "Cancel", exact: true })
    .evaluate(button => button === document.activeElement), true);
  assert.match(await updateConfirmation.getAttribute("aria-describedby"), /\S/);
  await page.keyboard.press("Escape");
  await updateConfirmation.waitFor({ state: "hidden", timeout: 5000 });
  assert.equal(await installUpdate.evaluate(button => button === document.activeElement), true);
  await page.keyboard.press("Enter");
  await updateConfirmation.waitFor({ timeout: 5000 });
  await page.evaluate(() => window.__dezirclipSmokeReplaceUpdate());
  await updateConfirmation.waitFor({ state: "hidden", timeout: 5000 });
  assert.deepEqual(await page.evaluate(() => window.__dezirclipSmokeInstallRequests), []);
  await installUpdate.click();
  await updateConfirmation.getByRole("button", { name: "Download, install and restart" }).click({ timeout: 5000 });
  await page.getByText("Update installation failed. Check again, or update manually from the release page.", { exact: true })
    .waitFor({ timeout: 5000 });
  assert.deepEqual(await page.evaluate(() => window.__dezirclipSmokeInstallRequests), ["replacement-update"],
    "only a newly confirmed release may be sent to the installer");
  assert.equal(await installUpdate.count(), 0, "an installation failure must require another check");
  const tagsURL = new URL(page.url());
  tagsURL.search = "?tag-library&late-tag-catalog";
  await page.goto(tagsURL.href);
  await page.getByText("Pinned row for keyboard check", { exact: true }).first().waitFor({ timeout: 5000 });
  const pendingTagSearch = page.locator("header").getByPlaceholder("Search clipboard...");
  await pendingTagSearch.click();
  const localTag = page.locator("header").getByRole("option", { name: "work", exact: true });
  await localTag.waitFor({ timeout: 5000 });
  await pendingTagSearch.press("ArrowDown");
  await page.waitForFunction(() => document.activeElement?.getAttribute("aria-activedescendant"));
  const localId = await localTag.getAttribute("id");
  await page.evaluate(() => window.__dezirclipSmokeReleaseTagCatalog());
  await page.locator("header").getByRole("option", { name: "personal", exact: true }).waitFor({ timeout: 5000 });
  await page.waitForFunction(oldId => {
    const id = document.activeElement?.getAttribute("aria-activedescendant");
    return id && id !== oldId && document.getElementById(id)?.dataset.tag === "work";
  }, localId, { timeout: 5000 });
  await pendingTagSearch.press("Enter");
  assert.equal(await pendingTagSearch.inputValue(), "tag:work");
  tagsURL.search = "?tag-library";
  await page.goto(tagsURL.href);
  const header = page.locator("header").filter({ has: page.getByRole("button", { name: "Hide", exact: true }) });
  const tagManagerButton = header.getByRole("button", { name: "Tag Manager", exact: true });
  await tagManagerButton.waitFor({ timeout: 5000 });
  const titleActions = header.locator(".header-top button[title]");
  assert.deepEqual(await titleActions.evaluateAll(buttons => buttons.slice(1).map(button => button.title)),
    ["Clear History", "Tag Manager", "Stickers", "Settings", "Hide"]);
  const searchBeforeTagPage = header.getByPlaceholder("Search clipboard...");
  const tagStyleOwners = () => page.evaluate(() => {
    const selectors = new Set(Array.from(document.styleSheets).flatMap(sheet => {
      try {
        return Array.from(sheet.cssRules, rule => rule.selectorText);
      } catch {
        return [];
      }
    }));
    return [".dc-tag-filter-picker", ".tag-manager", ".tag-manager-dialog--wide"].map(selector => selectors.has(selector));
  });
  assert.deepEqual(await tagStyleOwners(), [true, false, false]);
  await searchBeforeTagPage.fill("wor");
  const earlySuggestion = header.getByRole("option", { name: "work", exact: true });
  await earlySuggestion.waitFor({ timeout: 5000 });
  await page.waitForFunction(() => {
    const options = document.querySelectorAll("header .dc-tag-filter-picker [role=option]");
    return options.length === 1 && options[0].getAttribute("data-tag") === "work";
  });
  assert.equal(await earlySuggestion.evaluate(option => getComputedStyle(option).display), "flex");
  await searchBeforeTagPage.press("ArrowDown");
  await page.waitForFunction(id => document.activeElement?.getAttribute("aria-activedescendant") === id,
    await earlySuggestion.getAttribute("id"));
  assert.deepEqual(await earlySuggestion.evaluate(option => [option.getAttribute("aria-selected"), option.className,
    option.closest('[role="listbox"]').id]), ["true", "dc-tag-filter-option dc-tag-filter-active",
    await searchBeforeTagPage.getAttribute("aria-controls")]);
  await searchBeforeTagPage.dispatchEvent("compositionstart");
  await searchBeforeTagPage.evaluate(input => input.dispatchEvent(new KeyboardEvent("keydown", {
    key: "Enter", isComposing: true, bubbles: true, cancelable: true,
  })));
  assert.equal(await searchBeforeTagPage.inputValue(), "wor");
  assert.equal(await searchBeforeTagPage.getAttribute("aria-expanded"), "true");
  await searchBeforeTagPage.dispatchEvent("compositionend");
  await searchBeforeTagPage.press("Enter");
  assert.equal(await searchBeforeTagPage.inputValue(), "tag:work");
  assert.deepEqual(await tagStyleOwners(), [true, false, false]);
  await searchBeforeTagPage.fill("");
  await searchBeforeTagPage.press("Escape");
  const historyEdit = page.locator(".list-view [data-test-clipboard-item]")
    .filter({ hasText: "Pinned row for keyboard check" }).getByRole("button", { name: "Edit", exact: true });
  const historyEditBox = () => historyEdit.evaluate(button => {
    const action = button.getBoundingClientRect();
    const toolbar = button.closest(".deziro-item-card-meta").getBoundingClientRect();
    return { width: action.width, height: action.height, toolbarHeight: toolbar.height };
  });
  await historyEdit.waitFor({ timeout: 5000 });
  const historyEditBeforeLazyStyles = await historyEditBox();
  await historyEdit.press("Enter", { timeout: 5000 });
  const editor = page.getByRole("dialog", { name: "Edit Item Content" });
  const editorInput = editor.getByRole("textbox");
  await editorInput.waitFor({ timeout: 5000 });
  assert.equal(await editorInput.inputValue(), "Pinned row for keyboard check");
  assert.ok(await editor.evaluate(dialog => dialog.matches(":modal.deziro-dialog") &&
    dialog.closest('[data-deziro-theme="liquid-glass"]')?.dataset.mode === "dark"));
  assert.equal(await editorInput.evaluate(input => input === document.activeElement && getComputedStyle(input.parentElement).display === "flex"), true);
  const editorPaint = await editorInput.evaluate(input => {
    const before = getComputedStyle(input).backgroundColor;
    document.body.style.setProperty("--bg-input", "rgb(255, 0, 0)");
    const after = getComputedStyle(input).backgroundColor;
    document.body.style.removeProperty("--bg-input");
    return { before, after, padding: getComputedStyle(input).paddingInlineStart };
  });
  assert.equal(editorPaint.before, editorPaint.after);
  assert.ok(parseFloat(editorPaint.padding) > 0);
  assert.deepEqual(await tagStyleOwners(), [true, false, true]);
  await editorInput.press("Escape");
  await editor.waitFor({ state: "hidden", timeout: 5000 });
  assert.deepEqual(await historyEditBox(), historyEditBeforeLazyStyles, "Loading the editor must preserve history card action dimensions");
  console.log("Verified independent tag suggestions and entry editor styles before opening tag management");
  await searchBeforeTagPage.fill("keep this query");
  await tagManagerButton.click({ timeout: 5000 });
  await searchBeforeTagPage.waitFor({ state: "detached", timeout: 5000 });
  assert.equal(await header.locator(".header-title").textContent(), "Tag Manager");
  await checkGlassTitle();
  assert.equal(await titleActions.count(), 2, "Pin and Hide remain available on the tag page");
  await header.getByRole("button", { name: "Close", exact: true }).click();
  assert.equal(await searchBeforeTagPage.inputValue(), "keep this query");
  await searchBeforeTagPage.fill("wor");
  const workSuggestion = header.getByRole("option", { name: "work", exact: true });
  await workSuggestion.waitFor({ timeout: 5000 });
  assert.deepEqual(await header.getByTitle("Hide", { exact: true }).evaluate(button => {
    const style = getComputedStyle(button);
    return [style.borderWidth, style.borderRadius, style.fontWeight, style.boxShadow.includes("inset")];
  }), ["2px", "9px", "400", true]);
  await searchBeforeTagPage.press("ArrowDown");
  assert.equal(await searchBeforeTagPage.getAttribute("aria-activedescendant"), await workSuggestion.getAttribute("id"));
  await searchBeforeTagPage.press("Enter");
  assert.equal(await searchBeforeTagPage.inputValue(), "tag:work");
  assert.equal(await searchBeforeTagPage.getAttribute("aria-expanded"), "false");
  const imageFilter = header.locator(".clipboard-search-types").getByRole("button", { name: "Image", exact: true });
  await imageFilter.press("Space");
  assert.equal(await imageFilter.getAttribute("aria-pressed"), "true");
  await imageFilter.press("Space");
  assert.equal(await imageFilter.getAttribute("aria-pressed"), "false");
  await tagManagerButton.click({ timeout: 5000 });
  const tags = page.locator(".tag-manager");
  const tagNavigation = tags.locator(".tag-manager-rail");
  const activeTag = tagNavigation.getByRole("button", { name: "work · 4", exact: true });
  await activeTag.waitFor();
  assert.deepEqual(await tagStyleOwners(), [true, true, true]);
  assert.equal(await activeTag.getAttribute("aria-current"), "page");
  assert.equal(await tagNavigation.evaluate(rail => getComputedStyle(rail).flexDirection), "column");
  assert.deepEqual(await loadedSettingsStyles(), [false, false]);
  const tagContents = tags.getByRole("textbox", { name: "Search this tag's contents", exact: true });
  const isRoundedTagSearch = input => input.evaluate(field =>
    Number.parseFloat(getComputedStyle(field).borderRadius) > 0);
  assert.equal(await isRoundedTagSearch(tagContents), true);
  await tagNavigation.getByRole("button", { name: "Collapse tag navigation", exact: true }).click();
  await tagNavigation.getByRole("button", { name: "Search tags", exact: true }).click();
  const railField = tagNavigation.getByRole("textbox", { name: "Search tags", exact: true });
  await page.waitForFunction(() => document.activeElement?.matches(".tag-manager-rail-search input"));
  assert.equal(await isRoundedTagSearch(railField), true);
  await tagContents.focus();
  await tagContents.dispatchEvent("compositionstart");
  await tagContents.fill("编译");
  await tagContents.evaluate(input => input.dispatchEvent(new KeyboardEvent("keydown", {
    key: "Escape", isComposing: true, bubbles: true, cancelable: true,
  })));
  assert.equal(await tagContents.inputValue(), "编译");
  const committedTagResult = tags.getByText("Committed tag search result", { exact: true }).first();
  await assert.rejects(() => committedTagResult.waitFor({ timeout: 450 }), { name: "TimeoutError" });
  await tagContents.dispatchEvent("compositionend");
  await committedTagResult.waitFor();
  await tags.getByRole("button", { name: "Clear search", exact: true }).click();
  assert.equal(await tagContents.inputValue(), "");
  const workTagResult = tags.getByText("Work tag result", { exact: true }).first();
  await workTagResult.click({ button: "right", timeout: 5000 });
  const tagCard = tags.locator("[data-test-clipboard-item]").filter({ hasText: "Work tag result" }).first();
  const tagEdit = tagCard.getByRole("button", { name: "Edit", exact: true });
  assert.ok(await tagEdit.evaluate(button => {
    const { width, height } = button.getBoundingClientRect();
    return width > 0 && width === height;
  }), "Tag Manager must preserve the tagged card's square action buttons");
  await historyMenu.getByRole("menuitem", { name: "编辑标签", exact: true }).waitFor({ timeout: 5000 });
  assert.ok(await historyMenu.evaluate(menu => {
    const host = menu.closest(".history-menu-scope")?.parentElement;
    return menu.matches(".deziro-choice-popup") && host?.matches('.main-panel-view.history-theme > .tag-manager-theme[data-deziro-theme="liquid-glass"] > [data-deziro-overlay-host]') &&
      host.parentElement.querySelector(".tag-manager") !== null;
  }), "The tagged card menu must use the tag page's overlay host");
  await page.keyboard.press("Escape");
  await historyMenu.waitFor({ state: "hidden", timeout: 5000 });
  assert.equal(await tagCard.evaluate(card => card === document.activeElement), true);
  await tags.getByRole("button", { name: "Manage", exact: true }).click();
  const workCheckbox = tags.getByRole("checkbox", { name: "Select entry: Work tag result", exact: true });
  await workCheckbox.press("Enter");
  assert.equal(await workCheckbox.isChecked(), true);
  await workCheckbox.press("Space");
  assert.equal(await workCheckbox.isChecked(), false);
  await tags.getByRole("button", { name: "Select all", exact: true }).click();
  const selectedTagsCount = tags.getByText("2 selected", { exact: true });
  await selectedTagsCount.waitFor({ timeout: 5000 });
  const showTagBody = tags.getByRole("button", { name: "Show all content in this tag", exact: true });
  const hideTagBody = tags.getByRole("button", { name: "Hide all protected content", exact: true });
  await showTagBody.click();
  await page.waitForFunction(() => typeof window.__dezirclipSmokeReleaseTagBody === "function", undefined, { timeout: 5000 });
  assert.equal(await hideTagBody.getAttribute("aria-pressed"), "true");
  await hideTagBody.click();
  await page.evaluate(async () => {
    window.__dezirclipSmokeReleaseTagBody();
    await new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)));
  });
  assert.equal(await tags.getByText("Retired protected tag body", { exact: true }).count(), 0);
  await showTagBody.click();
  await tags.getByText("Visible protected tag body", { exact: true }).first().waitFor({ timeout: 5000 });
  assert.equal(await selectedTagsCount.isVisible(), true);
  assert.equal(await tags.getByRole("checkbox", { name: /^Select entry:/, checked: true }).count(), 2);
  await tags.getByRole("button", { name: "Done", exact: true }).click();
  await tags.locator(".tag-manager-content input").fill("delayed", { timeout: 5000 });
  await page.waitForFunction(() => typeof window.__dezirclipSmokeReleaseTagSearch === "function", undefined, { timeout: 5000 });
  const tagViewSize = page.viewportSize();
  await page.setViewportSize({ width: 430, height: 650 });
  const picker = tags.getByRole("button", { name: "Tags: work", exact: true });
  await picker.press("ArrowDown", { timeout: 5000 });
  const pickerField = tags.getByRole("combobox", { name: "Search tags" });
  await pickerField.waitFor({ timeout: 5000 });
  assert.equal(await isRoundedTagSearch(pickerField), true);
  const tagPicker = tags.locator(".tag-manager-picker.deziro-virtual-picker");
  assert.equal(await tagPicker.count(), 1);
  assert.equal(await legacyHistoryStylesLoaded(), false, "The scoped picker must not load the legacy menu");
  const selectedOption = tagPicker.getByRole("option", { selected: true });
  const otherOption = tagPicker.getByRole("option", { name: "personal · 2", exact: true });
  assert.equal(await tagPicker.evaluate(panel => getComputedStyle(panel).borderRadius), "16px");
  const selectedRadius = await selectedOption.evaluate(option => parseFloat(getComputedStyle(option).borderRadius));
  await otherOption.hover();
  assert.ok(selectedRadius > 0);
  assert.equal(await otherOption.evaluate(option => parseFloat(getComputedStyle(option).borderRadius)), selectedRadius);
  assert.notEqual(await otherOption.evaluate(option => getComputedStyle(option).backgroundColor), "rgba(0, 0, 0, 0)");
  await pickerField.press("Escape");
  assert.equal(await picker.evaluate(element => element === document.activeElement), true);
  await picker.press("ArrowDown");
  await pickerField.fill("personal");
  const tagList = tags.getByRole("listbox", { name: "Tags" }).and(tags.locator('[aria-busy="false"]'));
  const personal = tagList.getByRole("option", { name: "personal · 2", exact: true });
  await personal.waitFor({ timeout: 5000 });
  await pickerField.press("ArrowDown");
  await page.waitForFunction(id => document.activeElement?.getAttribute("aria-activedescendant") === id, await personal.getAttribute("id"));
  await pickerField.press("Enter");
  const selectedPicker = tags.getByRole("button", { name: "Tags: personal", exact: true });
  assert.equal(await selectedPicker.evaluate(element => element === document.activeElement), true);
  await page.setViewportSize(tagViewSize);
  await tags.getByText("Personal tag result", { exact: true }).first().waitFor({ timeout: 5000 });
  await page.evaluate(async () => {
    window.__dezirclipSmokeReleaseTagSearch();
    await new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)));
  });
  assert.equal(await tags.getByText("Retired tag search result", { exact: true }).count(), 0);
  assert.equal(await tags.getByText("Personal tag result", { exact: true }).first().isVisible(), true);
  const tagActions = tags.getByRole("button", { name: "Tag actions", exact: true });
  const tagMenu = page.getByRole("menu", { name: "Tag actions" });
  const renameTag = tagMenu.getByRole("menuitem", { name: "Rename tag", exact: true });
  const rename = page.getByRole("dialog", { name: "Rename tag", exact: true });
  await tagActions.press("ArrowDown");
  await tagMenu.waitFor();
  assert.equal(await tagMenu.evaluate(element => Boolean(element.closest("[data-deziro-overlay-host]"))), true);
  await page.keyboard.press("Escape");
  assert.equal(await tagActions.evaluate(element => element === document.activeElement), true);
  await tagActions.press("ArrowDown");
  await page.keyboard.press("ArrowDown");
  await page.keyboard.press("Enter");
  await rename.getByLabel("Tag name").fill("Retired draft");
  assert.equal(await rename.evaluate(dialog => dialog.matches(":modal.deziro-dialog")), true);
  await page.waitForFunction(() => !document.documentElement.classList.contains("is-dragging"));
  assert.equal(await rename.evaluate(dialog => getComputedStyle(dialog, "::backdrop").backdropFilter), "none");
  await page.evaluate(() => window.__dezirclipSmokeReplaceTagHost());
  await rename.waitFor({ state: "hidden", timeout: 5000 });
  assert.deepEqual(await page.evaluate(() => window.__dezirclipSmokeTagWrites), []);
  await tags.getByText("Personal tag result", { exact: true }).first().waitFor({ timeout: 5000 });
  await tagActions.click();
  await renameTag.click();
  await rename.getByLabel("Tag name").fill("new name");
  await rename.getByRole("button", { name: "Save", exact: true }).click();
  await tags.getByRole("region", { name: "new name", exact: true }).waitFor({ timeout: 5000 });
  assert.deepEqual(await page.evaluate(() => window.__dezirclipSmokeTagWrites), [
    { oldName: "personal", newName: "new name", expectedHostInstanceId: "replacement-host", expectedPrivacyEpoch: 0 },
  ]);
  const reorderURL = new URL(page.url());
  reorderURL.search = "?pin-reorder";
  await page.goto(reorderURL.href);
  await page.getByText("Anchored pin 503", { exact: true }).waitFor();
  await historySearch.fill("anchored");
  await historySearch.blur();
  await page.getByText("Outside filter pin 502", { exact: true }).waitFor({ state: "hidden", timeout: 5000 });
  await page.waitForFunction(() => window.__dezirclipSmokePinSearches > 0, undefined, { timeout: 5000 });
  const beginDrag = async (id, anchor) => {
    const grip = page.locator(`#clipboard-item-${id} [data-history-reorder]`);
    const destination = page.locator(`#clipboard-item-${anchor}`);
    const from = await grip.boundingBox();
    const to = await destination.boundingBox();
    assert.ok(from && to, "Both pinned entries must be mounted before dragging");
    await page.mouse.move(from.x + from.width / 2, from.y + from.height / 2);
    await page.mouse.down();
    await page.mouse.move(from.x + from.width / 2, from.y + from.height / 2 + 12);
    await page.locator(".pinned-reorder.dragging").waitFor({ timeout: 5000 });
    await page.mouse.move(from.x + from.width / 2, to.y + to.height, { steps: 12 });
    await page.waitForFunction(({ id, anchor }) => {
      const list = document.querySelector(".pinned-reorder.dragging");
      const ids = [...(list?.querySelectorAll("[data-test-clipboard-item]") ?? [])].map(row => row.id);
      return ids.indexOf(`clipboard-item-${anchor}`) === 0 && ids.indexOf(`clipboard-item-${id}`) === 1;
    }, { id, anchor }, { timeout: 5000 });
  };
  await beginDrag(503, 501);
  await page.evaluate(() => window.__dezirclipSmokeReplaceTagHost());
  await page.getByText("Replacement Anchored pin 503", { exact: true }).waitFor({ timeout: 5000 });
  await page.locator(".pinned-reorder.dragging").waitFor({ state: "hidden", timeout: 5000 });
  await page.mouse.up();
  assert.deepEqual(await page.evaluate(() => window.__dezirclipSmokePinMoves), []);
  await beginDrag(503, 501);
  await page.mouse.up();
  await page.waitForFunction(() => window.__dezirclipSmokePinMoves.length === 1, undefined, { timeout: 5000 });
  assert.deepEqual(await page.evaluate(() => window.__dezirclipSmokePinMoves), [
    { id: 503, anchorId: 501, before: false, expectedHostInstanceId: "replacement-host", expectedPrivacyEpoch: 0 },
  ]);
  await historySearch.fill("");
  await page.getByText("Replacement Outside filter pin 502", { exact: true }).waitFor({ timeout: 5000 });
  assert.deepEqual(await page.locator(".pinned-reorder [data-test-clipboard-item]").evaluateAll(items => items.map(item => item.id)),
    ["clipboard-item-502", "clipboard-item-501", "clipboard-item-503", "clipboard-item-500"]);
  console.log("Verified pinned drag from the original Host authority and relative placement across a filtered list");
  const pagingURL = new URL(page.url());
  pagingURL.search = "?paged-history&history-fonts";
  await page.goto(pagingURL.href);
  await page.getByText("Paging row 0", { exact: true }).waitFor({ timeout: 5000 });
  const viewport = page.getByTestId("virtuoso-scroller");
  const historyAppearance = selectors => page.evaluate(selectors => {
    const elements = selectors.map(selector => document.querySelector(selector));
    const read = () => elements.map(element => {
      const style = getComputedStyle(element);
      return [style.fontFamily, style.color, style.backgroundColor, style.backgroundImage, style.borderRadius, style.borderBottom];
    });
    const before = read();
    const bodyStyle = document.body.style.cssText;
    const classes = [document.documentElement, document.body].map(node => [node, node.className]);
    try {
      for (const [node] of classes) {
        for (const name of [...node.classList]) if (name.startsWith("theme-")) node.classList.remove(name);
      }
      document.body.style.setProperty("--font-main", "serif");
      document.body.style.setProperty("--font-mono", "serif");
      document.body.style.setProperty("--text-secondary", "rgb(255, 0, 0)");
      document.body.style.setProperty("--icon-btn-bg", "rgb(255, 0, 0)");
      return { before, after: read() };
    } finally {
      document.body.style.cssText = bodyStyle;
      for (const [node, names] of classes) node.className = names;
    }
  }, selectors);
  const readingPosition = () => viewport.evaluate(scroller => {
    const top = scroller.getBoundingClientRect().top;
    for (const row of scroller.querySelectorAll("[data-item-index]")) {
      const bounds = row.getBoundingClientRect();
      const entry = row.querySelector('[id^="clipboard-item-"]');
      if (entry && bounds.top <= top && bounds.bottom > top) {
        return { entry: entry.id, height: bounds.height, fraction: (top - bounds.top) / bounds.height };
      }
    }
    return null;
  });
  await viewport.evaluate(scroller => { scroller.scrollTop = 596; });
  await page.waitForFunction(() => {
    const scroller = document.querySelector('.list-view [data-testid="virtuoso-scroller"]');
    const top = scroller?.getBoundingClientRect().top;
    return top !== undefined && [...scroller.querySelectorAll("[data-item-index]")].some(row => {
      const bounds = row.getBoundingClientRect();
      return bounds.top <= top && bounds.bottom > top;
    });
  }, undefined, { timeout: 5000 });
  const beforeSettings = await readingPosition();
  assert.ok(beforeSettings && beforeSettings.entry !== "clipboard-item-1", JSON.stringify(beforeSettings));
  await settings.click({ timeout: 5000 });
  await viewport.waitFor({ state: "hidden", timeout: 5000 });
  await page.getByRole("button", { name: "Appearance", exact: true }).click({ timeout: 5000 });
  const compact = page.getByRole("checkbox", { name: "Compact Mode", exact: true });
  await page.locator("label.switch").filter({ has: compact }).click({ timeout: 5000 });
  assert.equal(await compact.isChecked(), true);
  await page.locator(".header-top").getByRole("button", { name: "Close", exact: true }).click({ timeout: 5000 });
  const restored = await page.evaluate(({ entry, height, fraction }) => new Promise(resolve => {
    const deadline = performance.now() + 5000;
    let stableSince;
    const observe = () => {
      const row = document.getElementById(entry)?.closest("[data-item-index]");
      const scroller = row?.closest('[data-testid="virtuoso-scroller"]');
      if (row && scroller) {
        const bounds = row.getBoundingClientRect();
        const clipped = (scroller.getBoundingClientRect().top - bounds.top) / bounds.height;
        const matches = bounds.height < height && clipped >= 0 && clipped < 1 && Math.abs(clipped - fraction) < 0.1;
        if (matches) stableSince ??= performance.now();
        else stableSince = undefined;
      } else {
        stableSince = undefined;
      }
      // The virtualizer may compensate again after measuring the new visible range.
      if (stableSince !== undefined && performance.now() - stableSince >= 160) resolve(true);
      else if (performance.now() >= deadline) resolve(false);
      else requestAnimationFrame(observe);
    };
    requestAnimationFrame(observe);
  }), beforeSettings);
  const afterSettings = await readingPosition();
  const scopedList = page.locator('.list-view[data-history-theme="liquid-glass"][data-history-mode="dark"]');
  const compactHistoryCard = scopedList.locator("[data-test-clipboard-item]").first();
  await compactHistoryCard.waitFor({ timeout: 5000 });
  assert.equal(await compactHistoryCard.getAttribute("data-compact"), "true");
  const paint = await compactHistoryCard.evaluate(card => {
    const button = card.querySelector(".deziro-item-card-actions button");
    const read = () => [getComputedStyle(card).backgroundImage, getComputedStyle(button).backgroundColor];
    const before = read();
    const oldProperties = ["--lg-history-bg", "--lg-history-action-btn-bg"];
    const saved = oldProperties.map(name => document.body.style.getPropertyValue(name));
    oldProperties.forEach(name => document.body.style.setProperty(name, "rgb(255, 0, 0)"));
    const after = read();
    oldProperties.forEach((name, index) => document.body.style.setProperty(name, saved[index]));
    return { before, after };
  });
  assert.match(paint.before[0], /^linear-gradient/);
  assert.deepEqual(paint.after, paint.before);

  assert.ok(restored && afterSettings?.entry === beforeSettings.entry,
    `Compact mode changed the reading position: ${JSON.stringify({ beforeSettings, afterSettings })}`);
  console.log("Verified the production history keeps its reading position after changing compact mode in Settings");
  const reachEnd = () => viewport.evaluate(element => { element.scrollTop = element.scrollHeight; });
  await reachEnd();
  await page.waitForFunction(() => typeof window.__dezirclipSmokeRejectAppend === "function", undefined, { timeout: 5000 });
  await viewport.evaluate(element => { element.scrollTop = 0; });
  await page.getByText("Paging row 0", { exact: true }).waitFor({ timeout: 5000 });
  await reachEnd();
  const expectedOffset = await page.evaluate(() => window.__dezirclipSmokeFirstPageLimit - 1);
  await page.evaluate(() => window.__dezirclipSmokeRejectAppend());
  const retry = page.getByRole("button", { name: "Retry", exact: true });
  await retry.waitFor({ timeout: 5000 });
  const backToTop = page.getByRole("button", { name: "Back to top", exact: true });
  await backToTop.waitFor({ timeout: 5000 });
  const historyPaint = await historyAppearance([
    ".deziro-item-card .deziro-item-card-meta", ".deziro-item-card .deziro-item-card-content",
    ".history-pagination-error button", 'button[aria-label="Back to top"]',
  ]);
  assert.deepEqual(historyPaint.after, historyPaint.before, "History text and list actions must keep their local theme");
  assert.deepEqual(historyPaint.before.slice(0, 2).map(([font]) => font), ['"Fixture UI"', '"Fixture Mono"']);
  assert.equal(await retry.evaluate(button => button.closest(".deziro-status-actions") !== null), true);
  assert.deepEqual(await page.evaluate(() => window.__dezirclipSmokeAppendOffsets), [expectedOffset]);
  await reachEnd();
  await page.getByText(`Paging row ${expectedOffset - 1}`, { exact: true }).waitFor({ timeout: 5000 });
  await retry.press("Enter");
  // The retry can extend the scrollable content after the first scroll to the end.
  await page.waitForFunction(() => {
    const scroller = document.querySelector('.list-view [data-testid="virtuoso-scroller"]');
    if (!scroller) return false;
    scroller.scrollTop = scroller.scrollHeight;
    return [...scroller.querySelectorAll(".deziro-item-card-content")].some(content => content.textContent === "Retry appended a new row");
  }, undefined, { timeout: 5000 });
  await page.getByText("Retry appended a new row", { exact: true }).waitFor({ timeout: 5000 });
  assert.deepEqual(await page.evaluate(() => window.__dezirclipSmokeAppendOffsets), [expectedOffset, expectedOffset]);
  await backToTop.press("Enter", { timeout: 5000 });
  await page.getByText("Paging row 0", { exact: true }).waitFor({ timeout: 5000 });
  assert.equal(await viewport.evaluate(element => element.scrollTop), 0);
  await page.getByPlaceholder("Search clipboard...").fill("missing-fixture");
  await page.locator(".history-empty").getByRole("status").getByText("No records found").waitFor();
  const emptyPaint = await historyAppearance([".history-empty"]);
  assert.deepEqual(emptyPaint.after, emptyPaint.before);

  await page.goto(new URL("/?ocr-history", page.url()).href);
  const ordinaryOcr = page.locator("#clipboard-item-301");
  const protectedOcr = page.locator("#clipboard-item-302");
  const ordinaryToggle = ordinaryOcr.getByRole("button", { name: "Show/Hide OCR Text" });
  const protectedToggle = protectedOcr.getByRole("button", { name: "Show/Hide OCR Text" });
  const dispatchCopy = region => region.getByTestId("ocr-text").evaluate(element => {
    element.ownerDocument.getSelection()?.removeAllRanges();
    return element.dispatchEvent(new Event("copy", { bubbles: true, cancelable: true }));
  });
  await ordinaryToggle.waitFor({ timeout: 5000 });
  assert.deepEqual(await ordinaryToggle.evaluate(button => {
    const style = getComputedStyle(button);
    return [style.borderWidth, style.backgroundColor, style.boxShadow, style.minHeight, style.cursor];
  }), ["0px", "rgba(0, 0, 0, 0)", "none", "0px", "pointer"]);
  await page.evaluate(() => window.__dezirclipSmokeNavigate("down"));
  await page.waitForFunction(() => window.__dezirclipSmokeNavigationActive === true, undefined, { timeout: 5000 });
  await ordinaryToggle.press("Enter", { timeout: 5000 });
  await ordinaryOcr.getByText("Ordinary OCR fixture text", { exact: true }).waitFor({ timeout: 5000 });
  assert.equal(await ordinaryToggle.getAttribute("aria-expanded"), "true");
  assert.equal(await dispatchCopy(ordinaryOcr), true);
  assert.equal(await protectedToggle.count(), 0);
  await protectedOcr.getByRole("button", { name: "Reveal/Hide" }).click({ timeout: 5000 });
  await protectedToggle.press("Space", { timeout: 5000 });
  await protectedOcr.getByText("Protected OCR fixture text", { exact: true }).waitFor({ timeout: 5000 });
  const panel = await protectedToggle.getAttribute("aria-controls");
  assert.ok(panel && panel !== await ordinaryToggle.getAttribute("aria-controls"));
  assert.equal(await protectedOcr.getByTestId("ocr-text").evaluate(element => element.parentElement.id), panel);
  assert.equal(await protectedOcr.getByTestId("ocr-section").getAttribute("data-privacy-protected"), "true");
  assert.equal(await dispatchCopy(protectedOcr), false);
  await protectedToggle.press("Enter");
  assert.equal(await protectedToggle.getAttribute("aria-expanded"), "false");
  assert.equal(await protectedOcr.getByTestId("ocr-text").count(), 0);
  assert.equal(await page.evaluate(id => document.getElementById(id).hidden, panel), true);
  await protectedToggle.press("Enter");
  await protectedOcr.getByText("Protected OCR fixture text", { exact: true }).waitFor({ timeout: 5000 });
  await protectedOcr.getByRole("button", { name: "Hide", exact: true }).click({ timeout: 5000 });
  await protectedToggle.waitFor({ state: "detached", timeout: 5000 });
  assert.equal(await protectedOcr.getByTestId("ocr-text").count(), 0);
  assert.deepEqual(await page.evaluate(() => window.__dezirclipSmokeCopies), []);
  console.log("Verified native copy protection and keyboard disclosure for OCR text in production history");

  const regionURL = new URL("/region-select.html?instance=41", page.url());
  const regionStyles = [];
  const trackStyles = request => {
    if (request.resourceType() === "stylesheet") regionStyles.push(new URL(request.url()).pathname);
  };
  page.on("request", trackStyles);
  await page.goto(regionURL.href);
  const overlay = page.getByTestId("region-select-overlay");
  await page.locator('[data-deziro-theme="liquid-glass"][data-mode="dark"]').waitFor({ state: "attached" });
  await page.locator('[data-testid="region-select-overlay"][data-ready="true"]').waitFor();
  await page.waitForFunction(() => window.__dezirclipSmokeRegion.ready.length > 0);
  await page.mouse.move(90, 70);
  await page.mouse.down();
  await page.mouse.move(214, 170);
  const dimensions = page.getByTestId("region-select-dimensions");
  await dimensions.getByText("124 × 100", { exact: true }).waitFor();
  assert.match(await dimensions.evaluate(element => getComputedStyle(element).fontFamily), /Smoke Mono/);
  const switchRegionTheme = async (theme, mode) => {
    await page.evaluate(([theme, mode]) => window.__dezirclipSmokeRegionTheme(theme, mode), [theme, mode]);
    await page.locator(`[data-deziro-theme="${theme}"][data-mode="${mode}"]`).waitFor({ state: "attached" });
  };
  for (const theme of desktopThemes) {
    await switchRegionTheme(theme, "light");
    await switchRegionTheme(theme, "dark");
  }
  await page.emulateMedia({ colorScheme: "light" });
  await page.evaluate(() => window.__dezirclipSmokeRegionTheme("liquid-glass", "system"));
  await page.locator('[data-deziro-theme="liquid-glass"][data-mode="light"]').waitFor({ state: "attached" });
  await page.emulateMedia({ colorScheme: "dark" });
  await page.locator('[data-deziro-theme="liquid-glass"][data-mode="dark"]').waitFor({ state: "attached" });
  assert.equal(await dimensions.textContent(), "124 × 100");
  assert.deepEqual(await page.evaluate(() => ({
    html: document.documentElement.className,
    body: document.body.className,
    adopted: document.adoptedStyleSheets.length,
  })), { html: "", body: "region-select", adopted: 0 });
  assert.ok(regionStyles.length === 1 && /^\/assets\/RegionSelectWindow-/.test(regionStyles[0]),
    `Unexpected styles in the standalone region selector: ${regionStyles.join(", ")}`);
  await page.mouse.up();
  await page.waitForFunction(() => window.__dezirclipSmokeRegion.park.length === 1);
  assert.deepEqual(await page.evaluate(() => window.__dezirclipSmokeRegion), {
    ready: [41], present: [{ sessionToken: "region-smoke-session", generation: 7 }],
    crop: [{ x: -10, y: 95, width: 124, height: 100, sessionToken: "region-smoke-session" }],
    park: ["region-smoke-session"],
  });
  page.off("request", trackStyles);

  await page.goto(new URL("/?window=region-select&instance=42", regionURL).href);
  await page.locator('[data-testid="region-select-overlay"][data-ready="true"]').waitFor();
  await page.waitForFunction(() =>
    getComputedStyle(document.querySelector('[data-testid="region-select-overlay"]'), "::after").backgroundColor
      === "rgba(0, 0, 0, 0.33)");
  assert.equal(await overlay.evaluate(element => !!element.closest("[data-deziro-theme]")), false);
  assert.equal(await mainWindowStylesLoaded(), false, "Imported-theme region select must omit history layout");
  await page.keyboard.press("Escape");
  await page.waitForFunction(() => window.__dezirclipSmokeRegion.park.length === 1);
  assert.deepEqual(await page.evaluate(() => window.__dezirclipSmokeRegion.crop), []);
  console.log("Verified region selection across all built-in themes and the custom CSS compatibility route");

  const mainControlsURL = new URL(server.resolvedUrls.local[0]);
  mainControlsURL.searchParams.set("main-controls", "1");
  const delayedSettingsURL = new URL(mainControlsURL);
  delayedSettingsURL.searchParams.set("settings-attach-race", "1");
  const legacyNoticesAsset = "**/assets/legacy-notifications-*.css";
  const legacyNoticesLink = page.locator('link[rel="stylesheet"][href*="/legacy-notifications-"]');
  await page.goto(delayedSettingsURL.href);
  await page.waitForFunction(() => window.__dezirclipSmokeSettingsAttachPending() > 0, undefined, { timeout: 5000 });
  await page.waitForFunction(() => window.__dezirclipSmokeDispatch("toast", "common_error") > 0);
  await page.locator(".deziro-toast").waitFor();
  assert.equal(await legacyNoticesLink.count(), 0, "Tauri notices before settings are ready should use the built-in boot theme");
  await page.evaluate(() => {
    window.__dezirclipSmokePublishControls({ "app.capture_files": "false" });
    window.__dezirclipSmokeReleaseSettingsAttach();
  });
  await settings.click({ timeout: 5000 });
  await page.getByRole("button", { name: "Clipboard", exact: true }).click({ timeout: 5000 });
  await page.getByRole("checkbox", { name: "Capture file copies", exact: true })
    .and(page.locator("input:not(:checked)")).waitFor({ state: "attached", timeout: 5000 });
  console.log("Verified a settings change during listener attachment appears in the startup snapshot");

  await page.goto(mainControlsURL.href);
  await settings.click({ timeout: 5000 });
  await page.getByRole("button", { name: "Clipboard", exact: true }).click();
  const controls = [
    ["Persistent Storage", "app.persistent", "false", true],
    ["Merge Duplicates", "app.deduplicate", "false", true],
    ["Capture file copies", "app.capture_files", "false", true],
    ["Capture formatted text", "app.capture_rich_text", "true", false],
  ];
  const clipboardControl = label => page.getByRole("checkbox", { name: label, exact: true });
  await clipboardControl("Persistent Storage").waitFor({ state: "attached", timeout: 5000 });
  await page.evaluate(values => window.__dezirclipSmokePublishControls(Object.fromEntries(values)), controls.map(([, key, value]) => [key, value]));
  for (const [label, , expected] of controls) {
    const state = expected === "true" ? ":checked" : ":not(:checked)";
    await clipboardControl(label).and(page.locator(`input${state}`)).waitFor({ state: "attached", timeout: 5000 });
  }
  assert.deepEqual(await page.evaluate(() => window.__dezirclipSmokeControlWrites), []);
  const clickControl = label => page.locator("label.switch").filter({ has: clipboardControl(label) }).click({ timeout: 5000 });
  for (const [label] of controls) await clickControl(label);
  await page.locator("header").getByRole("button", { name: "Close", exact: true }).click();
  await settings.click({ timeout: 5000 });
  await general.click({ timeout: 5000 });
  await clipboardControl("Arrow Key Selection").waitFor({ state: "attached", timeout: 5000 });
  assert.equal(await page.evaluate(() => window.__dezirclipSmokePreviewPreferenceListeners()), 1,
    "The main window and its keyboard preview setting must share one preferences subscription");
  await clickControl("Arrow Key Selection");
  const volume = page.getByRole("slider", { name: "Sound Volume", exact: true });
  await volume.press("End");
  await page.waitForFunction(() => typeof window.__dezirclipSmokeFinishVolume === "function");
  const reads = await page.evaluate(() => window.__dezirclipSmokeControlReads);
  await page.evaluate(() => window.__dezirclipSmokePublishControls({ "app.sound_volume": "30", "app.deduplicate": "false" }));
  await page.waitForFunction(count => window.__dezirclipSmokeControlReads > count, reads);
  await page.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))));
  assert.equal(await volume.inputValue(), "100", "A Host refresh must keep the volume draft while it is being saved");
  await page.evaluate(() => window.__dezirclipSmokeFinishVolume());
  assert.deepEqual(await page.evaluate(() => window.__dezirclipSmokeControlWrites), [
    ...controls.map(([, key, , value]) => ({ key, value: String(value) })),
    { key: "app.arrow_key_selection", value: "false" },
    { key: "app.sound_volume", value: "100" },
  ]);
  console.log("Verified Host settings refresh does not write back, explicit controls save once, and a pending volume draft survives a refresh");

  await page.getByRole("button", { name: "Tools", exact: true }).click({ timeout: 5000 });
  await checkGlassActions(".settings-capture-actions button");
  await checkGlassActions(".tools-engine-status-actions button");
  const toolToggles = [
    ["Screenshot", "app.screenshot_enabled"], ["Quick Paste", "app.quick_paste_enabled"],
    ["OCR Text Recognition", "app.ocr_enabled"],
  ];
  const waitForSwitch = (label, checked) => clipboardControl(label)
    .and(page.locator(checked ? "input:checked" : "input:not(:checked)")).waitFor({ state: "attached", timeout: 5000 });
  for (const [label] of toolToggles) await waitForSwitch(label, true);
  const writesBeforeTools = await page.evaluate(() => window.__dezirclipSmokeControlWrites.length);
  await page.evaluate(keys => window.__dezirclipSmokePublishControls(Object.fromEntries(keys.map(key => [key, "false"]))),
    toolToggles.map(([, key]) => key));
  for (const [label] of toolToggles) await waitForSwitch(label, false);
  assert.equal(await page.evaluate(() => window.__dezirclipSmokeControlWrites.length), writesBeforeTools);
  await page.evaluate(() => window.__dezirclipSmokePublishControls({
    "app.screenshot_hotkey": "", "app.screenshot_full_hotkey": "Alt+F8", "app.quick_paste_hotkey": "Alt+F9",
  }));
  await clickControl("Screenshot");
  await clickControl("Quick Paste");
  await waitForSwitch("Screenshot", true);
  await waitForSwitch("Quick Paste", true);
  const shortcut = label => page.locator(".hotkey-recorder").filter({ has: page.getByText(label, { exact: true }) });
  await shortcut("Screenshot Hotkey").getByText("Not Set", { exact: true }).waitFor({ timeout: 5000 });
  await shortcut("Full Screen Capture Hotkey").getByText("F8", { exact: true }).waitFor({ timeout: 5000 });
  await shortcut("Quick Paste Hotkey").getByText("F9", { exact: true }).waitFor({ timeout: 5000 });
  await page.evaluate(() => { window.__dezirclipSmokeRejectOcr = true; });
  await clickControl("OCR Text Recognition");
  await page.getByText("Could not save settings.", { exact: true }).waitFor({ timeout: 5000 });
  await waitForSwitch("OCR Text Recognition", false);
  assert.deepEqual(await page.evaluate(start => window.__dezirclipSmokeControlWrites.slice(start), writesBeforeTools),
    toolToggles.map(([, key]) => ({ key, value: "true" })));
  console.log("Verified live capture preferences, an unset shortcut, and OCR rollback in Tools");
  const screenshotRecorder = shortcut("Screenshot Hotkey").getByRole("button", { name: "Screenshot Hotkey", exact: true });
  assert.equal(await screenshotRecorder.locator(".deziro-keycap--unset").count(), 1);
  const shortcutPaint = await screenshotRecorder.locator(".deziro-keycap").evaluate(cap => {
    const read = () => {
      const style = getComputedStyle(cap);
      return [style.backgroundColor, style.color, style.borderRadius, style.fontFamily];
    };
    const before = read();
    document.body.classList.remove("theme-liquid-glass");
    document.body.style.setProperty("--lg-key-cap-bg", "red");
    document.body.style.setProperty("--font-main", "serif");
    const after = read();
    document.body.classList.add("theme-liquid-glass");
    document.body.style.removeProperty("--lg-key-cap-bg");
    document.body.style.removeProperty("--font-main");
    return { before, after };
  });
  assert.deepEqual(shortcutPaint.before, shortcutPaint.after);
  await screenshotRecorder.press("Space");
  await screenshotRecorder.and(page.locator('[data-recording][aria-busy="false"]')).waitFor();
  assert.equal(await screenshotRecorder.evaluate(element => document.activeElement === element), true);
  const darkRecording = await screenshotRecorder.locator(".deziro-keycap").evaluate(cap => {
    const view = cap.closest(".settings-view");
    const { settingsTheme, settingsMode } = view.dataset;
    const transition = cap.style.transition;
    try {
      cap.style.transition = "none";
      view.dataset.settingsMode = "dark";
      return ["mica", "acrylic"].map(theme => {
        view.dataset.settingsTheme = theme;
        const paint = getComputedStyle(cap);
        return [paint.backgroundColor, paint.borderTopColor];
      });
    } finally {
      Object.assign(view.dataset, { settingsTheme, settingsMode });
      cap.style.transition = transition;
    }
  });
  for (const paint of darkRecording) {
    assert.deepEqual(paint, ["rgba(255, 255, 255, 0.12)", "rgba(255, 255, 255, 0.2)"]);
  }
  await screenshotRecorder.press("Escape");
  await screenshotRecorder.and(page.locator('[aria-pressed="false"]')).waitFor();
  await page.getByRole("button", { name: "Clipboard", exact: true }).click();
  const removeBinding = page.getByRole("button", { name: "Delete Ctrl+Alt+K", exact: true });
  assert.ok(await removeBinding.evaluate(button => button.matches(".deziro-shortcut-remove") &&
    button.offsetWidth === 24 && button.querySelector("svg").getAttribute("width") === "12"));
  const previousControlWrites = await page.evaluate(() => window.__dezirclipSmokeControlWrites.length);
  await removeBinding.press("Enter");
  await removeBinding.waitFor({ state: "detached" });
  await page.waitForFunction(start => window.__dezirclipSmokeControlWrites.length > start, previousControlWrites);
  assert.deepEqual(await page.evaluate(start => window.__dezirclipSmokeControlWrites.slice(start), previousControlWrites),
    [{ key: "app.hotkey", value: "Alt+C" }]);
  console.log("Verified local shortcut paint, keyboard recording and one authorized removal");

  const partialCatalogUrl = new URL(server.resolvedUrls.local[0]);
  partialCatalogUrl.searchParams.set("partial-application-catalog", "1");
  await page.goto(partialCatalogUrl.href);
  await settings.click();
  await defaultAppsGroup.click();
  const partialCatalogStatus = page.getByRole("status").filter({ hasText: "Could not read all available applications." });
  await partialCatalogStatus.waitFor();
  const imageApplication = page.getByRole("combobox", { name: "Image", exact: true });
  await imageApplication.press("ArrowDown");
  await page.getByRole("option", { name: /System Default.*System Viewer/i }).waitFor();
  await imageApplication.press("Escape");
  const retryCatalog = partialCatalogStatus.locator("..").getByRole("button", { name: "Retry", exact: true });
  await retryCatalog.click();
  await partialCatalogStatus.waitFor({ state: "detached" });
  await textApplication.fill("果园");
  await matchingApplication.waitFor();
  assert.equal(await page.evaluate(() => window.__dezirclipSmokeApplicationReads), 2);
  console.log("Verified the application catalog loads on demand, retains partial defaults and retries on request");

  const wideViewport = page.viewportSize();
  await page.setViewportSize({ width: 440, height: 720 });
  await page.goto(new URL(server.resolvedUrls.local[0]).href);
  await settings.click({ timeout: 5000 });
  const narrowLayout = page.locator(".settings-layout--stack");
  await narrowLayout.locator('.settings-group-slot .settings-group').first().waitFor();
  assert.equal(await narrowLayout.locator("xpath=..").getAttribute("data-settings-theme"), "liquid-glass");
  const navigationPaint = await narrowLayout.evaluate(scope => {
    const card = scope.querySelector(".settings-group-slot .settings-group");
    const heading = card.querySelector(".group-header");
    const paint = () => [getComputedStyle(card).backgroundColor, getComputedStyle(heading).backgroundColor];
    const before = paint();
    const oldProperties = ["--lg-settings-bg", "--lg-settings-header-bg"];
    const saved = oldProperties.map(property => document.body.style.getPropertyValue(property));
    oldProperties.forEach(property => document.body.style.setProperty(property, "red"));
    const after = paint();
    oldProperties.forEach((property, index) => document.body.style.setProperty(property, saved[index]));
    return { before, after };
  });
  assert.deepEqual(navigationPaint.before, ["rgba(30, 33, 42, 0.78)", "rgba(35, 38, 48, 0.5)"]);
  assert.deepEqual(navigationPaint.after, navigationPaint.before);
  const cardNames = ["General Settings", "Clipboard", "Privacy", "Appearance", "Default Applications", "Data Management", "Tools", "About"];
  const cards = cardNames.map(name => narrowLayout.getByRole("button", { name, exact: true }));
  await cards[0].focus();
  const panels = new Set();
  for (const card of cards) {
    assert.equal(await card.evaluate(element => document.activeElement === element), true);
    assert.equal(await card.getAttribute("aria-expanded"), "false");
    const id = await card.getAttribute("aria-controls");
    assert.ok(id && !panels.has(id));
    panels.add(id);
    const panel = narrowLayout.locator("[id=" + JSON.stringify(id) + "]");
    assert.equal(await panel.evaluate(element => element.hidden && element.inert && !element.childElementCount), true);
    await page.keyboard.press("Space");
    assert.equal(await card.getAttribute("aria-expanded"), "true");
    assert.equal(await panel.evaluate(element => !element.hidden && !element.inert && element.childElementCount > 0), true);
    if (await card.textContent() === "Data Management") {
      const exportButton = panel.getByRole("button", { name: "Export Clipboard History", exact: true });
      await exportButton.scrollIntoViewIfNeeded();
      assert.equal(await exportButton.evaluate(button => {
        const { x, y, width, height } = button.getBoundingClientRect();
        return button.contains(document.elementFromPoint(x + width / 2, y + height / 2));
      }), true, "the expanded group heading must not intercept its contents");
    }
    await page.keyboard.press("Enter");
    assert.equal(await card.getAttribute("aria-expanded"), "false");
    assert.equal(await card.evaluate(element => document.activeElement === element), true);
    await page.keyboard.press("Tab");
  }
  await narrowLayout.getByRole("button", { name: "Tools", exact: true }).press("Space");
  await page.setViewportSize(wideViewport);
  const splitLayout = page.locator(".settings-layout--split");
  await splitLayout.getByRole("button", { name: "Tools", exact: true }).click({ timeout: 5000 });
  const toolHeading = splitLayout.getByRole("heading", { name: "Tools", exact: true });
  const railWidth = await splitLayout.locator(".settings-rail").evaluate(rail => {
    rail.style.setProperty("--settings-rail-width", "100px");
    const width = getComputedStyle(rail).width;
    rail.style.removeProperty("--settings-rail-width");
    return width;
  });
  assert.equal(railWidth, "160px");
  await toolHeading.waitFor({ timeout: 5000 });
  assert.equal(await toolHeading.getByRole("button").count(), 0);
  assert.equal(await splitLayout.locator(".group-header button").count(), 0);
  console.log("Verified the eight settings disclosures, their keyboard order and fixed headings in the split layout");

  const privacyControlsURL = new URL(server.resolvedUrls.local[0]);
  privacyControlsURL.searchParams.set("privacy-controls", "1");
  await page.goto(privacyControlsURL.href);
  await settings.click({ timeout: 5000 });
  await page.getByRole("button", { name: "Privacy", exact: true }).click();
  const protection = clipboardControl("Privacy Protection");
  await protection.and(page.locator("input:not(:checked)")).waitFor({ state: "attached", timeout: 5000 });
  const detectionOptions = page.getByRole("button", { name: "Potentially sensitive categories", exact: true });
  await detectionOptions.click();
  const detectionGroup = page.getByRole("group", { name: "Potentially sensitive categories", exact: true });
  await detectionGroup.getByRole("checkbox").first().waitFor({ state: "attached", timeout: 5000 });
  const detectionKinds = detectionGroup.locator("input[type=checkbox]");
  assert.equal(await detectionKinds.count(), 5);
  assert.equal(await detectionGroup.locator("input:checked").count(), 0, "A saved empty policy should keep all kinds unchecked");
  assert.deepEqual(await page.evaluate(() => window.__dezirclipSmokePrivacyControlWrites), []);
  await detectionGroup.locator("label.switch").nth(0).click();
  await page.waitForFunction(() => typeof window.__dezirclipSmokeReleasePrivacyKinds === "function");
  await detectionGroup.locator("label.switch").nth(2).click();
  await page.evaluate(() => window.__dezirclipSmokeRefreshPrivacyControls());
  await page.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))));
  assert.equal(await detectionGroup.locator("input:checked").count(), 2);
  assert.equal(await page.evaluate(() => window.__dezirclipSmokePrivacyControlWrites.length), 1);
  await page.evaluate(() => window.__dezirclipSmokeReleasePrivacyKinds());
  await page.waitForFunction(() => window.__dezirclipSmokePrivacyControlWrites.length === 2);
  await clickControl("Privacy Protection");
  await page.waitForFunction(() => window.__dezirclipSmokePrivacyControlWrites.length === 3);
  assert.deepEqual(await page.evaluate(() => window.__dezirclipSmokePrivacyControlWrites), [
    { command: "set_privacy_protection_kinds", kinds: ["phone"], expectedHostInstanceId: "web-smoke" },
    { command: "set_privacy_protection_kinds", kinds: ["phone", "email"], expectedHostInstanceId: "web-smoke" },
    { command: "set_privacy_protection", enabled: true, expectedHostInstanceId: "web-smoke" },
  ]);
  console.log("Verified the saved empty privacy policy and ordered writes across a stale snapshot");

  for (const pinned of [false, true]) {
    const url = new URL("/compact-preview.html", server.resolvedUrls.local[0]);
    url.searchParams.set("window", "compact-preview");
    url.searchParams.set("instance", "41");
    if (pinned) url.searchParams.set("pinned", "1");
    else url.searchParams.set("floating-appearance-race", "1");
    await page.goto(url.toString());
    if (!pinned) {
      await page.waitForFunction(() => window.__dezirclipSmokeFloatingAppearancePending(), undefined, { timeout: 5000 });
      await page.evaluate(() => window.__dezirclipSmokeCommitFloatingTheme());
      await page.locator('.compact-preview-theme[data-deziro-theme="scifi"][data-mode="dark"]').waitFor({ state: "attached", timeout: 5000 });
      await page.evaluate(() => window.__dezirclipSmokeRegionTheme("macos", "light"));
      const scope = page.locator('.compact-preview-theme[data-deziro-theme="macos"][data-mode="light"]');
      await scope.waitFor({ state: "attached", timeout: 5000 });
      assert.match(await scope.evaluate(element => getComputedStyle(element).fontFamily), /SF Pro Text/);
      assert.match(await scope.evaluate(element => getComputedStyle(element).getPropertyValue("--font-mono")), /SF Mono/);
      await page.evaluate(() => window.__dezirclipSmokeChangeFloatingFont("Smoke Floating Font", "Smoke Floating Mono"));
      await page.waitForFunction(() => document.querySelector(".compact-preview-document")?.style.getPropertyValue("--floating-font-override").includes("Smoke Floating Font"),
        undefined, { timeout: 5000 });
      await page.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))));
      assert.equal(await scope.count(), 1,
        "A font refresh must keep the live theme even while the persisted theme is older");
      assert.match(await scope.evaluate(element => getComputedStyle(element).fontFamily), /Smoke Floating Font/);
      assert.match(await scope.evaluate(element => getComputedStyle(element).getPropertyValue("--font-mono")), /Smoke Floating Mono/);
      await page.evaluate(() => window.__dezirclipSmokeChangeFloatingFont(""));
      await page.waitForFunction(() => {
        const preview = document.querySelector('.compact-preview-theme[data-deziro-theme="macos"][data-mode="light"]');
        if (!preview) return false;
        const style = getComputedStyle(preview);
        return style.fontFamily.includes("SF Pro Text") && style.getPropertyValue("--font-mono").includes("SF Mono");
      }, undefined, { timeout: 5000 });
      console.log("Verified floating appearance starts from the current theme and keeps it across a font refresh");
    }
    await page.waitForFunction(() => window.__dezirclipMountPreview(), undefined, { timeout: 5000 });
    const toolbar = page.getByRole("toolbar");
    const slider = toolbar.getByRole("slider");
    await slider.waitFor({ timeout: 5000 });
    await slider.press("End");
    await page.waitForFunction(() => window.__dezirclipSmokeOpacityWrites.at(-1) === "100");
    const zoom = toolbar.getByRole("group");
    await page.waitForFunction(() => window.__dezirclipPreviewCalls.some(call => call.event === "compact-preview-mounted" &&
      call.payload.imported === false && call.payload.instance === "41"));
    await page.waitForFunction(() => {
      const icon = document.querySelector(".popover-meta .meta-row img");
      return icon?.complete && icon.naturalWidth === 14 && icon.getBoundingClientRect().width === 14;
    }, undefined, { timeout: 5000 });
    const documentIsolation = await page.evaluate(() => ({
      html: document.documentElement.className,
      body: document.body.className,
      sheets: document.adoptedStyleSheets.length,
      mainStyles: Array.from(document.styleSheets).some(sheet =>
        Array.from(sheet.cssRules).some(rule => rule.selectorText?.includes(".history-virtual-row"))),
    }));
    assert.deepEqual(documentIsolation, {
      html: "", body: pinned ? "compact-preview pinned-preview" : "compact-preview", sheets: 0, mainStyles: false,
    });
    for (const mode of ["light", "dark"]) {
      await page.evaluate(mode => window.__dezirclipSmokeRegionTheme("cove", mode), mode);
      await page.locator('.compact-preview-theme[data-deziro-theme="cove"][data-mode="' + mode + '"]').waitFor();
      assert.deepEqual(await page.locator(".compact-preview-window").evaluate(el => {
        const style = getComputedStyle(el);
        return [style.borderRadius, style.getPropertyValue("--diffuse-radius").trim(), style.borderTopColor];
      }), ["16px", "16px", "rgba(0, 0, 0, 0)"]);
      const [wash, fallback, restored] = await page.locator(".compact-preview-window").evaluate(el => {
        const root = document.documentElement;
        const host = el.closest(".scoped-floating-document");
        const wasWindows11 = host.hasAttribute("data-windows11");
        host.toggleAttribute("data-windows11", true);
        const wash = getComputedStyle(el).backgroundImage;
        root.toggleAttribute("data-backdrop-unavailable", true);
        const fallback = getComputedStyle(el).backgroundColor;
        root.removeAttribute("data-backdrop-unavailable");
        const restored = getComputedStyle(el).backgroundImage;
        host.toggleAttribute("data-windows11", wasWindows11);
        return [wash, fallback, restored];
      });
      assert.match(wash, /linear-gradient\(126deg/);
      assert.equal(fallback, mode === "light" ? "rgb(230, 244, 245)" : "rgb(17, 44, 53)");
      assert.equal(restored, wash);
    }
    await page.evaluate(() => window.__dezirclipSmokeRegionTheme("macos", "light"));
    await page.locator('.compact-preview-theme[data-deziro-theme="macos"]').waitFor();
    assert.equal(await page.locator(".scoped-floating-document[data-diffuse]").count(), 0);
    if (!pinned) {
      for (const theme of ["mica", "acrylic", "macos", "liquid-glass", "retro", "scifi"]) {
        for (const mode of ["light", "dark"]) {
          await page.evaluate(([theme, mode]) => window.__dezirclipSmokeRegionTheme(theme, mode), [theme, mode]);
          await page.locator('.compact-preview-theme[data-deziro-theme="' + theme + '"][data-mode="' + mode + '"]').waitFor();
          const paint = await toolbar.evaluate(element => {
            const button = getComputedStyle(element.querySelector(".preview-toolbar-button"));
            return [button.borderTopWidth, button.borderTopLeftRadius,
              getComputedStyle(element).getPropertyValue("--preview-knob-radius").trim()];
          });
          assert.deepEqual(paint, [
            ["macos", "liquid-glass", "retro"].includes(theme) ? "2px" : "1px",
            theme === "scifi" ? "3px" : ["mica", "acrylic", "retro"].includes(theme) ? "6px" : "9px",
            theme === "retro" ? "0px" : "50%",
          ], theme + " " + mode + " preview controls");
          assert.notEqual(await page.locator(".compact-preview-window").evaluate(el => getComputedStyle(el).backgroundImage), "none");
        }
      }
    }
    if (pinned) {
      await page.evaluate(() => window.__dezirclipSmokeDispatch("compact-preview-presented", { requestId: "preview-smoke" }));
      const title = toolbar.locator("[data-draggable]");
      assert.equal(await title.evaluate(element => getComputedStyle(element).cursor), "move");
      const handles = page.locator(".preview-resize-handle");
      const directions = ["North", "NorthEast", "East", "SouthEast", "South", "SouthWest", "West", "NorthWest"];
      assert.deepEqual(await handles.evaluateAll(elements => elements.map(handle => {
        const { cursor, pointerEvents, touchAction } = getComputedStyle(handle);
        return [cursor, pointerEvents, touchAction];
      })), ["n", "ne", "e", "se", "s", "sw", "w", "nw"].map(direction => [`${direction}-resize`, "auto", "none"]));
      assert.equal(await handles.first().evaluate(handle => handle.dispatchEvent(new PointerEvent("pointerdown", {
        button: 2, bubbles: true, cancelable: true,
      }))), true);
      assert.deepEqual(await handles.evaluateAll(elements => elements.map(handle => handle.dispatchEvent(new PointerEvent("pointerdown", {
        button: 0, bubbles: true, cancelable: true,
      })))), directions.map(() => false));
      const resizeCalls = () => page.evaluate(() => window.__dezirclipPreviewCalls
        .filter(call => call.command === "plugin:window|start_resize_dragging").map(call => [call.label, call.value]));
      await page.waitForFunction(count => window.__dezirclipPreviewCalls.filter(call =>
        call.command === "plugin:window|start_resize_dragging").length >= count, directions.length);
      assert.deepEqual(await resizeCalls(), directions.map(direction => ["pinned-preview-01234567-89ab-cdef-0123-456789abcdef", direction]));
      await page.evaluate(() => window.__dezirclipSmokeRegionTheme("liquid-glass", "light"));
      await page.locator('.compact-preview-theme[data-deziro-theme="liquid-glass"][data-mode="light"]').waitFor();
      assert.deepEqual(await toolbar.locator(".preview-toolbar-button").evaluateAll(buttons =>
        buttons.map(button => getComputedStyle(button).borderRadius)), Array(5).fill("9px"));
      const actual = zoom.getByRole("button", { name: "Actual size (100%)" });
      await actual.press("Enter");
      assert.equal(await zoom.getByRole("status").textContent(), "100%");
      await zoom.getByRole("button", { name: "Zoom in" }).press("Space");
      assert.equal(await zoom.getByRole("status").textContent(), "125%");
      await zoom.getByRole("button", { name: "Fit to window" }).click();
      assert.equal(await zoom.getByRole("status").textContent(), "Fit");
      await toolbar.getByRole("button", { name: "Close preview" }).press("Enter");
      await page.waitForFunction(() => window.__dezirclipPreviewCalls.some(call => call.command === "plugin:window|close"));
    } else {
      assert.equal(await page.locator(".preview-resize-handle").count(), 0);
      assert.equal(await zoom.count(), 0);
      const pin = toolbar.getByRole("button", { name: "Pin this preview" });
      await pin.press("Enter");
      assert.ok(await pin.isDisabled());
      await page.waitForFunction(() => window.__dezirclipPreviewCalls.some(call =>
        call.event === "compact-preview-pin" && call.payload.requestId === "preview-smoke"));
    }
  }
  const plainPreview = new URL("/compact-preview.html?window=compact-preview&plain-preview=1", server.resolvedUrls.local[0]);
  await page.goto(plainPreview.href);
  await page.waitForFunction(() => window.__dezirclipMountPreview(), undefined, { timeout: 5000 });
  const plainPreviewText = page.locator(".preview-text");
  await plainPreviewText.waitFor();
  assert.deepEqual(await plainPreviewText.evaluate(node => [node.textContent, node.childElementCount, getComputedStyle(node).whiteSpace]),
    ["Plain preview <b>literal</b>\nSecond line", 0, "pre-wrap"]);
  const importedPreview = new URL("/index.html?window=compact-preview&custom-preview=1", server.resolvedUrls.local[0]);
  await page.goto(importedPreview.href);
  await page.waitForFunction(() => window.__dezirclipMountPreview(), undefined, { timeout: 5000 });
  await page.waitForFunction(() => document.body.classList.contains("theme-custom"));
  assert.equal(await page.locator(".compact-preview-window").evaluate(el => getComputedStyle(el).backgroundColor), "rgb(32, 54, 76)");
  assert.deepEqual(await legacyWindowStyleMarkers(), [".preview-resize-handles", ".compact-popover-portal"]);
  assert.equal(await page.locator(".preview-toolbar").evaluate(el => getComputedStyle(el).display), "flex");
  assert.equal(await mainWindowStylesLoaded(), false, "Imported-theme preview must omit history layout");
  assert.deepEqual(await page.locator(".compact-preview-window").evaluate(panel => {
    const style = getComputedStyle(panel);
    return [style.borderTopWidth, style.padding, getComputedStyle(panel.querySelector(".popover-content")).fontSize];
  }), ["1px", "12px", "13px"]);
  // Refresh the still-visible CSS window before the host opens the scoped document.
  for (const [name, radius] of [["macos", "12px"], ["liquid-glass", "14px"], ["scifi", "3px"]]) {
    await page.evaluate(theme => window.__dezirclipSmokeRegionTheme(theme, "dark"), name);
    await page.waitForFunction(theme => document.documentElement.dataset.deziroPresetSemantic === theme, name);
    assert.equal(await page.locator(".compact-preview-window").evaluate(el => getComputedStyle(el).borderRadius), radius);
  }
  await page.evaluate(() => window.__dezirclipSmokeRegionTheme("custom:smoke-preview", "light"));
  await page.waitForFunction(() => document.body.classList.contains("theme-custom"));
  assert.equal(await page.locator(".compact-preview-window").evaluate(el => getComputedStyle(el).backgroundColor), "rgb(32, 54, 76)");
  importedPreview.searchParams.set("use-theme-link", "1");
  await page.goto(importedPreview.href);
  await page.waitForFunction(() => window.__dezirclipMountPreview(), undefined, { timeout: 5000 });
  await page.waitForFunction(() => {
    const preview = document.querySelector(".compact-preview-window");
    const link = document.querySelector('link[data-dezirclip-theme="custom"]');
    return preview && link?.sheet && getComputedStyle(preview).backgroundColor === "rgb(32, 54, 76)";
  }, undefined, { timeout: 5000 });
  assert.deepEqual(await legacyWindowStyleMarkers(), [".preview-resize-handles", ".compact-popover-portal"]);
  assert.equal(await mainWindowStylesLoaded(), false);
  console.log("Verified isolated hover and pinned preview controls, resize directions, plain text and imported CSS");

  const shellUrl = new URL(server.resolvedUrls.local[0]);
  const mainRoot = page.locator("#root");
  shellUrl.searchParams.set("main-shell", "windows-mica");
  shellUrl.searchParams.set("hold-shell-settings", "1");
  await page.goto(shellUrl.href, { waitUntil: "domcontentloaded" });
  await page.waitForFunction(() => typeof window.__dezirclipSmokeReleaseShellSettings === "function");
  await page.locator('body[data-dezirclip-shell="mica"].dark-mode').waitFor();
  assert.deepEqual(await mainRoot.evaluate(root => {
    const style = getComputedStyle(root);
    return [style.backgroundColor, style.borderTopLeftRadius];
  }), ["rgba(20, 20, 20, 0.65)", "8px"]);
  await page.evaluate(() => window.__dezirclipSmokeReleaseShellSettings());
  shellUrl.searchParams.delete("hold-shell-settings");
  await page.locator('body[data-dezirclip-shell="mica"].windows-11').waitFor();
  await page.waitForFunction(() => getComputedStyle(document.querySelector("#root")).backgroundColor === "rgba(20, 20, 20, 0.16)");
  await page.evaluate(() => document.body.style.setProperty("--surface-shell-root-bg", "rgb(255, 0, 0)"));
  const micaAppearance = await mainRoot.evaluate(root => {
    const palette = getComputedStyle(document.documentElement);
    const paint = getComputedStyle(root);
    return [palette.getPropertyValue("--dc-surface-window").trim(), palette.getPropertyValue("--dc-accent").trim(),
      paint.color, paint.fontFamily, paint.backgroundColor, paint.borderRadius, paint.backdropFilter];
  });
  assert.deepEqual(micaAppearance.slice(0, 3), ["#181a20", "#5c91ef", "rgb(246, 247, 251)"]);
  assert.match(micaAppearance[3], /Segoe UI/);
  assert.deepEqual(micaAppearance.slice(4), ["rgba(20, 20, 20, 0.16)", "8px", "none"]);

  shellUrl.searchParams.set("main-shell", "wallpaper");
  shellUrl.searchParams.set("shell-borderless", "1");
  shellUrl.searchParams.set("update-theme", "cove");
  await page.goto(shellUrl.href);
  await page.locator('body[data-dezirclip-shell="blur"].has-custom-bg').waitFor();
  const diffuse = await mainRoot.evaluate(root => {
    const style = getComputedStyle(root);
    const artwork = getComputedStyle(document.body, "::before");
    return [style.borderRadius, style.backdropFilter, style.backgroundImage, artwork.clipPath, artwork.backgroundImage];
  });
  assert.equal(diffuse[0], "16px");
  assert.equal(diffuse[1], "blur(15px) saturate(1.06)");
  assert.match(diffuse[2], /linear-gradient\(126deg/);
  assert.match(diffuse[3], /round 16px/);
  assert.match(diffuse[4], /url\("blob:/);
  shellUrl.searchParams.delete("update-theme");
  await page.goto(shellUrl.href);
  await page.locator('body[data-dezirclip-shell="liquid-glass"].has-custom-bg.hide-app-border.linux').waitFor();
  assert.deepEqual(await mainRoot.evaluate(root => [document.documentElement, document.body, root].map(node =>
    getComputedStyle(node).borderRadius)), ["14px", "14px", "14px"]);
  await page.evaluate(() => document.body.style.setProperty("--glass-shell-bg", "rgb(255, 0, 0)"));
  const wallpaper = await mainRoot.evaluate(root => ({
    image: getComputedStyle(root).backgroundImage,
    blur: getComputedStyle(root).backdropFilter,
    behind: getComputedStyle(document.body, "::before").content,
  }));
  assert.match(wallpaper.image, /linear-gradient\(rgba\(25, 28, 38, 0\.4\), rgba\(25, 28, 38, 0\.4\)\), url\("blob:/);
  assert.deepEqual([wallpaper.blur, wallpaper.behind], ["none", "none"]);

  const scrollbarPaint = await page.evaluate(() => {
    const scroller = document.createElement("div");
    scroller.style.cssText = "position:fixed; width:40px; height:20px; overflow:scroll;";
    const content = document.createElement("div");
    content.style.height = "60px";
    scroller.append(content);
    document.body.append(scroller);
    const read = () => {
      const scrollerStyle = getComputedStyle(scroller);
      const bar = getComputedStyle(scroller, "::-webkit-scrollbar");
      const thumb = getComputedStyle(scroller, "::-webkit-scrollbar-thumb");
      return [scrollerStyle.scrollbarWidth, scrollerStyle.scrollbarColor, bar.width, bar.height,
        thumb.backgroundColor, thumb.borderRadius, thumb.borderTopWidth, thumb.backgroundClip];
    };
    try {
      return read();
    } finally {
      scroller.remove();
    }
  });
  assert.deepEqual(scrollbarPaint, ["thin", "rgb(161, 161, 166) rgba(0, 0, 0, 0)", "8px", "8px",
    "rgba(120, 120, 128, 0.2)", "999px", "2px", "content-box"]);
  shellUrl.searchParams.delete("shell-borderless");

  shellUrl.searchParams.set("main-shell", "custom");
  shellUrl.searchParams.set("use-theme-link", "1");
  shellUrl.searchParams.set("tag-library", "1");
  const compatibilityAsset = "**/assets/legacy-history-*.css";
  let releaseCompatibility;
  await page.route(compatibilityAsset, async route => {
    await new Promise(resolve => { releaseCompatibility = resolve; });
    await route.continue();
  });
  await page.goto(shellUrl.href, { waitUntil: "domcontentloaded" });
  const fallbackCard = page.locator(".list-view .deziro-item-card[data-test-clipboard-item]").first();
  try {
    await fallbackCard.waitFor({ timeout: 5000 });
    assert.equal(await legacyHistoryStylesLoaded(), false);
    assert.equal(await fallbackCard.evaluate(card => getComputedStyle(card).display), "flex");
    assert.equal(typeof releaseCompatibility, "function");
  } finally {
    releaseCompatibility?.();
  }
  await page.locator(".list-view .history-item[data-test-clipboard-item]").first().waitFor({ timeout: 5000 });
  await page.unroute(compatibilityAsset);
  assert.equal(await legacyHistoryStylesLoaded(), true, "Imported history must load compatibility styles");
  await page.waitForFunction(() => document.body.classList.contains("theme-custom") &&
    getComputedStyle(document.querySelector("#root")).backgroundColor === "rgb(26, 40, 61)");
  assert.equal(await page.locator("html[data-deziro-preset-semantic]").count(), 0);
  assert.equal(await page.locator("body[data-dezirclip-shell]").count(), 0);
  assert.equal(await mainRoot.evaluate(root => getComputedStyle(root).borderTopLeftRadius), "18px");
  assert.equal(await page.locator(".dezirclip-header-theme").count(), 0);
  assert.equal(await page.locator(".list-view[data-history-theme]").count(), 0);
  const customCard = page.locator("[data-test-clipboard-item]").first();
  assert.equal(await customCard.evaluate(card => getComputedStyle(card).backgroundColor), "rgb(71, 64, 57)");
  assert.equal(await customCard.locator(".content-preview").evaluate(content => getComputedStyle(content).letterSpacing), "1px");
  assert.equal(await page.locator("header").evaluate(header => getComputedStyle(header).backgroundColor), "rgb(43, 37, 58)");
  await searchBeforeTagPage.fill("wor");
  await earlySuggestion.waitFor();
  assert.deepEqual(await earlySuggestion.evaluate(option => [option.className, option.parentElement.className,
    getComputedStyle(option).backgroundColor]), ["dc-tag-filter-option", "dc-tag-filter-row", "rgb(39, 64, 81)"]);
  await earlySuggestion.click();
  assert.equal(await searchBeforeTagPage.inputValue(), "tag:work");
  assert.equal(await searchBeforeTagPage.evaluate(input => input === document.activeElement), true);
  await searchBeforeTagPage.fill("");
  await historyEdit.press("Enter", { timeout: 5000 });
  await editorInput.waitFor({ timeout: 5000 });
  assert.equal(await editorInput.inputValue(), "Pinned row for keyboard check");
  assert.equal(await editor.evaluate(dialog => dialog.matches(":modal.confirm-dialog") &&
    !dialog.closest("[data-deziro-theme]")), true);
  assert.ok(await editorInput.evaluate(() => {
    const imported = document.head.querySelector('link[data-dezirclip-theme="custom"]');
    const layout = document.head.querySelector('link[href*="/EntryEditDialog-"][rel="stylesheet"]');
    return imported && layout && Boolean(layout.compareDocumentPosition(imported) & Node.DOCUMENT_POSITION_FOLLOWING);
  }), "The imported stylesheet must keep precedence after opening the editor");
  await editorInput.press("Escape");
  await editor.waitFor({ state: "hidden", timeout: 5000 });
  await customCard.click({ button: "right", timeout: 5000 });
  await page.waitForFunction(() => {
    const menu = document.querySelector(".item-context-menu.deziro-legacy-menu[role=menu]");
    return menu && getComputedStyle(menu).backgroundColor === "rgb(47, 59, 71)";
  }, undefined, { timeout: 5000 });
  await historyMenu.locator('[data-choice="qrCode"]').press("Enter", { timeout: 5000 });
  await qrClose.waitFor({ timeout: 5000 });
  assert.ok(await qr.evaluate(dialog => dialog.matches(":modal.qr-dialog-overlay") && dialog.querySelector(".qr-dialog__btn")));
  await qr.locator(".qr-grid").click({ timeout: 5000 });
  await page.locator("dialog.qr-enlarged .qr-grid").click({ timeout: 5000 });
  await page.locator("dialog.qr-enlarged").waitFor({ state: "detached", timeout: 5000 });
  await page.mouse.click(3, 3);
  await qr.waitFor({ state: "hidden", timeout: 5000 });
  await settings.click({ timeout: 5000 });
  const customSettings = page.locator(".settings-layout");
  assert.equal(await customSettings.locator("xpath=..").getAttribute("data-settings-theme"), null);
  assert.equal(await customSettings.locator(".settings-group-slot .settings-group").first()
    .evaluate(card => getComputedStyle(card).backgroundColor), "rgb(41, 52, 63)");
  const themeLink = page.locator('head link[data-dezirclip-theme="custom"]');
  assert.equal(await themeLink.count(), 1);
  await page.getByRole("button", { name: "Data Management", exact: true }).click();
  await page.getByRole("button", { name: "Export Clipboard History", exact: true }).click();
  const importedBackup = page.getByRole("dialog", { name: "Export Clipboard History", exact: true });
  await page.waitForFunction(() => getComputedStyle(document.querySelector(".data-modal-content")).backgroundColor === "rgb(37, 57, 77)");
  assert.equal(await importedBackup.locator(".data-modal-content").evaluate(panel => getComputedStyle(panel).borderRadius), "19px");
  await page.keyboard.press("Escape");
  await importedBackup.waitFor({ state: "detached" });
  await page.getByRole("button", { name: "Clipboard", exact: true }).click();
  const importedKey = page.locator(".hotkey-recorder .key-cap").first();
  await importedKey.waitFor();
  assert.equal(await importedKey.evaluate(element => getComputedStyle(element).borderRadius), "13px");
  await page.locator("header").getByRole("button", { name: "Close", exact: true }).click();
  assert.equal(await characterStylesLoaded(), false);
  await page.getByTitle("Stickers", { exact: true }).click();
  const importedCharacters = page.locator(".emoji-panel");
  const importedCharacterSearch = importedCharacters.getByRole("searchbox");
  await importedCharacterSearch.waitFor();
  assert.deepEqual(await importedCharacterSearch.evaluate(field => {
    const wrapper = getComputedStyle(field.parentElement);
    return [field.classList.contains("search-input"), wrapper.marginTop, wrapper.paddingInline];
  }), [true, "0px", "0px"]);
  assert.equal(await importedCharacters.getAttribute("data-deziro-theme"), null);
  await page.waitForFunction(() => {
    const glyph = document.querySelector(".emoji-btn");
    return glyph && getComputedStyle(glyph).color === "rgb(111, 22, 77)";
  });
  assert.equal(await themeLink.count(), 1);
  await page.locator("header").getByRole("button", { name: "Close", exact: true }).click();
  const importedViewport = page.viewportSize();
  await page.setViewportSize({ width: 740, height: importedViewport.height });
  await tagManagerButton.click();
  const importedTag = page.locator(".tag-manager-rail").getByRole("button", { name: "work · 4", exact: true });
  await importedTag.waitFor();
  assert.equal(await page.locator(".tag-manager-theme").count(), 0);
  await page.waitForFunction(() => getComputedStyle(document.querySelector(".tag-manager-rail [aria-current]")).cursor === "crosshair");
  assert.equal(await sharedPanelStylesCount(), 1, "visiting both panels should load the shared controls once");
  await page.setViewportSize(importedViewport);
  console.log("Verified the product window shell, DWM tint, wallpaper and imported CSS compatibility");

  const publishNotices = () => page.evaluate(() => {
    const emit = window.__dezirclipSmokeDispatch;
    emit("toast", "common_error");
    emit("toast", "common_error");
    emit("dezirclip://progress", { id: "notice-running", message: "Synthetic export", progress: .38, status: "running" });
    emit("dezirclip://progress", { id: "notice-failed", message: "Export failed", progress: 0, status: "error" });
    emit("dezirclip://progress", { id: "notice-done", message: "Export finished", progress: 1, status: "done" });
  });
  assert.equal(await legacyNoticesLink.count(), 0, "Imported themes should wait for a notice to load compatibility styles");
  let releaseNoticesStyles;
  const noticeStylesGate = new Promise(resolve => { releaseNoticesStyles = resolve; });
  await page.route(legacyNoticesAsset, async route => {
    await noticeStylesGate;
    await route.continue();
  });
  const importedDismiss = page.getByTestId("progress-toast-notice-failed").getByRole("button", { name: "Close" });
  try {
    await publishNotices();
    await legacyNoticesLink.waitFor({ state: "attached" });
    await page.locator(".app-container > .deziro-toast-stack .deziro-toast").first().waitFor();
    await page.getByRole("progressbar", { name: "Synthetic export" }).waitFor();
    await importedDismiss.focus();
    await importedDismiss.evaluate(button => { button.dataset.noticeFocusMarker = "pending"; });
  } finally {
    releaseNoticesStyles();
  }
  const importedToast = page.locator(".toast-container > .toast-item").first();
  await importedToast.waitFor();
  assert.equal(await importedToast.evaluate(element => getComputedStyle(element).borderRadius), "19px");
  const importedProgress = page.getByTestId("progress-toast-notice-running");
  assert.equal(await importedProgress.evaluate(element => getComputedStyle(element).borderRadius), "21px");
  assert.equal(await importedDismiss.evaluate(button => button === document.activeElement && button.dataset.noticeFocusMarker === "pending"), true);
  await page.unroute(legacyNoticesAsset);

  shellUrl.searchParams.set("os", "wayland-no-data-control");
  await page.goto(shellUrl.href);
  await page.waitForFunction(() => document.body.classList.contains("theme-custom"));
  const importedClipboard = page.locator(".clipboard-import-bar .btn-icon");
  await importedClipboard.waitFor();
  assert.equal(await importedClipboard.evaluate(button => getComputedStyle(button).borderRadius), "17px");
  await page.evaluate(() => window.__dezirclipSmokePrivacySession(true));
  const importedPrivacy = page.locator(".privacy-status-banner");
  await importedPrivacy.waitFor();
  assert.equal(await importedPrivacy.evaluate(banner => getComputedStyle(banner).backgroundColor), "rgb(23, 45, 67)");
  assert.equal(await importedClipboard.count(), 0);
  shellUrl.searchParams.delete("os");

  shellUrl.searchParams.delete("use-theme-link");
  shellUrl.searchParams.set("main-shell", "wallpaper");
  await page.goto(shellUrl.href);
  const notifications = page.locator('[data-notification-theme="liquid-glass"]');
  await notifications.waitFor({ state: "attached" });
  await settings.focus();
  await publishNotices();
  const ordinary = notifications.locator(".deziro-toast");
  const running = notifications.getByRole("progressbar", { name: "Synthetic export" });
  const finished = notifications.getByRole("status").filter({ hasText: "Export finished" });
  const failed = notifications.getByTestId("progress-toast-notice-failed");
  await running.waitFor();
  assert.equal(await legacyNoticesLink.count(), 0, "Built-in notices should keep compatibility styles unloaded");
  assert.equal(await running.getAttribute("aria-valuenow"), "38");
  assert.equal(await ordinary.count(), 2);
  assert.equal(await settings.evaluate(button => button === document.activeElement), true);
  assert.equal(await failed.getByRole("alert").textContent(), "Export failed");
  const readPaint = () => ordinary.first().evaluate(element => {
    const paint = getComputedStyle(element);
    return [paint.color, paint.backgroundColor, paint.backdropFilter];
  });
  const normalPaint = await readPaint();
  await page.evaluate(() => {
    for (const element of [document.body, document.documentElement]) {
      element.classList.remove("theme-liquid-glass");
      element.style.setProperty("--surface-dialog-bg", "#ff0000");
      element.style.setProperty("--text-primary", "#ff0000");
    }
  });
  assert.deepEqual(await readPaint(), normalPaint);
  await finished.waitFor({ state: "detached", timeout: 5000 });
  assert.equal(await failed.isVisible(), true);
  await failed.getByRole("button", { name: "Close" }).press("Enter");
  await failed.waitFor({ state: "detached" });
  await ordinary.first().waitFor({ state: "detached", timeout: 5000 });
  assert.equal(await running.isVisible(), true);
  console.log("Verified separate notice lifetimes, progress updates, focus, scoped paint, and imported notification CSS");

  const themeFilesURL = new URL(server.resolvedUrls.local[0]);
  themeFilesURL.searchParams.set("appearance-files", "1");
  await page.goto(themeFilesURL.href);
  await settings.click();
  await page.getByRole("button", { name: "Appearance", exact: true }).click();
  const themeManager = page.getByRole("region", { name: "Visual Theme" });
  const builtins = themeManager.getByRole("group", { name: "Built-in themes" });
  const importTheme = themeManager.getByRole("button", { name: "Import theme" });
  await importTheme.waitFor();
  assert.equal(await legacyHistoryStylesLoaded(), false);
  assert.equal(await builtins.getByRole("button", { pressed: true }).count(), 1);
  assert.equal(await builtins.locator(".deziro-button").count(), desktopThemes.length);
  for (const { id } of themeCatalog.nativeThemes) {
    const choice = builtins.getByRole("button").nth(desktopThemes.indexOf(id));
    await choice.click();
    await page.waitForFunction(value => window.__dezirclipSmokeAppearanceFiles.theme === value, id);
    await themeManager.getByText(/Use MyGo Native/).waitFor();
    assert.equal(await choice.getAttribute("aria-pressed"), "true");
    const builtInDocument = JSON.parse(readFileSync(new URL(`../../design/themes/${id}.theme.json`, import.meta.url), "utf8"));
    const blur = builtInDocument.native.material === "blur";
    await page.waitForFunction(({ paint, property }) => document.body.classList.contains("theme-recipe") &&
      document.body.style.getPropertyValue(property) === paint, {
        paint: builtInDocument.recipe.modes.dark.tokens.background,
        property: blur ? "--diffuse-tint" : "--main-window-fill",
      });
    assert.equal(await page.evaluate(() => document.body.dataset.dezirclipShell === "blur"), blur);
    assert.equal(await page.evaluate(() => !!document.body.style.getPropertyValue("--diffuse-radius")), blur);
    assert.equal(await legacyHistoryStylesLoaded(), false);
  }
  assert.deepEqual(await page.evaluate(() => window.__dezirclipSmokeAppearanceFiles.calls),
    themeCatalog.nativeThemes.map(({ id }) => ({ action: "save", key: "app.theme", value: id })));
  console.log("Verified native themes are selectable and save independently in the portable renderer");
  await page.reload();
  await settings.click();
  await page.getByRole("button", { name: "Appearance", exact: true }).click();
  await importTheme.waitFor();
  await page.evaluate(() => { window.__dezirclipSmokeAppearanceFiles.hideOnPick = true; });
  await importTheme.press("Enter");
  await page.waitForFunction(() => window.__dezirclipSmokeAppearanceFiles.revealInvalidations > 0);
  await page.waitForFunction(() => !window.__dezirclipSmokeAppearanceFiles.pickerOpen &&
    document.querySelector(".theme-manager").getAttribute("aria-busy") === "false");
  assert.deepEqual(await page.evaluate(() => window.__dezirclipSmokeAppearanceFiles.calls), []);
  assert.deepEqual(await page.evaluate(() => window.__dezirclipSmokeAppearanceFiles.inspections), []);
  await page.reload();
  await settings.click();
  await page.getByRole("button", { name: "Appearance", exact: true }).click();
  await page.evaluate(() => { window.__dezirclipSmokeAppearanceFiles.rejectImport = true; });
  await importTheme.press("Enter");
  await themeManager.getByRole("alert").filter({ hasText: "Fixture theme rejected" }).waitFor();
  await page.evaluate(() => { window.__dezirclipSmokeAppearanceFiles.rejectImport = false; });
  await importTheme.press("Space");
  await page.waitForFunction(() => typeof window.__dezirclipSmokeAppearanceFiles.importPending === "function");
  assert.equal(await themeManager.getAttribute("aria-busy"), "true");
  assert.equal(await builtins.getByRole("button").count(), desktopThemes.length);
  assert.equal(await builtins.locator("button:enabled").count(), 0);
  await page.evaluate(() => window.__dezirclipSmokeAppearanceFiles.importPending());
  const importedChoice = themeManager.getByRole("group", { name: "Imported themes" }).getByRole("button", { name: "Orchard Paper" });
  await importedChoice.waitFor();
  await themeManager.getByRole("status").filter({ hasText: "Theme imported" }).waitFor();
  assert.equal(await importedChoice.getAttribute("aria-pressed"), "true");
  await page.locator(".list-view .history-item").first().waitFor({ state: "attached", timeout: 5000 });
  assert.equal(await legacyHistoryStylesLoaded(), true);
  await page.waitForFunction(() => document.body.classList.contains("theme-custom") &&
    getComputedStyle(document.querySelector(".theme-manager-heading button")).borderRadius === "17px");
  await themeManager.getByRole("button", { name: "Export theme" }).press("Enter");
  await themeManager.getByRole("status").filter({ hasText: "Theme exported" }).waitFor();
  await themeManager.getByRole("button", { name: "Delete theme" }).press("Enter");
  await importedChoice.waitFor({ state: "detached" });
  await page.waitForFunction(() => window.__dezirclipSmokeAppearanceFiles.theme === "mica");
  await page.locator(".list-view .deziro-item-card").first().waitFor({ state: "attached", timeout: 5000 });
  assert.equal(await builtins.getByRole("button", { name: "Mica", exact: true }).getAttribute("aria-pressed"), "true");
  const background = page.locator(".settings-background");
  await background.getByRole("button", { name: "Choose Background" }).press("Enter");
  await background.getByText("wallpaper.png", { exact: true }).waitFor();
  await background.getByRole("button", { name: "Clear Background" }).press("Space");
  await background.getByText("wallpaper.png", { exact: true }).waitFor({ state: "detached" });
  assert.deepEqual(await page.evaluate(() => window.__dezirclipSmokeAppearanceFiles.calls), [
    { action: "import", path: "/fixture/orchard-paper.json" },
    { action: "import", path: "/fixture/orchard-paper.json" },
    { action: "save", key: "app.theme", value: "custom:orchard-paper" },
    { action: "export_custom_theme", id: "orchard-paper", path: "/fixture/exported-orchard-paper.json" },
    { action: "delete_custom_theme", id: "orchard-paper" },
    { action: "save", key: "app.theme", value: "mica" },
    { action: "save", key: "app.custom_background", value: "/fixture/wallpaper.png" },
    { action: "save", key: "app.custom_background", value: "" },
  ]);
  assert.ok(await page.evaluate(() => window.__dezirclipSmokeAppearanceFiles.revealInvalidations >= 3));
  console.log("Verified theme and background pickers preserve their action on focus loss and retire it on window hide");

  themeFilesURL.searchParams.set("portable-theme-file", "1");
  await page.goto(themeFilesURL.href);
  await settings.click();
  await page.getByRole("button", { name: "Appearance", exact: true }).click();
  await importTheme.press("Enter");
  const portablePreview = page.getByRole("dialog", { name: "Orchard Paper" });
  await portablePreview.waitFor();
  const lightSample = portablePreview.getByText("Light preview", { exact: true });
  const darkSample = portablePreview.getByText("Dark preview", { exact: true });
  assert.equal(await lightSample.evaluate(node => getComputedStyle(node).backgroundColor), "rgb(255, 255, 255)");
  assert.equal(await darkSample.evaluate(node => getComputedStyle(node).backgroundColor), "rgb(23, 40, 59)");
  assert.equal(await legacyHistoryStylesLoaded(), false);
  await page.keyboard.press("Escape");
  await portablePreview.waitFor({ state: "detached" });
  assert.deepEqual(await page.evaluate(() => window.__dezirclipSmokeAppearanceFiles.calls), []);
  await importTheme.press("Space");
  await portablePreview.getByRole("button", { name: "Import theme" }).press("Enter");
  await page.waitForFunction(() => typeof window.__dezirclipSmokeAppearanceFiles.importPending === "function");
  await page.evaluate(() => window.__dezirclipSmokeAppearanceFiles.importPending());
  await importedChoice.waitFor();
  await page.waitForFunction(() => document.body.classList.contains("theme-recipe") &&
    document.body.style.getPropertyValue("--main-window-fill") === "#17283b");
  assert.equal(await page.locator("html[data-deziro-preset-semantic]").count(), 0);
  assert.equal(await legacyHistoryStylesLoaded(), false);
  assert.deepEqual(await page.evaluate(() => [
    JSON.parse(localStorage.getItem("dezirclip_custom_themes_v1")).length,
    JSON.parse(localStorage.getItem("dezirclip_portable_themes_v2")).map(theme => theme.id),
  ]), [0, ["orchard-paper"]]);
  await page.locator("header").getByRole("button", { name: "Close", exact: true }).click();
  await pinnedHistoryCard.press("Shift+F10");
  const readPortableMenuPaint = menu => menu.evaluate(popup => {
    const scope = popup.closest("[data-deziro-theme]");
    const paint = getComputedStyle(popup);
    return [scope?.getAttribute("data-deziro-theme"), paint.backgroundColor, paint.borderRadius];
  });
  const portableMenuPaint = ["orchard-palette", "rgb(23, 40, 59)", "9px"];
  assert.deepEqual(await readPortableMenuPaint(historyMenu), portableMenuPaint);
  for (const branch of ["Text transformations", "Privacy management"]) {
    await historyMenu.getByRole("menuitem", { name: branch, exact: true }).press("ArrowRight");
    const submenu = page.getByRole("menu", { name: branch, exact: true });
    assert.deepEqual(await readPortableMenuPaint(submenu), portableMenuPaint);
    await page.keyboard.press("Escape");
    await submenu.waitFor({ state: "detached" });
  }
  await page.keyboard.press("Escape");
  await historyMenu.waitFor({ state: "detached" });
  assert.equal(await pinnedHistoryCard.evaluate(card => card === document.activeElement), true);
  await publishNotices();
  const portableNotices = page.locator(".app-container[data-notification-theme]");
  const portableToast = portableNotices.locator(".deziro-toast").first();
  await portableToast.waitFor();
  assert.equal(await legacyNoticesLink.count(), 0, "A reviewed portable theme must keep legacy notification styles unloaded");
  assert.equal(await portableToast.evaluate(element => getComputedStyle(element).color), "rgb(255, 255, 255)");
  assert.equal(await portableNotices.evaluate(element =>
    getComputedStyle(element).getPropertyValue("--deziro-progress-accent").trim()), "#498abc");
  assert.equal(await pinnedHistoryCard.evaluate(card => card === document.activeElement), true);
  console.log("Verified portable theme notifications and paint in both levels of the history context menu");

  const lateCatalogURL = new URL(themeFilesURL.href);
  lateCatalogURL.searchParams.set("active-portable-theme", "1");
  lateCatalogURL.searchParams.set("late-portable-catalog", "1");
  await page.goto(lateCatalogURL.href);
  await settings.waitFor();
  await page.waitForFunction(() => document.body.classList.contains("theme-mica"));
  const portableSearch = page.locator("header [data-clipboard-search] input");
  assert.ok(await portableSearch.evaluate(input =>
    input.matches('.dezirclip-header-theme[data-deziro-theme="mica"] .deziro-search-input') &&
    !input.classList.contains("deziro-field-paint")));
  await publishNotices();
  await portableToast.waitFor();
  assert.ok(await page.evaluate(() => window.__dezirclipSmokePublishRecipe()) > 0);
  await page.waitForFunction(() => {
    const noticeScope = document.querySelector(".app-container[data-notification-theme]");
    return document.body.classList.contains("theme-recipe") && noticeScope &&
      getComputedStyle(noticeScope).getPropertyValue("--deziro-progress-accent").trim() === "#498abc";
  });
  await page.getByRole("progressbar", { name: "Synthetic export" }).waitFor();
  assert.equal(await legacyNoticesLink.count(), 0, "Notices must stay scoped while a selected theme's catalog is pending");
  await page.waitForFunction(() => document.querySelector("header [data-clipboard-search] input")
    ?.closest("[data-deziro-theme]")?.getAttribute("data-deziro-theme") === "orchard-palette");
  const readSearchPaint = input => {
    const paint = getComputedStyle(input);
    return [paint.backgroundColor, paint.color, paint.borderTopColor, paint.borderTopLeftRadius,
      paint.fontWeight, paint.lineHeight, input.getBoundingClientRect().height];
  };
  assert.deepEqual(await portableSearch.evaluate(readSearchPaint),
    ["rgb(31, 70, 56)", "rgb(224, 255, 207)", "rgb(123, 161, 137)", "13px", "500", "21px", 41]);
  await portableSearch.hover();
  assert.equal((await portableSearch.evaluate(readSearchPaint))[0], "rgb(49, 87, 74)");
  await page.mouse.move(0, 0);
  await portableSearch.focus();
  assert.deepEqual(await portableSearch.evaluate(input => {
    const paint = getComputedStyle(input);
    return [document.activeElement === input, input.getAttribute("aria-expanded"),
      paint.backgroundColor, paint.outlineColor, paint.outlineStyle];
  }), [true, "true", "rgb(31, 70, 56)", "rgb(172, 222, 241)", "solid"]);
  await portableSearch.press("Escape");
  assert.equal(await portableSearch.getAttribute("aria-expanded"), "false");
  assert.ok(await portableSearch.evaluate(input => document.activeElement === input));
  console.log("Verified the main search follows field paint and focus tokens after a late portable theme catalog");

  await settings.click();
  await page.getByRole("button", { name: "Appearance", exact: true }).click();
  await page.mouse.move(0, 0);
  const portableCombo = page.locator(".settings-view .deziro-combo-box__control").filter({ has: fontSelect });
  await portableCombo.waitFor({ timeout: 5000 });
  assert.deepEqual((await portableCombo.evaluate(readSearchPaint)).slice(0, 4),
    ["rgb(31, 70, 56)", "rgb(224, 255, 207)", "rgb(123, 161, 137)", "13px"]);
  await fontSelect.press("ArrowDown");
  await fontOptions.waitFor({ timeout: 5000 });
  assert.equal(await fontOptions.evaluate(list => list.closest("[data-deziro-theme]")?.dataset.deziroTheme), "orchard-palette");
  await fontSelect.press("Escape");
  await fontOptions.waitFor({ state: "detached", timeout: 5000 });
  assert.ok(await fontSelect.evaluate(input => input.ownerDocument.activeElement === input));
  console.log("Verified the settings font picker and its menu use the active portable recipe");

  for (const [pageName, windowLabel, pinned] of [
    ["quick-paste.html", "quick-paste", false],
    ["region-select.html", null, false],
    ["compact-preview.html", "compact-preview", false],
    ["compact-preview.html", "compact-preview", true],
  ]) {
    const portableWindow = new URL(pageName, server.resolvedUrls.local[0]);
    if (windowLabel) portableWindow.searchParams.set("window", windowLabel);
    if (pinned) portableWindow.searchParams.set("pinned", "true");
    if (pageName === "region-select.html") portableWindow.searchParams.set("instance", "41");
    portableWindow.searchParams.set("appearance-files", "1");
    portableWindow.searchParams.set("portable-theme-file", "1");
    portableWindow.searchParams.set("active-portable-theme", "1");
    for (const [mode, background] of [["light", "#ffffff"], ["dark", "#17283b"]]) {
      portableWindow.searchParams.set("update-mode", mode);
      await page.goto(portableWindow.href);
      const scope = page.locator(`[data-deziro-theme="orchard-palette"][data-mode="${mode}"]`).first();
      await scope.waitFor({ state: "attached" });
      if (pageName === "region-select.html") {
        await page.locator('[data-testid="region-select-overlay"][data-ready="true"]').waitFor();
      }
      assert.equal(await scope.evaluate(element => getComputedStyle(element).getPropertyValue("--deziro-background").trim()), background);
      assert.equal(await page.evaluate(() => document.body.classList.contains("theme-custom")), false);
      assert.equal(await legacyHistoryStylesLoaded(), false);
    }
  }
  console.log("Verified portable theme light and dark settings in Quick Paste, region selection, hover and pinned preview documents");

  await page.setViewportSize({ width: 380, height: 500 });
  const updateUrl = new URL(server.resolvedUrls.local[0]);
  // v0.2.0 desktop measurements. Reuse the existing theme/mode visits so
  // removing a theme sheet cannot silently revert these controls to Retro.
  const characterBorders = {
    retro: ["2px", "0px", "3px", "0px"],
    mica: ["1px", "6px", "1px", "10px"],
    acrylic: ["1px", "6px", "1px", "10px"],
    macos: ["2px", "9px", "1px", "10px"],
    "liquid-glass": ["2px", "9px", "1px", "10px"],
    scifi: ["1px", "2px", "1px", "3px"],
  };
  const checkStatusBadges = async () => {
    const badges = page.locator(".tools-engine-status-actions, .tools-path-status-actions");
    await badges.locator(".deziro-status-badge[data-positive]").filter({ hasText: "Windows.Media.Ocr" }).waitFor({ timeout: 5000 });
    await badges.locator(".deziro-status-badge:not([data-positive])").waitFor({ timeout: 5000 });
    const contrast = await badges.locator(".deziro-status-badge").evaluateAll(nodes => {
      // Composite the actual CSS paint over either extreme of a custom wallpaper.
      const ctx = document.createElement("canvas").getContext("2d", { willReadFrequently: true });
      const luminance = (paint, backdrop) => {
        for (const color of [backdrop, paint]) {
          ctx.fillStyle = color;
          ctx.fillRect(0, 0, 1, 1);
        }
        const [r, g, b] = Array.from(ctx.getImageData(0, 0, 1, 1).data, byte => {
          const v = byte / 255;
          return v <= .04045 ? v / 12.92 : ((v + .055) / 1.055) ** 2.4;
        });
        return .2126 * r + .7152 * g + .0722 * b;
      };
      return nodes.flatMap(node => {
        const style = getComputedStyle(node);
        const action = node.closest(".deziro-status-actions").querySelector("button");
        const positive = node.hasAttribute("data-positive");
        const role = positive ? "--deziro-status-positive-text" : "--deziro-status-neutral-text";
        if (!style.getPropertyValue(role).trim() || (action && style.borderRadius !== getComputedStyle(action).borderRadius)) {
          throw Error("Status badge lost its settings theme");
        }
        const text = luminance(style.color, "white");
        return ["white", "black"].map(backdrop => {
          const bg = luminance(style.backgroundColor, backdrop);
          return (Math.max(text, bg) + .05) / (Math.min(text, bg) + .05);
        });
      });
    });
    assert.ok(contrast.length >= 4 && Math.min(...contrast) >= 4.5, updateUrl.search + " status contrast " + contrast);
  };
  const checkConsoleFrame = async () => {
    await page.mouse.move(1, 1);
    const card = page.locator('.list-view .deziro-item-card[data-deziro-frame="chamfer"]').first();
    await card.waitFor({ timeout: 5000 });
    assert.deepEqual(await card.evaluate(node => {
      const header = document.querySelector("header[data-deziro-console]");
      const edge = getComputedStyle(node, "::before");
      return [header && getComputedStyle(header).backgroundImage.includes("linear-gradient("),
        edge.clipPath.startsWith("polygon("), edge.pointerEvents, getComputedStyle(node, "::after").backgroundColor];
    }), [true, true, "none", updateUrl.searchParams.get("update-mode") === "dark"
      ? "rgb(12, 28, 47)" : "rgb(249, 253, 255)"], updateUrl.search);
  };
  const openUpdateDialog = async (theme) => {
    await page.goto(updateUrl.href);
    if (theme) {
      if (theme === "scifi") await checkConsoleFrame();
      await page.getByTitle("Stickers", { exact: true }).click();
      await characterSearch.waitFor({ timeout: 5000 });
      const borders = await emoji.evaluate(panel => {
        const frame = node => {
          const style = getComputedStyle(node);
          return [style.borderTopWidth, style.borderTopLeftRadius];
        };
        return [...frame(panel.querySelector('[role="tab"][aria-selected="true"]')), ...frame(panel.querySelector("input"))];
      });
      assert.deepEqual(borders, characterBorders[theme], updateUrl.search);
      if (theme === "scifi") {
        const selected = emoji.getByRole("tab", { selected: true });
        assert.equal(await selected.evaluate(node => getComputedStyle(node).color),
          updateUrl.searchParams.get("update-mode") === "dark" ? "rgb(2, 23, 38)" : "rgb(255, 255, 255)");
      }
      await page.locator("header").getByRole("button", { name: "Close", exact: true }).click();
      // The lazily loaded picker CSS stays installed after the panel closes.
      if (theme === "scifi") await checkConsoleFrame();
      const offset = await page.locator("header [data-clipboard-search] input").evaluate(input => {
        const field = input.getBoundingClientRect();
        const icon = input.parentElement.querySelector(".deziro-search-icon").getBoundingClientRect();
        return Math.abs(icon.y + icon.height / 2 - field.y - field.height / 2);
      });
      assert.ok(offset <= 0.5, updateUrl.search + " search icon offset " + offset);
    }
    await settings.click();
    if (theme) {
      await page.getByRole("button", { name: "Tools", exact: true }).click();
      await checkStatusBadges();
    }
    await page.locator(".about-settings-group").getByRole("button", { name: "About", exact: true }).click();
    if (theme) {
      const channel = page.locator(".update-channel-choices");
      await channel.waitFor({ timeout: 5000 });
      assert.deepEqual(await channel.evaluate(group => {
        const buttons = [...group.querySelectorAll(".deziro-button")];
        const reference = getComputedStyle(document.querySelector(".update-actions button"));
        return [buttons.length, buttons.filter(b => b.getAttribute("aria-pressed") === "true").length,
          buttons.every(b => getComputedStyle(b).borderRadius === reference.borderRadius &&
            getComputedStyle(b).borderTopWidth === reference.borderTopWidth && b.scrollWidth <= b.clientWidth),
          new Set(buttons.map(b => getComputedStyle(b).background)).size];
      }), [2, 1, true, 2], updateUrl.search);
    }
    await page.getByRole("button", { name: "Check now", exact: true }).press("Enter");
    await installUpdate.press("Enter");
    await updateConfirmation.waitFor();
  };
  const readUpdatePaint = () => updateConfirmation.evaluate(dialog => {
    const style = getComputedStyle(dialog);
    return [style.backgroundColor, style.backgroundImage, style.borderColor, style.borderRadius, style.color, style.boxShadow];
  });
  const updatePaint = new Set();
  for (const theme of ["retro", "mica", "acrylic", "macos", "liquid-glass", "scifi"]) {
    for (const mode of ["light", "dark"]) {
      updateUrl.searchParams.set("update-theme", theme);
      updateUrl.searchParams.set("update-mode", mode);
      await openUpdateDialog(theme);
      assert.deepEqual(await updateConfirmation.evaluate(dialog => {
        const scope = dialog.closest("[data-deziro-theme]");
        const bounds = dialog.getBoundingClientRect();
        return [scope?.getAttribute("data-deziro-theme"), scope?.getAttribute("data-mode"),
          bounds.left >= 0 && bounds.right <= innerWidth && bounds.top >= 0 && bounds.bottom <= innerHeight];
      }), [theme, mode, true]);
      const paint = await readUpdatePaint();
      updatePaint.add(JSON.stringify(paint));
      await page.evaluate(() => {
        for (const node of [document.documentElement, document.body]) {
          for (const name of [...node.classList]) {
            if (name.startsWith("theme-")) node.classList.remove(name);
          }
          node.style.setProperty("--text-primary", "rgb(255, 0, 0)");
          node.style.setProperty("--bg-primary", "rgb(0, 255, 0)");
        }
      });
      assert.deepEqual(await readUpdatePaint(), paint, "Built-in update dialog paint must stay inside its theme scope");
      await page.keyboard.press("Escape");
      await updateConfirmation.waitFor({ state: "hidden" });
      assert.deepEqual(await page.evaluate(() => window.__dezirclipSmokeInstallRequests), []);
    }
  }
  assert.ok(updatePaint.size >= 6, "Built-in update confirmations must resolve distinct theme materials");
  updateUrl.search = "?appearance-files=1&portable-theme-file=1&active-portable-theme=1";
  for (const [mode, background] of [["light", "rgb(255, 255, 255)"], ["dark", "rgb(23, 40, 59)"]]) {
    updateUrl.searchParams.set("update-mode", mode);
    await openUpdateDialog();
    assert.deepEqual(await updateConfirmation.evaluate(dialog => {
      const scope = dialog.closest("[data-deziro-theme]");
      return [scope?.getAttribute("data-deziro-theme"), scope?.getAttribute("data-mode"), getComputedStyle(dialog).backgroundColor];
    }), ["orchard-palette", mode, background]);
    await page.keyboard.press("Escape");
    await updateConfirmation.waitFor({ state: "hidden" });
  }
  updateUrl.search = "?main-shell=custom";
  await openUpdateDialog();
  assert.equal((await readUpdatePaint())[3], "23px");
  assert.equal(await updateConfirmation.evaluate(dialog => dialog.closest("[data-deziro-theme]") === null), true);
  await page.keyboard.press("Escape");
  await updateConfirmation.waitFor({ state: "hidden" });
  console.log("Verified built-in, portable and imported CSS update confirmations and keyboard cancellation");

  updateUrl.search = "?update-theme=mica&history-compact=1";
  await page.mouse.move(378, 498);
  await page.goto(updateUrl.href);
  const compactPin = page.locator(".list-view .deziro-item-card.pinned[data-compact]");
  await compactPin.waitFor();
  assert.ok(await compactPin.locator("[data-history-reorder]").isVisible());
  assert.ok(await compactPin.locator(".deziro-item-card-label").isHidden());
  assert.equal(await compactPin.locator(".history-pin-marker").getAttribute("aria-hidden"), "true");
  const compactActions = compactPin.locator(".deziro-item-card-actions");
  const actionState = () => compactActions.evaluate(toolbar => {
    const { opacity, pointerEvents } = getComputedStyle(toolbar);
    return [opacity, pointerEvents];
  });
  assert.deepEqual(await actionState(), ["0", "none"]);
  for (let step = 0; step < 25; step++) {
    await page.keyboard.press("Tab");
    if (await compactActions.evaluate(toolbar => toolbar.contains(document.activeElement))) break;
  }
  assert.equal(await compactActions.evaluate(toolbar => toolbar.contains(document.activeElement) &&
    document.activeElement.matches(":focus-visible")), true, "Tab must reach compact actions without pointer hover");
  assert.deepEqual(await actionState(), ["1", "auto"]);
  // Sequential keyboard focus passes through search and can open its suggestion popup.
  await historySearch.focus();
  await page.waitForFunction(() => document.activeElement?.getAttribute("aria-expanded") === "true");
  await historySearch.press("Escape");
  await page.waitForFunction(() => document.activeElement?.getAttribute("aria-expanded") === "false");
  await page.evaluate(() => window.__dezirclipSmokeNavigate("down"));
  await page.waitForFunction(() => document.querySelector(".list-view .deziro-item-card.pinned")?.hasAttribute("data-selected") &&
    getComputedStyle(document.querySelector(".list-view .deziro-item-card.pinned .deziro-item-card-actions")).opacity === "1",
    undefined, { timeout: 5000 });
  const compactTags = compactActions.getByRole("button", { name: "Tags", exact: true });
  await compactTags.focus();
  await page.waitForFunction(() => window.__dezirclipSmokeNavigationActive === false, undefined, { timeout: 5000 });
  await page.evaluate(() => window.__dezirclipSmokeNavigate("enter"));
  await page.keyboard.press("Enter");
  const compactTagField = compactPin.getByRole("textbox", { name: "Add tag" });
  await compactTagField.waitFor();
  assert.equal(await compactTagField.evaluate(field => {
    const card = field.closest(".deziro-item-card");
    const editor = field.closest(".deziro-item-card-badges");
    const { left, right } = card.getBoundingClientRect();
    return editor.querySelectorAll(".deziro-item-card-badge").length === 3 &&
      getComputedStyle(editor).position === "static" && getComputedStyle(editor).flexWrap === "wrap" &&
      [...editor.children].every(child => {
        const box = child.getBoundingClientRect();
        return box.left >= left && box.right <= right;
      });
  }), true, "Editing tags must keep existing tags and input within the compact card");
  await compactPin.locator(".history-tag-editor label").click();
  assert.deepEqual(await page.evaluate(() => window.__dezirclipSmokeCopies), [],
    "Enter on a card action must activate the focused control without pasting the selected row");
  console.log("Verified compact history action visibility, Tab access and Enter routing");

  await page.route(compatibilityAsset, route => route.abort("failed"));
  updateUrl.search = "?main-shell=custom&legacy-css-failure=1&tag-library";
  await page.goto(updateUrl.href);
  const missingStyleCard = page.locator(".list-view[data-history-theme='mica'] .deziro-item-card.pinned");
  await missingStyleCard.waitFor({ timeout: 5000 });
  await missingStyleCard.getByRole("button", { name: "Tags", exact: true }).press("Enter");
  await missingStyleCard.getByRole("textbox", { name: "Add tag" }).waitFor({ timeout: 5000 });
  await missingStyleCard.click({ button: "right", timeout: 5000 });
  await historyMenu.waitFor({ timeout: 5000 });
  assert.ok(await historyMenu.evaluate(menu => menu.matches(".deziro-choice-popup") &&
    !!menu.closest('[data-deziro-theme="mica"]')));
  await page.keyboard.press("Escape");
  await tagManagerButton.click({ timeout: 5000 });
  await picker.press("ArrowDown", { timeout: 5000 });
  await tagPicker.waitFor({ timeout: 5000 });
  assert.equal(await tagPicker.evaluate(panel => !!panel.closest('[data-deziro-theme="mica"]')), true);
  await page.keyboard.press("Escape");
  assert.equal(await legacyHistoryStylesLoaded(), false);
  await page.unroute(compatibilityAsset);
  console.log("Verified usable scoped history when an imported theme stylesheet cannot load");

  await page.goto(new URL("/", page.url()).href);
  await pinnedHistoryCard.waitFor({ timeout: 5000 });
  const qrStylesLoaded = () => page.evaluate(() => Array.from(document.styleSheets).some(sheet => {
    try {
      return Array.from(sheet.cssRules).some(rule => rule.selectorText === ".qr-dialog-overlay");
    } catch {
      return false;
    }
  }));
  assert.equal(await qrStylesLoaded(), false, "The main window should defer QR dialog styles");
  const qrViewport = page.viewportSize();
  await page.setViewportSize({ width: 352, height: 380 });
  await pinnedHistoryCard.press("Shift+F10", { timeout: 5000 });
  await historyMenu.locator('[data-choice="qrCode"]').press("Enter", { timeout: 5000 });
  await qrCopy.waitFor({ timeout: 5000 });
  await qr.getByRole("img", { name: "QR code", exact: true }).evaluate(image => image.decode());
  assert.ok(await qr.evaluate(dialog => dialog.matches(":modal.deziro-dialog.qr-panel") &&
    dialog.closest('[data-deziro-theme="liquid-glass"]') &&
    dialog.querySelector(".qr-panel-image img")?.naturalWidth > 0));
  assert.ok(await qrCopy.evaluate(button => {
    const bounds = button.getBoundingClientRect();
    const content = button.closest(".qr-panel-content").getBoundingClientRect();
    return bounds.top >= content.top && bounds.bottom <= Math.min(content.bottom, innerHeight)
      && content.top >= 0 && bounds.right <= innerWidth;
  }), "The Copy SVG action must fit in a short main window before focus moves");
  assert.equal(await qrClose.evaluate(button => button === document.activeElement), true);
  const zoomGrid = qr.locator(".qr-panel-image > .qr-grid");
  await page.keyboard.press("Shift+Tab");
  assert.equal(await zoomGrid.evaluate(button => button === document.activeElement), true);
  await page.keyboard.press("Enter");
  await page.waitForFunction(() => window.__dezirclipSmokeQrZoom === 185, undefined, { timeout: 5000 });
  await page.setViewportSize({ width: 555, height: 555 });
  await page.waitForFunction(() => {
    const grid = document.querySelector("dialog.qr-enlarged:modal img");
    return grid && grid.getBoundingClientRect().width === 555 && grid.getBoundingClientRect().height === 555;
  }, undefined, { timeout: 5000 });
  await page.keyboard.press("Escape");
  await page.waitForFunction(() => window.__dezirclipSmokeQrZoom === 0, undefined, { timeout: 5000 });
  await page.setViewportSize({ width: 352, height: 380 });
  assert.equal(await zoomGrid.evaluate(button => button === document.activeElement), true);
  await page.keyboard.press("Tab");
  assert.equal(await qrClose.evaluate(button => button === document.activeElement), true);
  await page.keyboard.press("Tab");
  assert.equal(await qrCopy.evaluate(button => button === document.activeElement), true);
  await page.keyboard.press("Enter");
  await page.waitForFunction(() => window.__dezirclipSmokeQrCopies.length === 1, undefined, { timeout: 5000 });
  await page.keyboard.press("Escape");
  await qr.waitFor({ state: "hidden", timeout: 5000 });
  assert.equal(await pinnedHistoryCard.evaluate(card => card === document.activeElement), true);
  await page.setViewportSize(qrViewport);
  console.log("Verified dense QR enlargement and restoration, keyboard focus, digest-bound SVG copy, and focus return");

  const legacyModalLink = page.locator('head link[href*="/legacy-modal-"][rel="stylesheet"]');
  for (const imported of [false, true]) {
    const confirmationUrl = new URL("/?dialog-acceptance", page.url());
    if (imported) {
      confirmationUrl.searchParams.set("main-shell", "custom");
      confirmationUrl.searchParams.set("use-theme-link", "1");
    }
    await page.goto(confirmationUrl.href);
    await page.getByText("Pinned row for keyboard check", { exact: true }).first().waitFor({ timeout: 5000 });
    assert.equal(await legacyModalLink.count(), 0, "History must defer compatibility modal styles in both theme paths");
    const clear = page.locator("header").getByRole("button", { name: "Clear History", exact: true });
    const confirmation = page.getByRole("dialog", { name: "Clear History", exact: true });
    await clear.press("Enter");
    const cancel = confirmation.getByRole("button", { name: "Cancel", exact: true });
    await cancel.waitFor({ timeout: 5000 });
    assert.equal(await cancel.evaluate(button => button === document.activeElement), true);
    if (imported) {
      assert.equal(await legacyModalLink.count(), 1, "An imported theme must load the legacy modal stylesheet");
      await page.waitForFunction(() => {
        const panel = document.querySelector("dialog.confirm-dialog-overlay:modal > .confirm-dialog");
        return panel && getComputedStyle(panel).borderTopLeftRadius === "25px";
      });
    } else {
      assert.equal(await legacyModalLink.count(), 1);
      assert.ok(await confirmation.evaluate(dialog => dialog.matches(":modal.confirm-dialog-overlay") &&
        dialog.querySelector(".confirm-dialog.theme-liquid-glass") && dialog.getAttribute("aria-describedby")));
      assert.deepEqual(await cancel.evaluate(button => {
        const style = getComputedStyle(button);
        return [style.fontSize, style.padding, style.borderRadius, style.borderWidth];
      }), ["14px", "8px 18px", "10px", "1px"], "Liquid Glass must retain the v0.2.0 confirmation sizing");
    }
    await page.keyboard.press("Escape");
    await confirmation.waitFor({ state: "hidden", timeout: 5000 });
    assert.equal(await clear.evaluate(button => button === document.activeElement), true);
    assert.deepEqual(await page.evaluate(() => window.__dezirclipSmokeClearHistory), []);
    await clear.press("Enter");
    await confirmation.getByRole("button", { name: "Confirm", exact: true }).press("Enter");
    await confirmation.waitFor({ state: "hidden", timeout: 5000 });
    await page.waitForFunction(() => window.__dezirclipSmokeClearHistory.length === 1, undefined, { timeout: 5000 });
    assert.deepEqual(await page.evaluate(() => window.__dezirclipSmokeClearHistory), [
      { expectedHostInstanceId: "web-smoke", expectedPrivacyEpoch: 0 },
    ]);
  }
  console.log("Verified safe clear-history focus, cancellation, and one authorized confirmation in both theme paths");

  await page.goto(new URL("/?dialog-acceptance", page.url()).href);
  const focusSearch = page.locator("[data-clipboard-search] input").first();
  await focusSearch.waitFor();
  await page.evaluate(() => {
    const invoke = window.__TAURI_INTERNALS__.invoke.bind(window.__TAURI_INTERNALS__);
    window.__editorFocusFixture = { focused: true, calls: 0 };
    document.hasFocus = () => window.__editorFocusFixture.focused;
    window.__TAURI_INTERNALS__.invoke = (command, ...args) => {
      if (command !== "activate_window_focus") return invoke(command, ...args);
      window.__editorFocusFixture.calls++;
      window.__editorFocusFixture.focused = true;
      return Promise.resolve();
    };
  });
  await page.locator(".clipboard-search-types button").first().click();
  assert.equal(await page.evaluate(() => window.__editorFocusFixture.calls), 0);
  await focusSearch.click();
  await page.waitForFunction(() => window.__editorFocusFixture.calls === 1);
  await page.evaluate(() => { window.__editorFocusFixture.focused = false; });
  await page.locator("header").getByRole("button", { name: "Clear History", exact: true }).click();
  await page.getByRole("dialog", { name: "Clear History", exact: true }).waitFor();
  await page.waitForFunction(() => window.__editorFocusFixture.calls === 2);
  await page.keyboard.press("Escape");
  console.log("Verified a passive history control, explicit text entry, and explicit confirmation focus");

  assert.deepEqual(fullThemeRequests, [], "No desktop route should request a full legacy built-in theme");
  assert.deepEqual(errors, []);
  console.log("The production WebView checks platform-specific settings, privacy session, feedback and settings draft controls, queue revision conflicts, native and Layer Shell drag materials, thumbnail reuse and epoch renewal, clipboard history, keyboard selection, Quick Paste settings and list/ring actions, backup dialog typography and password errors, character search, exclusive file drop routing, update confirmation, tag selection and bulk disclosure.");
} catch (error) {
  if (errors.length) console.error(errors.join("\n"));
  throw error;
} finally {
  await browser?.close();
  await new Promise((resolve) => server.httpServer.close(resolve));
}
