// Render the product's real MyGo view with fixture data, without a desktop session.
import { execFileSync } from "node:child_process";
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const root = fileURLToPath(new URL("../", import.meta.url));
const args = process.argv.slice(2);
if (args[0] === "--") args.shift();
if (args.length !== 2) {
  throw new Error("Usage: pnpm run theme:preview -- THEME.theme.json NEW_OUTPUT_DIRECTORY");
}
const [source, output] = args.map((arg) => resolve(arg));

function dzc(...command) {
  return execFileSync("cargo", [
    "run", "--quiet", "--locked", "-p", "dzc-cli", "--bin", "dzc", "--", "theme", ...command,
  ], { cwd: root, encoding: "utf8", stdio: ["ignore", "pipe", "inherit"] });
}

const staging = mkdtempSync(join(tmpdir(), "dzc-native-preview-"));
try {
  // Snapshot once through Core's bounded file reader and normalize before rendering.
  const snapshot = join(staging, "theme.json");
  dzc("compile", source, "--target", "v3", "--output", snapshot);
  const { base } = JSON.parse(dzc("validate", snapshot, "--json"));
  const entry = { ...JSON.parse(readFileSync(snapshot, "utf8")), base };
  const wire = join(staging, "entry.json");
  writeFileSync(wire, JSON.stringify(entry), { flag: "wx" });
  mkdirSync(output);
  execFileSync("go", ["test", "-count=1", "-run", "^TestNativeThemePreview$", "./cmd/dzc-desktop"], {
    cwd: join(root, "frontends/dzc-surface"),
    stdio: "inherit",
    env: { ...process.env, DZC_THEME_PREVIEW_SOURCE: wire, DZC_THEME_PREVIEW_DIR: output },
  });
  console.log("Native previews for " + entry.name + " saved to " + output);
} finally {
  rmSync(staging, { recursive: true, force: true });
}
