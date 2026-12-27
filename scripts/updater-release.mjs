import { createHash, createPublicKey, verify } from 'node:crypto';
import { execFileSync } from 'node:child_process';
import { readFileSync, writeFileSync, appendFileSync, mkdtempSync, rmSync, lstatSync, realpathSync,
  openSync, closeSync, fstatSync, readSync, constants, copyFileSync, mkdirSync, readdirSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { basename, dirname, join, resolve } from 'node:path';
import { pathToFileURL } from 'node:url';
import { rpmBundleConfig } from './bundle-rpm.mjs';
import { compareVersions, parseVersion } from './release-semver.mjs';
import { imageUpdateInfo, verifyImageUpdate } from './appimage-update.mjs';
import { dualChannelUpdate, previewImageChannel } from './release-channel.mjs';
import { effectiveJobs, jobOrigin, partitionReports, reportMatches } from './release-attempts.mjs';
import { attachCandidate, candidateBytes, candidateFilename, candidateSealJob, requireCandidateAsset } from './release-candidate.mjs';
import { releaseAssetDownloadArgs, streamReleaseAsset, verifyReleaseAssetDownloads } from './release-asset-readback.mjs';

export { compareVersions, parseVersion } from './release-semver.mjs';

export const repository = 'qiyuanhuakai/dezirclip';
export const channelTag = 'updater-channels';
export const channelUrl = channel => `https://github.com/${repository}/releases/download/${channelTag}/${channel}.json`;
// The pre-0.4 producers and their signed manifests remain reproducible for readback.
export const nativeOnly = version => Boolean(version) && compareVersions(version, '0.4.0-0') >= 0;
const expectedPlatforms = {
  'windows-x86_64': 'x64-setup.exe',
  'windows-aarch64': 'arm64-setup.exe',
  'linux-x86_64': 'amd64.AppImage',
  'linux-aarch64': 'aarch64.AppImage',
};
const mygoAsset = (version, platform) => ({
  'windows-x86_64': `DezirClip-v${version}-windows-x64-MyGo-setup.exe`,
  'windows-aarch64': `DezirClip-v${version}-windows-arm64-MyGo-setup.exe`,
  'darwin-x86_64': `DezirClip-MyGo_${version}_x86_64.dmg`,
  'darwin-aarch64': `DezirClip-MyGo_${version}_aarch64.dmg`,
  'linux-x86_64': `DezirClip-MyGo_${version}_amd64.AppImage`,
  'linux-aarch64': `DezirClip-MyGo_${version}_aarch64.AppImage`,
})[platform];

function decodeBase64(value) {
  if (typeof value !== 'string' || !/^[A-Za-z0-9+/]+={0,2}$/.test(value.trim())) {
    throw new Error('Invalid base64 signing material');
  }
  return Buffer.from(value.trim(), 'base64');
}

export function readPublicKey(encoded) {
  const lines = decodeBase64(encoded).toString('utf8').trim().split(/\r?\n/);
  const packet = decodeBase64(lines[1]);
  if (packet.length !== 42 || packet.subarray(0, 2).toString() !== 'Ed') {
    throw new Error('A real Tauri public signing key must be configured');
  }
  return packet;
}

// Minisign's Ed25519/BLAKE2b format, also used by the official Tauri verifier.
// Both the artifact signature and the trusted-comment signature are mandatory.
export function verifyTauriSignature(data, encodedSignature, encodedPublicKey, version, filename) {
  const publicPacket = readPublicKey(encodedPublicKey);
  const lines = decodeBase64(encodedSignature).toString('utf8').trim().split(/\r?\n/);
  const packet = decodeBase64(lines[1]);
  const globalSignature = decodeBase64(lines[3]);
  if (lines.length !== 4 || !lines[2].startsWith('trusted comment: ')
      || packet.length !== 74 || globalSignature.length !== 64
      || !packet.subarray(2, 10).equals(publicPacket.subarray(2, 10))) {
    throw new Error('Invalid Tauri signature or signing key');
  }
  const algorithm = packet.subarray(0, 2).toString();
  if (!['Ed', 'ED'].includes(algorithm)) throw new Error('Unsupported signature algorithm');
  const comment = lines[2].slice('trusted comment: '.length);
  const key = createPublicKey({ key: Buffer.concat([
    Buffer.from('302a300506032b6570032100', 'hex'), publicPacket.subarray(10),
  ]), format: 'der', type: 'spki' });
  const signature = packet.subarray(10);
  const message = algorithm === 'ED' ? createHash('blake2b512').update(data).digest() : data;
  if (!verify(null, message, key, signature)
      || !verify(null, Buffer.concat([signature, Buffer.from(comment)]), key, globalSignature)) {
    throw new Error('Tauri artifact signature verification failed');
  }
  const fields = comment.split('\t');
  const signedVersions = fields.filter(field => field.startsWith('version:'));
  const signedFiles = fields.filter(field => field.startsWith('file:'));
  if (signedVersions.length !== 1 || parseVersion(signedVersions[0].slice(8)).value !== parseVersion(version).value) {
    throw new Error('Tauri signature does not bind the announced version');
  }
  if (filename && (signedFiles.length !== 1 || signedFiles[0].slice(5) !== filename)) {
    throw new Error('Tauri signature does not bind the artifact filename');
  }
}

export function preflight(config, pkg) {
  readPublicKey(config.plugins?.updater?.pubkey);
  if (config.bundle?.createUpdaterArtifacts !== true
      || config.plugins.updater.requireSignedVersion !== true
      || JSON.stringify(config.plugins.updater.endpoints) !== JSON.stringify(['native-stable', 'native-preview'].map(channelUrl))
      || pkg.devDependencies['@tauri-apps/cli'] !== '2.12.3') {
    throw new Error('Updater signing and fixed endpoint configuration is incomplete');
  }
}

export function makeManifest(version, assets, readAsset, publicKey, notes = '', dual = false) {
  return assembleManifest(version, notes, dual, (name, normalizedVersion) => {
    for (const required of [name, name + '.sig']) {
      if (assets.filter(asset => asset.name === required && asset.size > 0).length !== 1) {
        throw new Error('Missing or duplicate release asset: ' + required);
      }
    }
    const data = readAsset(name);
    const signature = readAsset(name + '.sig').toString('utf8').trim();
    if (data.length !== assets.find(asset => asset.name === name).size) {
      throw new Error('Release asset size differs: ' + name);
    }
    verifyTauriSignature(data, signature, publicKey, normalizedVersion, name);
    return signature;
  }, assets.some(asset => asset.name.endsWith('.dmg')));
}

function assembleManifest(version, notes, dual, readSignature, dmg) {
  const parsed = parseVersion(version);
  const root = 'https://github.com/' + repository + '/releases/download/v' + parsed.value + '/';
  function signedAsset(name) {
    return { url: root + encodeURIComponent(name), signature: readSignature(name, parsed.value) };
  }
  const platforms = dual && nativeOnly(parsed.value) ? {} : Object.fromEntries(Object.entries(expectedPlatforms)
    .map(([platform, suffix]) => [platform, signedAsset(`DezirClip_${parsed.value}_${suffix}`)]));
  const manifest = { version: parsed.value, notes, platforms };
  if (dual) manifest.mygo_platforms = Object.fromEntries(packageTargets(dmg ? 'dmg' : false)
    .map(platform => [platform, signedAsset(mygoAsset(parsed.value, platform))]));
  return manifest;
}

export function promotionChannel(version) { return parseVersion(version).pre.length ? 'preview' : 'stable'; }
const indexName = version => (nativeOnly(version) ? 'native-' : '') + promotionChannel(version);
export function shouldPromote(current, candidate) {
  return !current || compareVersions(candidate, current) > 0;
}

const acceptanceGates = ['public_assets', 'appimage_updates', 'windows_upgrade', 'performance'];
const assetIdentity = assets => !Array.isArray(assets) || assets.length !== 8 ? null : JSON.stringify(
  assets.map(asset => ({ name: asset.name, id: asset.id, size: asset.size,
    updated_at: asset.updated_at, sha256: asset.sha256 })).sort((a, b) => a.name.localeCompare(b.name)));

function readEvidenceJson(path) {
  let descriptor;
  try {
    const info = lstatSync(path);
    if (!info.isFile() || info.isSymbolicLink() || info.size === 0 || info.size > 8 * 1024 * 1024) throw new Error();
    descriptor = openSync(path, constants.O_RDONLY | (constants.O_NOFOLLOW ?? 0));
    const unchanged = observed => observed.isFile() && !observed.isSymbolicLink()
      && observed.dev === info.dev && observed.ino === info.ino && observed.size === info.size
      && observed.mtimeMs === info.mtimeMs && observed.ctimeMs === info.ctimeMs;
    if (!unchanged(fstatSync(descriptor))) throw new Error();
    const buffer = Buffer.alloc(info.size + 1);
    let length = 0;
    while (length < buffer.length) {
      const count = readSync(descriptor, buffer, length, buffer.length - length, null);
      if (!count) break;
      length += count;
    }
    if (length !== info.size || !unchanged(fstatSync(descriptor)) || !unchanged(lstatSync(path))) throw new Error();
    const bytes = buffer.subarray(0, length);
    return { value: JSON.parse(bytes.toString('utf8')), sha256: createHash('sha256').update(bytes).digest('hex') };
  } catch { throw new Error('Public acceptance report is missing, malformed or changed'); }
  finally { if (descriptor !== undefined) closeSync(descriptor); }
}

function acceptanceBundle(path) {
  if (typeof path !== 'string' || !path) throw new Error('Promotion requires an acceptance bundle path');
  const file = resolve(path);
  const root = realpathSync(dirname(file));
  const acceptance = readEvidenceJson(file).value;
  const reports = {};
  for (const gate of acceptanceGates) {
    const reference = acceptance.gates?.[gate];
    const name = reference?.file;
    if (typeof name !== 'string' || !/^[A-Za-z0-9][A-Za-z0-9._-]*\.json$/.test(name)
        || typeof reference.sha256 !== 'string' || !/^[a-f0-9]{64}$/.test(reference.sha256)) {
      throw new Error('Promotion requires completed public acceptance report files');
    }
    const report = readEvidenceJson(join(root, name));
    if (report.sha256 !== reference.sha256 || report.value?.status !== 'passed'
        || report.value.schema_version !== 1 || report.value.kind !== gate
        || report.value.version !== acceptance.version || report.value.source_revision !== acceptance.source_revision
        || report.value.release_id !== acceptance.release_id
        || assetIdentity(report.value.signed_assets) !== assetIdentity(acceptance.signed_assets)
        || !Array.isArray(report.value.checks) || report.value.checks.length === 0
        || report.value.checks.some(check => !check || typeof check.name !== 'string' || !check.name.trim() || check.status !== 'passed')) {
      throw new Error('Promotion requires matching passed public acceptance reports');
    }
    reports[gate] = report.sha256;
  }
  return { acceptance, reports };
}

function gh(args, binary = false) {
  return execFileSync('gh', args, { encoding: binary ? undefined : 'utf8',
    maxBuffer: 1024 * 1024 * 1024, stdio: ['ignore', 'pipe', 'pipe'] });
}
function githubClient(transport, paginateAssets = false) {
  const api = path => JSON.parse(transport(['api', `repos/${repository}/${path}`]));
  function releaseByTag(tag, optional = false) {
    // The by-tag endpoint only returns published releases. Authenticated, fully
    // paginated listing includes drafts; only a successful empty match is absent.
    const pages = JSON.parse(transport([
      'api', `repos/${repository}/releases?per_page=100`, '--paginate', '--slurp',
    ]));
    if (!Array.isArray(pages) || pages.some(page => !Array.isArray(page))) {
      throw new Error('GitHub release listing is incomplete');
    }
    const matches = pages.flat().filter(release => release.tag_name === tag);
    if (!matches.length && optional) return null;
    if (matches.length !== 1 || !Number.isSafeInteger(matches[0].id) || matches[0].id <= 0) {
      throw new Error(`Missing or ambiguous GitHub release: ${tag}`);
    }
    const release = api(`releases/${matches[0].id}`);
    if (release.id !== matches[0].id || release.tag_name !== tag) {
      throw new Error('GitHub release identity changed during lookup');
    }
    if (paginateAssets) {
      const assetPages = JSON.parse(transport(['api',
        `repos/${repository}/releases/${release.id}/assets?per_page=100`, '--paginate', '--slurp']));
      if (!Array.isArray(assetPages) || !assetPages.length || assetPages.some(page => !Array.isArray(page))) {
        throw new Error('GitHub release asset listing is incomplete');
      }
      release.assets = assetPages.flat();
    }
    return release;
  }
  function downloadAsset(asset) {
    return transport(releaseAssetDownloadArgs(repository, asset.id), true);
  }
  function moveAsset(asset, name) {
    return JSON.parse(transport(['api', `repos/${repository}/releases/assets/${asset.id}`,
      '-X', 'PATCH', '-f', `name=${name}`]));
  }
  function releaseTag(tag) {
    let object = api(`git/ref/tags/${encodeURIComponent(tag)}`).object;
    let subject = '';
    for (let depth = 0; object.type === 'tag' && depth < 8; depth++) {
      const annotation = api(`git/tags/${object.sha}`);
      if (depth === 0) subject = annotation.message?.split(/\r?\n/, 1)[0];
      object = annotation.object;
    }
    if (object.type !== 'commit' || !/^[a-f0-9]{40}$/.test(object.sha)) {
      throw new Error('Release tag does not resolve to a Git commit');
    }
    return { commit: object.sha, subject };
  }
  return { releaseByTag, downloadAsset, moveAsset, releaseTag, releaseCommit: tag => releaseTag(tag).commit };
}

// actions/checkout may re-fetch the local tag as a bare commit. Only the
// remote tag object still carries the original review instruction.
export function reviewBeforeSeal(tag, source, transport = gh) {
  const version = parseVersion(tag);
  const { commit, subject } = githubClient(transport).releaseTag(tag);
  if (commit !== source) throw new Error('Release tag changed after the push');
  return version.pre.length > 0 && subject === 'review-before-seal';
}

const publisherJobs = [
  'Verify signed artifacts and publish before public acceptance',
  'Verify signed artifacts, publish and synchronize update channel',
];
const releaseGateJobs = [
  'Collect actual final package identities / Bind final source and all fourteen assets',
  'Verify actual signed Windows upgrades / Bind all actual final installer upgrades',
];
const mygoJob = 'Windows x64 MyGo test download';
const requiresMyGo = version => compareVersions(version, '0.2.0-alpha.9') >= 0;
const requiresFullSourceAcceptance = version => compareVersions(version, '0.2.0-alpha.10') >= 0;
const fullSourceJobs = [
  'Full source acceptance / Frontend',
  ...['windows-x86_64', 'windows-aarch64', 'linux-x86_64', 'linux-aarch64'].map(platform => `Full source acceptance / Tauri backend (${platform})`),
  ...['LegacyUninstall', 'OldToNew', 'PublishedAlphaToAlpha', 'OwnedUpgrade', 'OwnedExternalEdit', 'DeniedGuiUpgrade'].map(scenario => `Full source acceptance / Native NSIS (${scenario})`),
  ...['linux-x86_64', 'linux-aarch64'].map(platform => `Full source acceptance / Verified Flatpak / Flatpak (${platform})`),
];
const nativeReleaseJobs = [
  'Create GitHub release', 'Publish verified standalone archives',
  ...Object.keys(expectedPlatforms).map(platform => `Tauri release (${platform})`),
  ...Object.keys(expectedPlatforms).map(platform => `Build compatible standalone CLI / Standalone (${platform})`),
  ...['linux-x86_64', 'linux-aarch64'].map(platform => `Verified Flatpak release / Flatpak (${platform})`),
  'Verify actual signed Windows upgrades / Verify final signed upgrade inputs',
  ...Object.keys(expectedPlatforms).map(platform => `Collect actual final package identities / Release identities (${platform})`),
  ...['LegacyToAlpha2', 'PublishedAlphaToAlpha2', 'PublishedAlpha2ToRelease']
    .map(scenario => `Verify actual signed Windows upgrades / Final published upgrade (${scenario})`),
];
const desktopBuildJobs = native => Object.keys(expectedPlatforms).map(target => desktopProducer(target, native));
const desktopReleaseJobs = native => ['Create GitHub release', 'Publish verified standalone archives',
  ...desktopBuildJobs(native), ...Object.keys(expectedPlatforms).map(platform => `Build compatible standalone CLI / Standalone (${platform})`)];
const archPackagingStep = 'Build Arch Linux packages and AUR recipes';
const sourceJobs = native => [
  native ? 'Native contracts' : 'Frontend', 'Select desktop acceptance targets', 'Bind candidate source',
  ...['linux-x86_64', 'windows-x86_64'].map(name => `${native ? 'Native desktop' : 'Tauri backend'} (${name})`),
  ...['ubuntu-24.04', 'windows-latest'].flatMap(os => [
    `Go development (${os})`, `Rust development (${os}, core-tests)`, `Rust development (${os}, desktop-check)`,
  ]),
].map(name => `Source acceptance / ${name}`);
const desktopUploadJob = 'Upload verified desktop assets';
const desktopRehearsalJob = 'Verify rehearsed release archives';
const rehearsalRuntimePlanJob = 'Resolve completed rehearsal artifacts';
const sealReviewJob = 'Review interrupted release seal';
const publishedSealVerificationJob = 'Verify published candidate seal';
const optionalReleaseJobs = [
  'Synchronize an already published update channel', 'Supplement published MyGo installer',
  'Resume verified publication or synchronize update channel', 'Publish the fixed historical recovery',
  'Resume dual-desktop publication or synchronize its channel', sealReviewJob, publishedSealVerificationJob,
  desktopRehearsalJob, rehearsalRuntimePlanJob,
  'Collect actual final package identities', 'Verify actual signed Windows upgrades',
  'Full source acceptance / Published Windows memory comparison', 'Full source acceptance / native-file-drag',
  'Full source acceptance / Optional Windows Surface comparison or crash diagnostics',
  ...['Published Windows memory comparison', 'native-file-drag', 'Compatible standalone CLI', 'Darwin native foundations',
    'Build shared native NSIS fixtures', 'Native NSIS (${{ matrix.scenario }})', 'Verified Flatpak', 'MyGo installer acceptance',
    'Optional Windows Surface comparison or crash diagnostics', 'Windows Surface comparison or crash diagnostics',
    'Diagnose Windows Service startup'].map(name => `Source acceptance / ${name}`),
];

function releaseAttemptJobs(transport, runId, runAttempt, commit) {
  const pages = JSON.parse(transport(['api',
    `repos/${repository}/actions/runs/${runId}/attempts/${runAttempt}/jobs?per_page=100`, '--paginate', '--slurp']));
  const count = pages?.[0]?.total_count;
  if (!Array.isArray(pages) || !pages.length || !Number.isSafeInteger(count) || count <= 0
      || pages.some(page => page.total_count !== count || !Array.isArray(page.jobs))) {
    throw new Error('Release attempt job listing is incomplete');
  }
  const jobs = pages.flatMap(page => page.jobs);
  if (jobs.length !== count || new Set(jobs.map(job => job.id)).size !== count
      || new Set(jobs.map(job => job.name)).size !== count
      || jobs.some(job => !Number.isSafeInteger(job.id) || job.id <= 0 || typeof job.name !== 'string'
        || !job.name.trim() || job.run_id !== Number(runId) || job.run_attempt !== Number(runAttempt)
        || job.head_sha !== commit)) {
    throw new Error('Release attempt jobs have missing or conflicting identities');
  }
  return jobs;
}

function releaseJobsThrough(transport, runId, attempt, commit, required, current) {
  return effectiveJobs(attempt, required, n => n === Number(attempt) && current
    ? current : releaseAttemptJobs(transport, runId, n, commit));
}

function desktopGates(tag) {
  const native = nativeOnly(tag);
  return [...desktopReleaseJobs(native), ...sourceJobs(native), ...installerVariants(native).map(windowsCandidateJob),
    ...linuxTargets.map(linuxRuntimeJob)];
}

function matchesReleaseRun(value, workflow, event, tag, commit, runId) {
  return value?.id === Number(runId) && value.workflow_id === workflow.id && value.path === '.github/workflows/release.yml'
    && value.event === event && value.head_branch === tag && value.head_sha === commit
    && value.repository?.full_name === repository && value.head_repository?.full_name === repository;
}

// Only an explicit dispatch on the original prerelease tag can omit the Mac
// pair. The failed run is immutable input, never treated as a successful run.
function previewSource(transport, workflow, tag, source, runId, attempt) {
  if (!parseVersion(tag).pre.length || ![runId, attempt].every(n => /^[1-9]\d*$/.test(n) && Number.isSafeInteger(Number(n)))) {
    throw new Error('Omitting macOS requires a prerelease tag and exact Release run and attempt');
  }
  const route = `repos/${repository}/actions/runs/${runId}`;
  for (const path of [route, route + '/attempts/' + attempt]) {
    const record = JSON.parse(transport(['api', path]));
    if (!matchesReleaseRun(record, workflow, 'push', tag, source, runId) || record.run_attempt !== Number(attempt)
        || record.status !== 'completed' || !['failure', 'cancelled', 'timed_out'].includes(record.conclusion)) {
      throw new Error('Expected the latest failed push of this preview tag and commit');
    }
  }
  const required = desktopGates(tag);
  const macNames = dmgTargets.map(macProducer);
  const jobs = releaseJobsThrough(transport, runId, attempt, source, [...required, ...macNames]);
  const mac = macNames.map(name => jobs.find(job => job.name === name));
  const passed = job => job?.status === 'completed' && job.conclusion === 'success';
  const downstream = [desktopUploadJob, candidateSealJob, ...publisherJobs];
  const neverStarted = job => job.status === 'completed' && (job.conclusion === 'skipped' ||
    (job.conclusion === 'cancelled' && !job.runner_id && Array.isArray(job.steps) && !job.steps.length));
  if (!mac.every(job => job?.status === 'completed' && ['success', 'failure', 'cancelled', 'timed_out'].includes(job.conclusion))
      || mac.every(passed) || !required.every(name => passed(jobs.find(job => job.name === name)))
      || jobs.some(job => downstream.includes(job.name) ? !neverStarted(job)
        : !mac.includes(job) && !passed(job) && !(job.status === 'completed' && job.conclusion === 'skipped'
          && ['MyGo macOS / readback', ...optionalReleaseJobs].includes(job.name)))) {
    throw new Error('Only unsealed previews blocked exclusively by macOS may omit both DMGs');
  }
  const builds = jobs.filter(job => required.includes(job.name));
  const arch = builds.find(job => job.name === desktopProducer('linux-x86_64', nativeOnly(tag))).steps?.filter(s => s.name === archPackagingStep);
  if (arch?.length !== 1 || !passed(arch[0])) throw new Error('Missing successful Arch packaging step');
  return { jobs: builds, origin: { run_id: Number(runId), run_attempt: Number(attempt),
    omitted: mac.map(({ id, name, run_attempt, conclusion }) => ({ id, name, run_attempt, conclusion })) } };
}

function previewDispatchJobs(transport, workflow, tag, source, runId, attempt, current) {
  const local = releaseJobsThrough(transport, runId, attempt, source, [desktopUploadJob], current);
  const names = [desktopUploadJob, candidateSealJob, publisherJobs[1]];
  const upload = local.find(job => job.name === desktopUploadJob);
  const authorizations = upload?.steps?.filter(step => step.name.startsWith('Authorize preview without macOS from ')) ?? [];
  const [authorization] = authorizations;
  const match = /^Authorize preview without macOS from ([1-9]\d*)\/([1-9]\d*)$/.exec(authorization?.name);
  if (authorizations.length !== 1 || !match || authorization.status !== 'completed' || authorization.conclusion !== 'success'
      || !local.some(job => job.name === candidateSealJob)
      || local.some(job => !names.includes(job.name) && !(job.status === 'completed' && job.conclusion === 'skipped'))) {
    throw new Error('No authorized preview-only release dispatch');
  }
  const upstream = previewSource(transport, workflow, tag, source, match[1], match[2]);
  return { jobs: [...upstream.jobs, ...local.filter(job => names.includes(job.name))], origin: upstream.origin };
}

function verifiedReleaseRun(transport, tag, commit, runId, runAttempt,
  { repair = false, dual = false, sealing = false, reviewInterruptedSeal = false } = {}) {
  if (!/^[1-9]\d*$/.test(String(runId)) || !Number.isSafeInteger(Number(runId))
      || !/^[1-9]\d*$/.test(String(runAttempt)) || !Number.isSafeInteger(Number(runAttempt))) {
    throw new Error('Synchronization requires an exact Release run and attempt');
  }
  const api = route => JSON.parse(transport(['api', `repos/${repository}/${route}`]));
  const workflow = api('actions/workflows/release.yml');
  const run = api(`actions/runs/${runId}/attempts/${runAttempt}`);
  const latest = api(`actions/runs/${runId}`);
  const withoutMac = dual && run.event === 'workflow_dispatch' && parseVersion(tag).pre.length > 0;
  const sameRun = value => matchesReleaseRun(value, workflow, withoutMac ? 'workflow_dispatch' : 'push', tag, commit, runId);
  const validRun = value => sameRun(value) && value.run_attempt === Number(runAttempt)
    && ((value.status === 'in_progress' && value.conclusion === null)
      || (value.status === 'completed' && (value.conclusion === 'success'
        || repair && (value.conclusion === 'failure' || dual && value.conclusion === 'cancelled'))));
  const historicalAttempt = repair && dual && sameRun(latest)
    && latest.status === 'completed' && Number.isSafeInteger(latest.run_attempt) && latest.run_attempt > Number(runAttempt);
  if (!Number.isSafeInteger(workflow?.id) || workflow.id <= 0 || workflow.path !== '.github/workflows/release.yml'
      || workflow.state !== 'active' || !validRun(run)
      || (!historicalAttempt && (!validRun(latest) || latest.status !== run.status || latest.conclusion !== run.conclusion))) {
    throw new Error('Release workflow run/source/attempt is not eligible for synchronization');
  }
  const current = releaseAttemptJobs(transport, runId, runAttempt, commit);
  const retry = dual && Number(runAttempt) > 1 && current.some(job => job.name === candidateSealJob);
  const fallback = withoutMac && previewDispatchJobs(transport, workflow, tag, commit, runId, runAttempt, current);
  const jobs = fallback ? fallback.jobs : retry ? releaseJobsThrough(transport, runId, runAttempt, commit,
    [...desktopGates(tag), desktopUploadJob, ...dmgTargets.map(macProducer)], current) : current;
  // Older sealed releases have neither the macOS producer nor its upload step.
  const dmg = dual && !withoutMac && jobs.some(job => dmgTargets.some(target => job.name === macProducer(target)) ||
    (job.name === desktopUploadJob && job.steps?.some(step => step.name === 'Resolve desktop producer artifact IDs including DMGs')));
  const mac = dmg ? 'dmg' : dual && jobs.some(job => job.name === macJob || (job.name === desktopUploadJob &&
    job.steps?.some(step => step.name === "Resolve desktop producer artifact IDs including macOS")));
  const native = dual && nativeOnly(tag);
  const candidateSourceJobs = sourceJobs(native);
  const requiredDesktop = desktopReleaseJobs(native);
  if (native && (!withoutMac && !dmg || !jobs.some(job => job.name === candidateSealJob))) {
    throw new Error('Native releases require a seal and both macOS producers unless explicitly omitted for preview');
  }
  const archSteps = dual ? (jobs.find(job => job.name === desktopProducer('linux-x86_64', native))?.steps ?? [])
    .filter(step => step.name === archPackagingStep) : [];
  if (archSteps.length > 1 || archSteps.some(step => step.status !== 'completed' || step.conclusion !== 'success')) {
    throw new Error('Arch Linux package verification did not succeed');
  }
  const currentContract = dual && (archSteps.length === 1 || jobs.some(job => candidateSourceJobs.includes(job.name)));
  if (currentContract && archSteps.length === 0) throw new Error('Arch Linux package verification did not execute');
  const windowsJobs = installerVariants(native).map(windowsCandidateJob);
  const linuxJobs = linuxTargets.map(linuxRuntimeJob);
  const seal = dual ? jobs.find(job => job.name === candidateSealJob) : undefined;
  const windowsCandidateGate = dual && (seal !== undefined || jobs.some(job => windowsJobs.includes(job.name)));
  const linuxRuntimeGate = dual && (seal !== undefined || jobs.some(job => linuxJobs.includes(job.name)));
  const cancelledPublisher = repair && seal && run.conclusion === 'cancelled';
  const failedSeal = run.conclusion === 'failure' && seal?.conclusion === 'failure';
  const interruptedSeal = reviewInterruptedSeal && repair && run.status === 'completed'
    && seal?.status === 'completed'
    && ((cancelledPublisher && seal.conclusion === 'cancelled') || failedSeal);
  if (interruptedSeal && !(Date.parse(seal.completed_at) >= Date.parse(seal.started_at))) {
    throw new Error('The interrupted seal has no bounded original job interval');
  }
  if ((seal && !currentContract) || (historicalAttempt && (!seal || run.status !== 'completed')) || (run.conclusion === 'cancelled' && !cancelledPublisher)
      || (sealing && (run.status !== 'in_progress' || seal?.status !== 'in_progress' || seal.conclusion !== null))) {
    throw new Error('The release has no eligible candidate seal');
  }
  const requiredJobs = dual
    ? [...(currentContract ? [...requiredDesktop, desktopUploadJob, ...candidateSourceJobs] : requiredDesktop),
      ...(windowsCandidateGate ? windowsJobs : []), ...(linuxRuntimeGate ? linuxJobs : []), ...macTargets(mac).map(macProducer)]
    : [...releaseGateJobs, ...nativeReleaseJobs];
  const publishers = jobs.filter(job => publisherJobs.includes(job.name));
  const publisher = publishers[0];
  const skippedSeal = reviewInterruptedSeal && repair && currentContract
    && run.status === 'completed' && run.conclusion === 'success'
    && seal?.status === 'completed' && seal.conclusion === 'skipped'
    && publisher?.status === 'completed' && publisher.conclusion === 'skipped'
    && Number.isFinite(Date.parse(seal.completed_at));
  if ((sealing || interruptedSeal ? publishers.length > 1 : publishers.length !== 1)
      || (!dual && requiresMyGo(tag) && jobs.filter(job => job.name === mygoJob).length !== 1)
      || (!dual && requiresFullSourceAcceptance(tag) && fullSourceJobs.some(name => !jobs.some(job => job.name === name && job.conclusion === 'success')))
      || jobs.some(job => !(job.status === 'completed' && job.conclusion === 'success')
      // macos-mygo.yml runs this extra readback on branches only. For tags,
      // both DMG producers and the desktop upload readback remain mandatory.
      && !((optionalReleaseJobs.includes(job.name) || (dmg && job.name === 'MyGo macOS / readback'))
        && job.status === 'completed' && job.conclusion === 'skipped')
      && !((sealing || interruptedSeal || skippedSeal) && job === seal)
      && !(sealing && job === publisher && ['queued', 'waiting', 'requested', 'pending'].includes(job.status))
      && !(repair && job === publisher && job.status === 'completed' && job.conclusion === 'failure')
      && !((skippedSeal || interruptedSeal) && job === publisher && job.status === 'completed' && job.conclusion === 'skipped')
      && !(cancelledPublisher && job === publisher && job.status === 'completed' && ['cancelled', 'skipped'].includes(job.conclusion))
      && !(job === publisher && job.status === 'in_progress' && job.conclusion === null))
      || (run.status === 'completed' && publisher && publisher.status !== 'completed')
      || (run.conclusion === 'failure' && (interruptedSeal
        ? publisher && publisher.conclusion !== 'skipped' : publisher?.conclusion !== 'failure'))
      || (cancelledPublisher && publisher && !['cancelled', 'skipped'].includes(publisher.conclusion))
      || (run.conclusion === 'success' && !skippedSeal && publisher?.conclusion !== 'success')
      || requiredJobs.some(name => !jobs.some(job => job.name === name && job.status === 'completed' && job.conclusion === 'success'))) {
    throw new Error('Release native identity/upgrade gates or another job have not succeeded');
  }
  const uploaders = [desktopUploadJob, 'Publish verified standalone archives'];
  const identities = seal ? jobs.filter(job => uploaders.includes(job.name))
    : dual ? jobs.filter(job => requiredDesktop.includes(job.name) || job.name === desktopUploadJob) : Object.keys(expectedPlatforms)
    .map(platform => jobs.find(job => job.name === `Collect actual final package identities / Release identities (${platform})`));
  const times = identities.map(job => Date.parse(dual ? job.completed_at : job.started_at));
  if (times.some(time => !Number.isFinite(time))) {
    throw new Error('Native release identity times are missing');
  }
  return { run_id: Number(runId), run_attempt: Number(runAttempt), workflow_id: workflow.id,
    ...(native ? { native_only: true } : {}),
    ...(fallback ? { preview_without_macos: fallback.origin } : {}),
    status: run.status, conclusion: run.conclusion, asset_cutoff: dual ? Math.max(...times) : Math.min(...times),
    ...(dual ? { run_started_at: run.run_started_at, arch_packages: archSteps.length === 1, ...(mac ? { mac } : {}), source_acceptance: currentContract,
      windows_candidate_gate: windowsCandidateGate, linux_runtime_gate: linuxRuntimeGate,
      ...(seal ? { seal: { id: seal.id, started_at: seal.started_at, completed_at: sealing ? null : seal.completed_at,
        ...(interruptedSeal ? { interrupted: true } : {}), ...(skippedSeal ? { skipped: true } : {}) },
        product_cutoffs: Object.fromEntries(uploaders.map(name => [name, Date.parse(jobs.find(job => job.name === name).completed_at)])) } : {}) } : {}),
    jobs: jobs.map(job => ({ id: job.id, name: job.name, status: job.status, conclusion: job.conclusion,
      ...(job.run_attempt !== Number(runAttempt) || job.run_id !== Number(runId)
        ? { run_id: job.run_id, run_attempt: job.run_attempt } : {}),
      started_at: job.started_at, ...(seal ? { completed_at: job.completed_at } : {}) })).sort((a, b) => a.id - b.id) };
}

// Historical Universal ZIP receipts remain reproducible. New runs bind two separate DMG producers.
export const desktopReleaseTargets = Object.freeze(Object.keys(expectedPlatforms));
const macTarget = "darwin-universal";
const macJob = "MyGo macOS / Universal app";
const dmgTargets = ['darwin-x86_64', 'darwin-aarch64'];
const macTargets = mac => mac === 'dmg' ? dmgTargets : mac ? [macTarget] : [];
const macProducer = target => target === macTarget ? macJob : `MyGo macOS / DMG (${target})`;
const desktopProducer = (target, native) => target.startsWith('darwin-') ? macProducer(target)
  : `${native ? 'Native' : 'Dual'} desktop release (${target})`;
const cliProducer = target => `Build compatible standalone CLI / Standalone (${target})`;
const packageTargets = mac => [...desktopReleaseTargets, ...macTargets(mac)];

export function expectedDesktopCandidateFiles(version, target, archPackages = true) {
  const { value } = parseVersion(version);
  if (dmgTargets.includes(target)) {
    const name = mygoAsset(value, target);
    return [name, name + '.sig'];
  }
  if (target === macTarget) return ["DezirClip-MyGo_" + value + "_universal.app.zip"];
  if (!desktopReleaseTargets.includes(target)) throw new Error("Invalid desktop release target");
  const native = nativeOnly(value);
  const variants = (old, current) => native ? [current] : [old, current];
  const signed = variants(`DezirClip_${value}_${expectedPlatforms[target]}`, mygoAsset(value, target));
  const names = [];
  if (target.startsWith('linux-')) {
    if (compareVersions(value, '0.3.3') >= 0) names.push(...signed.map(name => name + '.zsync'));
    const amd64 = target === 'linux-x86_64';
    const debArch = amd64 ? 'amd64' : 'arm64';
    const rpmArch = amd64 ? 'x86_64' : 'aarch64';
    signed.push(...variants(`DezirClip_${value}_${debArch}.deb`, `DezirClip-MyGo_${value}_${debArch}.deb`));
    const rpm = rpmBundleConfig(value);
    const rpmSuffix = `${rpm.version}-${rpm.bundle.linux.rpm.release}.${rpmArch}.rpm`;
    const signedRpm = compareVersions(value, '0.3.0-alpha.4') >= 0;
    (signedRpm ? signed : names).push(...variants(`DezirClip-${rpmSuffix}`, `DezirClip-MyGo-${rpmSuffix}`));
    if (amd64 && archPackages) {
      const match = /^([0-9]+\.[0-9]+\.[0-9]+)(?:-([a-z]+)\.?([0-9]+))?$/.exec(value);
      if (!match) throw new Error('Invalid Arch Linux package version');
      const pkgver = match.slice(1).join('');
      names.push(...variants('dezirclip-bin', 'dezirclip-mygo-bin').flatMap(name =>
        [`${name}-${pkgver}-1-x86_64.pkg.tar.zst`, `${name}-${pkgver}-1.src.tar.gz`]));
    }
  }
  return [...names, ...signed.flatMap(name => [name, `${name}.sig`])];
}

const desktopBuildReceipt = 'desktop-build.json';
const digest = bytes => createHash('sha256').update(bytes).digest('hex');

function localReleaseAsset(path) {
  const stat = lstatSync(path);
  if (!stat.isFile() || !stat.size) throw new Error(`Invalid release asset: ${basename(path)}`);
  const bytes = readFileSync(path);
  if (bytes.length !== stat.size) throw new Error(`Release asset changed while reading: ${basename(path)}`);
  return { name: basename(path), size: bytes.length, sha256: digest(bytes) };
}

function requireExactNames(actual, expected, context) {
  if (actual.length !== expected.length || new Set(actual).size !== expected.length ||
      expected.some(name => !actual.includes(name))) {
    throw new Error(`Release asset inventory differs: ${context}`);
  }
}

export function stageDesktopCandidate({ tag, source, target, runId, attempt, destination, files, rehearsalPublicKey }) {
  if (!/^v[0-9]/.test(tag) || !/^[a-f0-9]{40}$/.test(source) ||
      !/^[1-9][0-9]*$/.test(runId) || !/^[1-9][0-9]*$/.test(attempt)) {
    throw new Error("Invalid desktop build provenance");
  }
  const expected = expectedDesktopCandidateFiles(tag, target);
  requireExactNames(files.map(file => basename(file)), expected, target);
  if (rehearsalPublicKey !== undefined) readPublicKey(rehearsalPublicKey);
  const inputs = files.map(file => ({ file, ...localReleaseAsset(file) }));
  mkdirSync(destination);
  const assets = inputs.map(({ file, name, size, sha256 }) => {
    const staged = join(destination, name);
    copyFileSync(file, staged, constants.COPYFILE_EXCL);
    const asset = localReleaseAsset(staged);
    if (asset.size !== size || asset.sha256 !== sha256) throw new Error(`Desktop staging changed ${name}`);
    return asset;
  });
  writeFileSync(join(destination, desktopBuildReceipt), JSON.stringify({
    schema_version: 1, tag, source_revision: source, target, run_id: runId, run_attempt: attempt, assets,
    ...(rehearsalPublicKey === undefined ? {} : { rehearsal_public_key: rehearsalPublicKey }),
  }, null, 2) + '\n', { flag: 'wx' });
}

export function readDesktopCandidates({ tag, source, runId, attempt, directory, rehearsal = false, mac = false, attempts = {} }) {
  const artifactName = rehearsal ? desktopRehearsalArtifact : desktopProducerArtifact;
  const targets = packageTargets(mac);
  const names = targets.map(target => artifactName(target, attempts[target] ?? attempt));
  requireExactNames(readdirSync(directory), names, 'producer artifacts');
  return targets.flatMap((target, index) => readDesktopCandidate({
    tag, source, runId, attempt: attempts[target] ?? attempt, target, directory: join(directory, names[index]), rehearsal,
  }));
}

function readDesktopCandidate({ tag, source, runId, attempt, target, directory, rehearsal = false }) {
  if (!lstatSync(directory).isDirectory()) throw new Error(`Invalid desktop producer directory: ${target}`);
  const expected = expectedDesktopCandidateFiles(tag, target);
  requireExactNames(readdirSync(directory), [...expected, desktopBuildReceipt], target);
  const { value: receipt } = readEvidenceJson(join(directory, desktopBuildReceipt));
  if (receipt.schema_version !== 1 || receipt.tag !== tag || receipt.source_revision !== source ||
      receipt.target !== target || receipt.run_id !== runId || receipt.run_attempt !== attempt || !Array.isArray(receipt.assets)) {
    throw new Error(`Desktop receipt has the wrong provenance: ${target}`);
  }
  if (Object.hasOwn(receipt, 'rehearsal_public_key') !== rehearsal) {
    throw new Error(`Desktop receipt has the wrong signing purpose: ${target}`);
  }
  const rehearsalPublicKey = receipt.rehearsal_public_key;
  if (rehearsal) readPublicKey(rehearsalPublicKey);
  requireExactNames(receipt.assets.map(asset => asset.name), expected, target);
  return receipt.assets.map(asset => {
    const path = join(directory, asset.name);
    const actual = localReleaseAsset(path);
    if (actual.size !== asset.size || actual.sha256 !== asset.sha256) throw new Error(`Desktop asset digest differs: ${asset.name}`);
    return { ...actual, path, target, ...(rehearsal ? { rehearsalPublicKey } : {}) };
  });
}

function candidateArtifactIds({ source, runId, attempt, attempts = {} }, nameForTarget, transport, targets = desktopReleaseTargets) {
  if (!/^[1-9][0-9]*$/.test(attempt)) throw new Error("Invalid candidate artifact provenance");
  return candidateArtifacts(source, runId, targets.map(target => nameForTarget(target, attempts[target] ?? attempt)), transport)
    .map(artifact => artifact.id);
}

function candidateArtifacts(source, runId, names, transport) {
  if (!/^[a-f0-9]{40}$/.test(source) || !/^[1-9][0-9]*$/.test(runId) ||
      new Set(names).size !== names.length) throw new Error("Invalid candidate artifact provenance");
  const pages = JSON.parse(transport(['api', `repos/${repository}/actions/runs/${runId}/artifacts?per_page=100`,
    '--paginate', '--slurp']));
  if (!Array.isArray(pages) || !pages.length || pages.some(page => !Array.isArray(page.artifacts))) {
    throw new Error("Incomplete candidate artifact listing");
  }
  const artifacts = pages.flatMap(page => page.artifacts);
  const selected = names.map(requested => {
    const matches = artifacts.filter(artifact => artifact.name === requested);
    const [artifact] = matches;
    if (matches.length === 1 && artifact.expired === true) {
      throw new Error(`Producer artifact expired: ${requested}`);
    }
    if (matches.length !== 1 || !Number.isSafeInteger(artifact.id) || artifact.id <= 0 || artifact.expired !== false ||
        artifact.workflow_run?.id !== Number(runId) || artifact.workflow_run.head_sha !== source ||
        artifact.workflow_run.head_repository_id !== artifact.workflow_run.repository_id ||
        !/^sha256:[a-f0-9]{64}$/.test(artifact.digest ?? '')) {
      throw new Error(`Producer artifact is missing or does not identify the candidate: ${requested}`);
    }
    return artifact;
  });
  if (new Set(selected.map(artifact => artifact.id)).size !== names.length) {
    throw new Error("Candidate artifact IDs are not unique");
  }
  return selected;
}

function producerAttempts({ source, runId, attempt }, targets, producer, transport) {
  if (String(attempt) === '1') return {};
  if (![runId, attempt].every(n => /^[1-9]\d*$/.test(n) && Number.isSafeInteger(Number(n))) ||
      !/^[a-f0-9]{40}$/.test(source)) throw new Error('Invalid candidate artifact provenance');
  const jobs = releaseJobsThrough(transport, runId, attempt, source, targets.map(producer));
  return Object.fromEntries(targets.map(target => {
    const job = jobs.find(item => item.name === producer(target));
    if (job?.status !== 'completed' || job.conclusion !== 'success') {
      throw new Error('Release producer has not succeeded: ' + producer(target));
    }
    return [target, String(job.run_attempt)];
  }));
}

function desktopInputs(candidate, transport, targets = packageTargets(candidate.mac)) {
  return { ...candidate, attempts: producerAttempts(candidate, targets, target => desktopProducer(target, nativeOnly(candidate.tag)), transport) };
}

export function desktopArtifactIds(candidate, transport = gh) {
  return candidateArtifactIds(desktopInputs(candidate, transport), desktopProducerArtifact, transport, packageTargets(candidate.mac));
}

export function branchDmgArtifactIds(candidate, transport = gh) {
  const attempts = producerAttempts(candidate, dmgTargets, target => `DMG (${target})`, transport);
  return candidateArtifactIds({ ...candidate, attempts }, desktopProducerArtifact, transport, dmgTargets);
}

export function standaloneArtifactIds(candidate, transport = gh) {
  const attempts = producerAttempts(candidate, desktopReleaseTargets, cliProducer, transport);
  return candidateArtifactIds({ ...candidate, attempts }, (target, attempt) => `release-cli-${attempt}-${target}`, transport);
}

const noMacNotice = '本次预览版仅提供 Windows 和 Linux。macOS 请继续使用上一可用版本。\n\n' +
  'This preview is available for Windows and Linux only. On macOS, keep using the previous available version.';

export function previewWithoutMacPlan(tag, source, runId, attempt, transport = gh) {
  const client = githubClient(transport, true);
  if (!tag.startsWith('v') || reviewBeforeSeal(tag, source, transport)) {
    throw new Error('A preview retained for independent review cannot be published by this route');
  }
  const workflow = JSON.parse(transport(['api', `repos/${repository}/actions/workflows/release.yml`]));
  if (!Number.isSafeInteger(workflow?.id) || workflow.id <= 0 || workflow.state !== 'active'
      || workflow.path !== '.github/workflows/release.yml') throw new Error('Inactive Release workflow');
  const { jobs } = previewSource(transport, workflow, tag, source, runId, attempt);
  const draft = client.releaseByTag(tag);
  const allowed = desktopReleaseTargets.flatMap(target => {
    const archive = standaloneArchiveName(parseVersion(tag).value, target);
    return [archive, archive + '.sha256', ...expectedDesktopCandidateFiles(tag, target)];
  });
  if (draft.draft !== true || draft.prerelease !== true || draft.assets.some(asset => !allowed.includes(asset.name))) {
    throw new Error('Expected an unsealed preview draft without any Mac packages');
  }
  const names = desktopReleaseTargets.map(target => desktopProducer(target, nativeOnly(tag)));
  names.push('Publish verified standalone archives');
  const declarations = names.map((job, i) => {
    const n = jobs.find(j => j.name === job).run_attempt;
    return { job, name: i < desktopReleaseTargets.length
      ? desktopProducerArtifact(desktopReleaseTargets[i], n) : 'verified-standalone-assets-' + n };
  });
  const artifacts = resolveOriginalArtifacts(source, { run_id: Number(runId), jobs }, declarations, transport);
  return { release_id: String(draft.id), ids: artifacts.slice(0, -1).map(x => x.evidence.artifact_id).join(','),
    standalone_id: artifacts.at(-1).evidence.artifact_id, standalone_attempt: jobs.find(j => j.name === names.at(-1)).run_attempt };
}

export function preparePreviewWithoutMac(candidate, receipt, transport = gh) {
  const { tag, source, runId, attempt, releaseId } = candidate;
  const plan = previewWithoutMacPlan(tag, source, runId, attempt, transport);
  const draft = githubClient(transport, true).releaseByTag(tag);
  if (String(draft.id) !== releaseId || plan.release_id !== releaseId || !draft.draft || !draft.prerelease ||
      receipt?.kind !== 'standalone' || receipt.schema_version !== 1 || receipt.tag !== tag || receipt.source_revision !== source ||
      receipt.release_id !== releaseId || receipt.run_id !== Number(runId) || receipt.run_attempt !== plan.standalone_attempt) {
    throw new Error('The original standalone readback does not identify this preview draft');
  }
  const cli = draft.assets.filter(a => a.name.startsWith('dzc-'));
  if (cli.length !== 8 || receipt.assets?.length !== 8 || !cli.every(a => receipt.assets.some(b =>
    b.name === a.name && b.id === a.id && b.size === a.size && 'sha256:' + b.sha256 === a.digest))) {
    throw new Error('Preview draft no longer matches the original CLI upload');
  }
  if (!draft.body?.replaceAll('\r\n', '\n').includes(noMacNotice)) {
    const body = noMacNotice + '\n\n' + (draft.body ?? '');
    const updated = JSON.parse(transport(['api', `repos/${repository}/releases/${draft.id}`, '-X', 'PATCH', '-f', 'body=' + body]));
    if (updated.id !== draft.id || !updated.draft || !updated.prerelease || updated.tag_name !== tag
        || updated.body?.replaceAll('\r\n', '\n') !== body.replaceAll('\r\n', '\n')) {
      throw new Error('Could not verify the preview notice on the original draft');
    }
  }
}

export function rehearsalRuntimePlan(runId, attempt, branch, transport = gh) {
  if (!/^[1-9][0-9]*$/.test(runId) || !/^[1-9][0-9]*$/.test(attempt) ||
      !Number.isSafeInteger(Number(runId)) || !Number.isSafeInteger(Number(attempt)) || !branch) {
    throw new Error('An exact rehearsal run and attempt on this branch are required');
  }
  const api = route => JSON.parse(transport(['api', `repos/${repository}/${route}`]));
  const workflow = api('actions/workflows/release.yml');
  const original = api(`actions/runs/${runId}/attempts/${attempt}`);
  const latest = api(`actions/runs/${runId}`);
  const source = original.head_sha;
  const matches = run => run.id === Number(runId) && run.workflow_id === workflow.id &&
    run.path === '.github/workflows/release.yml' && run.run_attempt === Number(attempt) &&
    run.event === 'workflow_dispatch' && run.head_branch === branch && run.head_sha === source &&
    run.repository?.full_name === repository && run.head_repository?.full_name === repository &&
    run.status === 'completed' && run.conclusion === 'success';
  if (workflow.path !== '.github/workflows/release.yml' || workflow.state !== 'active' ||
      !/^[a-f0-9]{40}$/.test(source) || !matches(original) || !matches(latest)) {
    throw new Error('The original successful rehearsal attempt is required');
  }
  const jobs = releaseAttemptJobs(transport, runId, attempt, source);
  const required = [desktopRehearsalJob, ...desktopBuildJobs(jobs.some(job => job.name === desktopProducer('linux-x86_64', true))),
    ...desktopReleaseTargets.map(target => `Build compatible standalone CLI / Standalone (${target})`)];
  requireExactNames(jobs.filter(job => job.status === 'completed' && job.conclusion === 'success').map(job => job.name),
    required, 'successful rehearsal jobs');
  if (jobs.some(job => job.status !== 'completed' || !['success', 'skipped'].includes(job.conclusion))) {
    throw new Error('All rehearsal jobs must have finished successfully or been skipped');
  }
  const artifacts = candidateArtifacts(source, runId, [
    ...desktopReleaseTargets.map(target => desktopRehearsalArtifact(target, attempt)),
    `release-build-rehearsal-${attempt}`,
  ], transport);
  return { run_id: runId, run_attempt: attempt, source_revision: source,
    receipt: artifacts.at(-1).id, producers: Object.fromEntries(desktopReleaseTargets.map((target, index) =>
      [target, artifacts[index].id])) };
}

const windowsX64 = 'windows-x86_64';
const windowsArm64 = 'windows-aarch64';
const installerVariants = native => native ? ['mygo'] : ['tauri', 'mygo'];
const windowsCandidateJob = variant => `Verify final Windows installer (${variant})`;
const nativeUpgradeTag = 'v0.3.3';
const publishedDesktopBaselines = {
  'v0.3.3': { source: '522da9db643d618a04cc9f2bb061d81eed27aae6', releaseId: 498288254,
    mygo: [945885325, 945885340, 'd05542d401ce26cc8ae3f597c4479d44e1e0b957fcd8c9b221773c121a3d2407'] },
  'v0.2.0': { source: 'ba0ad71f7b9d8caddac45d0bc5588254a8273482', releaseId: 460242002,
    tauri: [799308519, 799308514, 'e9406e6da0ad5cbe64d1f45209ac82e34d8161d5d6ce2da50737f835c83e25dd'],
    mygo: [799308522, 799308518, 'f7d408f94eec8118767457db90c43ef5e232ae0b6cce63d8c80c0704c33fca92'] },
  'v0.2.0-rc5': { source: '026c931a06656a4e9a40ef28360acf13564c9f03', releaseId: 460224068,
    tauri: [799245488, 799245496, '2d20646581c453ba86d7954c34f6710d9d416a9c49065a1715e3eb038bc40202'],
    mygo: [799245492, 799245493, '1ca4ee2050edf7afd858d1194d2f30e1e12d657d6faf01b97423e03c04dd93fd'] },
};

const publishedArmWindowsBaselines = {
  'v0.3.3': { source: '522da9db643d618a04cc9f2bb061d81eed27aae6', releaseId: 498288254,
    mygo: [945885427, 945885469, '7846392f2110cf448fe74dc08f5a0c0862b95a1f589cb82bbf53538fedb70fbe'] },
  'v0.2.0': { source: 'ba0ad71f7b9d8caddac45d0bc5588254a8273482', releaseId: 460242002,
    tauri: [799325380, 799325384, '917c968e72e2186e932830bcf0304236728777f18a4adc51e2a4d88e7f607ca1'],
    mygo: [799325386, 799325381, 'cbb8bf75ee83679e7dfc20b92517af912f0633c52155b9798a252c2ff0b4a2f5'] },
  'v0.3.0-alpha.6': { source: '51f1ae404dfdf28bfb5da0e119e343d90b662299', releaseId: 468623968,
    tauri: [830203898, 830203929, '9598daf96b29552e100d794fa0dfffd429bc6d1b42f0dfedbf931e6f3d250459'],
    mygo: [830203928, 830203956, 'dde82a874808516a6a4548dabc3e7e050df25e381426dac518cdcaa52015a22b'] },
};

function windowsInstaller(tag, variant, target = windowsX64) {
  const { value } = parseVersion(tag);
  const arch = target === windowsArm64 ? 'arm64' : 'x64';
  return variant === 'mygo' ? mygoAsset(value, target) : `DezirClip_${value}_${arch}-setup.exe`;
}

function publishedWindowsInstaller(tag, variant, publicKey, transport, target) {
  const pinned = (target === windowsArm64 ? publishedArmWindowsBaselines : publishedDesktopBaselines)[tag];
  const [id, signatureId, sha256] = pinned[variant];
  const name = windowsInstaller(tag, variant, target);
  const client = githubClient(transport, true);
  const release = client.releaseByTag(tag);
  if (release.draft || release.id !== pinned.releaseId || client.releaseCommit(tag) !== pinned.source) {
    throw new Error(`Historical Windows installer release differs: ${tag}`);
  }
  const find = (id, name) => {
    const asset = release.assets.find(item => item.id === id && item.name === name && item.state === 'uploaded');
    if (!asset) throw new Error(`Historical Windows asset missing: ${name}`);
    return asset;
  };
  const bytes = client.downloadAsset(find(id, name));
  const signature = client.downloadAsset(find(signatureId, `${name}.sig`));
  if (digest(bytes) !== sha256) throw new Error(`Historical Windows installer bytes differ: ${name}`);
  verifyTauriSignature(bytes, signature.toString('utf8'), publicKey, tag, name);
  return { name, tag, source_revision: pinned.source, sha256, bytes };
}

export function sealedArmWindowsInstaller({ tag, originalRun, originalAttempt, receipt }, variant, publicKey, transport = gh) {
  const validId = id => Number.isSafeInteger(id) && id > 0;
  if (!installerVariants(nativeOnly(tag)).includes(variant) || compareVersions(tag, 'v0.2.0') <= 0
      || !/^[1-9][0-9]*$/.test(originalRun) || !/^[1-9][0-9]*$/.test(originalAttempt)
      || receipt?.tag !== tag || String(receipt.run_id) !== originalRun || String(receipt.run_attempt) !== originalAttempt
      || ![receipt.id, receipt.release_id, receipt.run_id, receipt.run_attempt, receipt.original_seal_job_id].every(validId)
      || receipt.name !== candidateFilename || !validId(receipt.size) || receipt.size > 64 * 1024
      || !/^[a-f0-9]{40}$/.test(receipt.source_revision) || !/^[a-f0-9]{64}$/.test(receipt.sha256)) {
    throw new Error('Invalid verified published Windows ARM64 seal receipt');
  }
  const client = githubClient(releaseReviewReadOnly(transport), true);
  const release = client.releaseByTag(tag);
  if (release.draft !== false || release.id !== receipt.release_id || release.tag_name !== tag
      || client.releaseCommit(tag) !== receipt.source_revision) {
    throw new Error('Published Windows ARM64 release identity changed');
  }
  const readAsset = (expected, expectedDigest) => {
    const matches = release.assets.filter(asset => asset.name === expected.name);
    const [asset] = matches;
    if (matches.length !== 1 || !validId(expected.id) || !validId(expected.size)
        || asset.id !== expected.id || asset.state !== 'uploaded' || asset.size !== expected.size
        || asset.digest !== 'sha256:' + expectedDigest || asset.updated_at !== expected.updated_at) {
      throw new Error('Published Windows ARM64 asset differs from the verified seal: ' + expected.name);
    }
    const payload = client.downloadAsset(asset);
    if (payload.length !== expected.size || digest(payload) !== expectedDigest) {
      throw new Error('Published Windows ARM64 asset bytes differ from the verified seal: ' + expected.name);
    }
    return payload;
  };
  const seal = JSON.parse(readAsset(receipt, receipt.sha256));
  if (seal.schema_version !== 1 || seal.policy !== (nativeOnly(tag) ? 'native-desktop-arch-v1' : 'dual-desktop-arch-v1') || seal.repository !== repository
      || seal.tag !== tag || seal.source_revision !== receipt.source_revision || seal.release_id !== receipt.release_id
      || seal.original_run?.run_id !== receipt.run_id || seal.original_run?.run_attempt !== receipt.run_attempt
      || !Array.isArray(seal.products)) {
    throw new Error('Published Windows ARM64 seal identity differs from the original attempt');
  }
  const member = name => {
    const matches = seal.products.filter(asset => asset?.name === name);
    if (matches.length !== 1 || !/^sha256:[a-f0-9]{64}$/.test(matches[0].digest)) {
      throw new Error('Published Windows ARM64 seal lacks exact asset identity: ' + name);
    }
    const asset = matches[0];
    return { bytes: readAsset(asset, asset.digest.slice(7)), sha256: asset.digest.slice(7) };
  };
  const name = windowsInstaller(tag, variant, windowsArm64);
  const { bytes, sha256 } = member(name);
  verifyTauriSignature(bytes, member(name + '.sig').bytes.toString('utf8'), publicKey, tag, name);
  const { release_id, run_id, run_attempt, id, original_seal_job_id } = receipt;
  return {
    current: { name, tag, source_revision: receipt.source_revision, sha256, bytes },
    publishedSeal: { release_id, run_id, run_attempt, id, sha256: receipt.sha256, original_seal_job_id },
  };
}

export function stageWindowsCandidate({ tag, source, runId, attempt, directory, artifactId, variant, destination, publicKey, replay, rehearsal,
  target = windowsX64, publishedReplay },
  transport = gh) {
  if (publishedReplay && (!replay || rehearsal || target !== windowsArm64)) {
    throw new Error('Explicit published replay requires the Windows ARM64 acceptance route');
  }
  if (!installerVariants(!replay && nativeOnly(tag)).includes(variant)) throw new Error('Invalid Windows desktop variant');
  if (target !== windowsX64 && !((replay || rehearsal) && target === windowsArm64)) {
    throw new Error('Invalid Windows acceptance target');
  }
  let current, publishedSeal;
  if (replay) {
    if (publishedReplay) {
      ({ current, publishedSeal } = sealedArmWindowsInstaller(publishedReplay, variant, publicKey, transport));
      tag = current.tag;
    } else {
      tag = target === windowsArm64 ? 'v0.3.0-alpha.6' : 'v0.2.0';
      current = publishedWindowsInstaller(tag, variant, publicKey, transport, target);
    }
    source = current.source_revision;
    artifactId = null;
  } else {
    let assets;
    if (rehearsal) {
      assets = rehearsal.assets;
    } else {
      const inputs = desktopInputs({ tag, source, runId, attempt }, transport, [windowsX64]);
      const [id] = candidateArtifactIds(inputs, desktopProducerArtifact, transport, [windowsX64]);
      if (String(id) !== artifactId || compareVersions(tag, 'v0.2.0') <= 0) {
        throw new Error('Invalid Windows candidate provenance or version');
      }
      assets = readDesktopCandidate({ tag, source, runId, attempt: inputs.attempts[windowsX64] ?? attempt, target: windowsX64, directory });
    }
    const name = windowsInstaller(tag, variant, target);
    const installer = assets.find(asset => asset.name === name);
    const bytes = readFileSync(installer.path);
    if (digest(bytes) !== installer.sha256) throw new Error('Candidate installer changed during staging');
    verifyTauriSignature(bytes, readFileSync(assets.find(asset => asset.name === `${name}.sig`).path, 'utf8'),
      rehearsal ? installer.rehearsalPublicKey : publicKey, tag, name);
    current = { name, tag, source_revision: source, sha256: installer.sha256, bytes };
  }
  // Explicit replay resolves its tag from the published seal above. Use
  // the same bridge as the installer rehearsal for that release.
  const previousTag = nativeOnly(tag) ? nativeUpgradeTag
    : target === windowsX64 && (replay || rehearsal) ? 'v0.2.0-rc5' : 'v0.2.0';
  const previous = publishedWindowsInstaller(previousTag, variant, publicKey, transport, target);
  mkdirSync(destination);
  const write = ({ bytes, ...identity }) => {
    writeFileSync(join(destination, identity.name), bytes, { flag: 'wx' });
    return identity;
  };
  writeFileSync(join(destination, 'windows-candidate-inputs.json'), JSON.stringify({
    schema_version: 1, origin: rehearsal ? 'rehearsal-producer' : replay ? 'published-replay' : 'release-producer',
    target, variant,
    source_revision: source, tag, run_id: Number(runId), run_attempt: Number(attempt), producer_artifact_id: artifactId,
    current: write(current), previous: write(previous),
    ...(publishedSeal ? { published_seal: publishedSeal } : {}),
    ...(rehearsal ? { rehearsal: rehearsal.provenance } : {}),
  }), { flag: 'wx' });
}

function verifyWindowsCandidateReports(reports, desktop, tag, source, run) {
  if (!Array.isArray(reports)) throw new Error('Missing Windows candidate reports');
  requireExactNames(reports.map(report => report?.variant), installerVariants(nativeOnly(tag)), 'Windows candidate reports');
  const previousTag = nativeOnly(tag) ? nativeUpgradeTag : 'v0.2.0';
  const baselines = publishedDesktopBaselines[previousTag];
  const producerIds = new Set();
  for (const { schema_version, status, origin, target, variant, source_revision, tag: testedTag, run_id, run_attempt,
    producer_artifact_id, current, previous, members } of reports) {
    const name = windowsInstaller(tag, variant);
    const archive = desktop.archives.find(item => item.name === name);
    if (schema_version !== 1 || status !== 'passed' || origin !== 'release-producer' || target !== windowsX64 ||
        testedTag !== tag || source_revision !== source || !reportMatches(run, windowsCandidateJob(variant), { run_id, run_attempt }) ||
        !/^[1-9][0-9]*$/.test(producer_artifact_id ?? '') || current?.name !== name || current.tag !== tag ||
        current.source_revision !== source || current.sha256 !== archive?.sha256 ||
        previous?.tag !== previousTag || previous.source_revision !== baselines.source ||
        previous.name !== windowsInstaller(previous.tag, variant) || previous.sha256 !== baselines[variant][2] ||
        !members || Object.keys(members).length !== 3 ||
        ['desktop', 'cli', 'service'].some(role => members[role]?.path !== archive?.members[role]?.path ||
          members[role]?.sha256 !== archive?.members[role]?.sha256)) {
      throw new Error(`Windows candidate report does not match the final signed installer: ${name}`);
    }
    producerIds.add(producer_artifact_id);
  }
  if (producerIds.size !== 1) throw new Error('Windows variants must come from the same producer artifact');
}

const linuxTargets = desktopReleaseTargets.filter(target => target.startsWith('linux-'));
const linuxRuntimeJob = target => `Verify final Linux desktop runtime (${target})`;
const linuxRuntimeArtifact = (target, attempt) => `linux-runtime-${target}-${attempt}`;
const desktopProducerArtifact = (target, attempt) => `release-desktop-${target}-${attempt}`;
const desktopRehearsalArtifact = (target, attempt) => `desktop-rehearsal-${target}-${attempt}`;
const linuxRuntimeFiles = (tag, target, archPackages) => expectedDesktopCandidateFiles(tag, target, archPackages)
  .filter(name => !name.endsWith('.sig') && !name.endsWith('.zsync') && !name.endsWith('.src.tar.gz'));
const linuxReplayTag = 'v0.2.0';
// Pin installation baselines independently of signature verification. Early
// RPMs predate detached signatures, newer releases require both.
const linuxInstallerHashes = {
  'DezirClip-MyGo-0.3.3-1.aarch64.rpm': '3c72445ec71ab86d53ef5a5f3e2379c6a2190f34d156f268e9702a4905250a6a',
  'DezirClip-MyGo-0.3.3-1.x86_64.rpm': 'e4dc90aa3b1239082ce969e284e04b795da024f3f328bf691ae882e4642121d1',
  'DezirClip-MyGo_0.3.3_amd64.deb': '17673febf30f1649417164fd74e7c589f1a4f45ff57b0ca073910cdee9093cd6',
  'DezirClip-MyGo_0.3.3_arm64.deb': '72564740fabe7a44447faa0d1c717b73fd4aeecd5d0a7498a2ddd378dd6f9f1a',
  'DezirClip-0.2.0-1.x86_64.rpm': 'd55291474b2cbba4e14a3fd2450b8983adba5209de7848b8fffba47f5c58f03d',
  'DezirClip-MyGo-0.2.0-1.x86_64.rpm': '8eff2b7525e80ab001cf740ce5f9248774542734994f6522356b3d1c74f772d5',
  'DezirClip-0.2.0-1.aarch64.rpm': '82af26d4faf6aeb3cd1034ce3c5397e9b7f0350d58599e2d13d6fd8b241fb3f0',
  'DezirClip-MyGo-0.2.0-1.aarch64.rpm': '82af6ace94986fe674605fd062aec17ac7a3492055147deacd9c057ff16a6586',
  'DezirClip_0.2.0_amd64.deb': 'eca045be38707b4b99a1433f6e4287f6705fba5e75c572f038b1f3bb823d6b9c',
  'DezirClip-MyGo_0.2.0_amd64.deb': '560c6209445cca15ab83ab3d47943e82922398cf47ecac7786dd99b741dde3ba',
  'DezirClip_0.2.0_arm64.deb': 'b1e48decdb152ed024267a064aba079b5b2be086cfc62dd12ac8a693ded4167c',
  'DezirClip-MyGo_0.2.0_arm64.deb': '4442352b30c4e8e9639404e384c2cfd2cfaf1d4427544da0175e65d86dd0207c',
  'DezirClip-0.2.0-0.rc5.x86_64.rpm': '1342b5da0d9d11f1a58fce35cf7daa3c995971d02051f9b971da121875d9e6d9',
  'DezirClip-MyGo-0.2.0-0.rc5.x86_64.rpm': '955e27d9e81f700c2c1cdf444917a073f0bb27c3a610f2854b67067afbf819f3',
  'DezirClip-0.2.0-0.rc5.aarch64.rpm': '5a1ca6237d6ceba69926a1cf4bd21bb82425f0563c1a41146f361bbba45c8dca',
  'DezirClip-MyGo-0.2.0-0.rc5.aarch64.rpm': 'fbd0284b6e930ba0698355d635c77546272d5354e7634a6841da48d334b04658',
  'DezirClip_0.2.0-rc5_amd64.deb': '5bc1b57579404101cf930c188684977c6f4ea34f123a5d0312a7673195d75e6f',
  'DezirClip-MyGo_0.2.0-rc5_amd64.deb': 'a97c39620c59ce332b4b4db0953262ef671619696ca5f859842ab47fb69e054d',
  'DezirClip_0.2.0-rc5_arm64.deb': '0f5020c812bef2a0bb15fd33b62d04c4ddac22367acc41c0f492c4fa52de5984',
  'DezirClip-MyGo_0.2.0-rc5_arm64.deb': '661b5181d20e0f4d583c3067fdbc12ce7b314cc03df80ff20c13ce7aed489d2a',
};

function verifyDesktopSignatures(tag, assets, publicKey) {
  const byName = new Map(assets.map(asset => [asset.name, asset]));
  for (const { name, path } of assets.filter(asset => asset.name.endsWith('.sig'))) {
    const signedName = name.slice(0, -4);
    const data = readFileSync(byName.get(signedName).path);
    verifyTauriSignature(data, readFileSync(path, 'utf8'), publicKey, tag, signedName);
    if (signedName.endsWith('.AppImage') && compareVersions(parseVersion(tag).value, '0.3.3') >= 0) {
      verifyImageUpdate(signedName, tag, data, readFileSync(byName.get(signedName + '.zsync').path));
    }
  }
}

const linuxManagedPackage = name => name.endsWith('.deb') || name.endsWith('.rpm');
const linuxArchPackage = name => name.endsWith('.pkg.tar.zst');
const linuxInstalledPackage = name => linuxManagedPackage(name) || linuxArchPackage(name);
const linuxManager = name => name.endsWith('.deb') ? 'dpkg' : linuxArchPackage(name) ? 'pacman' : 'rpm';
const linuxDesktopVariant = name => name.startsWith('DezirClip-MyGo') || name.startsWith('dezirclip-mygo-bin-') ? 'mygo' : 'tauri';
const linuxInstallerKind = name => linuxDesktopVariant(name) + '-' + linuxManager(name);

function stagePublishedLinuxAssets(tag, names, destination, publicKey, cache, transport) {
  const pinned = publishedDesktopBaselines[tag];
  const client = githubClient(transport, true);
  const release = client.releaseByTag(tag);
  if (release.draft !== false || release.id !== pinned.releaseId || client.releaseCommit(tag) !== pinned.source) {
    throw new Error('Historical Linux release identity differs');
  }
  const assets = names.map(name => {
    const found = release.assets.filter(item => item.name === name);
    const [item] = found;
    if (found.length !== 1 || item.state !== 'uploaded' || !Number.isSafeInteger(item.id) || item.id <= 0 ||
        !/^sha256:[a-f0-9]{64}$/.test(item.digest ?? '')) {
      throw new Error('Historical Linux release asset is absent or ambiguous: ' + name);
    }
    const bytes = cache ? readFileSync(join(cache, name)) : client.downloadAsset(item);
    const sha256 = digest(bytes);
    if (bytes.length !== item.size || item.digest !== 'sha256:' + sha256 ||
        (linuxManagedPackage(name) && linuxInstallerHashes[name] !== sha256)) {
      throw new Error('Historical Linux release asset has different bytes: ' + name);
    }
    const path = join(destination, name);
    writeFileSync(path, bytes, { flag: 'wx' });
    return { name, path, size: item.size, sha256, asset_id: item.id };
  });
  verifyDesktopSignatures(tag, assets, publicKey);
  return assets;
}

export function stageLinuxRuntime({ tag, source, runId, attempt, target, directory, artifactId, destination, publicKey, cache, rehearsal },
  transport = gh) {
  if (!linuxTargets.includes(target) || !/^[1-9][0-9]*$/.test(runId) || !/^[1-9][0-9]*$/.test(attempt)) {
    throw new Error('Invalid Linux runtime candidate identity');
  }
  const replay = !directory;
  mkdirSync(destination);
  let assets;
  if (replay) {
    tag = linuxReplayTag;
    source = publishedDesktopBaselines[tag].source;
    artifactId = null;
    assets = stagePublishedLinuxAssets(tag, expectedDesktopCandidateFiles(tag, target, false),
      destination, publicKey, cache, transport);
  } else {
    let input;
    if (rehearsal) {
      input = rehearsal.assets;
    } else {
      const inputs = desktopInputs({ tag, source, runId, attempt }, transport, [target]);
      const [id] = candidateArtifactIds(inputs, desktopProducerArtifact, transport, [target]);
      if (String(id) !== artifactId || compareVersions(tag, linuxReplayTag) <= 0) {
        throw new Error('Linux runtime verifier received a different producer artifact or an invalid upgrade version');
      }
      input = readDesktopCandidate({ tag, source, runId, attempt: inputs.attempts[target] ?? attempt, target, directory });
    }
    assets = input.map(asset => {
      const path = join(destination, asset.name);
      copyFileSync(asset.path, path, constants.COPYFILE_EXCL);
      const copy = localReleaseAsset(path);
      if (copy.sha256 !== asset.sha256 || copy.size !== asset.size) throw new Error('Linux runtime candidate changed during staging');
      return { ...copy, path };
    });
  }
  if (!replay) verifyDesktopSignatures(tag, assets, rehearsal ? rehearsal.assets[0].rehearsalPublicKey : publicKey);
  const packages = assets.filter(({ name }) => !name.endsWith('.sig') && !name.endsWith('.zsync') && !name.endsWith('.src.tar.gz'))
    .map(({ path, ...identity }) => identity);
  const receipt = {
    schema_version: 1, origin: rehearsal ? 'rehearsal-producer' : replay ? 'published-replay' : 'release-producer',
    tag, source_revision: source,
    run_id: Number(runId), run_attempt: Number(attempt), producer_artifact_id: artifactId, target, packages,
    ...(rehearsal ? { rehearsal: rehearsal.provenance } : {}),
  };
  const baselineTag = nativeOnly(tag) ? nativeUpgradeTag : replay || rehearsal ? 'v0.2.0-rc5' : linuxReplayTag;
  const baselineNames = expectedDesktopCandidateFiles(baselineTag, target, false)
    .filter(name => linuxManagedPackage(name) || name.endsWith('.deb.sig') || name.endsWith('.rpm.sig'))
    .filter(name => !nativeOnly(tag) || linuxDesktopVariant(name) === 'mygo');
  const previous = new Map(stagePublishedLinuxAssets(baselineTag, baselineNames, destination, publicKey, cache, transport)
    .filter(asset => linuxManagedPackage(asset.name))
    .map(({ path, ...asset }) => [linuxInstallerKind(asset.name),
      { ...asset, tag: baselineTag, source_revision: publishedDesktopBaselines[baselineTag].source }]));
  const transactions = packages.filter(asset => linuxManagedPackage(asset.name)).map(asset => ({
    current: { ...asset, tag, source_revision: source },
    previous: previous.get(linuxInstallerKind(asset.name)),
  }));
  writeFileSync(join(destination, 'linux-package-transactions-inputs.json'),
    JSON.stringify({ target, packages: transactions }, null, 2) + '\n', { flag: 'wx' });
  writeFileSync(join(destination, 'linux-runtime-inputs.json'), JSON.stringify(receipt, null, 2) + '\n', { flag: 'wx' });
}

function sameLinuxMembers(installed, expected) {
  return installed && expected && Object.keys(installed).length === 3 && Object.keys(expected).length === 3 &&
    ['desktop', 'cli', 'service'].every(role => typeof expected[role]?.path === 'string' &&
      /^[0-9a-f]{64}$/.test(expected[role]?.sha256 ?? '') &&
      installed[role]?.path === expected[role].path && installed[role]?.sha256 === expected[role].sha256);
}

function verifyArchTransactionBaseline(transaction, archBaseline, debTransaction, debBaseline) {
  const previous = transaction.previous;
  const deb = previous?.debian_source;
  const checked = debTransaction?.previous;
  if (!deb || !checked || previous.name !== archBaseline || !/^[0-9a-f]{64}$/.test(previous.sha256 ?? '') ||
      deb.name !== debBaseline || deb.sha256 !== linuxInstallerHashes[debBaseline] ||
      deb.tag !== previous.tag || deb.source_revision !== previous.source_revision ||
      deb.name !== checked.name || deb.sha256 !== checked.sha256 ||
      deb.size !== checked.size || deb.asset_id !== checked.asset_id ||
      !Number.isSafeInteger(deb.size) || deb.size <= 0 || !Number.isSafeInteger(deb.asset_id) || deb.asset_id <= 0 ||
      !sameLinuxMembers(transaction.previous_members, debTransaction.previous_members)) {
    throw new Error('Arch Linux baseline does not match the installed signed Debian package: ' + transaction.current.name);
  }
}

function verifyLinuxRuntimeReports(reports, desktop, tag, source, run, transport) {
  if (!Array.isArray(reports)) throw new Error('Missing Linux runtime reports');
  requireExactNames(reports.map(report => report?.target), linuxTargets, 'Linux runtime reports');
  const origins = linuxTargets.map(target => jobOrigin(run, desktopProducer(target, nativeOnly(tag))));
  const producerIds = candidateArtifacts(source, String(origins[0].run_id),
    linuxTargets.map((target, index) => desktopProducerArtifact(target, origins[index].run_attempt)), transport)
    .map(artifact => artifact.id);
  const archives = new Map(desktop.archives.map(archive => [archive.name, archive]));
  const assets = new Map(desktop.assets.map(asset => [asset.name, asset]));
  for (const report of reports) {
    const { target, packages } = report;
    if (report.schema_version !== 1 || report.status !== 'passed' || report.origin !== 'release-producer' ||
        report.tag !== tag || report.source_revision !== source || !reportMatches(run, linuxRuntimeJob(target), report) ||
        report.producer_artifact_id !== String(producerIds[linuxTargets.indexOf(target)]) ||
        !Array.isArray(packages)) {
      throw new Error(`Linux runtime report does not identify the candidate: ${target}`);
    }
    const names = linuxRuntimeFiles(tag, target, run.arch_packages);
    requireExactNames(packages.map(asset => asset?.name), names, target);
    const transactions = report.package_transactions;
    if (!Array.isArray(transactions)) throw new Error('Missing Linux package-manager transaction results');
    requireExactNames(transactions.map(item => item?.current?.name), names.filter(linuxInstalledPackage), 'Linux package transactions');
    const transactionsByName = new Map(transactions.map(item => [item.current.name, item]));
    const currentByKind = new Map(names.filter(linuxInstalledPackage).map(name => [linuxInstallerKind(name), name]));
    const baselineTag = nativeOnly(tag) ? nativeUpgradeTag : linuxReplayTag;
    const baselineByKind = new Map(linuxRuntimeFiles(baselineTag, target, run.arch_packages).filter(linuxInstalledPackage)
      .map(name => [linuxInstallerKind(name), name]));
    for (const item of packages) {
      const archive = archives.get(item.name);
      const asset = assets.get(item.name);
      const runtime = item.name.endsWith('.AppImage') ? 'appimage' : 'extracted-native-launcher';
      if (archive?.target !== target || item.size !== asset?.size || item.sha256 !== archive.sha256 ||
          item.runtime !== runtime || item.history_rendered !== true || item.service_verified !== true ||
          !item.members || Object.keys(item.members).length !== 3 ||
          ['desktop', 'cli', 'service'].some(role => item.members[role]?.path !== archive.members[role].path ||
            item.members[role]?.sha256 !== archive.members[role].sha256)) {
        throw new Error(`Linux runtime report does not match the final package: ${item.name}`);
      }
      if (!linuxInstalledPackage(item.name)) continue;
      const transaction = transactionsByName.get(item.name);
      const { current, previous, members, package_manager, installed, upgraded, reinstalled, uninstalled, profile_retained } = transaction;
      const baseline = baselineByKind.get(linuxInstallerKind(item.name));
      const arch = linuxArchPackage(item.name);
      if (package_manager !== linuxManager(item.name) || current.tag !== tag || current.source_revision !== source ||
          current.sha256 !== item.sha256 || current.size !== item.size || Object.hasOwn(current, 'debian_source') ||
          previous?.name !== baseline || previous.tag !== baselineTag ||
          previous.source_revision !== publishedDesktopBaselines[baselineTag].source ||
          (!arch && previous.sha256 !== linuxInstallerHashes[baseline]) ||
          ![installed, upgraded, reinstalled, uninstalled, profile_retained].every(value => value === true) ||
          !sameLinuxMembers(members, item.members)) {
        throw new Error('Linux package transaction did not verify the final bytes and historical upgrade: ' + item.name);
      }
      if (arch) {
        const debKind = linuxDesktopVariant(item.name) + '-dpkg';
        verifyArchTransactionBaseline(transaction, baseline, transactionsByName.get(currentByKind.get(debKind)),
          baselineByKind.get(debKind));
      }
    }
  }
}

function standaloneArchiveName(version, target) {
  return `dzc-${version}-${target}.${target.startsWith('windows-') ? 'zip' : 'tar.gz'}`;
}

export function readStandaloneCandidates(tag, directory) {
  const { value } = parseVersion(tag);
  const archives = desktopReleaseTargets.map(target => standaloneArchiveName(value, target));
  requireExactNames(readdirSync(directory), archives.flatMap(name => [name, `${name}.sha256`]), 'standalone archives');
  return archives.flatMap(name => {
    const path = join(directory, name);
    const checksum = `${path}.sha256`;
    const archive = { ...localReleaseAsset(path), path };
    const companion = { ...localReleaseAsset(checksum), path: checksum };
    const contents = readFileSync(checksum, 'utf8').replace(/\r\n$/, '\n');
    if (contents !== `${archive.sha256}  ${name}\n`) {
      throw new Error(`Standalone archive digest differs: ${name}`);
    }
    return [archive, companion];
  });
}

export async function attachDesktopCandidates(candidate, transport = gh, examine) {
  if (candidate.rehearsal) throw new Error('Rehearsal artifacts cannot be attached to a release');
  const assets = readDesktopCandidates(desktopInputs(candidate, transport));
  examine?.(assets);
  return attachReleaseFiles(candidate, assets, transport);
}

function examineDesktopArchives(tag, source, assets, publicKey) {
  verifyDesktopSignatures(tag, assets, publicKey);
  return inspectDesktopArchives(tag, source, assets);
}

function inspectDesktopArchives(tag, source, assets) {
  const { value } = parseVersion(tag);
  const byName = new Map(assets.map(asset => [asset.name, asset]));
  const archives = assets.filter(asset => !asset.name.endsWith('.sig') && !asset.name.endsWith('.zsync'));
  const inspection = JSON.parse(execFileSync('python3',
    ['scripts/release_identity_packages.py', '--candidate-version', value, '--candidate-revision', source],
    { input: JSON.stringify(archives), encoding: 'utf8', timeout: 120_000 }));
  const targets = new Map(archives.map(asset => [asset.name, asset.target]));
  requireArchiveReadback(tag, inspection, targets, byName);
  return inspection;
}

function inspectRehearsedRelease(candidate, standaloneDirectory, releasePublicKey) {
  const { tag, source, runId, attempt } = candidate;
  const assets = readDesktopCandidates({ ...candidate, rehearsal: true });
  const releaseKey = readPublicKey(releasePublicKey);
  const signers = new Set();
  for (const target of desktopReleaseTargets) {
    const group = assets.filter(asset => asset.target === target);
    const key = group[0].rehearsalPublicKey;
    const packet = readPublicKey(key);
    if (packet.equals(releaseKey) || signers.has(packet.toString('hex'))) {
      throw new Error('Rehearsal requires a different disposable signing key for each producer');
    }
    signers.add(packet.toString('hex'));
    verifyDesktopSignatures(tag, group, key);
  }
  const archives = inspectDesktopArchives(tag, source, assets);
  const standalone = readStandaloneCandidates(tag, standaloneDirectory);
  return {
    schema_version: 1, kind: 'release-build-rehearsal', tag, source_revision: source,
    run_id: runId, run_attempt: attempt, archives,
    assets: [...assets, ...standalone].map(({ name, size, sha256, target }) => ({ name, size, sha256, target })),
  };
}

function stageRehearsedRuntime({ producerRun, producerAttempt, target, variant, directory, receiptPath, destination,
  publicKey, environment }, transport = gh) {
  if (environment.GITHUB_REF_TYPE !== 'branch' || environment.GITHUB_EVENT_NAME !== 'workflow_dispatch') {
    throw new Error('Native rehearsal requires a manually selected branch');
  }
  const plan = rehearsalRuntimePlan(producerRun, producerAttempt, environment.GITHUB_REF_NAME, transport);
  const { value: receipt, sha256: receiptHash } = readEvidenceJson(receiptPath);
  const source = plan.source_revision;
  if (receipt.schema_version !== 1 || receipt.kind !== 'release-build-rehearsal' || receipt.source_revision !== source ||
      receipt.run_id !== producerRun || receipt.run_attempt !== producerAttempt ||
      !Array.isArray(receipt.assets) || !Array.isArray(receipt.archives) ||
      compareVersions(receipt.tag, 'v0.2.0-rc5') <= 0) {
    throw new Error('Native rehearsal requires the verified and newer rehearsal packages');
  }
  const tag = receipt.tag;
  const artifactId = String(plan.producers[target]);
  const assets = readDesktopCandidate({ tag, source, runId: producerRun, attempt: producerAttempt,
    target, directory, rehearsal: true });
  const accepted = receipt.assets.filter(asset => asset.target === target);
  requireExactNames(accepted.map(asset => asset.name), assets.map(asset => asset.name), 'accepted rehearsal archive names');
  const byName = new Map(accepted.map(asset => [asset.name, asset]));
  for (const asset of assets) {
    const sealed = byName.get(asset.name);
    if (asset.sha256 !== sealed.sha256 || asset.size !== sealed.size) {
      throw new Error(`Native rehearsal package differs from its accepted archive: ${asset.name}`);
    }
  }
  const targets = new Map(assets.filter(asset => !asset.name.endsWith('.sig') && !asset.name.endsWith('.zsync')).map(asset => [asset.name, target]));
  requireArchiveReadback(tag, receipt.archives.filter(archive => archive.target === target), targets, byName);
  if (readPublicKey(assets[0].rehearsalPublicKey).equals(readPublicKey(publicKey))) {
    throw new Error('Native rehearsal requires a disposable signing key');
  }
  const provenance = {
    run_id: Number(producerRun), run_attempt: Number(producerAttempt), receipt_artifact_id: plan.receipt,
    receipt_sha256: receiptHash, workflow_source_revision: environment.GITHUB_SHA,
  };
  const candidate = { tag, source, artifactId, directory, destination, publicKey,
    runId: environment.GITHUB_RUN_ID, attempt: environment.GITHUB_RUN_ATTEMPT, rehearsal: { assets, provenance } };
  if (target === windowsX64 || target === windowsArm64) {
    stageWindowsCandidate({ ...candidate, target, variant }, transport);
  } else {
    stageLinuxRuntime({ ...candidate, target }, transport);
  }
}

function requireArchiveReadback(tag, inspection, targets, assets) {
  if (!Array.isArray(inspection)) throw new Error('Missing desktop package inspection');
  requireExactNames(inspection.map(archive => archive?.name), [...targets.keys()], 'desktop package inspection');
  for (const archive of inspection) {
    const roles = archive.target.startsWith('darwin-')
      ? nativeOnly(tag) ? ['desktop', 'helper', 'cli'] : ['desktop', 'helper']
      : archive.name.endsWith('.src.tar.gz') ? [] : ['desktop', 'cli', 'service'];
    const asset = assets.get(archive.name);
    if (!asset || archive.target !== targets.get(archive.name) || archive.sha256 !== asset.sha256 ||
        !archive.members || typeof archive.members !== 'object' || Array.isArray(archive.members)) {
      throw new Error(`Package inspection differs: ${archive.name}`);
    }
    requireExactNames(Object.keys(archive.members), roles, archive.name);
    for (const member of Object.values(archive.members)) {
      if (typeof member?.path !== 'string' || !/^[a-f0-9]{64}$/.test(member.sha256 ?? '')) {
        throw new Error(`Invalid packaged executable identity: ${archive.name}`);
      }
    }
  }
}

async function attachReleaseFiles({ tag, source, releaseId }, assets, transport) {
  const client = githubClient(transport, true);
  const assertDraft = () => {
    const release = client.releaseByTag(tag);
    if (String(release.id) !== releaseId || release.draft !== true || client.releaseCommit(tag) !== source) {
      throw new Error("The original draft no longer identifies this candidate");
    }
    return release;
  };
  const matching = (release, expected) => {
    const matches = release.assets.filter(asset => asset.name === expected.name);
    if (!matches.length) return null;
    const [asset] = matches;
    if (matches.length !== 1 || asset.state !== 'uploaded' || asset.size !== expected.size ||
        asset.digest !== `sha256:${expected.sha256}` || !Number.isSafeInteger(asset.id) || asset.id <= 0) {
      throw new Error(`Release draft conflicts with the candidate: ${expected.name}`);
    }
    return asset;
  };
  const draft = assertDraft();
  const missing = assets.filter(asset => !matching(draft, asset)).map(asset => asset.path);
  if (missing.length) transport(['release', 'upload', tag, '--repo', repository, ...missing]);
  const uploaded = assertDraft();
  const readbacks = assets.map(asset => {
    const remote = matching(uploaded, asset);
    if (!remote) throw new Error(`Uploaded product bytes differ: ${asset.name}`);
    return { id: remote.id, name: asset.name, size: asset.size, sha256: asset.sha256 };
  });
  await verifyReleaseAssetDownloads(readbacks, transport === gh
    ? asset => streamReleaseAsset(repository, asset)
    : asset => [client.downloadAsset(asset)]);
  return readbacks;
}

function verifiedReleaseAssets(release, version, cutoff, dual = false, archPackages = false, mac = false) {
  const { value } = parseVersion(version);
  const rpm = rpmBundleConfig(value);
  const rpmVersion = rpm.version, rpmRelease = rpm.bundle.linux.rpm.release;
  const updater = Object.values(expectedPlatforms).map(suffix => `DezirClip_${value}_${suffix}`);
  const cli = desktopReleaseTargets.map(target => standaloneArchiveName(value, target));
  const deb = ['amd64', 'arm64'].map(arch => `DezirClip_${value}_${arch}.deb`);
  const names = cli.flatMap(name => [name, `${name}.sha256`]);
  if (dual) {
    names.push(...packageTargets(mac).flatMap(target => expectedDesktopCandidateFiles(value, target, archPackages)));
  } else {
    names.push(...updater.flatMap(name => [name, `${name}.sig`]), ...deb.flatMap(name => [name, `${name}.sig`]),
      ...['x86_64', 'aarch64'].map(arch => `DezirClip-${rpmVersion}-${rpmRelease}.${arch}.rpm`));
    names.push(...['x86_64', 'aarch64'].map(arch => `DezirClip-${value}-linux-${arch}.flatpak`));
    if (requiresMyGo(value)) names.push(`DezirClip-v${value}-windows-x64-MyGo${value === '0.2.0-alpha.9' ? '.zip' : '-setup.exe'}`);
  }
  let assets = release.assets;
  // alpha.9's original gate predates its separately tested installer supplement.
  // That attachment is outside the signed updater set and original time cutoff.
  if (!dual && value === '0.2.0-alpha.9' && !release.draft && Array.isArray(assets)) {
    const supplements = assets.filter(asset => asset.name === `DezirClip-v${value}-windows-x64-MyGo-setup.exe`);
    if (supplements.length > 1 || supplements.some(asset => !Number.isSafeInteger(asset.id) || asset.id <= 0
        || !Number.isSafeInteger(asset.size) || asset.size <= 0 || asset.state !== 'uploaded'
        || !/^sha256:[a-f0-9]{64}$/.test(asset.digest ?? ''))) {
      throw new Error('Invalid alpha.9 MyGo installer supplement');
    }
    assets = assets.filter(asset => !supplements.includes(asset));
  }
  if (!Array.isArray(assets) || assets.length !== names.length || new Set(assets.map(asset => asset.id)).size !== names.length
      || names.some(name => assets.filter(asset => asset.name === name).length !== 1)
      || assets.some(asset => !Number.isSafeInteger(asset.id) || asset.id <= 0
        || !Number.isSafeInteger(asset.size) || asset.size <= 0 || asset.state !== 'uploaded'
        || !/^sha256:[a-f0-9]{64}$/.test(asset.digest ?? '') || typeof asset.updated_at !== 'string'
        || !Number.isFinite(Date.parse(asset.updated_at))
        || Date.parse(asset.updated_at) > cutoff)) {
    throw new Error(`All ${names.length} release assets must retain their pre-gate identities`);
  }
  return JSON.stringify(assets.map(({ id, name, size, state, digest, updated_at }) =>
    ({ id, name, size, state, digest, updated_at })).sort((a, b) => a.name.localeCompare(b.name)));
}

function verifiedProducts(release, tag, run, dual) {
  const assets = run.seal ? release.assets.filter(asset => asset.name !== candidateFilename) : release.assets;
  if (run.seal) {
    const cutoffFor = name => run.product_cutoffs[name.startsWith('dzc-') ? 'Publish verified standalone archives' : desktopUploadJob];
    if (assets.some(asset => !(Date.parse(asset.updated_at) <= cutoffFor(asset.name)))) {
      throw new Error('Product assets changed after their original upload job');
    }
  }
  return verifiedReleaseAssets({ ...release, assets }, tag, run.asset_cutoff, dual, run.arch_packages, run.mac);
}

function sealArtifactDeclarations(run) {
  const declare = (job, artifact, report = false) => ({
    name: artifact(jobOrigin(run, job).run_attempt), job, report,
  });
  return [
    declare('Source acceptance / Bind candidate source', n => 'source-acceptance-' + n, true),
    declare(desktopUploadJob, n => 'verified-desktop-assets-' + n, true),
    declare('Publish verified standalone archives', n => 'verified-standalone-assets-' + n, true),
    ...installerVariants(run.native_only).map(variant => declare(windowsCandidateJob(variant), n => `windows-candidate-${variant}-${n}`, true)),
    ...linuxTargets.map(target => declare(linuxRuntimeJob(target), n => linuxRuntimeArtifact(target, n), true)),
    ...macTargets(run.mac).map(target => declare(macProducer(target), n => desktopProducerArtifact(target, n))),
    ...desktopReleaseTargets.flatMap(target => [
      declare(desktopProducer(target, run.native_only), n => desktopProducerArtifact(target, n)),
      declare(cliProducer(target), n => `release-cli-${n}-${target}`),
    ]),
  ];
}

function resolveOriginalArtifacts(source, run, declarations, transport) {
  const groups = new Map();
  for (const { job, name } of declarations) {
    const { run_id } = jobOrigin(run, job);
    if (!groups.has(run_id)) groups.set(run_id, []);
    groups.get(run_id).push(name);
  }
  const artifacts = [...groups].flatMap(([id, names]) => candidateArtifacts(source, String(id), names, transport));
  if (new Set(artifacts.map(a => a.id)).size !== declarations.length) throw new Error('Duplicate release evidence');
  return declarations.map(({ job, report, name }) => {
    const producer = run.jobs.find(entry => entry.name === job);
    const artifact = artifacts.find(a => a.name === name);
    const origin = producer.run_id ? jobOrigin(run, job) : {};
    return { evidence: { ...originalArtifact(artifact, producer), ...origin, report }, expiresAt: artifact.expires_at };
  });
}

function sealArtifacts(source, run, transport) {
  return resolveOriginalArtifacts(source, run, sealArtifactDeclarations(run), transport).map(input => input.evidence);
}

function originalArtifact(artifact, producer) {
  const { id, name, size_in_bytes, digest, created_at, workflow_run } = artifact;
  const created = Date.parse(created_at);
  const start = Date.parse(producer?.started_at), end = Date.parse(producer?.completed_at);
  if (producer?.status !== 'completed' || producer.conclusion !== 'success'
      || !Number.isSafeInteger(workflow_run.repository_id) || workflow_run.repository_id <= 0
      || !Number.isSafeInteger(size_in_bytes) || size_in_bytes <= 0
      || !(created >= start && created <= end)) {
    throw new Error('Artifact lies outside its successful producer job: ' + name);
  }
  return { name, artifact_id: id, producer_job_id: producer.id, digest, size_in_bytes, created_at };
}

export function releaseSealReceiptId(tag, runId, runAttempt, transport = gh) {
  const client = githubClient(transport, true);
  const source = client.releaseCommit(tag);
  const run = verifiedReleaseRun(transport, tag, source, runId, runAttempt, { repair: true, dual: true });
  return originalSealReceiptId(source, run, transport);
}

function originalSealReceiptId(source, run, transport) {
  if (run.status !== 'completed') throw new Error('The original Release attempt is still running');
  if (!run.seal) return null;
  const [{ evidence }] = resolveOriginalArtifacts(source, run, [originalSealReceiptDeclaration(run)], transport);
  return boundedSealReceiptId(evidence);
}

function originalSealReceiptDeclaration(run) {
  return { name: 'release-seal-attempt-' + run.run_attempt, job: candidateSealJob, report: false };
}

function boundedSealReceiptId(evidence) {
  if (evidence.size_in_bytes > 8192) throw new Error('Original release seal receipt exceeds its artifact budget');
  return evidence.artifact_id;
}

// Draft discovery and the reconstruction of release evidence use only GET requests.
// A skipped seal can attach the reconstructed bytes after authorizing its review job.
function releaseReviewReadOnly(transport) {
  return (args, binary) => {
    const options = args.slice(2).join('\0');
    if (args[0] !== 'api' || !args[1]?.startsWith(`repos/${repository}/`)
        || !['', '--paginate\0--slurp', '-H\0Accept: application/octet-stream'].includes(options)) {
      throw new Error('The seal review can only read release evidence');
    }
    return transport(args, binary);
  };
}

function validateRecoveryState(mode, release, run) {
  if (mode === 'sync-published' && (release.draft !== false || run.status !== 'completed')) {
    throw new Error('Published-channel synchronization requires a public release and completed eligible original run');
  }
  if (mode === 'resume-verified-draft' && (release.draft !== true || run.status !== 'completed'
      || (!['failure', 'cancelled'].includes(run.conclusion) && !run.seal?.skipped))) {
    throw new Error('Draft recovery requires an unpublished release and an eligible completed original run');
  }
}

export function releaseSealRecoveryPlan(tag, runId, runAttempt, transport = gh, mode) {
  const verifyPublished = mode === 'verify-published-seal';
  if (mode !== undefined && !verifyPublished && !['resume-dual-draft', 'sync-dual-channel'].includes(mode)) {
    throw new Error('Unknown dual-desktop recovery mode');
  }
  transport = releaseReviewReadOnly(transport);
  const client = githubClient(transport, true);
  const source = client.releaseCommit(tag);
  const run = verifiedReleaseRun(transport, tag, source, runId, runAttempt,
    { repair: true, dual: true, reviewInterruptedSeal: true });
  if (run.status !== 'completed') throw new Error('The original Release attempt is still running');
  if (!run.seal && mode === undefined) return { original_receipt_id: null };
  const release = client.releaseByTag(tag);
  if (verifyPublished) verifyPublishedSealState(release, run);
  else if (mode !== undefined) validateRecoveryState(dualActions[mode], release, run);
  if (!run.seal) return { original_receipt_id: null };
  verifiedProducts(release, tag, run, true);
  const needsReview = run.seal.interrupted || run.seal.skipped;
  const declarations = sealArtifactDeclarations(run);
  if (!needsReview) declarations.push(originalSealReceiptDeclaration(run));
  const inputs = resolveOriginalArtifacts(source, run, declarations, transport);
  const now = Date.now();
  let deadline = Infinity;
  for (const { evidence, expiresAt } of inputs) {
    const expires = Date.parse(expiresAt);
    if (typeof expiresAt !== 'string' || !Number.isFinite(expires) || expires <= Date.parse(evidence.created_at)) {
      throw new Error(`Invalid artifact expiration for the original attempt: ${evidence.name}`);
    }
    if (expires <= now) throw new Error(`Producer artifact expired: ${evidence.name}`);
    deadline = Math.min(deadline, expires);
  }
  const plan = { recovery_expires_at: new Date(deadline).toISOString(), evidence_count: inputs.length };
  const reports = partitionReports(inputs.map(input => input.evidence), run.run_id);
  if (!needsReview) {
    const receiptId = boundedSealReceiptId(inputs.at(-1).evidence);
    return { ...plan, original_receipt_id: receiptId,
      ...(verifyPublished ? { release_id: String(release.id), ...reports } : {}) };
  }
  return { ...plan, release_id: String(release.id), ...reports };
}

function verifyPublishedSealState(release, run) {
  if (release.draft !== false || run.status !== 'completed' || run.conclusion !== 'success'
      || !run.seal || run.seal.interrupted || run.seal.skipped) {
    throw new Error('Published seal verification requires the original successful seal of a public release');
  }
}

function sameManifest(value, expected) {
  const matches = (actualSet, expectedSet) => actualSet
    && JSON.stringify(Object.keys(actualSet).sort()) === JSON.stringify(Object.keys(expectedSet).sort())
    && Object.entries(expectedSet).every(([platform, item]) => {
      const actual = actualSet[platform];
      return actual && Object.keys(actual).sort().join(',') === 'signature,url'
        && actual.url === item.url && actual.signature === item.signature;
    });
  return value && JSON.stringify(Object.keys(value).sort()) === JSON.stringify(Object.keys(expected).sort())
    && value.version === expected.version && value.notes === expected.notes
    && matches(value.platforms, expected.platforms)
    && (!expected.mygo_platforms || matches(value.mygo_platforms, expected.mygo_platforms));
}

function channelWriteIdentity(release) {
  if (release === null) return null;
  return { id: release.id, tag_name: release.tag_name, draft: release.draft, prerelease: release.prerelease,
    ...(release.draft ? { body: release.body } : {}),
    assets: release.assets.map(({ id, name, size, state, digest, updated_at }) =>
      ({ id, name, size, state, digest, updated_at })).sort((a, b) => a.name.localeCompare(b.name)) };
}

function verifiedUpgradeGate(evidence, receipt) {
  const gate = evidence.value;
  const names = ['LegacyToAlpha2', 'PublishedAlphaToAlpha2', 'PublishedAlpha2ToRelease'];
  if (gate?.schema_version !== 1 || gate.kind !== 'windows_upgrade' || gate.status !== 'passed'
      || gate.version !== receipt.version || gate.source_revision !== receipt.source_revision
      || gate.release_id !== receipt.release_id || !/^[a-f0-9]{64}$/.test(gate.policy_sha256 ?? '')
      || assetIdentity(gate.signed_assets) !== assetIdentity(receipt.signed_assets)
      || !Array.isArray(gate.checks) || gate.checks.length !== names.length
      || names.some(name => gate.checks.filter(check => check?.name === name).length !== 1)
      || gate.checks.some(check => check.status !== 'passed' || !/^[a-f0-9]{64}$/.test(check.report_sha256 ?? '')
        || !/^[a-f0-9]{64}$/.test(check.raw_native_sha256 ?? ''))) {
    throw new Error('Windows upgrade gate does not bind the exact source, eight signed assets and three native upgrades');
  }
}

function verifyUploadReadbacks(release, tag, source, run, readbacks, transport, inputs) {
  const { value } = parseVersion(tag);
  const expected = {
    desktop: packageTargets(run.mac).flatMap(target => expectedDesktopCandidateFiles(tag, target, run.arch_packages)),
    standalone: desktopReleaseTargets.flatMap(target => {
      const name = standaloneArchiveName(value, target);
      return [name, `${name}.sha256`];
    }),
  };
  if (String(release.id) !== readbacks.releaseId) {
    throw new Error('Upload readbacks identify a different draft release');
  }
  const archives = new Map(packageTargets(run.mac).flatMap(target =>
    expectedDesktopCandidateFiles(tag, target, run.arch_packages).filter(name => !name.endsWith('.sig') && !name.endsWith('.zsync')).map(name => [name, target])));
  const remote = new Map(release.assets.map(asset => [asset.name, asset]));
  for (const [kind, names] of Object.entries(expected)) {
    const report = readbacks[kind];
    if (report?.schema_version !== 1 || report.kind !== kind || report.tag !== tag || report.release_id !== readbacks.releaseId ||
        report.source_revision !== source ||
        !reportMatches(run, kind === 'desktop' ? desktopUploadJob : 'Publish verified standalone archives', report) ||
        !Array.isArray(report.assets)) {
      throw new Error(`Invalid ${kind} upload readback provenance`);
    }
    requireExactNames(report.assets.map(asset => asset?.name), names, `${kind} upload readback`);
    if (inputs) {
      const prefix = kind === 'desktop' ? 'release-desktop-' : 'release-cli-';
      const builds = inputs.filter(input => !input.report && input.name.startsWith(prefix));
      const reused = builds.some(input => (input.run_id ?? run.run_id) !== report.run_id
        || (input.run_attempt ?? run.run_attempt) !== report.run_attempt);
      // Old receipts can only attest builds made in the same run and attempt.
      if (reused || Object.hasOwn(report, 'producer_artifact_ids')) {
        if (!Array.isArray(report.producer_artifact_ids)) throw new Error('Missing ' + kind + ' build IDs');
        requireExactNames(report.producer_artifact_ids, builds.map(build => build.artifact_id), kind + ' build IDs');
      }
    }
    for (const entry of report.assets) {
      const asset = remote.get(entry.name);
      if (!asset || asset.id !== entry.id || asset.size !== entry.size || asset.digest !== `sha256:${entry.sha256}`) {
        throw new Error(`Upload readback no longer matches ${entry.name}`);
      }
    }
    if (kind === 'desktop') {
      requireArchiveReadback(tag, report.archives, archives, new Map(report.assets.map(asset => [asset.name, asset])));
      if (run.windows_candidate_gate) verifyWindowsCandidateReports(readbacks.windows, report, tag, source, run);
      if (run.linux_runtime_gate) verifyLinuxRuntimeReports(readbacks.linux, report, tag, source, run, transport);
    }
  }
}

function verifySourceReadback(receipt, source, run) {
  const jobs = [run.native_only ? 'contracts' : 'frontend', 'rust-development', 'go-development',
    'ci-desktop-plan', run.native_only ? 'desktop' : 'tauri'];
  const binding = 'Source acceptance / Bind candidate source';
  const reused = receipt?.reused_jobs ?? {};
  const required = sourceJobs(run.native_only).filter(name => name !== binding);
  let count = 0;
  for (const name of required) {
    const origin = jobOrigin(run, name);
    if (origin.run_attempt === receipt?.run_attempt) continue;
    const job = run.jobs.find(entry => entry.name === name);
    if (!(origin.run_attempt < receipt?.run_attempt) || reused[name]?.id !== job.id
        || reused[name]?.run_attempt !== origin.run_attempt) throw new Error('Source acceptance job origin changed: ' + name);
    count++;
  }
  if (receipt?.schema_version !== 1 || receipt.mode !== 'source-acceptance'
      || receipt.source_revision !== source || !reportMatches(run, binding, receipt) || Object.keys(reused).length !== count
      || JSON.stringify(receipt.desktop_targets) !== '["linux-x86_64","windows-x86_64"]'
      || !receipt.jobs || Object.keys(receipt.jobs).length !== jobs.length
      || jobs.some(name => receipt.jobs[name] !== 'success')) {
    throw new Error('Source acceptance receipt does not attest the candidate');
  }
}

export function releaseSealInputIds(tag, source, runId, runAttempt, transport = gh) {
  return releaseSealInputPlan(tag, source, runId, runAttempt, transport).report_ids.split(',').map(Number);
}

export function releaseSealInputPlan(tag, source, runId, runAttempt, transport = gh) {
  const run = verifiedReleaseRun(transport, tag, source, runId, runAttempt, { dual: true, sealing: true });
  return partitionReports(sealArtifacts(source, run, transport), run.run_id);
}

function candidateSealEvidence(tag, runId, runAttempt, readbacks, readbackIds, transport, mode = 'sealing') {
  const version = parseVersion(tag);
  const client = githubClient(transport, true);
  const release = client.releaseByTag(tag);
  const source = client.releaseCommit(tag);
  const run = verifiedReleaseRun(transport, tag, source, runId, runAttempt, mode === 'sealing'
    ? { dual: true, sealing: true } : { repair: true, dual: true, reviewInterruptedSeal: mode === 'review' });
  if (mode === 'published') verifyPublishedSealState(release, run);
  if (mode === 'review' && !run.seal?.interrupted && !run.seal?.skipped) {
    throw new Error('No interrupted or skipped original seal to review');
  }
  if (((mode === 'sealing' || run.seal?.skipped) && release.draft !== true) || typeof release.draft !== 'boolean') {
    throw new Error('Invalid draft state during candidate sealing');
  }
  const products = verifiedProducts(release, tag, run, true);
  if (run.preview_without_macos && (!release.prerelease || !release.body?.replaceAll('\r\n', '\n').includes(noMacNotice))) {
    throw new Error('Preview without macOS requires an explicit release note');
  }
  const inputs = sealArtifacts(source, run, transport);
  if (readbackIds !== inputs.filter(input => input.report).map(input => input.artifact_id).join(',')) {
    throw new Error('Downloaded reports do not identify the expected producer artifacts');
  }
  verifySourceReadback(readbacks.source, source, run);
  verifyUploadReadbacks(release, tag, source, run, readbacks, transport, inputs);
  const windowsProducer = inputs.find(input => input.name === desktopProducerArtifact(windowsX64,
    jobOrigin(run, desktopProducer(windowsX64, run.native_only)).run_attempt));
  if (readbacks.windows.some(report => report.producer_artifact_id !== String(windowsProducer.artifact_id))) {
    throw new Error('Windows reports do not bind the original desktop producer artifact');
  }
  const manifest = assembleManifest(version.value, release.body ?? '', true, name => {
    const asset = release.assets.find(item => item.name === name + '.sig');
    if (!asset || asset.size > 16 * 1024) throw new Error('Missing or oversized verified signature');
    const bytes = client.downloadAsset(asset);
    if (bytes.length !== asset.size || asset.digest !== 'sha256:' + digest(bytes)) {
      throw new Error('Verified signature differs from the final package readback');
    }
    return bytes.toString('utf8').trim();
  }, run.mac === 'dmg');
  const bytes = candidateBytes({ tag, source, releaseId: release.id, repository, run, products, inputs,
    channel: indexName(version.value), manifest });
  const readRelease = () => {
    const observed = client.releaseByTag(tag);
    if (observed.id !== release.id || observed.tag_name !== tag || observed.draft !== release.draft
        || observed.prerelease !== Boolean(version.pre.length)
        || observed.body !== release.body || client.releaseCommit(tag) !== source
        || verifiedProducts(observed, tag, run, true) !== products) {
      throw new Error('The original release changed during candidate sealing');
    }
    return observed;
  };
  const origin = { release_id: release.id, source_revision: source, run_id: run.run_id, run_attempt: run.run_attempt };
  return { bytes, interval: run.seal, readRelease, download: client.downloadAsset, origin, run };
}

export function sealReleaseCandidate(tag, runId, runAttempt, readbacks, readbackIds, transport = gh) {
  const { bytes, interval, readRelease, download, origin } =
    candidateSealEvidence(tag, runId, runAttempt, readbacks, readbackIds, transport);
  const identity = attachCandidate({ tag, repository, bytes, interval, readDraft: readRelease, download, transport });
  return { ...identity, ...origin };
}

export function reviewInterruptedReleaseSeal(tag, runId, runAttempt, readbacks, readbackIds, transport = gh, review) {
  const { bytes, interval, readRelease, download, origin, run } =
    candidateSealEvidence(tag, runId, runAttempt, readbacks, readbackIds, releaseReviewReadOnly(transport), 'review');
  const identity = interval.skipped
    ? attachCandidate({ tag, repository, bytes, interval: sealReviewProducer(review, run, transport, 'in_progress'),
      readDraft: readRelease, download, transport })
    : requireCandidateAsset(readRelease(), bytes, interval, download);
  return { ...identity, ...origin, tag, original_seal_job_id: interval.id };
}

export function verifyPublishedReleaseSeal(tag, runId, runAttempt, readbacks, readbackIds, receipt, transport = gh) {
  const { bytes, interval, readRelease, download, origin } = candidateSealEvidence(tag, runId, runAttempt,
    readbacks, readbackIds, releaseReviewReadOnly(transport), 'published');
  const identity = { ...requireCandidateAsset(readRelease(), bytes, interval, download), ...origin };
  if (!receipt || Object.entries(identity).some(([key, value]) => receipt[key] !== value)) {
    throw new Error('Reconstructed candidate differs from the original successful seal receipt');
  }
  return { ...identity, tag, original_seal_job_id: interval.id };
}

function sealReviewProducer(review, run, transport, status) {
  if ((!run.seal?.interrupted && !run.seal?.skipped) || !review || Number(review.runId) === run.run_id
      || !/^[1-9][0-9]*$/.test(review.runId) || !/^[1-9][0-9]*$/.test(review.attempt)
      || !/^[a-f0-9]{40}$/.test(review.source)) {
    throw new Error('Seal recovery requires an independent release review');
  }
  const observed = JSON.parse(transport(['api', `repos/${repository}/actions/runs/${review.runId}`]));
  if (observed.id !== Number(review.runId) || observed.workflow_id !== run.workflow_id
      || observed.path !== '.github/workflows/release.yml' || observed.event !== 'workflow_dispatch'
      || observed.status !== 'in_progress' || observed.conclusion !== null || observed.head_branch !== 'master'
      || observed.head_sha !== review.source || observed.run_attempt !== Number(review.attempt)
      || observed.repository?.full_name !== repository || observed.head_repository?.full_name !== repository) {
    throw new Error('Seal review does not identify the current recovery workflow');
  }
  const jobs = releaseAttemptJobs(transport, review.runId, review.attempt, review.source);
  const producer = jobs.find(job => job.name === sealReviewJob);
  if (!(Date.parse(producer?.started_at) >= Date.parse(run.seal.completed_at))) {
    throw new Error('The independent review job did not start after the original seal ended');
  }
  if (producer.status !== status || (status === 'completed' && producer.conclusion !== 'success')) {
    throw new Error('The independent seal review is not the required active or successful producer job');
  }
  return producer;
}

function verifiedSealReview(review, run, source, tag, release, sealed, transport) {
  if (!sealed) throw new Error('The independently reviewed release has no candidate attachment');
  const producer = sealReviewProducer(review, run, transport, 'completed');
  const [artifact] = candidateArtifacts(review.source, String(review.runId), [`reviewed-seal-attempt-${review.attempt}`], transport);
  const evidence = originalArtifact(artifact, producer);
  const expected = { ...sealed, release_id: release.id, source_revision: source, tag,
    run_id: run.run_id, run_attempt: run.run_attempt, original_seal_job_id: run.seal.id };
  if (evidence.artifact_id !== Number(review.artifactId) || evidence.size_in_bytes > 8192 ||
      Object.keys(review.receipt ?? {}).length !== Object.keys(expected).length ||
      Object.entries(expected).some(([key, value]) => review.receipt?.[key] !== value)) {
    throw new Error('Independent seal review receipt does not bind the original candidate');
  }
  return { run_id: producer.run_id, run_attempt: producer.run_attempt, source_revision: review.source, ...evidence };
}

function publication(mode, version, config, log, transport, bundle) {
  const dual = bundle?.dual === true;
  const client = githubClient(transport, dual);
  const parsed = parseVersion(version);
  const tag = `v${parsed.value}`;
  const channel = dual ? indexName(parsed.value) : promotionChannel(parsed.value);
  const release = client.releaseByTag(tag);
  if (release.tag_name !== tag || release.prerelease !== Boolean(parsed.pre.length)) {
    throw new Error('Release tag or prerelease flag differs from the signed version');
  }
  const commit = client.releaseCommit(tag);
  const resumeDraft = mode === 'resume-verified-draft';
  const synchronize = mode === 'publish-and-sync' || mode === 'sync-published' || resumeDraft;
  const repair = mode === 'sync-published' || resumeDraft;
  const review = repair && dual ? bundle.sealReview : undefined;
  const verification = { repair, dual, reviewInterruptedSeal: Boolean(review) };
  const run = synchronize ? verifiedReleaseRun(transport, tag, commit, bundle.runId, bundle.runAttempt, verification) : null;
  const releaseAssets = synchronize ? verifiedProducts(release, parsed.value, run, dual) : null;
  if (bundle?.readbacks) verifyUploadReadbacks(release, tag, commit, run, bundle.readbacks, transport);
  if (synchronize && typeof release.draft !== 'boolean') throw new Error('Release draft state is missing');
  if (repair) validateRecoveryState(mode, release, run);
  if (mode === 'promote' && release.draft) throw new Error('Promotion requires an already published release');
  const signedAssets = [];
  const images = [];
  const manifest = makeManifest(parsed.value, release.assets, name => {
    const asset = release.assets.find(asset => asset.name === name);
    const bytes = client.downloadAsset(asset);
    if (synchronize && (bytes.length !== asset.size
        || `sha256:${createHash('sha256').update(bytes).digest('hex')}` !== asset.digest)) {
      throw new Error('Downloaded signed asset differs from GitHub digest');
    }
    if (dual && nativeOnly(tag) && name.endsWith('.AppImage')) {
      const delta = release.assets.find(item => item.name === name + '.zsync');
      if (!delta || delta.size > 1024 * 1024) throw Error('Missing or oversized AppImage control file');
      const bytesDelta = client.downloadAsset(delta);
      if (bytesDelta.length !== delta.size || 'sha256:' + digest(bytesDelta) !== delta.digest) {
        throw Error('Downloaded AppImage control file differs from seal');
      }
      verifyImageUpdate(name, tag, bytes, bytesDelta);
      if (parsed.pre.length) images.push([imageUpdateInfo(name, tag).alias, bytesDelta]);
    }
    signedAssets.push({ name, id: asset.id, size: asset.size, updated_at: asset.updated_at,
      sha256: createHash('sha256').update(bytes).digest('hex') });
    return bytes;
  }, config.plugins.updater.pubkey, release.body ?? '', dual);
  const checkSeal = observed => {
    if (!run?.seal) return null;
    if (!Number.isFinite(Date.parse(run.seal.completed_at))) throw new Error('Candidate seal completion time is missing');
    const inputs = sealArtifacts(commit, run, transport);
    const bytes = candidateBytes({ tag, source: commit, releaseId: observed.id, repository, run,
      products: releaseAssets, inputs, channel, manifest });
    const interval = run.seal.skipped ? sealReviewProducer(review, run, transport, 'completed') : run.seal;
    return requireCandidateAsset(observed, bytes, interval, client.downloadAsset);
  };
  const sealed = checkSeal(release);
  const reviewEvidence = review ? verifiedSealReview(review, run, commit, tag, release, sealed, transport) : null;
  if (sealed && repair && !bundle.sealIdentity && !reviewEvidence) {
    throw new Error('Recovery requires the original frozen candidate receipt');
  }
  if (bundle?.sealIdentity && (sealed?.id !== bundle.sealIdentity.id || sealed?.sha256 !== bundle.sealIdentity.sha256
      || release.id !== bundle.sealIdentity.releaseId)) {
    throw new Error('Frozen candidate differs from the successful seal job outputs');
  }
  bundle?.trace?.('candidate-verified', { release_id: release.id, candidate: sealed, ...(reviewEvidence ? { seal_review: reviewEvidence } : {}) });
  const receipt = { schema_version: 1, version: parsed.value, source_revision: commit,
    release_id: release.id, signed_assets: signedAssets };
  if (synchronize && !dual) verifiedUpgradeGate(bundle.upgradeEvidence, receipt);
  const syncReceipt = synchronize ? { ...receipt, workflow: run,
    ...(sealed ? { sealed_candidate: sealed } : {}),
    ...(reviewEvidence ? { seal_review: reviewEvidence } : {}),
    ...(dual ? {} : { windows_upgrade_gate_sha256: bundle.upgradeEvidence.sha256 }) } : null;
  if (mode === 'promote') {
    const acceptance = bundle?.acceptance;
    if (acceptance?.status !== 'passed' || acceptance.schema_version !== 1
        || acceptance.version !== receipt.version || acceptance.source_revision !== commit
        || acceptance.release_id !== release.id
        || assetIdentity(acceptance.signed_assets) !== assetIdentity(signedAssets)
        || acceptanceGates.some(gate => bundle.reports[gate] !== acceptance.gates?.[gate]?.sha256)) {
      throw new Error('Promotion requires matching completed public acceptance evidence');
    }
  }
  let channels = mode !== 'publish-only' ? client.releaseByTag(channelTag, true) : null;
  const identity = dual && { releaseId: release.id, source: commit, runId: run.run_id, attempt: run.run_attempt, assets: releaseAssets };
  const channelUpdate = dual ? dualChannelUpdate({ channel, manifest, sameManifest, identity }) : null;
  const aliases = images.map(([name, bytes]) => previewImageChannel(name, bytes, identity));
  let old, currentBytes, current;
  if (channelUpdate) {
    if (nativeOnly(tag) && (!channels || channels.draft)) throw Error('The compatibility release must provision the public Native channel first');
    const active = channelUpdate.inspect(client, channels);
    if (!(active.order > 0) && aliases.some(alias => alias.inspect(client, channels).order > 0)) {
      throw Error('A newer preview AppImage transition needs to finish first');
    }
  } else {
    if (channels?.draft) throw new Error('Existing channel release is still a draft; inspect it before retrying');
    if (synchronize && channels && channels.assets.filter(asset => asset.name === `${channel}.json`).length > 1) {
      throw new Error('Updater channel contains duplicate active manifests');
    }
    old = channels?.assets.find(asset => asset.name === `${channel}.json`);
    currentBytes = old ? client.downloadAsset(old) : null;
    current = currentBytes ? JSON.parse(currentBytes.toString('utf8')) : null;
  }
  if (current) {
    parseVersion(current.version);
    if (channel === 'stable' && parseVersion(current.version).pre.length) {
      throw new Error('Stable channel contains a prerelease');
    }
    if (synchronize && compareVersions(current.version, parsed.value) === 0 && !sameManifest(current, manifest)) {
      throw new Error('Equal-version channel manifest does not exactly match the verified release');
    }
  }
  // Check asset identity again before making the verified release public.
  const currentRun = synchronize
    ? verifiedReleaseRun(transport, tag, commit, bundle.runId, bundle.runAttempt, verification) : null;
  const latest = client.releaseByTag(tag);
  if (latest.id !== release.id || client.releaseCommit(tag) !== commit) throw new Error('Release source changed during verification');
  for (const asset of release.assets) {
    if (!latest.assets.some(value => value.id === asset.id && value.name === asset.name && value.size === asset.size
        && value.updated_at === asset.updated_at)) {
      throw new Error('Release assets changed during verification');
    }
  }
  if (synchronize) {
    if (latest.tag_name !== tag || latest.prerelease !== release.prerelease || latest.body !== release.body
        || verifiedProducts(latest, parsed.value, run, dual) !== releaseAssets
        || JSON.stringify(currentRun) !== JSON.stringify(run)
        || JSON.stringify(checkSeal(latest)) !== JSON.stringify(sealed)
        || (review && JSON.stringify(verifiedSealReview(review, run, commit, tag, latest, sealed, transport))
          !== JSON.stringify(reviewEvidence))) {
      throw new Error('Release workflow gates or asset identities changed before publication');
    }
    if (!dual && readEvidenceJson(bundle.upgradePath).sha256 !== bundle.upgradeEvidence.sha256) {
      throw new Error('Windows upgrade gate changed before publication');
    }
    const freshChannels = client.releaseByTag(channelTag, true);
    if (JSON.stringify(channelWriteIdentity(freshChannels)) !== JSON.stringify(channelWriteIdentity(channels))) {
      throw new Error('Updater channel changed before synchronization');
    }
  }
  if (release.draft) {
    bundle?.trace?.('publish-product-requested', { release_id: release.id });
    transport(['release', 'edit', tag, '--repo', repository, '--draft=false',
      parsed.pre.length ? '--latest=false' : '--latest']);
  }
  const published = client.releaseByTag(tag);
  if (published.draft) throw new Error('Release has not been published');
  if (synchronize && (published.draft !== false || published.id !== release.id || published.tag_name !== tag
      || published.prerelease !== release.prerelease || published.body !== release.body
      || client.releaseCommit(tag) !== commit || verifiedProducts(published, parsed.value, run, dual) !== releaseAssets
      || JSON.stringify(checkSeal(published)) !== JSON.stringify(sealed))) {
    throw new Error('Published release readback differs from the verified release');
  }
  if (mode === 'publish-only') {
    log(`Published ${tag}; updater channels await separate public acceptance.`);
    return { ...receipt, status: 'awaiting_acceptance' };
  }
  if (channelUpdate) {
    bundle.trace?.('product-public-readback', { release_id: published.id });
    const observed = client.releaseByTag(channelTag, true);
    if (JSON.stringify(channelWriteIdentity(observed)) !== JSON.stringify(channelWriteIdentity(channels))) {
      throw new Error('Updater channel changed before activation');
    }
    let latestChannels = observed;
    if (!(channelUpdate.inspect(client, observed).order > 0)) {
      for (const alias of aliases) {
        const result = alias.synchronize({ client, tag: channelTag, repository, release: latestChannels, transport, log });
        if (result.channel_version !== parsed.value) throw Error('Preview AppImage channel advanced during publication');
        latestChannels = client.releaseByTag(channelTag);
      }
    }
    const outcome = channelUpdate.synchronize({ client, tag: channelTag, repository, release: latestChannels,
      transport, log, trace: bundle.trace });
    return { ...syncReceipt, ...outcome, channel };
  }
  if (!shouldPromote(current?.version, parsed.value)) {
    log(`Published ${tag}; ${channel} already points to an equal or newer version.`);
    if (synchronize) {
      const active = client.releaseByTag(channelTag).assets.filter(asset => asset.name === `${channel}.json`);
      if (active.length !== 1 || active[0].id !== old.id || !client.downloadAsset(active[0]).equals(currentBytes)) {
        throw new Error('Existing updater channel readback differs');
      }
      return { ...syncReceipt, status: compareVersions(current.version, parsed.value) === 0
        ? 'already_synchronized' : 'newer_channel_preserved', channel, channel_version: current.version };
    }
    return;
  }
  const staging = mkdtempSync(join(tmpdir(), 'dezirclip-channel-'));
  try {
    const stagedName = `${channel}-${parsed.value}.json`;
    const path = join(staging, stagedName);
    const contents = Buffer.from(`${JSON.stringify(manifest, null, 2)}\n`);
    writeFileSync(path, contents);
    const fresh = !channels;
    if (fresh) {
      transport(['release', 'create', channelTag, '--repo', repository, '--draft', '--prerelease',
        '--latest=false', '--target', commit, '--title', 'DezirClip updater channels',
        '--notes', 'Signed updater manifests. Stable accepts official releases; Preview checks both channels.']);
      channels = client.releaseByTag(channelTag);
    }
    transport(['release', 'upload', channelTag, path, '--repo', repository, '--clobber']);
    channels = client.releaseByTag(channelTag);
    const staged = channels.assets.find(asset => asset.name === stagedName);
    if (!staged || !client.downloadAsset(staged).equals(contents)) throw new Error('Uploaded channel verification failed');
    if (synchronize) {
      const active = channels.assets.filter(asset => asset.name === `${channel}.json`);
      if (active.length !== Number(Boolean(old)) || (old && (active[0].id !== old.id
          || active[0].size !== old.size || active[0].updated_at !== old.updated_at
          || !client.downloadAsset(active[0]).equals(currentBytes)))) {
        throw new Error('Current updater channel changed during staging');
      }
    }
    try {
      if (old) client.moveAsset(old, `${channel}-previous-${old.id}.json`);
      if (synchronize && client.releaseByTag(channelTag).assets.some(asset => asset.name === `${channel}.json`)) {
        throw new Error('Another active updater channel appeared before activation');
      }
      client.moveAsset(staged, `${channel}.json`);
    }
    catch (error) {
      const active = client.releaseByTag(channelTag).assets.find(asset => asset.name === `${channel}.json`);
      // A lost API response can follow a successful rename; resolve that outcome first.
      if (!active || !client.downloadAsset(active).equals(contents)) {
        if (old && !active) client.moveAsset(old, `${channel}.json`);
        throw error;
      }
    }
    if (fresh) transport(['release', 'edit', channelTag, '--repo', repository, '--draft=false', '--latest=false']);
    if (synchronize) {
      const readback = client.releaseByTag(channelTag);
      const active = readback.assets.filter(asset => asset.name === `${channel}.json`);
      if (readback.draft || active.length !== 1
          || !client.downloadAsset(active[0]).equals(contents)) throw new Error('Active updater channel readback differs');
    }
    log(`Published ${tag}; advanced ${channel}.json after verifying all ${dual ? 'eight' : 'four'} signed updater artifacts.`);
    if (synchronize) return { ...syncReceipt, status: 'synchronized', channel, channel_version: parsed.value };
  } finally {
    if (resolve(staging).startsWith(resolve(tmpdir()) + (process.platform === 'win32' ? '\\' : '/'))
        && basename(staging).startsWith('dezirclip-channel-')) rmSync(staging, { recursive: true, force: true });
  }
}

export function publishOnly(version, config, log = console.log, transport = gh) {
  return publication('publish-only', version, config, log, transport);
}

export function promote(version, config, acceptancePath, log = console.log, transport = gh) {
  return publication('promote', version, config, log, transport, acceptanceBundle(acceptancePath));
}

function synchronizationBundle(runId, runAttempt, upgradePath) {
  if (typeof upgradePath !== 'string' || !upgradePath) throw new Error('An original Windows upgrade gate file is required');
  return { runId, runAttempt, upgradePath, upgradeEvidence: readEvidenceJson(upgradePath) };
}

export function publishAndSync(version, config, runId, runAttempt, upgradePath, log = console.log, transport = gh) {
  return publication('publish-and-sync', version, config, log, transport, synchronizationBundle(runId, runAttempt, upgradePath));
}

export function syncPublished(version, config, runId, runAttempt, upgradePath, log = console.log, transport = gh) {
  return publication('sync-published', version, config, log, transport, synchronizationBundle(runId, runAttempt, upgradePath));
}

export function resumeVerifiedDraft(version, config, runId, runAttempt, upgradePath, log = console.log, transport = gh) {
  return publication('resume-verified-draft', version, config, log, transport, synchronizationBundle(runId, runAttempt, upgradePath));
}

const dualActions = {
  'publish-dual': 'publish-and-sync',
  'sync-dual-channel': 'sync-published',
  'resume-dual-draft': 'resume-verified-draft',
};

export function publishDual(mode, version, config, runId, runAttempt, log = console.log, transport = gh, readbacks, sealIdentity, trace, sealReview) {
  if (!Object.hasOwn(dualActions, mode)) throw new Error('Unknown dual desktop publication mode');
  return publication(dualActions[mode], version, config, log, transport, { dual: true, runId, runAttempt, readbacks, sealIdentity, trace, sealReview });
}

function uploadReceipt(kind, tag, source, releaseId, assets) {
  const ids = process.env.DZC_PRODUCER_IDS?.split(',').map(Number);
  if (!ids?.length || new Set(ids).size !== ids.length || ids.some(id => !Number.isSafeInteger(id) || id <= 0)) {
    throw new Error('Missing or invalid producer artifact IDs');
  }
  return { schema_version: 1, kind, tag, release_id: releaseId, source_revision: source,
    producer_artifact_ids: ids,
    run_id: Number(process.env.GITHUB_RUN_ID), run_attempt: Number(process.env.GITHUB_RUN_ATTEMPT), assets };
}

function publicationTrace(tag, originalRun, originalAttempt) {
  return (stage, detail = {}) => {
    if (!process.env.DZC_PUBLICATION_TRACE) return;
    appendFileSync(process.env.DZC_PUBLICATION_TRACE, JSON.stringify({
      stage, tag, original_run_id: Number(originalRun), original_attempt: Number(originalAttempt),
      run_id: Number(process.env.GITHUB_RUN_ID), run_attempt: Number(process.env.GITHUB_RUN_ATTEMPT),
      time: new Date().toISOString(), ...detail,
    }) + '\n');
  };
}

function publishDualCommand(mode, tag, config, runId, runAttempt, identity, sealReview) {
  const trace = publicationTrace(tag, runId, runAttempt);
  trace('started', { candidate: identity });
  try {
    const result = publishDual(mode, tag, config, runId, runAttempt, console.error, gh, undefined, identity, trace, sealReview);
    const verifiedAt = new Date().toISOString();
    trace('completed', { status: result.status });
    console.log(JSON.stringify({ ...result, channel_verified_at: verifiedAt }));
  } catch (error) {
    trace('failed');
    throw error;
  }
}

export function readSealReadbacks(directory, releaseId, tag) {
  const read = name => readEvidenceJson(join(directory, name + '.json')).value;
  return { releaseId, source: read('source-acceptance'), desktop: read('desktop-readback'),
    standalone: read('standalone-readback'), windows: installerVariants(nativeOnly(tag)).map(variant => read('windows-candidate-' + variant)),
    linux: linuxTargets.map(target => read('linux-runtime-' + target)) };
}

if (process.argv[1] && import.meta.url === pathToFileURL(resolve(process.argv[1])).href) {
  const config = JSON.parse(readFileSync('packaging/desktop.json', 'utf8'));
  const pkg = JSON.parse(readFileSync('package.json', 'utf8'));
  preflight(config, pkg);
  const [mode, version, acceptancePath, runAttempt, upgradePath, ...remaining] = process.argv.slice(2);
  const previewDispatch = process.env.GITHUB_EVENT_NAME === 'workflow_dispatch' &&
    process.env.DZC_RELEASE_MODE === 'publish-preview-without-macos' && process.env.GITHUB_REF_TYPE === 'tag' &&
    process.env.GITHUB_REF_NAME === version;
  const publishing = process.env.GITHUB_EVENT_NAME === 'push' || previewDispatch;
  if (mode === 'preflight') {
    parseVersion(version);
    if (!process.env.TAURI_SIGNING_PRIVATE_KEY) throw new Error('Release signing secret is not configured');
    console.log('Updater signing configuration is ready.');
  } else if (mode === 'review-policy') {
    console.log(reviewBeforeSeal(version, acceptancePath));
  } else if (mode === 'stage-desktop') {
    const rehearsalKey = process.env.DZC_REHEARSAL_KEY_PATH;
    if (rehearsalKey && process.env.GITHUB_EVENT_NAME !== 'workflow_dispatch') {
      throw new Error('Desktop rehearsal signing is only available on a manual run');
    }
    stageDesktopCandidate({ tag: version, source: acceptancePath, target: runAttempt, destination: upgradePath,
      runId: process.env.GITHUB_RUN_ID, attempt: process.env.GITHUB_RUN_ATTEMPT, files: remaining,
      rehearsalPublicKey: rehearsalKey ? readFileSync(rehearsalKey + '.pub', 'utf8').trim() : undefined });
  } else if (mode === 'desktop-rehearsal-artifact-ids' && process.env.GITHUB_EVENT_NAME === 'workflow_dispatch') {
    console.log(candidateArtifactIds({ source: acceptancePath, runId: process.env.GITHUB_RUN_ID,
      attempt: process.env.GITHUB_RUN_ATTEMPT }, desktopRehearsalArtifact, gh).join(','));
  } else if (mode === 'inspect-rehearsed-release' && process.env.GITHUB_EVENT_NAME === 'workflow_dispatch') {
    const candidate = { tag: version, source: acceptancePath, directory: runAttempt,
      runId: process.env.GITHUB_RUN_ID, attempt: process.env.GITHUB_RUN_ATTEMPT };
    console.log(JSON.stringify(inspectRehearsedRelease(candidate, upgradePath, config.plugins.updater.pubkey)));
  } else if (mode === 'rehearsal-runtime-plan' && process.env.GITHUB_EVENT_NAME === 'workflow_dispatch') {
    console.log(JSON.stringify(rehearsalRuntimePlan(version, acceptancePath, process.env.GITHUB_REF_NAME)));
  } else if (mode === 'stage-rehearsed-runtime' && process.env.GITHUB_EVENT_NAME === 'workflow_dispatch' &&
      ((runAttempt === windowsX64 || runAttempt === windowsArm64) && remaining.length === 3 ||
       linuxTargets.includes(runAttempt) && remaining.length === 2)) {
    stageRehearsedRuntime({ producerRun: version, producerAttempt: acceptancePath, target: runAttempt,
      directory: upgradePath, receiptPath: remaining[0], destination: remaining[1], variant: remaining[2],
      publicKey: config.plugins.updater.pubkey, environment: process.env });
  } else if (mode === 'preview-without-macos-plan' && previewDispatch) {
    console.log(JSON.stringify(previewWithoutMacPlan(version, acceptancePath, runAttempt, upgradePath)));
  } else if (mode === 'attach-desktop' && publishing) {
    let archives;
    const candidate = { mac: previewDispatch ? false : 'dmg', tag: version, source: acceptancePath, directory: runAttempt,
      releaseId: upgradePath, runId: previewDispatch ? process.env.DZC_UPSTREAM_RUN : process.env.GITHUB_RUN_ID,
      attempt: previewDispatch ? process.env.DZC_UPSTREAM_ATTEMPT : process.env.GITHUB_RUN_ATTEMPT };
    const assets = await attachDesktopCandidates(candidate, gh, files => {
      archives = examineDesktopArchives(version, acceptancePath, files, config.plugins.updater.pubkey);
      if (previewDispatch) preparePreviewWithoutMac(candidate, readEvidenceJson(remaining[0]).value);
    });
    console.log(JSON.stringify({ ...uploadReceipt('desktop', version, acceptancePath, upgradePath, assets), archives }));
  } else if (mode === 'attach-standalone') {
    const assets = await attachReleaseFiles({ tag: version, source: acceptancePath, releaseId: upgradePath },
      readStandaloneCandidates(version, runAttempt), gh);
    console.log(JSON.stringify(uploadReceipt('standalone', version, acceptancePath, upgradePath, assets)));
  } else if (mode === 'windows-producer-id' || mode === 'windows-report-ids') {
    const producer = mode === 'windows-producer-id';
    const names = producer ? (target, attempt) => `release-desktop-${target}-${attempt}`
      : (variant, attempt) => `windows-candidate-${variant}-${attempt}`;
    const candidate = { source: acceptancePath, runId: process.env.GITHUB_RUN_ID, attempt: process.env.GITHUB_RUN_ATTEMPT };
    const targets = producer ? [windowsX64] : installerVariants(nativeOnly(version));
    const attempts = producerAttempts(candidate, targets, producer ? target => desktopProducer(target, nativeOnly(version)) : windowsCandidateJob, gh);
    console.log(candidateArtifactIds({ ...candidate, attempts }, names, gh, targets).join(','));
  } else if (mode === 'stage-windows-candidate' && remaining.length === 2) {
    stageWindowsCandidate({ tag: version, source: acceptancePath, variant: runAttempt, directory: upgradePath,
      destination: remaining[0], artifactId: remaining[1], publicKey: config.plugins.updater.pubkey,
      runId: process.env.GITHUB_RUN_ID, attempt: process.env.GITHUB_RUN_ATTEMPT });
  } else if ((mode === 'replay-windows-candidate' || mode === 'replay-windows-arm64') && process.env.GITHUB_EVENT_NAME === 'workflow_dispatch') {
    const { DZC_PUBLISHED_REPLAY_TAG: tag, DZC_PUBLISHED_REPLAY_RUN: originalRun,
      DZC_PUBLISHED_REPLAY_ATTEMPT: originalAttempt } = process.env;
    if (Boolean(runAttempt) !== Boolean(tag || originalRun || originalAttempt) || upgradePath) {
      throw new Error('Explicit Windows ARM64 replay requires a verified publication receipt and original attempt');
    }
    const publishedReplay = runAttempt && { tag, originalRun, originalAttempt, receipt: JSON.parse(readFileSync(runAttempt, 'utf8')) };
    stageWindowsCandidate({ replay: true, variant: version, destination: acceptancePath, publishedReplay,
      target: mode === 'replay-windows-arm64' ? windowsArm64 : windowsX64,
      publicKey: config.plugins.updater.pubkey, runId: process.env.GITHUB_RUN_ID, attempt: process.env.GITHUB_RUN_ATTEMPT });
  } else if (mode === 'replay-linux-runtime' && process.env.GITHUB_EVENT_NAME === 'workflow_dispatch') {
    stageLinuxRuntime({ target: version, destination: acceptancePath, publicKey: config.plugins.updater.pubkey,
      runId: process.env.GITHUB_RUN_ID, attempt: process.env.GITHUB_RUN_ATTEMPT });
  } else if (mode === 'linux-runtime-report-ids' || (mode === 'linux-runtime-producer-id' && linuxTargets.includes(runAttempt))) {
    const reporting = mode === 'linux-runtime-report-ids';
    const candidate = { source: acceptancePath, runId: process.env.GITHUB_RUN_ID, attempt: process.env.GITHUB_RUN_ATTEMPT };
    const targets = reporting ? linuxTargets : [runAttempt];
    const attempts = producerAttempts(candidate, targets, reporting ? linuxRuntimeJob : target => desktopProducer(target, nativeOnly(version)), gh);
    console.log(candidateArtifactIds({ ...candidate, attempts }, reporting ? linuxRuntimeArtifact : desktopProducerArtifact,
      gh, targets).join(','));
  } else if (mode === 'stage-linux-runtime' && remaining.length === 2) {
    stageLinuxRuntime({ tag: version, source: acceptancePath, target: runAttempt, directory: upgradePath,
      destination: remaining[0], artifactId: remaining[1], publicKey: config.plugins.updater.pubkey,
      runId: process.env.GITHUB_RUN_ID, attempt: process.env.GITHUB_RUN_ATTEMPT });
  } else if (mode === 'source-attempt-jobs' && process.env.GITHUB_EVENT_NAME === 'push'
      && process.env.GITHUB_REF_TYPE === 'tag' && process.env.GITHUB_REPOSITORY === repository) {
    const jobs = releaseJobsThrough(gh, process.env.GITHUB_RUN_ID, process.env.GITHUB_RUN_ATTEMPT,
      process.env.GITHUB_SHA, sourceJobs(nativeOnly(process.env.GITHUB_REF_NAME)));
    console.log(JSON.stringify(jobs.filter(job => job.name.startsWith('Source acceptance / '))));
  } else if (mode === 'branch-dmg-ids' && process.env.GITHUB_REF_TYPE === 'branch') {
    console.log(branchDmgArtifactIds({ source: process.env.GITHUB_SHA, runId: process.env.GITHUB_RUN_ID,
      attempt: process.env.GITHUB_RUN_ATTEMPT }).join(','));
  } else if (mode === 'desktop-artifact-ids' || mode === 'standalone-artifact-ids') {
    const resolveIds = mode === 'desktop-artifact-ids' ? desktopArtifactIds : standaloneArtifactIds;
    console.log(resolveIds({ tag: version, mac: 'dmg', source: acceptancePath, runId: process.env.GITHUB_RUN_ID,
      attempt: process.env.GITHUB_RUN_ATTEMPT }).join(','));
  } else if (mode === 'seal-input-ids' && process.env.GITHUB_EVENT_NAME === 'push') {
    console.log(releaseSealInputIds(version, acceptancePath, process.env.GITHUB_RUN_ID, process.env.GITHUB_RUN_ATTEMPT).join(','));
  } else if (mode === 'seal-input-plan' && publishing) {
    console.log(JSON.stringify(releaseSealInputPlan(version, acceptancePath, process.env.GITHUB_RUN_ID, process.env.GITHUB_RUN_ATTEMPT)));
  } else if (mode === 'seal-dual' && publishing && remaining.length === 2) {
    const readbacks = readSealReadbacks(upgradePath, remaining[0], version);
    console.log(JSON.stringify(sealReleaseCandidate(version, acceptancePath, runAttempt, readbacks, remaining[1])));
  } else if (mode === 'publish-sealed-dual' && publishing && remaining.length === 2) {
    const sealIdentity = { id: Number(remaining[0]), sha256: remaining[1], releaseId: Number(upgradePath) };
    publishDualCommand('publish-dual', version, config, acceptancePath, runAttempt, sealIdentity);
  } else if (mode === 'seal-recovery-plan' && process.env.GITHUB_EVENT_NAME === 'workflow_dispatch' && remaining.length === 0) {
    console.log(JSON.stringify(releaseSealRecoveryPlan(version, acceptancePath, runAttempt, gh, upgradePath)));
  } else if (mode === 'review-interrupted-seal' && process.env.GITHUB_EVENT_NAME === 'workflow_dispatch' && remaining.length === 2) {
    const readbacks = readSealReadbacks(upgradePath, remaining[0], version);
    const review = { runId: process.env.GITHUB_RUN_ID, attempt: process.env.GITHUB_RUN_ATTEMPT, source: process.env.GITHUB_SHA };
    console.log(JSON.stringify(reviewInterruptedReleaseSeal(version, acceptancePath, runAttempt, readbacks, remaining[1], gh, review)));
  } else if (mode === 'verify-published-seal' && process.env.GITHUB_EVENT_NAME === 'workflow_dispatch' && remaining.length === 2) {
    const readbacks = readSealReadbacks(upgradePath, remaining[0], version);
    const receipt = readEvidenceJson(join(upgradePath, 'release-seal.json')).value;
    console.log(JSON.stringify(verifyPublishedReleaseSeal(version, acceptancePath, runAttempt, readbacks, remaining[1], receipt)));
  } else if (mode === 'publish-only') publishOnly(version, config);
  else if (mode !== 'publish-dual' && Object.hasOwn(dualActions, mode) && acceptancePath && runAttempt
      && process.env.GITHUB_EVENT_NAME === 'workflow_dispatch' && remaining.length <= 1) {
    let identity, sealReview;
    if (upgradePath && remaining.length === 1) {
      sealReview = { runId: process.env.GITHUB_RUN_ID, attempt: process.env.GITHUB_RUN_ATTEMPT, source: process.env.GITHUB_SHA,
        artifactId: remaining[0], receipt: readEvidenceJson(upgradePath).value };
    } else if (upgradePath) {
      const receipt = readEvidenceJson(upgradePath).value;
      if (receipt?.name !== candidateFilename || receipt.run_id !== Number(acceptancePath)
          || receipt.run_attempt !== Number(runAttempt) || !/^[a-f0-9]{64}$/.test(receipt.sha256 ?? '')
          || !Number.isSafeInteger(receipt.id) || receipt.id <= 0 || !Number.isSafeInteger(receipt.release_id)
          || receipt.release_id <= 0 || githubClient(gh).releaseCommit(version) !== receipt.source_revision) {
        throw new Error('Recovery receipt does not identify the original candidate');
      }
      identity = { id: receipt.id, sha256: receipt.sha256, releaseId: receipt.release_id };
    }
    publishDualCommand(mode, version, config, acceptancePath, runAttempt, identity, sealReview);
  }
  else if (['publish-and-sync', 'sync-published', 'resume-verified-draft'].includes(mode) && acceptancePath && runAttempt && upgradePath) {
    const synchronize = mode === 'resume-verified-draft' ? resumeVerifiedDraft
      : mode === 'sync-published' ? syncPublished : publishAndSync;
    console.log(JSON.stringify(synchronize(version, config, acceptancePath, runAttempt, upgradePath, console.error)));
  }
  else if (mode === 'promote' && acceptancePath) {
    promote(version, config, acceptancePath);
  } else throw new Error('Unsupported updater release command or missing required candidate arguments');
}
