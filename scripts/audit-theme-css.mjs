import { readdirSync, readFileSync } from "node:fs";
import { createRequire } from "node:module";
import { join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { BUILTIN_THEMES } from "@deziro/ui-react/theme-ids";

// Vite already supplies PostCSS for the production CSS build.
const require = createRequire(import.meta.url);
const postcss = createRequire(require.resolve("vite"))("postcss");
const root = fileURLToPath(new URL("../src/", import.meta.url));
const publicStyles = new Set([
  "core", "field", "capability-status", "desktop-widgets", "desktop-shell", "preset-semantic",
  "preset-scrollbar", "preset-menu", "preset-settings", "preset-select",
  "components/buttons", "components/console", "components/header-layout", "components/desktop-select",
  "components/shortcut-keys", "components/viewer-toolbar",
].map(name => "styles/" + name + ".css"));
const publicEntries = new Set([
  ...publicStyles, ...BUILTIN_THEMES.map(id => "recipes/" + id + ".json"),
  "controls", "dialog", "patterns", "theme", "theme-ids", "attachment-layout",
  "fuzzy", "preview-image-geometry", "scroll-coalesce",
]);

// Audit the CSS the product owns and the public entries it actually uses.
// Package-internal files and the old global theme bundles need not be shipped.
function* sources(directory) {
  for (const entry of readdirSync(directory, { withFileTypes: true })) {
    const path = join(directory, entry.name);
    if (entry.isDirectory()) yield* sources(path);
    else if (/\.(?:css|[cm]?[jt]sx?)$/.test(path)) yield path;
  }
}
const files = new Map();
for (const path of sources(root)) {
  const name = relative(root, path).replaceAll("\\", "/");
  const source = readFileSync(path, "utf8");
  if (name.endsWith(".css")) files.set(name, path);
  for (const match of source.matchAll(/["'`]@deziro\/ui-react(?:\/([^"'\s`]*))?["'`]/g)) {
    const entry = match[1];
    if (!publicEntries.has(entry)) throw new Error(name + " imports unsupported Deziro UI entry " + match[0]);
    if (publicStyles.has(entry)) files.set(entry, fileURLToPath(import.meta.resolve("@deziro/ui-react/" + entry)));
  }
}

const definitions = new Set();
const references = new Map();
const results = [];
const scopedPalettes = new Map();
const scopedPaletteSelector = /^:root(\.dark-mode)?\[data-deziro-preset-semantic="([\w-]+)"\]$/;
const componentPolicyViolations = [];
const cleanComponents = new Set(["features/settings/styles/theme-manager.css", "styles/main-tag-manager.css"]);
const paletteKeys = [
  "surface-window", "surface-panel", "surface-raised", "surface-input", "surface-hover", "surface-active",
  "text-primary", "text-secondary", "text-muted", "text-on-accent", "border", "border-strong",
  "accent", "accent-hover", "accent-soft", "success", "warning", "danger", "info", "radius",
].map((name) => `--dc-${name}`);
for (const [name, path] of files) {
  const sheet = postcss.parse(readFileSync(path, "utf8"), { from: path });
  const result = { file: name, rules: 0, declarations: 0, important: 0,
    unscopedImportant: 0, backdropDeclarations: 0, activeBackdropRules: 0,
    legacyTagRules: 0, longSelectors: 0, idSelectors: 0 };
  sheet.walkRules((rule) => {
    result.rules += 1;
    const selectors = rule.selectors;
    const legacyTag = selectors.some((selector) => selector.includes(".themed-tag-manager"));
    if (legacyTag) result.legacyTagRules += 1;
    result.longSelectors += selectors.filter((selector) => selector.trim().split(/\s+(?![^()]*\))/).length >= 5).length;
    result.idSelectors += selectors.filter((selector) => /#[a-z_][\w-]*/i.test(selector)).length;
    if (rule.nodes.some((node) => node.type === "decl" && /^(?:-webkit-)?backdrop-filter$/.test(node.prop)
      && node.value.trim() !== "none")) result.activeBackdropRules += 1;
    // These are static rule candidates, not a count of painted DOM layers.
    if (name === "styles/preset-semantic.css") {
      const match = scopedPaletteSelector.exec(rule.selector);
      if (!match) return;
      const key = match[2] + "/" + (match[1] ? "dark" : "light");
      if (scopedPalettes.has(key) || !BUILTIN_THEMES.includes(match[2])) throw new Error("Unexpected palette " + key);
      const declarations = rule.nodes.filter(node => node.type === "decl");
      scopedPalettes.set(key, new Map(declarations.map(node => [node.prop, node.value])));
    }
  });
  sheet.walkDecls((declaration) => {
    result.declarations += 1;
    if (declaration.important) {
      result.important += 1;
      if (!declaration.parent.selector?.includes("theme-")) result.unscopedImportant += 1;
    }
    if (/^(?:-webkit-)?backdrop-filter$/.test(declaration.prop)) result.backdropDeclarations += 1;
    if (cleanComponents.has(name) && (declaration.important
      || (/^(?:-webkit-)?backdrop-filter$/.test(declaration.prop) && declaration.value.trim() !== "none"))) {
      componentPolicyViolations.push({ file: name, line: declaration.source.start.line,
        property: declaration.prop, reason: declaration.important ? "priority override" : "backdrop layer" });
    }
    if (declaration.prop.startsWith("--")) definitions.add(declaration.prop);
    for (const match of declaration.value.matchAll(/var\(\s*(--dc-[\w-]+)/g)) {
      if (!references.has(match[1])) references.set(match[1], new Set());
      references.get(match[1]).add(name);
    }
  });
  results.push(result);
}

const sums = (selected) => Object.fromEntries([
  "rules", "declarations", "important", "unscopedImportant", "backdropDeclarations",
  "activeBackdropRules", "legacyTagRules", "longSelectors", "idSelectors",
].map((key) => [key, selected.reduce((sum, entry) => sum + entry[key], 0)]));

const invalidPaletteMappings = [];
for (const theme of BUILTIN_THEMES) {
  for (const mode of ["light", "dark"]) {
    const name = theme + "/" + mode;
    const palette = scopedPalettes.get(name);
    const tokens = paletteKeys.filter(key => !palette?.has(key)
      || !(key === "--dc-radius" ? /^(?:\d|1\d|2[0-4])px$/ : /^#[\da-f]{6}$/i).test(palette.get(key)));
    if (tokens.length) invalidPaletteMappings.push({ name, tokens });
  }
}

const report = {
  totals: sums(results),
  themes: sums(results.filter((entry) => entry.file.startsWith("styles/preset-"))),
  core: sums(results.filter((entry) => /^styles\/(shell|tokens)\//.test(entry.file))),
  components: sums(results.filter((entry) => entry.file.startsWith("features/") || entry.file.includes("/components/"))),
  undefinedSemanticTokens: [...references].filter(([name]) => !definitions.has(name))
    .map(([name, paths]) => ({ name, files: [...paths] })),
  invalidPaletteMappings,
  componentPolicyViolations,
  files: results,
};
const baselineAt = process.argv.indexOf("--baseline");
if (baselineAt !== -1) {
  const baseline = JSON.parse(readFileSync(process.argv[baselineAt + 1], "utf8"));
  report.change = Object.fromEntries(Object.entries(report.totals).map(([key, value]) => [key, value - baseline.totals[key]]));
}
if (process.argv.includes("--json")) {
  console.log(JSON.stringify(report, null, 2));
} else {
  console.log(JSON.stringify({ totals: report.totals, themes: report.themes,
    core: report.core, components: report.components, change: report.change,
    undefinedSemanticTokens: report.undefinedSemanticTokens, invalidPaletteMappings,
    componentPolicyViolations }, null, 2));
}
if (process.argv.includes("--check") && (report.undefinedSemanticTokens.length || invalidPaletteMappings.length
  || componentPolicyViolations.length || report.totals.legacyTagRules)) process.exitCode = 1;
