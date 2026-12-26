import assert from "node:assert/strict";
import { spawn, spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import { existsSync, linkSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import test from "node:test";
import { once } from "node:events";
import { performance } from "node:perf_hooks";
import { setImmediate as nextTurn } from "node:timers/promises";
import { prepareSidecars, sidecarOptions } from "../prepare-tauri-sidecars.mjs";
import { bundleRpm, rpmBundleConfig } from "../bundle-rpm.mjs";
import { releaseArchive, deziroReactRevision, ensureDeziroReactLockPath } from "../update-deziro-react.mjs";
import { nativeWriterTimeoutMs, waitForNativeProcess } from "./native-process-deadline.mjs";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "../..");
const hash = (value) => createHash("sha256").update(value).digest("hex");

test("React upgrades resolve a published archive with matching tag and package version", () => {
  assert.equal(releaseArchive("v1.2.3-beta.4"), "https://github.com/qiyuanhuakai/deziro-ui/releases/download/v1.2.3-beta.4/deziro-ui-react-1.2.3-beta.4.tgz");
  for (const value of ["latest", "abc", "v1.2.3/other", "a".repeat(40)]) assert.throws(() => releaseArchive(value));
});

test("the Deziro UI dependency has a complete pnpm resolution", () => {
  const manifest = JSON.parse(readFileSync(join(root, "package.json"), "utf8"));
  const dependency = manifest.dependencies["@deziro/ui-react"];
  const revision = deziroReactRevision(dependency);
  const lock = readFileSync(join(root, "pnpm-lock.yaml"), "utf8");
  if (revision !== null) {
    assert.equal(ensureDeziroReactLockPath(lock, revision), lock);
    return;
  }

  const release = /^https:\/\/github\.com\/qiyuanhuakai\/deziro-ui\/releases\/download\/v(\d+\.\d+\.\d+(?:-[a-zA-Z0-9.-]+)?)\/deziro-ui-react-\1\.tgz$/.exec(dependency);
  assert.ok(release, "expected a React tarball for the matching Deziro UI release tag");
  const entries = lock.split(/\r?\n/);
  const index = entries.indexOf(`  '@deziro/ui-react@${dependency}':`);
  assert.ok(index >= 0, "missing the tarball package entry in the lockfile");
  assert.match(entries[index + 1], /\bintegrity: sha512-[A-Za-z0-9+/]{86}==[,}]/);
  assert.ok(entries[index + 1].includes(`tarball: ${dependency}}`));
  assert.equal(entries[index + 2].trim(), `version: ${release[1]}`);

  const goModule = readFileSync(join(root, "frontends/dzc-surface/go.mod"), "utf8");
  const requirements = goModule.split(/\r?\n/).map(line => line.trim().split(/\s+/));
  for (const name of ["ui-native", "ui-presets"]) {
    const path = "github.com/qiyuanhuakai/deziro-ui/packages/" + name;
    const versions = requirements.filter(([target]) => target === path).map(([, version]) => version);
    assert.deepEqual(versions, ["v" + release[1]], name + " must match the released React archive");
  }
});

test("the Deziro React pin normalizes the pnpm Git subpackage resolution", () => {
  const revision = "a".repeat(40);
  const tarball = `https://codeload.github.com/qiyuanhuakai/deziro-ui/tar.gz/${revision}`;
  const before = `packages:
  '@deziro/ui-react@${tarball}#path:packages/ui-react':
    resolution: {gitHosted: true, integrity: sha512-test, tarball: ${tarball}}
`;
  assert.throws(() => ensureDeziroReactLockPath(before, revision), /fresh pnpm store/);
  const after = ensureDeziroReactLockPath(before, revision, { repair: true });
  assert.equal(after, before.replace("tarball: ", "path: packages/ui-react, tarball: "));
  assert.equal(ensureDeziroReactLockPath(after, revision, { repair: true }), after);
  assert.throws(() => ensureDeziroReactLockPath(after.replace("path: packages/ui-react", "path: packages/ui-native"),
    revision, { repair: true }), /fresh pnpm store/);
});

test("standalone acceptance and release artifacts have disjoint namespaces", () => {
  const ci = readFileSync(join(root, ".github/workflows/ci.yml"), "utf8");
  const release = readFileSync(join(root, ".github/workflows/release.yml"), "utf8");
  const child = readFileSync(join(root, ".github/workflows/standalone-cli.yml"), "utf8");
  assert.ok(child.includes("inputs.artifact-prefix == 'release-cli' && format('release-cli-{0}', github.run_attempt) || inputs.artifact-prefix }}-${{ matrix.name }}"));
  const prefixes = [[ci, "standalone-cli"], [release, "build-standalone-cli"]].map(([workflow, job]) => {
    const caller = releaseJob(workflow, job);
    assert(caller.includes("uses: ./.github/workflows/standalone-cli.yml"));
    return caller.match(/artifact-prefix: ([a-z-]+)/)?.[1];
  });
  assert(prefixes.every(Boolean));
  assert.notEqual(prefixes[0], prefixes[1]);
  const publisher = releaseJob(release, "publish-standalone-cli");
  assert.match(publisher, /^    if: github\.event_name == 'push'$/m);
  assert.match(publisher, /artifact-ids:/);
  assert.ok(publisher.includes('DZC_PRODUCER_IDS: ${{ steps.producers.outputs.ids }}'));
  const candidate = releaseJob(release, "build-standalone-cli");
  assert.match(candidate, /^      artifact-prefix: release-cli$/m);
  assert.match(candidate, /github\.event_name == 'workflow_dispatch' && \(inputs\.mode == 'verify-standalone-candidate' \|\| inputs\.mode == 'verify-release-builds'\)/);
  assert.match(candidate, /permissions:\n      contents: read\n/);
  assert.match(candidate, /^      package-only: true$/m);
  assert.match(child, /run: node scripts\/set-release-version\.mjs --check "\$RELEASE_VERSION"/);
});

function releaseJob(workflow, name) {
  const text = workflow.replaceAll("\r\n", "\n");
  const section = text.split(`\n  ${name}:`);
  assert.equal(section.length, 2, `one release job is required: ${name}`);
  return section[1].split(/\n  [A-Za-z0-9_-]+:/)[0];
}

function releaseJobNeeds(section) {
  const line = /^    needs:[ \t]*\[([^\]\r\n]*)\][ \t]*$/m.exec(section);
  assert.ok(line, "expected inline job dependencies");
  return { line: line[0], jobs: line[1].split(",").map(job => job.trim()) };
}

function changeReleaseJobNeeds(workflow, job, change) {
  const section = releaseJob(workflow, job);
  const { line, jobs } = releaseJobNeeds(section);
  const changed = section.replace(line, "    needs: [" + change(jobs).join(", ") + "]");
  return workflow.replace("\n  " + job + ":" + section, "\n  " + job + ":" + changed);
}

function assertReleaseSourceRouting(workflow) {
  const create = releaseJob(workflow, "create-release");
  assert.match(create, /^    if: github\.event_name == 'push'$/m);
  assert.match(create, /^      source: \$\{\{ github\.sha \}\}$/m);
  assert.match(create, /^      release_id: \$\{\{ steps\.release\.outputs\.release_id \}\}$/m);
  assert.doesNotMatch(workflow, /resume-existing-alpha2|publish-mygo-installer|publish-historical-recovery/);
  const source = releaseJob(workflow, "accept-source");
  assert.match(source, /inputs\.mode == 'verify-source-candidate'/);
  assert.match(source, /permissions:\n      contents: read\n      actions: read\n/);
  assert.match(source, /with:\n      mode: source-acceptance\n/);
  assert.match(create, /updater-release\.mjs review-policy "\$GITHUB_REF_NAME" "\$GITHUB_SHA"/);
  assert.doesNotMatch(create, /git for-each-ref/);
  const seal = releaseJob(workflow, "seal-candidate");
  assert.match(seal, /needs\.create-release\.outputs\.review_before_seal == 'false'/);
  assert.match(seal, /!cancelled\(\) && needs\.upload-desktop\.result == 'success'/);
  assert.match(seal, /github\.event_name == 'push'\s+&& needs\.create-release\.outputs\.review_before_seal/);
  assert.match(seal, /needs\.verify-windows-candidate\.result == 'success'/);
  assert.match(seal, /needs\.verify-linux-runtime\.result == 'success'/);
  assert.match(seal, /RELEASE_SOURCE: \$\{\{ needs\.create-release\.outputs\.source \}\}/);
  assert.match(seal, /ACCEPTED_SOURCE: \$\{\{ needs\.accept-source\.outputs\.accepted_source \}\}/);
  assert.match(seal, /needs: \[create-release, upload-desktop, publish-standalone-cli, accept-source, verify-windows-candidate, verify-linux-runtime\]/);
  assert.match(seal, /updater-release\.mjs seal-dual/);
  const promote = releaseJob(workflow, "verify-publish-and-promote");
  assert.match(promote, /!cancelled\(\) && needs\.seal-candidate\.result == 'success'/);
  assert.match(promote, /github\.event_name == 'push' && needs\.create-release\.result == 'success'/);
  assert.match(promote, /RELEASE_ID: \$\{\{ needs\.seal-candidate\.outputs\.release_id \}\}/);
  assert.match(promote, /needs\.seal-candidate\.result == 'success'/);
  assert.match(promote, /needs: \[create-release, seal-candidate\]/);
  assert.match(promote, /SEAL_ID: \$\{\{ needs\.seal-candidate\.outputs\.asset_id \}\}/);
  assert.match(promote, /SEAL_SHA256: \$\{\{ needs\.seal-candidate\.outputs\.sha256 \}\}/);
  assert.match(promote, /updater-release\.mjs publish-sealed-dual/);
  const rehearsal = releaseJob(workflow, "verify-rehearsed-archives");
  assert.match(rehearsal, /^    if: github\.event_name == 'workflow_dispatch' && inputs\.mode == 'verify-release-builds'$/m);
  assert.match(rehearsal, /permissions:\n      contents: read\n      actions: read\n/);
  assert.match(rehearsal, /updater-release\.mjs inspect-rehearsed-release/);
  const desktopBuild = releaseJob(workflow, "publish-desktop");
  const winX64Build = releaseJob(workflow, "publish-desktop-windows-x64");
  const winArm64Build = releaseJob(workflow, "publish-desktop-windows-arm64");
  // Manual recovery lists skipped jobs before matrix expansion. Duplicate
  // raw names fail the same identity check as duplicate producer names.
  const rawNames = [...workflow.matchAll(/^    name: (.+)$/gm)].map(match => match[1]);
  assert.equal(new Set(rawNames).size, rawNames.length);
  assert.ok(winX64Build.includes("    name: Dual desktop release (${{ matrix.name || 'windows-x86_64' }})\n"));
  assert.ok(winArm64Build.includes("    name: Dual desktop release (${{ matrix.name || 'windows-aarch64' }})\n"));
  assert.match(desktopBuild, /^    steps: &desktop_build_steps$/m);
  for (const build of [winX64Build, winArm64Build]) {
    assert.match(build, /^    steps: \*desktop_build_steps$/m);
    assert.match(build, /^    permissions: \*desktop_build_permissions$/m);
    assert.match(build, /^    env: \*desktop_build_env$/m);
  }
  const windowsRuntime = releaseJob(workflow, "verify-windows-candidate");
  const linuxRuntime = releaseJob(workflow, "verify-linux-runtime");
  assert.deepEqual(releaseJobNeeds(windowsRuntime).jobs.sort(),
    ["plan-rehearsed-runtime", "publish-desktop-windows-x64", "verify-published-seal"]);
  const arm64Route = /inputs\.mode == 'replay-windows-arm64' && \(!\(([^()]+)\) \|\| needs\.verify-published-seal\.result == 'success'\)/
    .exec(windowsRuntime);
  assert.ok(arm64Route, "explicit Windows ARM64 replay must wait for the published seal");
  assert.deepEqual(arm64Route[1].split("||").map(input => input.trim()).sort(),
    ["inputs.release-run-attempt != '1'", "inputs.release-run-id != ''", "inputs.tag != ''"]);
  assert.match(windowsRuntime, /artifact-ids: \$\{\{ needs\.verify-published-seal\.outputs\.receipt \}\}/);
  assert.match(windowsRuntime, /github\.event_name == 'push' && needs\.publish-desktop-windows-x64\.result == 'success'/);
  assert.match(linuxRuntime, /^    needs: \[publish-desktop, plan-rehearsed-runtime\]$/m);
  assert.match(linuxRuntime, /github\.event_name == 'push' && needs\.publish-desktop\.result == 'success'/);
  assert.match(rehearsal, /^    needs: \[publish-desktop, publish-desktop-windows-x64, publish-desktop-windows-arm64, build-standalone-cli\]$/m);
  assert.equal([...desktopBuild.matchAll(/TAURI_SIGNING_PRIVATE_KEY: \$\{\{ github\.event_name == 'push' && secrets\.TAURI_SIGNING_PRIVATE_KEY \|\| '' \}\}/g)].length, 2);
  assert.match(desktopBuild, /github\.event_name == 'push' && 'release-desktop' \|\| 'desktop-rehearsal'/);
  const desktopUpload = releaseJob(workflow, "upload-desktop");
  assert.match(desktopUpload, /github\.event_name == 'push' && needs\.create-release\.result == 'success'/);
  for (const name of ["publish-desktop", "publish-desktop-windows-x64", "publish-desktop-windows-arm64", "publish-macos"]) {
    assert.ok(desktopUpload.includes("needs." + name + ".result == 'success'"));
  }
  for (const job of [desktopUpload, seal, promote]) {
    assert.match(job, /github\.event_name == 'workflow_dispatch' && inputs\.mode == 'publish-preview-without-macos'/);
    assert.doesNotMatch(job, /continue-on-error/);
  }
  assert.match(desktopUpload, /test "\$GITHUB_REF_TYPE" = tag/);
  assert.ok(desktopUpload.includes('DZC_PRODUCER_IDS: ${{ steps.producers.outputs.ids || steps.fallback.outputs.ids }}'));
  for (const name of ['publish-standalone-cli', 'upload-desktop', 'verify-windows-candidate', 'verify-linux-runtime', 'seal-candidate']) {
    const job = releaseJob(workflow, name);
    assert.match(job, /actions: read/);
    assert.match(job, /github-token: \$\{\{ github\.token \}\}\n\s+run-id: .*github\.run_id.*\n\s+artifact-ids:/);
  }
  assert.match(desktopUpload, /preview-without-macos-plan "\$GITHUB_REF_NAME" "\$GITHUB_SHA" "\$ORIGINAL_RUN" "\$ORIGINAL_ATTEMPT"/);
  assert.match(desktopUpload, /Authorize preview without macOS from \$\{\{ inputs\.release-run-id \}\}\/\$\{\{ inputs\.release-run-attempt \}\}/);
  assert.match(seal, /seal-input-plan/);
  assert.match(seal, /REPORT_IDS: \$\{\{ steps\.reports\.outputs\.report_ids \}\}/);
  assert.deepEqual(releaseJobNeeds(desktopUpload).jobs.sort(),
    ["create-release", "publish-desktop", "publish-desktop-windows-arm64", "publish-desktop-windows-x64", "publish-macos"]);
  assert.match(releaseJob(workflow, "publish-macos"), /uses: \.\/\.github\/workflows\/macos-mygo\.yml/);
  const publishedSeal = releaseJob(workflow, "verify-published-seal");
  const review = releaseJob(workflow, "review-dual-seal");
  const recover = releaseJob(workflow, "recover-dual-release");
  for (const job of [publishedSeal, review, recover]) {
    assert.match(job, /github.event_name == 'workflow_dispatch'/);
    assert.match(job, /RELEASE_RUN: \$\{\{ inputs\.release-run-id \}\}/);
    assert.match(job, /RELEASE_ATTEMPT: \$\{\{ inputs\.release-run-attempt \}\}/);
  }
  assert.match(publishedSeal, /inputs\.mode == 'verify-published-seal'/);
  assert.match(publishedSeal, /permissions:\n      actions: read\n      contents: read\n/);
  assert.match(publishedSeal, /updater-release\.mjs verify-published-seal "\$RELEASE_TAG" "\$RELEASE_RUN" "\$RELEASE_ATTEMPT"/);
  const publishedSealCondition = /^    if: github\.event_name == 'workflow_dispatch' && ([^\r\n]+)$/m.exec(publishedSeal);
  assert.ok(publishedSealCondition, "published seal must be verified on dispatch");
  assert.deepEqual([...publishedSealCondition[1].matchAll(/inputs\.mode == '([^']+)'/g)].map(mode => mode[1]).sort(),
    ["replay-release-recovery", "replay-windows-arm64", "verify-published-seal"]);
  assert.ok(publishedSealCondition[1].includes("inputs.mode == 'replay-windows-arm64' && (" + arm64Route[1] + ")"),
    "the seal job and ARM64 runtime must agree which replay uses explicit inputs");
  assert.match(publishedSeal, /receipt: \$\{\{ steps\.published-proof\.outputs\.artifact-id \}\}/);
  assert.match(publishedSeal, /if: inputs\.mode == 'replay-release-recovery'\n[\s\S]*rehearse-release-recovery\.mjs rehearse/);
  for (const job of [review, recover]) {
    assert.match(job, /inputs\.mode == 'resume-dual-draft'/);
    assert.match(job, /test "\$GITHUB_REF" = refs\/heads\/master/);
  }
  assert.equal([...review.matchAll(/RELEASE_RUN: \$\{\{ inputs\.release-run-id \}\}/g)].length, 2);
  assert.equal([...review.matchAll(/RELEASE_ATTEMPT: \$\{\{ inputs\.release-run-attempt \}\}/g)].length, 2);
  assert.match(review, /updater-release\.mjs seal-recovery-plan[^\n]+"\$RELEASE_MODE"/);
  assert.match(review, /RELEASE_MODE: \$\{\{ inputs\.mode \}\}/);
  assert.match(review, /updater-release\.mjs review-interrupted-seal/);
  for (const job of [review, publishedSeal]) {
    assert.match(job, /run-id: \$\{\{ inputs\.release-run-id \}\}\n\s+artifact-ids: \$\{\{ steps\.plan\.outputs\.local_ids \|\| steps\.plan\.outputs\.report_ids \}\}/);
    assert.match(job, /run-id: \$\{\{ steps\.plan\.outputs\.upstream_run \}\}\n\s+artifact-ids: \$\{\{ steps\.plan\.outputs\.upstream_ids \}\}/);
  }
  assert.match(recover, /needs: review-dual-seal/);
  assert.match(recover, /artifact-ids: \$\{\{ needs\.review-dual-seal\.outputs\.original_receipt_id \}\}/);
  assert.match(recover, /artifact-ids: \$\{\{ needs\.review-dual-seal\.outputs\.review_receipt_id \}\}/);
}

function fixture(t, { host = "x86_64-pc-windows-msvc", target = host, profile = "release", portable = false, omitOutput = false, withDesktop = false } = {}) {
  const temporaryRoot = resolve(tmpdir());
  const directory = mkdtempSync(join(temporaryRoot, "dzc-sidecar-contract-"));
  assert.equal(dirname(resolve(directory)), temporaryRoot);
  t.after(() => rmSync(directory, { recursive: true, force: true }));
  const targetDirectory = join(directory, "custom cargo target");
  const producer = withDesktop ? targetDirectory : join(targetDirectory, "sidecar-build");
  const extension = target.includes("windows") ? ".exe" : "";
  const source = join(producer, target, profile, `dzc${extension}`);
  const serviceSource = join(producer, target, profile, `dzc-service${extension}`);
  const hostDefault = join(targetDirectory, profile, `dzc${host.includes("windows") ? ".exe" : ""}`);
  const cache = join(targetDirectory, "cached-desktop.bin");
  mkdirSync(dirname(hostDefault), { recursive: true });
  writeFileSync(cache, "desktop-feature-cached-artifact");
  linkSync(cache, hostDefault);
  writeFileSync(join(directory, "Cargo.lock"), "locked fixture dependencies\n");
  writeFileSync(join(directory, "package.json"), JSON.stringify({ version: "0.2.0-alpha.1" }));
  const payload = Buffer.from(`standalone:${target}:${profile}:portable=${portable}`);
  const calls = [];
  const run = (command, args, options) => {
    calls.push([command, args]);
    assert.equal(options.cwd, directory);
    if (command === "rustc") {
      assert.deepEqual(args, ["--print", "host-tuple"]);
      return host + "\n";
    }
    if (command === source || command === serviceSource) {
      assert.deepEqual(args, command === source ? ["build-info", "--json"] : ["--build-info"]);
      return JSON.stringify({ component: command === source ? "cli" : "service", component_version: "0.2.0-alpha.1", target,
        linked_components: ["dzc-host", "dzc-service"].map((component) => ({component,version:"0.2.0-alpha.1"})),
        source_revision: "a".repeat(40), build_id: "0.2.0-alpha.1@" + "a".repeat(40), source_state: "verified_checkout" });
    }
    if (command === "git") return "a".repeat(40);
    assert.equal(command, "cargo");
    if (args[0] === "metadata") return JSON.stringify({ target_directory: targetDirectory });
    assert.deepEqual(args, ["build", "--locked", "-p", "dzc-cli", "-p", "dzc-service", "--bin", "dzc", "--bin", "dzc-service",
      "--no-default-features", "--target", target, "--target-dir", producer, "--features", "dzc-cli/native-screen,dzc-service/native-screen",
      ...(profile === "release" ? ["--release"] : []),
      ...(withDesktop ? ["-p", "dezirclip", "--bin", "dezirclip", "--features", "dezirclip/desktop,tauri/custom-protocol"] : []),
      ...(portable ? ["--features", "dzc-cli/portable,dzc-service/portable"] : [])]);
    if (!omitOutput) {
      mkdirSync(dirname(source), { recursive: true });
      writeFileSync(source, payload);
      writeFileSync(serviceSource, Buffer.from("service:"+payload.toString()));
    }
  };
  return { directory, targetDirectory, source, serviceSource, hostDefault, cache, payload, calls, run, host, target };
}

for (const parameters of [
  { host: "x86_64-pc-windows-msvc", profile: "release" },
  { host: "x86_64-pc-windows-msvc", profile: "debug" },
  { host: "x86_64-unknown-linux-gnu", profile: "release" },
  { host: "x86_64-unknown-linux-gnu", profile: "debug" },
]) {
  test(`shared bundle hook stages standalone companions: ${parameters.host} ${parameters.profile}`, (t) => {
    const f = fixture(t, parameters);
    const proof = prepareSidecars({ repoRoot: f.directory, run: f.run, args: ["--phase", "bundle"], env: { TAURI_ENV_DEBUG: String(parameters.profile === "debug"), TAURI_ENV_TARGET_TRIPLE: f.host } });
    assert.equal(proof.sha256, hash(f.payload));
    assert.equal(proof.phase, "bundle");
    assert.equal(proof.binaryPaths.length, 2);
    for (const item of proof.binaryPaths) {
      assert.deepEqual(readFileSync(item.path), f.payload);
      assert.equal(item.sha256, proof.sha256);
    }
    assert.equal(readFileSync(f.cache, "utf8"), "desktop-feature-cached-artifact", "publishing must not mutate Cargo's cached hardlink");
    assert.equal(readFileSync(f.hostDefault, "utf8"), "desktop-feature-cached-artifact");
    const staged = proof.binaryPaths.find((item) => item.role === "external-bin").path;
    assert.deepEqual(JSON.parse(readFileSync(staged + ".proof.json", "utf8")), proof);
    assert.equal(proof.cargoLockSha256, hash(readFileSync(join(f.directory, "Cargo.lock"))));
    assert.equal(f.calls.length, 5, "the helpers share one build and retain distinct identity checks");
    assert.deepEqual(proof.command, proof.serviceHelper.command);
    assert.equal(proof.buildInfoVerification, "executed_native_cli");
    assert.equal(proof.buildInfo.component, "cli");
    assert.equal(proof.serviceHelper.buildInfo.component, "service");
    assert.equal(proof.serviceHelper.binaryPaths.length, 2);
    for (const item of proof.serviceHelper.binaryPaths) {
      assert.equal(hash(readFileSync(item.path)), proof.serviceHelper.sha256);
      assert.deepEqual(readFileSync(item.path), Buffer.from("service:"+f.payload.toString()));
    }
  });
}

test("cross target updates only target and external inputs, preserving host artifacts", (t) => {
  const f = fixture(t, { target: "aarch64-pc-windows-msvc" });
  const proof = prepareSidecars({ repoRoot: f.directory, run: f.run, args: ["--phase", "bundle"], env: { TAURI_ENV_TARGET_TRIPLE: f.target } });
  assert.equal(proof.binaryPaths.length, 2);
  assert.equal(proof.target, f.target);
  assert.equal(proof.buildInfo, null);
  assert.equal(proof.buildInfoVerification, "cross_target_not_executed");
  assert.equal(readFileSync(f.hostDefault, "utf8"), "desktop-feature-cached-artifact");
  assert.deepEqual(readFileSync(proof.source), f.payload);
});

test("native component version and unknown or mismatched identities fail closed", (t) => {
  for (const changed of [
    { component_version: "0.1.20" }, { component: "desktop" }, { build_id: "different-build" },
    { source_revision: null, source_state: "unknown", build_id: "claimed-unknown-build" },
  ]) {
    const f = fixture(t);
    const run = (command, args, options) => {
      const result = f.run(command, args, options);
      return command === f.source ? JSON.stringify({ ...JSON.parse(result), ...changed }) : result;
    };
    assert.throws(() => prepareSidecars({ repoRoot: f.directory, run, args: [], env: {} }), /build identity/);
    assert.equal(readFileSync(f.hostDefault, "utf8"), "desktop-feature-cached-artifact");
  }
});

test("portable no-bundle preparation explicitly matches release and portable features", (t) => {
  const f = fixture(t, { portable: true });
  const proof = prepareSidecars({ repoRoot: f.directory, run: f.run, args: ["--portable", "--release", "--phase", "portable"], env: { TAURI_ENV_DEBUG: "true" } });
  assert.equal(proof.portable, true);
  assert.equal(proof.profile, "release");
  assert.equal(proof.phase, "portable");
  assert.deepEqual(readFileSync(f.hostDefault), f.payload);
});

test("missing explicit-target output fails instead of reusing a desktop executable", (t) => {
  const f = fixture(t, { omitOutput: true });
  assert.throws(() => prepareSidecars({ repoRoot: f.directory, run: f.run, args: [], env: {} }), /ENOENT/);
  assert.equal(readFileSync(f.hostDefault, "utf8"), "desktop-feature-cached-artifact");
  assert.equal(existsSync(join(f.directory, "src-tauri", "binaries")), false);
});

test("invalid hook settings fail closed before building", () => {
  for (const [args, env] of [
    [["--phase", "unknown"], {}], [["--target", "../../escape"], {}], [["--debug", "--release"], {}], [[], { TAURI_ENV_DEBUG: "1" }],
  ]) assert.throws(() => sidecarOptions(args, env));
  assert.equal(sidecarOptions([], {}).profile, "release");
  assert.equal(sidecarOptions([], { TAURI_ENV_DEBUG: "true" }).profile, "debug");
  let calls = 0;
  assert.throws(() => prepareSidecars({ args: [], env: { TAURI_ENV_TARGET_TRIPLE: "../windows" }, run: () => { calls += 1; return "x86_64-pc-windows-msvc"; } }), /Unsupported/);
  assert.equal(calls, 1);
});

test("packaging entry points use the shared hook and portable CLI feature", () => {
  const config = JSON.parse(readFileSync(join(root, "src-tauri/tauri.conf.json"), "utf8"));
  const sidecars = JSON.parse(readFileSync(join(root, "src-tauri/tauri.sidecars.json"), "utf8"));
  const pkg = JSON.parse(readFileSync(join(root, "package.json"), "utf8"));
  assert.equal(config.build.beforeBuildCommand, "pnpm run build");
  assert.equal(sidecars.build.beforeBuildCommand, "pnpm run build && pnpm run tauri:prepare-sidecars --phase build");
  assert.equal(sidecars.build.beforeBundleCommand, "pnpm run tauri:prepare-sidecars --phase bundle");
  assert.deepEqual(sidecars.bundle.externalBin, ["binaries/dzc", "binaries/dzc-service"]);
  assert.match(pkg.scripts["build:portable"], /^tauri build --no-bundle --features portable && pnpm run tauri:prepare-sidecars --portable --release --phase portable && powershell /);
  const native = readFileSync(join(root, "scripts/build-native-windows-fixture.ps1"), "utf8");
  assert.match(native, /'build', '--debug', '--bundles', 'nsis', '--no-sign'/);
  assert.doesNotMatch(native, /beforeBuildCommand\s*=|beforeBundleCommand\s*=/, "the native fixture must not replace the production hooks");
  assert.match(native, /sidecarProof\.phase -ne 'bundle'/);
  assert.equal(pkg.scripts["tauri:build"], "tauri build --config src-tauri/tauri.sidecars.json");
  assert.equal(pkg.scripts["tauri:bundle:rpm"], "node scripts/bundle-rpm.mjs");
  assert.deepEqual(config.bundle.targets, ["nsis", "deb", "appimage"]);
  const workflow = readFileSync(join(root, ".github/workflows/release.yml"), "utf8");
  const rpmStep = workflow.split("- name: Package MyGo Native and the Tauri RPM")[1]?.split("- name: Attach both desktop variants")[0];
  assert(rpmStep);
  assert.match(rpmStep, /if \[\[ "\$RUNNER_OS" == Linux \]\]/);
  assert.match(rpmStep, /node scripts\/bundle-rpm\.mjs --receipt/);
  assert.match(rpmStep, /echo "rpm=\$rpm_path" >> "\$GITHUB_OUTPUT"/);
  assert.match(rpmStep, /--reuse-sidecars/);
  assertReleaseSourceRouting(workflow);
  const desktop = releaseJob(workflow, "publish-desktop");
  for (const [job, targets] of [
    ["publish-desktop", ["linux-x86_64", "linux-aarch64"]],
    ["publish-desktop-windows-x64", ["windows-x86_64"]],
    ["publish-desktop-windows-arm64", ["windows-aarch64"]],
  ]) {
    const section = releaseJob(workflow, job);
    assert.deepEqual([...section.matchAll(/^\s+- name: ((?:windows|linux)-(?:x86_64|aarch64))$/gm)].map(match => match[1]), targets);
  }
  assert.match(desktop, /python scripts\/bundle-mygo\.py --target "\$MYGO_PLATFORM" --sidecars "\$SIDECARS"/);
  assert.match(desktop, /tag="\$GITHUB_REF_NAME"/);
  assert.match(desktop, /node scripts\/set-release-version\.mjs --check "\$tag"/);
  assert.match(desktop, /--revision "\$GITHUB_SHA" --tag "\$DZC_CANDIDATE_TAG" --smoke/);
  assert.doesNotMatch(desktop, /--portable|package-portable\.ps1|portable-release/);
  assert.match(desktop, /prepare-tauri-sidecars\.mjs --with-desktop --release --phase bundle/);
  const compatibility = readFileSync(join(root, "scripts/compat/build-appimage.sh"), "utf8");
  assert.match(desktop, /bash scripts\/compat\/build-appimage\.sh tauri/);
  assert.match(compatibility, /prepare-tauri-sidecars\.mjs --with-desktop --release --phase bundle/);
  assert.match(compatibility, /--bundles deb,appimage/);
  assert.doesNotMatch(compatibility, /TAURI_SIGNING_PRIVATE_KEY/);
  const offline = desktop.indexOf("Open both signed AppImages offline on Ubuntu 22.04");
  assert(offline > desktop.indexOf("updater-release.mjs stage-desktop"));
  assert(offline < desktop.indexOf("Upload the signed desktop build for verification"));
  assert.match(desktop.slice(offline), /--network=none[\s\S]*desktop-candidate:\/packages:ro/);
  assert.match(desktop, /'tauri', 'bundle'/);
  assert.doesNotMatch(desktop, /needs:.*create-release/);
  assert.match(desktop, /updater-release\.mjs stage-desktop/);
  assert.doesNotMatch(desktop, /gh release upload/);
  assert.match(releaseJob(workflow, 'upload-desktop'), /updater-release\.mjs attach-desktop/);
  assert.match(releaseJob(workflow, 'build-standalone-cli'), /package-only: true/);
  assert.match(releaseJob(workflow, 'accept-source'), /uses: \.\/\.github\/workflows\/ci\.yml/);
  assert.doesNotMatch(workflow, /publish-flatpak/);
});

test("release source routing rejects tag mismatch, lost recovery identity or retired operations", () => {
  const workflow = readFileSync(join(root, ".github/workflows/release.yml"), "utf8").replaceAll("\r\n", "\n");
  const changes = [
    ["changed tag source", value => value.replace("source: ${{ github.sha }}", "source: ${{ github.ref_name }}")],
    ["lost prerequisite source", value => value.replace("RELEASE_SOURCE: ${{ needs.create-release.outputs.source }}", "RELEASE_SOURCE: ${{ github.ref_name }}")],
    ["publishes around seal", value => value.replace("needs: [create-release, seal-candidate]", "needs: [create-release]")],
    ["lost immutable asset identity", value => value.replace("SEAL_ID: ${{ needs.seal-candidate.outputs.asset_id }}", "SEAL_ID: 1")],
    ...["verify-published-seal", "review-dual-seal", "recover-dual-release"].map(job => [
      "lost original attempt in " + job,
      value => {
        const section = "\n  " + job + ":" + releaseJob(value, job);
        return value.replace(section, section.replace("RELEASE_ATTEMPT: ${{ inputs.release-run-attempt }}", "RELEASE_ATTEMPT: 1"));
      },
    ]),
    ["publication bypasses interrupted seal review", value => value.replace("    needs: review-dual-seal", "")],
    ["Windows installer check waits on ARM64 too", value => changeReleaseJobNeeds(value, "verify-windows-candidate",
      needs => [...needs, "publish-desktop-windows-arm64"])],
    ["Windows ARM64 replay loses its verified seal prerequisite", value => changeReleaseJobNeeds(value, "verify-windows-candidate",
      needs => needs.filter(job => job !== "verify-published-seal"))],
    ["explicit Windows ARM64 replay bypasses seal verification", value => value.replace(
      "|| needs.verify-published-seal.result == 'success'", "|| true")],
    ["loses the macOS upload prerequisite", value => changeReleaseJobNeeds(value, "upload-desktop",
      needs => needs.filter(name => name !== "publish-macos"))],
    ["push bypasses Mac acceptance", value => value.replace("needs.publish-macos.result == 'success'", "true")],
    ["manual fallback on a branch", value => value.replace('test "$GITHUB_REF_TYPE" = tag', 'true')],
    ["unbound fallback source", value => value.replace("preview-without-macos-plan", "desktop-artifact-ids")],
    ["publication without approved fallback", value => value.replace("inputs.mode == 'publish-preview-without-macos'", "true")],
    ["loses the Windows ARM64 upload prerequisite", value => changeReleaseJobNeeds(value, "upload-desktop",
      needs => needs.filter(job => job !== "publish-desktop-windows-arm64"))],
    ["candidate read permission elevated", value => value.replace("      contents: read\n      actions: read\n    uses: ./.github/workflows/ci.yml", "      contents: write\n      actions: read\n    uses: ./.github/workflows/ci.yml")],
    ["retired operation", value => value.replace(/^(        options: \[[^\n]+)\]$/m, "$1, resume-existing-alpha2]")],
  ];
  for (const [name, change] of changes) {
    const value = change(workflow);
    assert(value !== workflow, `mutation did not apply: ${name}`);
    assert.throws(() => assertReleaseSourceRouting(value), undefined, name);
  }
});

test("RPM metadata derives supported preview and stable versions without build metadata precedence", () => {
  for (const [app, version, release] of [
    ["0.2.0-alpha.0", "0.2.0", "0.alpha.0"], ["0.2.0-alpha.10+ci.22", "0.2.0", "0.alpha.10"],
    ["0.2.0-beta.2", "0.2.0", "0.beta.2"], ["0.2.0-rc.1", "0.2.0", "0.rc.1"],
    ["0.2.0-rc1", "0.2.0", "0.rc1"],
    ["0.2.0", "0.2.0", "1"], ["1.12.300+linux-x64.001", "1.12.300", "1"],
  ]) {
    const override = rpmBundleConfig(app);
    assert.equal(override.version, version);
    assert.equal(override.bundle.linux.rpm.release, release);
    assert.equal(override.bundle.createUpdaterArtifacts, false, "RPM remains a package-manager update path");
  }
  for (const version of ["0.2.0-alpha.01", "0.2.0-preview.1", "0.2.0-alpha-beta.1", "0.2.0-1", "0.2.0-alpha", "01.2.0", "v0.2.0", "0.2.0+", "0.2.0-alpha.1+bad..metadata", "0.2.0-alpha.1\n"]) {
    assert.throws(() => rpmBundleConfig(version), /Unsupported RPM/);
  }
});

test("RPM wrapper invokes only the bundle process and keeps source versions and prepared CLI bytes", (t) => {
  const f = fixture(t, { host: "x86_64-unknown-linux-gnu" });
  prepareSidecars({ repoRoot: f.directory, run: f.run, args: ["--phase", "bundle"], env: {} });
  mkdirSync(join(f.directory, "src-tauri"), { recursive: true });
  const config = JSON.parse(readFileSync(join(root, "src-tauri/tauri.conf.json"), "utf8"));
  config.version = JSON.parse(readFileSync(join(f.directory, "package.json"), "utf8")).version;
  writeFileSync(join(f.directory, "src-tauri/tauri.conf.json"), JSON.stringify(config));
  const protectedPaths = [join(f.directory, "package.json"), join(f.directory, "src-tauri/tauri.conf.json"), join(f.directory, "Cargo.lock"), f.hostDefault];
  const before = protectedPaths.map((path) => hash(readFileSync(path)));
  const env = { CARGO_TARGET_DIR: f.targetDirectory };
  let calls = 0;
  const rpm = Buffer.from("isolated fake RPM output for wrapper invocation contract");
  const result = bundleRpm({ repoRoot: f.directory, platform: "linux", env, run: (command, args, options) => {
    calls += 1;
    assert.equal(options.cwd, f.directory);
    assert.equal(options.env, env);
    if (command === "cargo") {
      assert.deepEqual(args, ["metadata", "--format-version", "1", "--no-deps", "--locked"]);
      return JSON.stringify({ target_directory: f.targetDirectory });
    }
    assert.equal(command, "pnpm");
    assert.deepEqual(args.slice(0, 6), ["exec", "tauri", "bundle", "--bundles", "rpm", "--config"]);
    assert.deepEqual(args.slice(6, 8), ["src-tauri/tauri.sidecars.json", "--config"]);
    assert.deepEqual(JSON.parse(args[8]), rpmBundleConfig("0.2.0-alpha.1"));
    assert.equal(options.stdio, "inherit");
    const directory = join(f.targetDirectory, "release/bundle/rpm");
    mkdirSync(directory, { recursive: true });
    writeFileSync(join(directory, "DezirClip-0.2.0-0.alpha.1.aarch64.rpm"), rpm);
  } });
  assert.equal(calls, 2);
  assert.equal(result.appVersion, "0.2.0-alpha.1");
  assert.equal(result.rpmVersion, "0.2.0");
  assert.equal(result.rpmRelease, "0.alpha.1");
  assert.equal(result.sha256, hash(rpm));
  assert.equal(result.bytes, rpm.length);
  assert.deepEqual(protectedPaths.map((path) => hash(readFileSync(path))), before);
  assert.equal(readFileSync(f.hostDefault, "utf8"), "desktop-feature-cached-artifact");
});

test("RPM wrapper skips Windows before reading files or starting any command", () => {
  const result = bundleRpm({ repoRoot: "missing-fixture", platform: "win32", run: () => { throw new Error("must not execute"); } });
  assert.equal(result.skipped, true);
  for (const env of [{ CARGO_BUILD_TARGET: "aarch64-unknown-linux-gnu" }, { TAURI_ENV_TARGET_TRIPLE: "aarch64-unknown-linux-gnu" }]) {
    assert.throws(() => bundleRpm({ repoRoot: "missing-fixture", platform: "linux", env, run: () => { throw new Error("must not execute"); } }), /native Linux release/);
  }
});

test("release RPM reuses verified sidecars in the explicit target directory", (t) => {
  const f = fixture(t, { host: "aarch64-unknown-linux-gnu", withDesktop: true });
  const env = { DZC_BUILD_REVISION: "a".repeat(40) };
  const proof = prepareSidecars({ repoRoot: f.directory, run: f.run, args: ["--with-desktop", "--release", "--phase", "bundle"], env });
  assert.equal(proof.withDesktop, true);
  assert.equal(proof.source, f.source);
  assert.equal(proof.serviceHelper.source, f.serviceSource);
  assert.equal(f.calls.filter(([command, args]) => command === "cargo" && args[0] === "build").length, 1);
  writeFileSync(join(f.directory, "src-tauri/tauri.conf.json"),
    JSON.stringify({ version: "0.2.0-alpha.1", productName: "DezirClip" }));
  const expected = join(f.targetDirectory, f.target, "release/bundle/rpm/DezirClip-0.2.0-0.alpha.1.aarch64.rpm");
  let bundles = 0;
  const options = { repoRoot: f.directory, platform: "linux", env, reuseSidecars: true,
    run: (command, args, invocation) => {
      if (command !== "pnpm") return f.run(command, args, invocation);
      bundles++;
      assert.deepEqual(args.slice(0, 8), ["exec", "tauri", "bundle", "--target", f.target, "--bundles", "rpm", "--config"]);
      assert.deepEqual(args.slice(8, 10), ["src-tauri/tauri.sidecars.json", "--config"]);
      assert.equal(JSON.parse(args[10]).build.beforeBundleCommand, null);
      mkdirSync(dirname(expected), { recursive: true });
      writeFileSync(expected, "RPM test payload");
    } };
  assert.equal(bundleRpm(options).artifact, expected);
  writeFileSync(f.serviceSource, "changed service payload");
  assert.throws(() => bundleRpm(options), /RPM sidecar differs: dzc-service/);
  assert.equal(bundles, 1);
});

test("RPM wrapper rejects unsupported versions and preserves bundle failures", (t) => {
  const f = fixture(t);
  mkdirSync(join(f.directory, "src-tauri"));
  const configPath = join(f.directory, "src-tauri/tauri.conf.json");
  const writeVersion = (version) => {
    writeFileSync(join(f.directory, "package.json"), JSON.stringify({ version }));
    writeFileSync(configPath, JSON.stringify({ version, productName: "DezirClip" }));
  };
  writeVersion("0.2.0-preview.1");
  assert.throws(() => bundleRpm({ repoRoot: f.directory, platform: "linux", run: () => { throw new Error("must not execute"); } }), /Unsupported RPM/);
  writeVersion("0.2.0-alpha.1");
  const failure = new Error("actual bundler failure");
  assert.throws(() => bundleRpm({ repoRoot: f.directory, platform: "linux", run: (command) => {
    if (command === "cargo") return JSON.stringify({ target_directory: f.targetDirectory });
    throw failure;
  } }), (error) => error === failure);
  writeFileSync(configPath, JSON.stringify({ version: "0.2.0", productName: "DezirClip" }));
  assert.throws(() => bundleRpm({ repoRoot: f.directory, platform: "linux" }), /versions must match/);
});

for (const parameters of [
  { host: "x86_64-pc-windows-msvc" },
  { host: "x86_64-pc-windows-msvc", target: "aarch64-pc-windows-msvc" },
  { host: "x86_64-unknown-linux-gnu" },
  { host: "x86_64-unknown-linux-gnu", target: "aarch64-unknown-linux-gnu" },
]) {
  test("Bundles register each independently staged executable once: " + (parameters.target ?? parameters.host), (t) => {
    const config = JSON.parse(readFileSync(join(root, "src-tauri/tauri.sidecars.json"), "utf8"));
    const manifest = readFileSync(join(root, "src-tauri/Cargo.toml"), "utf8");
    const desktopBinaries = manifest.split(/\r?\n\[\[bin\]\]\r?\n/).slice(1).map(section =>
      /^name\s*=\s*"([^"]+)"/m.exec(section)?.[1]);
    assert.deepEqual(desktopBinaries, ["dezirclip"]);

    const f = fixture(t, parameters);
    const proof = prepareSidecars({ repoRoot: f.directory, run: f.run, args: ["--phase", "bundle"], env: { TAURI_ENV_TARGET_TRIPLE: f.target } });
    const extension = f.target.includes("windows") ? ".exe" : "";
    const stage = (name) => join(f.directory, "src-tauri", name + "-" + f.target + extension);
    const destinations = [...desktopBinaries, ...config.bundle.externalBin.map(name => name.split("/").at(-1))];
    assert.deepEqual(destinations, ["dezirclip", "dzc", "dzc-service"]);
    assert.equal(new Set(destinations).size, destinations.length);
    assert.equal(hash(readFileSync(stage(config.bundle.externalBin[0]))), proof.sha256);
    assert.equal(hash(readFileSync(stage(config.bundle.externalBin[1]))), proof.serviceHelper.sha256);
    assert.deepEqual(readFileSync(f.source), f.payload);
    assert.equal(readFileSync(f.hostDefault, "utf8"), "desktop-feature-cached-artifact");
  });
}

test("native acceptance refuses local execution before any product operation", { skip: process.platform !== "win32" }, () => {
  for (const args of [
    ["scripts/build-native-windows-fixture.ps1", "-Version", "0.2.0-alpha.1", "-Destination", "unused-local-fixture.exe"],
    ["scripts/test-native-windows-upgrade.ps1", "-Scenario", "LegacyUninstall"],
  ]) {
    const result = spawnSync("pwsh", ["-NoProfile", "-File", ...args], {
      cwd: root, encoding: "utf8", env: { ...process.env, GITHUB_ACTIONS: "false", RUNNER_ENVIRONMENT: "local" },
    });
    assert.equal(result.error, undefined);
    assert.notEqual(result.status, 0);
    assert.match(result.stderr, /GitHub-hosted/);
  }
});

const nativeObservation = () => ({ status: "starting", stdout: "", stderr: "" });

test("native writer wait retains output and settles once for real process exits", async () => {
  assert.equal(nativeWriterTimeoutMs, 15000);
  for (const exitCode of [0, 7]) {
    const child = spawn(process.execPath, ["-e", `process.stdout.write('synthetic-output'); process.stderr.write('synthetic-error'); process.exitCode=${exitCode}`],
      { windowsHide: true, stdio: ["ignore", "pipe", "pipe"] });
    const observation = nativeObservation();
    const waiting = waitForNativeProcess(child, observation);
    if (exitCode) await assert.rejects(waiting, /failed \(7\)/);
    else await waiting;
    assert.equal(observation.exitCode, exitCode);
    assert.equal(observation.status, exitCode ? "failed" : "passed");
    assert.equal(observation.stdout, "synthetic-output");
    assert.equal(observation.stderr, "synthetic-error");
  }
});

async function runningNativeChild(t) {
  const source = "process.stdout.write('synthetic-before-timeout'); process.send({ ready: true }); setInterval(() => {}, 1000)";
  const child = spawn(process.execPath, ["-e", source], { windowsHide: true, stdio: ["ignore", "pipe", "pipe", "ipc"] });
  const kill = child.kill.bind(child);
  t.after(() => {
    kill();
    child.stdout.destroy();
    child.stderr.destroy();
    if (child.connected) child.disconnect();
    child.unref();
  });
  await once(child, "message", { signal: AbortSignal.timeout(10000) });
  return { child, kill };
}

test("native writer deadline rejects immediately when its real process cannot be terminated", async t => {
  const { child, kill } = await runningNativeChild(t);
  child.kill = () => false;
  const observation = nativeObservation();
  const started = performance.now();
  await assert.rejects(waitForNativeProcess(child, observation, 150), /timed out/);
  assert(performance.now() - started < 1000, "Cleanup must not add the former two-second grace period");
  assert.equal(observation.status, "timeout");
  await nextTurn();
  assert.equal(observation.killRequested, false);
  assert.equal(child.exitCode, null, "The controlled child is still alive after the failed termination request");
  assert.equal(observation.stdout, "synthetic-before-timeout");
  const finishedAt = observation.finishedAt;
  child.ref();
  const closed = once(child, "close", { signal: AbortSignal.timeout(5000) });
  kill();
  await closed;
  assert.equal(observation.status, "timeout");
  assert.equal(observation.finishedAt, finishedAt);
  assert.equal(observation.exitCode, null);
});
