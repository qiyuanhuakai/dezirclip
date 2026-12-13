import { execFileSync } from "node:child_process";
import { copyFileSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const packageName = "@deziro/ui-react";
const packagePath = "packages/ui-react";
const revisionPattern = /^[0-9a-f]{40}$/;

export function deziroReactRevision(dependency) {
  if (typeof dependency !== "string") throw new Error(`${packageName} is missing from dependencies`);
  if (!dependency.startsWith("git+") && !dependency.startsWith("github:")) return null;
  const [, spec] = dependency.split("#", 2);
  const [revision, ...options] = (spec ?? "").split("&");
  if (!revisionPattern.test(revision) || !options.includes(`path:${packagePath}`)) {
    throw new Error(`${packageName} requires a full Git commit and path:${packagePath}`);
  }
  return revision;
}

export function ensureDeziroReactLockPath(lock, revision, { repair = false } = {}) {
  if (!revisionPattern.test(revision)) throw new Error("Expected a full Git commit");
  const tarball = `https://codeload.github.com/qiyuanhuakai/deziro-ui/tar.gz/${revision}`;
  const archive = `${tarball}#path:${packagePath}`;
  const packageEntry = `  '${packageName}@${archive}':`;
  const lines = lock.split("\n");
  const index = lines.findIndex(line => line.trimEnd() === packageEntry);
  if (index === -1 || lines.findLastIndex(line => line.trimEnd() === packageEntry) !== index) {
    throw new Error(`Expected one pnpm package entry for ${archive}`);
  }
  const resolution = lines[index + 1];
  if (!resolution?.startsWith("    resolution: {") || !resolution.includes(`tarball: ${tarball}}`)) {
    throw new Error(`Expected the codeload resolution at ${packageEntry.trim()}`);
  }
  if (/(?:^|[,{]\s*)path: packages\/ui-react(?=\s*[,}])/.test(resolution)) return lock;
  if (!repair || /(?:^|[,{]\s*)path:/.test(resolution)) {
    throw new Error(`A fresh pnpm store needs path: ${packagePath} in the codeload resolution`);
  }
  lines[index + 1] = resolution.replace(`tarball: ${tarball}`, `path: ${packagePath}, tarball: ${tarball}`);
  return lines.join("\n");
}

export function releaseArchive(version) {
  if (!/^v(?:0|[1-9]\d*)\.(?:0|[1-9]\d*)\.(?:0|[1-9]\d*)(?:-[\da-zA-Z-]+(?:\.[\da-zA-Z-]+)*)?$/.test(version)) {
    throw new Error("Run pnpm run deps:deziro-react -- <vX.Y.Z>");
  }
  return "https://github.com/qiyuanhuakai/deziro-ui/releases/download/" + version + "/deziro-ui-react-" + version.slice(1) + ".tgz";
}

function update(root, revision) {
  const pnpm = process.env.npm_execpath;
  if (!pnpm) throw new Error("Run this command through pnpm");
  const dependency = releaseArchive(revision);
  const manifestPath = join(root, "package.json");
  const lockPath = join(root, "pnpm-lock.yaml");
  const beforeManifest = readFileSync(manifestPath, "utf8");
  const beforeLock = readFileSync(lockPath, "utf8");
  const manifest = JSON.parse(beforeManifest);
  const beforeDependency = manifest.dependencies[packageName];
  const nextManifest = beforeManifest.replace(JSON.stringify(beforeDependency), JSON.stringify(dependency));
  if (JSON.parse(nextManifest).dependencies[packageName] !== dependency) {
    throw new Error(`Could not find ${packageName} in package.json`);
  }

  const candidate = mkdtempSync(join(tmpdir(), "deziro-react-pin-"));
  try {
    writeFileSync(join(candidate, "package.json"), nextManifest);
    writeFileSync(join(candidate, "pnpm-lock.yaml"), beforeLock);
    copyFileSync(join(root, "pnpm-workspace.yaml"), join(candidate, "pnpm-workspace.yaml"));
    const isScript = /\.[cm]?js$/i.test(pnpm);
    const args = ["install", "--lockfile-only", "--no-frozen-lockfile", "--ignore-scripts"];
    execFileSync(isScript ? process.execPath : pnpm, isScript ? [pnpm, ...args] : args,
      { cwd: candidate, stdio: "inherit", env: process.env });
    const lock = readFileSync(join(candidate, "pnpm-lock.yaml"), "utf8");
    const entries = lock.split(/\r?\n/);
    const index = entries.indexOf("  '" + packageName + "@" + dependency + "':");
    if (index < 0 || !/\bintegrity: sha512-[A-Za-z0-9+/]{86}==[,}]/.test(entries[index + 1]) ||
        !entries[index + 1].includes("tarball: " + dependency + "}") || entries[index + 2]?.trim() !== "version: " + revision.slice(1)) {
      throw new Error("Expected a matching archive, version and sha512 integrity in the candidate lockfile");
    }
    if (readFileSync(manifestPath, "utf8") !== beforeManifest || readFileSync(lockPath, "utf8") !== beforeLock) {
      throw new Error("The manifest or lockfile changed while preparing the dependency update");
    }
    writeFileSync(lockPath, lock);
    try {
      writeFileSync(manifestPath, nextManifest);
    } catch (error) {
      writeFileSync(lockPath, beforeLock);
      throw error;
    }
    console.log(`Updated ${packageName} to ${revision} (${packagePath})`);
  } finally {
    rmSync(candidate, { recursive: true, force: true });
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  try {
    const [revision, ...extra] = process.argv.slice(process.argv[2] === "--" ? 3 : 2);
    if (extra.length) throw new Error("Pass one release tag");
    update(resolve(dirname(fileURLToPath(import.meta.url)), ".."), revision);
  } catch (error) {
    console.error(error.message);
    process.exitCode = 1;
  }
}
