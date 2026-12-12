// Run after pnpm run build:mygo:web. This tests the production browser
// bundle and its host contract without accessing a desktop clipboard.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { chromium } from "playwright";
import { preview } from "vite";

const presets = ["mica", "acrylic", "retro", "scifi", "macos", "liquid-glass"];
const recipe = name => JSON.parse(readFileSync(new URL(import.meta.resolve("@deziro/ui-react/recipes/" + name + ".json")), "utf8"));
const portable = { format: "dezirclip-theme", version: 2, name: "Orbit", id: "orbit", base: "macos", recipe: recipe("macos") };
for (const variant of Object.values(portable.recipe.modes)) {
  variant.tokens.accent = variant.colors.accent = "#a42266";
}
const legacy = {
  format: "dezirclip-theme", version: 1, name: "Paper", id: "paper", base: "mica",
  css: ":root.theme-custom { --accent-color: rgb(43 76 88); --surface-shell-rgb: 26 30 44; --radius-md: 19px; }",
};

function installHost({ theme, mode, custom }) {
  const preferences = { "app.theme": theme, "app.color_mode": mode };
  localStorage.setItem("dezirclip_theme", theme);
  localStorage.setItem("dezirclip_color_mode", mode);
  if (custom) {
    const json = JSON.stringify([custom]);
    preferences[custom.version === 1 ? "app.custom_themes" : "app.portable_themes"] = json;
    localStorage.setItem(custom.version === 1 ? "dezirclip_custom_themes_v1" : "dezirclip_portable_themes_v2", json);
  }
  const state = { service_instance_id: "fixture", history_revision: 1, privacy_epoch: 1, event_sequence: 1 };
  const row = { id: 11, preview: "Scope test", content: "Scope test", content_type: "text", content_kinds: ["text"],
    is_pinned: false, timestamp: 1700000001, source_app: "Scope", tags: [], host_instance_id: state.service_instance_id };
  window.mygo = {
    on: () => () => {},
    async call(method, arg) {
      switch (method) {
        case "History.PrivacyStatus": return { state, privacy: { active: false, privacy_epoch: 1, expires_at_ms: null } };
        case "History.Changes": return arg == null ? { state, events: [], resync_required: false } : new Promise(() => {});
        case "Library.ProfileInfo": return { data_directory: "fixture", database_schema_version: 1 };
        case "Library.Preferences": return preferences;
        case "Library.ToolCatalog": return { transforms: [], content_kinds: ["text"] };
        case "Library.TagColors": return [];
        case "Library.Page": return [row];
        case "DesktopShell.IsVisible": return true;
        case "DesktopShell.SystemThemeMode": return mode;
        case "DesktopShell.ResumeRequest": return null;
        case "DesktopShell.SyncAppearance": window.lastPalette = arg; return;
        default: return false;
      }
    },
  };
}

const server = await preview({ configFile: false, build: { outDir: "dist/mygo-web" }, preview: { host: "127.0.0.1", port: 0 } });
let browser;
try {
  browser = await chromium.launch({ channel: process.env.PLAYWRIGHT_CHROMIUM_CHANNEL });
  for (const name of [...presets, portable, legacy]) {
    const custom = typeof name === "string" ? null : name;
    const theme = custom ? "custom:" + custom.id : name;
    const base = custom?.base ?? theme;
    const savedCss = custom === legacy;
    for (const mode of ["light", "dark"]) {
      const page = await browser.newPage();
      const errors = [];
      page.setDefaultTimeout(8000);
      page.on("pageerror", e => errors.push(e.message));
      page.on("response", r => { if (r.status() >= 400) errors.push(r.url()); });
      await page.addInitScript(installHost, { theme, mode, custom });
      await page.goto(server.resolvedUrls.local[0]);
      await page.getByText("Scope test", { exact: true }).first().waitFor();
      await page.waitForFunction(() => window.lastPalette && document.querySelector('.main-resume-content[data-pending="false"]'));
      const observed = await page.evaluate(() => ({
        shell: document.body.dataset.dezirclipShell,
        widgets: document.documentElement.dataset.deziroDesktopWidgets,
        notifications: document.querySelector(".app-container").dataset.notificationTheme,
        history: document.querySelector(".history-theme").dataset.historyTheme,
        search: document.querySelectorAll("header [data-clipboard-search] input").length,
        filters: document.querySelectorAll("header .clipboard-search-types button").length,
        portable: !!document.querySelector("header[data-portable-search]"),
        compatibility: [...document.styleSheets].some(sheet => sheet.href?.includes("/legacy-history-")),
        mode: window.lastPalette.Mode,
        accent: window.lastPalette.Tokens.Accent,
      }));
      const accent = savedCss ? "#2b4c58" : (custom?.recipe ?? recipe(base)).modes[mode].tokens.accent.slice(0, 7);
      assert.deepEqual(observed, {
        shell: savedCss ? undefined : base, widgets: custom ? undefined : base,
        notifications: base, history: savedCss ? undefined : base,
        search: 1, filters: 7, portable: custom === portable, compatibility: savedCss, mode, accent,
      }, theme + " " + mode);
      assert.deepEqual(errors, []);
      await page.close();
      console.log("Verified MyGo Web", theme, mode);
    }
  }
} finally {
  await browser?.close();
  server.httpServer.close();
}
