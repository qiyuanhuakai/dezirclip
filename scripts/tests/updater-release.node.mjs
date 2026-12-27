import assert from 'node:assert/strict';
import { imageUpdateInfo } from '../appimage-update.mjs';
import { execFileSync } from 'node:child_process';
import { createHash, generateKeyPairSync, sign } from 'node:crypto';
import { existsSync, readFileSync, mkdtempSync, writeFileSync, rmSync, mkdirSync, renameSync, symlinkSync } from 'node:fs';
import { basename, dirname, join, posix, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { tmpdir } from 'node:os';
import { setImmediate as nextTurn } from 'node:timers/promises';
import test from 'node:test';
import { compareVersions, makeManifest, parseVersion, promotionChannel, publishOnly, publishAndSync, publishDual, syncPublished, resumeVerifiedDraft, promote as promoteFile, repository, shouldPromote, verifyTauriSignature } from '../updater-release.mjs';
import { attachDesktopCandidates, desktopArtifactIds, desktopReleaseTargets, expectedDesktopCandidateFiles, readDesktopCandidates, readStandaloneCandidates, sealedArmWindowsInstaller, standaloneArtifactIds, stageDesktopCandidate, stageWindowsCandidate } from '../updater-release.mjs';
import { reviewBeforeSeal, rehearsalRuntimePlan, releaseSealInputIds, releaseSealReceiptId, releaseSealRecoveryPlan, reviewInterruptedReleaseSeal, sealReleaseCandidate, verifyPublishedReleaseSeal } from '../updater-release.mjs';
import { branchDmgArtifactIds, preparePreviewWithoutMac, previewWithoutMacPlan, releaseSealInputPlan } from '../updater-release.mjs';
import { candidateFilename, candidateSealJob } from '../release-candidate.mjs';
import { verifyReleaseAssetDownloads } from '../release-asset-readback.mjs';

test('review policy uses the pushed annotation even when checkout peels the local tag', () => {
  const sha = 'a'.repeat(40);
  const annotation = 'b'.repeat(40);
  const remote = (tag, message) => ([command, path]) => {
    assert.equal(command, 'api');
    const commit = { type: 'commit', sha };
    if (path === `repos/${repository}/git/ref/tags/${tag}`) {
      return JSON.stringify({ object: message == null ? commit : { type: 'tag', sha: annotation } });
    }
    assert.equal(path, `repos/${repository}/git/tags/${annotation}`);
    return JSON.stringify({ object: commit, message });
  };
  const preview = 'v1.2.3-beta.1';
  const marker = 'review-before-seal';
  assert.equal(reviewBeforeSeal(preview, sha, remote(preview, marker + '\n')), true);
  assert.equal(reviewBeforeSeal(preview, sha, remote(preview, undefined)), false);
  assert.equal(reviewBeforeSeal(preview, sha, remote(preview, marker + ' later')), false);
  assert.equal(reviewBeforeSeal('v1.2.3', sha, remote('v1.2.3', marker)), false);
  assert.throws(() => reviewBeforeSeal(preview, annotation, remote(preview, marker)), /tag changed/);
});

const gateNames = ['public_assets', 'appimage_updates', 'windows_upgrade', 'performance'];

test('new Linux releases require signatures for both desktop RPMs on each architecture', () => {
  for (const [target, architecture] of [['linux-x86_64', 'x86_64'], ['linux-aarch64', 'aarch64']]) {
    const signatures = expectedDesktopCandidateFiles('v0.3.0-alpha.4', target).filter(name => name.endsWith('.rpm.sig'));
    assert.deepEqual(signatures.sort(), [
      `DezirClip-0.3.0-0.alpha.4.${architecture}.rpm.sig`,
      `DezirClip-MyGo-0.3.0-0.alpha.4.${architecture}.rpm.sig`,
    ]);
    assert.equal(expectedDesktopCandidateFiles('v0.3.0-alpha.3', target)
      .some(name => name.endsWith('.rpm.sig')), false);
    assert.equal(expectedDesktopCandidateFiles('v0.4.0', target)
      .filter(name => name.endsWith('.rpm.sig')).length, 1);
  }
});
const gateReport = (receipt, kind) => ({ schema_version: 1, kind, status: 'passed',
  version: receipt.version, source_revision: receipt.source_revision, release_id: receipt.release_id,
  signed_assets: receipt.signed_assets, checks: [{ name: `synthetic-${kind}`, status: 'passed' }] });
const reportBytes = (receipt, gate) => Buffer.from(JSON.stringify(gateReport(receipt, gate)));
const accepted = receipt => ({ ...receipt, status: 'passed', gates: Object.fromEntries(gateNames.map(gate => [gate,
  { file: `${gate}.json`, sha256: createHash('sha256').update(reportBytes(receipt, gate)).digest('hex') }])) });
function promote(version, config, receipt, log, transport, options = {}) {
  const directory = mkdtempSync(join(tmpdir(), 'dezirclip-acceptance-test-'));
  try {
    for (const gate of gateNames) {
      if (options.missing === gate) continue;
      const report = gateReport(receipt, gate);
      if (options.failed === gate) report.status = 'failed';
      if (options.wrongSource === gate) report.source_revision = 'd'.repeat(40);
      if (options.changeReport && gate === 'performance') options.changeReport(report);
      const bytes = options.rawReport && gate === 'performance'
        ? options.rawReport : Buffer.from(JSON.stringify(report));
      writeFileSync(join(directory, `${gate}.json`), bytes);
      if (options.rehash && receipt.gates?.[gate]) receipt.gates[gate].sha256 = createHash('sha256').update(bytes).digest('hex');
    }
    const path = join(directory, 'acceptance.json');
    writeFileSync(path, JSON.stringify(receipt));
    options.setup?.(directory, path);
    return promoteFile(version, config, path, log, transport);
  } finally {
    assert.equal(dirname(resolve(directory)), resolve(tmpdir()));
    assert(basename(directory).startsWith('dezirclip-acceptance-test-'));
    rmSync(directory, { recursive: true, force: true });
  }
}
function publish(version, config, log, transport) {
  const receipt = publishOnly(version, config, log, transport);
  return promote(version, config, accepted(receipt), log, transport);
}

// Public test vector from tauri-plugin-updater 2.14.0, updater.rs offline_tests.
// https://docs.rs/tauri-plugin-updater/2.14.0/src/tauri_plugin_updater/updater.rs.html
const encode = value => Buffer.from(value).toString('base64');
const publicKey = encode('untrusted comment: minisign public key: A49EF4746FA6E6D7\nRWTX5qZvdPSepDGWg2bz8n6ArQnBMwgQK1geVosorcbLzcunD+KJ+cYe');
const signatureText = 'untrusted comment: signature from tauri secret key\nRUTX5qZvdPSepPF2zsjvP/L/TQtBLRnWRvaq+4omK1UEugtQp/USrGiI1v762sDy3id3aor7bRC9ETyeot6lMHHrWoZ5hjUM1Qc=\ntrusted comment: timestamp:1791649051\tfile:payload\tversion:2.0.0\nDDq2CLOEl5cQmC2eJRHlnZPVViOZsu1CjpPKQoei4A/XBfkDqGO0B+QMrcrHgEQ5qV3mne75tdFWhJpqUXh9AA==';
const signature = encode(signatureText);

test('official Tauri fixture verifies artifact and authenticated version', () => {
  verifyTauriSignature(Buffer.from('test'), signature, publicKey, '2.0.0', 'payload');
  assert.throws(() => verifyTauriSignature(Buffer.from('changed'), signature, publicKey, '2.0.0'));
  assert.throws(() => verifyTauriSignature(Buffer.from('test'), signature, publicKey, '9.0.0'));
  assert.throws(() => verifyTauriSignature(Buffer.from('test'), signature, publicKey, '2.0.0', 'other.exe'));
  assert.throws(() => verifyTauriSignature(Buffer.from('test'), encode(signatureText.replace('version:2.0.0', 'version:9.0.0')), publicKey, '9.0.0'));
  assert.throws(() => verifyTauriSignature(Buffer.from('test'), encode(signatureText.replace('\tversion:2.0.0', '')), publicKey, '2.0.0'));
});

test('all four updater artifacts and signatures are required before promotion', () => {
  let reads = 0;
  assert.throws(() => makeManifest('0.2.0-alpha.1', [], () => { reads++; }, publicKey), /Missing/);
  assert.equal(reads, 0);
  const name = 'DezirClip_2.0.0_x64-setup.exe';
  const assets = [{ name, size: 4 }, { name: `${name}.sig`, size: signature.length }];
  assert.throws(() => makeManifest('2.0.0', assets,
    asset => Buffer.from(asset.endsWith('.sig') ? signature : 'test'), publicKey), /filename/);
});

test('channel progression follows SemVer and refuses equal versions and downgrades', () => {
  assert.equal(compareVersions('0.2.0-alpha.10', '0.2.0-alpha.2'), 1);
  assert.equal(compareVersions('0.2.0', '0.2.0-rc.1'), 1);
  assert.equal(compareVersions('0.2.0+new', '0.2.0+old'), 0);
  assert.equal(promotionChannel('0.2.0-alpha.1'), 'preview');
  assert.equal(promotionChannel('0.2.0'), 'stable');
  assert.equal(shouldPromote(undefined, '0.2.0-alpha.1'), true);
  assert.equal(shouldPromote('0.2.0', '0.2.0-alpha.9'), false);
  assert.equal(shouldPromote('0.2.0-alpha.10', '0.2.0-alpha.2'), false);
  // Preview compares both indexes, so a newer formal release wins over an older preview.
  assert.equal(compareVersions('0.2.0', '0.2.0-alpha.9'), 1);
  for (const invalid of ['1.2', '01.2.3', '1.2.3-alpha.01', '1.2.3\n']) {
    assert.throws(() => parseVersion(invalid));
  }
});

// All publisher calls use the injected in-memory transport. Test signing keys
// exist only in memory; no GitHub process, production key or remote write runs.
function signedImageFixture(name, tag) {
  const { machine, info, url } = imageUpdateInfo(name, tag);
  const data = Buffer.alloc(4096);
  data.writeUInt32BE(0x7f454c46);
  data[4] = 2;
  data[5] = 1;
  data.writeUIntBE(0x414902, 8, 3);
  data.writeUInt16LE(machine, 18);
  data.writeBigUInt64LE(2048n, 40);
  data.writeUInt16LE(64, 58);
  data.writeUInt16LE(2, 60);
  data.writeBigUInt64LE(3000n, 2048 + 24);
  data.writeUInt32LE(1, 2112);
  data.writeUInt32LE(1, 2116);
  data.writeBigUInt64LE(128n, 2112 + 24);
  data.writeBigUInt64LE(1024n, 2112 + 32);
  data.write('.upd_info\0', 3001);
  data.write(info, 128);
  const header = ['zsync: 0.6.2', 'Filename: ' + name, 'MTime: Thu, 01 Jan 1970 00:00:01 +0000',
    'Blocksize: 2048', 'Length: 4096', 'Hash-Lengths: 1,2,4', 'URL: ' + url,
    'SHA-1: ' + createHash('sha1').update(data).digest('hex'), '', ''].join('\n');
  return { data, delta: Buffer.concat([Buffer.from(header), Buffer.alloc(12)]) };
}

function publisherFixture(options = {}) {
  const version = options.version ?? '0.2.0-alpha.1';
  const tag = `v${version}`;
  const keyPair = generateKeyPairSync('ed25519');
  const keyId = Buffer.from('0102030405060708', 'hex');
  const rawKey = keyPair.publicKey.export({ format: 'der', type: 'spki' }).subarray(-32);
  const signingKey = encode(`untrusted comment: test public key\n${Buffer.concat([Buffer.from('Ed'), keyId, rawKey]).toString('base64')}`);
  const bytes = new Map();
  let nextId = 100;
  const state = {
    calls: [], mutations: [], uploadPaths: [], draftIdsRead: [], listCalls: 0,
    product: { id: 10, tag_name: tag, draft: options.published !== true,
      prerelease: Boolean(parseVersion(version).pre.length), body: 'Synthetic release notes', assets: [] },
    channel: null,
  };
  const asset = (name, data) => {
    const value = { id: nextId++, name, size: data.length, updated_at: '2026-10-20T00:00:00Z',
      state: 'uploaded', digest: `sha256:${createHash('sha256').update(data).digest('hex')}` };
    bytes.set(value.id, Buffer.from(data));
    return value;
  };
  const suffixes = ['x64-setup.exe', 'arm64-setup.exe', 'amd64.AppImage', 'aarch64.AppImage'];
  const only = options.dual && compareVersions(tag, '0.4.0-0') >= 0;
  const signedNames = only ? [] : suffixes.map(suffix => `DezirClip_${version}_${suffix}`);
  if (options.dual) signedNames.push(
    ...['x64', 'arm64'].map(arch => `DezirClip-v${version}-windows-${arch}-MyGo-setup.exe`),
    ...['amd64', 'aarch64'].map(arch => `DezirClip-MyGo_${version}_${arch}.AppImage`));
  if (options.dmg) signedNames.push(...['aarch64', 'x86_64'].map(arch => `DezirClip-MyGo_${version}_${arch}.dmg`));
  for (const name of signedNames) {
    const image = only && name.endsWith('.AppImage') && signedImageFixture(name, tag);
    const payload = image ? image.data : Buffer.from('Synthetic ' + name);
    if (image) state.product.assets.push(asset(name + '.zsync', image.delta));
    const signed = sign(null, createHash('blake2b512').update(payload).digest(), keyPair.privateKey);
    const comment = `timestamp:1\tfile:${name}\tversion:${version}`;
    const global = sign(null, Buffer.concat([signed, Buffer.from(comment)]), keyPair.privateKey);
    const packet = Buffer.concat([Buffer.from('ED'), keyId, signed]);
    const encoded = encode(`untrusted comment: test signature\n${packet.toString('base64')}\ntrusted comment: ${comment}\n${global.toString('base64')}`);
    state.product.assets.push(asset(name, payload), asset(`${name}.sig`, Buffer.from(encoded)));
  }
  for (const platform of ['linux-x86_64', 'linux-aarch64', 'windows-x86_64', 'windows-aarch64']) {
    const name = `dzc-${version}-${platform}.${platform.startsWith('windows') ? 'zip' : 'tar.gz'}`;
    state.product.assets.push(asset(name, Buffer.from('archive')), asset(`${name}.sha256`, Buffer.from('checksum')));
  }
  for (const arch of options.dual ? [] : ['x86_64', 'aarch64']) {
    state.product.assets.push(asset(`DezirClip-${version}-linux-${arch}.flatpak`, Buffer.from('flatpak')));
  }
  if (options.sync) {
    const hasMyGo = compareVersions(version, '0.2.0-alpha.9') >= 0;
    if (hasMyGo && !options.dual) state.product.assets.push(asset(`DezirClip-v${version}-windows-x64-MyGo${version === '0.2.0-alpha.9' ? '.zip' : '-setup.exe'}`, Buffer.from('standalone MyGo package')));
    for (const arch of ['amd64', 'arm64']) {
      const name = `DezirClip_${version}_${arch}.deb`;
      if (!only) state.product.assets.push(asset(name, Buffer.from('deb')), asset(`${name}.sig`, Buffer.from('signature')));
      if (options.dual) state.product.assets.push(asset(`DezirClip-MyGo_${version}_${arch}.deb`, Buffer.from('deb')),
        asset(`DezirClip-MyGo_${version}_${arch}.deb.sig`, Buffer.from('signature')));
    }
    const parsed = parseVersion(version);
    for (const arch of ['x86_64', 'aarch64']) {
      const suffix = `${parsed.numbers.join('.')}-${parsed.pre.length ? `0.${parsed.pre.join('.')}` : '1'}.${arch}.rpm`;
      if (!only) state.product.assets.push(asset(`DezirClip-${suffix}`, Buffer.from('rpm')));
      if (options.dual) {
        state.product.assets.push(asset(`DezirClip-MyGo-${suffix}`, Buffer.from('rpm')));
        for (const name of expectedDesktopCandidateFiles(tag, `linux-${arch}`).filter(name => name.endsWith('.rpm.sig') || (!only && name.endsWith('.zsync')))) {
          state.product.assets.push(asset(name, Buffer.from('signature')));
        }
      }
    }
    state.workflow = { id: 303481695, path: '.github/workflows/release.yml', state: 'active' };
    state.run = { id: 7001, run_attempt: 1, workflow_id: state.workflow.id, path: state.workflow.path,
      event: 'push', head_branch: tag, head_sha: 'a'.repeat(40),
      run_started_at: '2026-10-21T00:00:00Z',
      repository: { full_name: repository }, head_repository: { full_name: repository },
      status: options.running ? 'in_progress' : 'completed', conclusion: options.running ? null : 'success' };
    const names = [
      'Create GitHub release', 'Publish verified standalone archives',
      ...(compareVersions(version, '0.2.0-alpha.10') >= 0 ? [
        'Full source acceptance / Frontend',
        ...['windows-x86_64', 'windows-aarch64', 'linux-x86_64', 'linux-aarch64'].map(platform => `Full source acceptance / Tauri backend (${platform})`),
        ...['LegacyUninstall', 'OldToNew', 'PublishedAlphaToAlpha', 'OwnedUpgrade', 'OwnedExternalEdit', 'DeniedGuiUpgrade'].map(scenario => `Full source acceptance / Native NSIS (${scenario})`),
        ...['linux-x86_64', 'linux-aarch64'].map(platform => `Full source acceptance / Verified Flatpak / Flatpak (${platform})`),
      ] : []),
      ...(hasMyGo ? ['Windows x64 MyGo test download'] : []),
      ...['windows-x86_64', 'windows-aarch64', 'linux-x86_64', 'linux-aarch64'].map(platform => `Tauri release (${platform})`),
      ...['windows-x86_64', 'windows-aarch64', 'linux-x86_64', 'linux-aarch64']
        .map(platform => `Build compatible standalone CLI / Standalone (${platform})`),
      ...['linux-x86_64', 'linux-aarch64'].map(platform => `Verified Flatpak release / Flatpak (${platform})`),
      'Verify actual signed Windows upgrades / Verify final signed upgrade inputs',
      'Collect actual final package identities / Bind final source and all fourteen assets',
      'Verify actual signed Windows upgrades / Bind all actual final installer upgrades',
      ...['windows-x86_64', 'windows-aarch64', 'linux-x86_64', 'linux-aarch64']
        .map(platform => `Collect actual final package identities / Release identities (${platform})`),
      ...['LegacyToAlpha2', 'PublishedAlphaToAlpha2', 'PublishedAlpha2ToRelease']
        .map(scenario => `Verify actual signed Windows upgrades / Final published upgrade (${scenario})`),
      options.oldPublisher ? 'Verify signed artifacts and publish before public acceptance'
        : 'Verify signed artifacts, publish and synchronize update channel',
    ];
    const jobs = options.dual ? names.filter(name => name === 'Create GitHub release' || name === 'Publish verified standalone archives' ||
      name.startsWith('Tauri release') || name.startsWith('Build compatible standalone CLI') ||
      name.startsWith('Verify signed artifacts,')).map(name => name.replace(/^Tauri release/, 'Dual desktop release')) : names;
    state.jobs = jobs.map((name, index) => ({ id: 8000 + index, name, run_id: 7001, run_attempt: 1,
      head_sha: 'a'.repeat(40), status: options.running && index === jobs.length - 1 ? 'in_progress' : 'completed',
      conclusion: options.running && index === jobs.length - 1 ? null : 'success',
      started_at: '2026-10-21T00:00:00Z', completed_at: '2026-10-21T01:00:00Z' }));
  }
  if (options.dmg) {
    for (const [i, arch] of ['x86_64', 'aarch64'].entries()) {
      state.jobs.push({ ...state.jobs[0], name: `MyGo macOS / DMG (darwin-${arch})`, id: 8900 + i });
    }
    state.jobs.push({ ...state.jobs[0], name: 'MyGo macOS / readback', id: 8902,
      started_at: null, conclusion: 'skipped' });
  }
  if (options.mac) {
    state.jobs.push({ ...state.jobs[0], name: 'MyGo macOS / Universal app', id: 8900 });
    state.product.assets.push(asset(`DezirClip-MyGo_${version}_universal.app.zip`, Buffer.from('Universal app')));
  }
  if (options.tampered) bytes.get(state.product.assets[0].id)[0] ^= 1;
  if (options.arch) {
    const job = state.jobs.find(job => job.name === 'Dual desktop release (linux-x86_64)');
    job.steps = [{ name: 'Build Arch Linux packages and AUR recipes', status: 'completed', conclusion: 'success' }];
    for (const name of [
      'Frontend', 'Select desktop acceptance targets', 'Bind candidate source',
      'Tauri backend (linux-x86_64)', 'Tauri backend (windows-x86_64)',
      'Go development (ubuntu-24.04)', 'Go development (windows-latest)',
      'Rust development (ubuntu-24.04, core-tests)', 'Rust development (ubuntu-24.04, desktop-check)',
      'Rust development (windows-latest, core-tests)', 'Rust development (windows-latest, desktop-check)',
    ]) {
      state.jobs.push({ ...state.jobs[0], id: 8_000 + state.jobs.length, name: `Source acceptance / ${name}` });
    }
    state.jobs.push({ ...state.jobs[0], id: 8_000 + state.jobs.length, name: 'Upload verified desktop assets' });
    const archFiles = expectedDesktopCandidateFiles(tag, 'linux-x86_64').filter(name => name.startsWith('dezirclip-'));
    for (const name of archFiles) state.product.assets.push(asset(name, Buffer.from('arch package')));
  }
  if (only) {
    for (const job of state.jobs) job.name = job.name.replace('Dual desktop release', 'Native desktop release')
      .replace('Source acceptance / Frontend', 'Source acceptance / Native contracts')
      .replace('Source acceptance / Tauri backend', 'Source acceptance / Native desktop');
  }
  if (options.channel) {
    state.channel = { id: 20, tag_name: 'updater-channels', draft: options.channel === 'draft',
      prerelease: true, assets: [
        asset('stable.json', Buffer.from('{"version":"0.1.20"}')),
        asset('preview.json', Buffer.from('{"version":"0.2.0-alpha.0"}')),
      ] };
  }
  const json = value => JSON.stringify(value);
  function recordMutation(stage) {
    state.mutations.push(stage);
    if (options.stopAfter === stage && !state.stoppedOnce) {
      state.stoppedOnce = state.interrupted = true;
      throw new Error('Synthetic publisher interruption');
    }
    if (options.loseResponseAfter === stage && !state.lostStageResponse) {
      state.lostStageResponse = true;
      throw new Error('Synthetic lost channel response');
    }
  }
  const transport = (args, binary = false) => {
    if (state.interrupted) throw new Error('Synthetic publisher interruption');
    state.calls.push([...args]);
    if (args[0] === 'api') {
      const path = args[1].replace(`repos/${repository}/`, '');
      assert.equal(args[1], `repos/${repository}/${path}`);
      options.onApi?.(path, state);
      if (path === 'releases?per_page=100') {
        assert.deepEqual(args.slice(2), ['--paginate', '--slurp']);
        if (++state.listCalls === options.listErrorAt) throw options.apiError;
        if (state.listCalls === options.renameAssetAt) state.product.assets[0].name += '.renamed';
        const matches = [state.product, ...(state.channel ? [state.channel] : [])];
        if (options.duplicate) matches.push({ ...state.product, id: 11 });
        // Put the target on a later page: checking only the first page fails.
        return json([[{ id: 1, tag_name: 'v0.0.0', draft: false }], matches]);
      }
      if (path.startsWith('releases/tags/')) {
        assert.fail('Publisher must not use the published-only by-tag endpoint for drafts');
      }
      if (path === 'actions/workflows/release.yml') return json(state.workflow);
      if (path === 'actions/runs/7001' || path === 'actions/runs/7001/attempts/1') {
        if (path.endsWith('/attempts/1') && ++state.runReads === options.changeRunAt) state.run.head_sha = 'b'.repeat(40);
        return json(path === 'actions/runs/7001' && state.latestRun ? state.latestRun : state.run);
      }
      if (path === 'actions/runs/7001/artifacts?per_page=100') {
        assert.deepEqual(args.slice(2), ['--paginate', '--slurp']);
        return json([{ artifacts: state.artifacts }]);
      }
      if (path === 'actions/runs/7001/attempts/1/jobs?per_page=100') {
        assert.deepEqual(args.slice(2), ['--paginate', '--slurp']);
        const jobs = options.incompleteJobs ? state.jobs.slice(1) : state.jobs;
        return json([{ total_count: state.jobs.length, jobs: jobs.slice(0, 4) },
          { total_count: state.jobs.length, jobs: jobs.slice(4) }]);
      }
      if (path === `git/ref/tags/${tag}`) return json({ object: { type: 'commit', sha: 'a'.repeat(40) } });
      if (options.dual && /^releases\/(10|20)\/assets\?per_page=100$/.test(path)) {
        assert.deepEqual(args.slice(2), ['--paginate', '--slurp']);
        const release = path.startsWith('releases/10') ? state.product : state.channel;
        return json([release.assets.slice(0, 30), release.assets.slice(30)]);
      }
      if (path === 'releases/10' || path === 'releases/20') {
        const release = path === 'releases/10' ? state.product : state.channel;
        assert.ok(release);
        if (path === 'releases/20' && options.channelError) throw options.channelError;
        if (release.draft) state.draftIdsRead.push(release.id);
        return json(release);
      }
      const match = /^releases\/assets\/(\d+)$/.exec(path);
      if (match) {
        const id = Number(match[1]);
        if (args.includes('PATCH')) {
          assert.deepEqual(args.slice(2, 5), ['-X', 'PATCH', '-f']);
          const name = args[5].slice('name='.length);
          assert.equal(args[5], `name=${name}`);
          const found = state.channel.assets.find(value => value.id === id);
          assert.ok(found);
          const activating = name === 'preview.json' && /^preview-(0\.2\.0|pending-)/.test(found.name);
          if (activating && options.failRename && !state.renameFailure) {
            state.renameFailure = true;
            throw new Error('Synthetic rename rejected');
          }
          found.name = name;
          recordMutation(name.startsWith('preview-previous-') && options.stopAfter === 'backup:preview'
            ? 'backup:preview' : `rename:${name}`);
          if (name.startsWith('preview-previous-') && options.lostOldRenameResponse && !state.lostOldResponse) {
            state.lostOldResponse = true;
            throw new Error('Synthetic lost old rename response');
          }
          if (activating && options.lostRenameResponse && !state.lostResponse) {
            state.lostResponse = true;
            throw new Error('Synthetic lost rename response');
          }
          return json(found);
        }
        assert.equal(binary, true);
        assert.deepEqual(args.slice(2), ['-H', 'Accept: application/octet-stream']);
        assert.ok(bytes.has(id));
        return Buffer.from(bytes.get(id));
      }
      assert.fail('Unexpected fake API path: ' + path);
    }
    assert.equal(args[0], 'release');
    assert.equal(args[args.indexOf('--repo') + 1], repository);
    const action = args[1], target = args[2];
    if (action === 'create' && target === 'updater-channels') {
      assert.equal(state.product.draft, false);
      assert.equal(state.channel, null);
      assert.ok(args.includes('--draft') && args.includes('--prerelease') && args.includes('--latest=false'));
      assert.equal(args[args.indexOf('--target') + 1], 'a'.repeat(40));
      state.channel = { id: 20, tag_name: target, draft: true, prerelease: true, assets: [],
        body: args[args.indexOf('--notes') + 1] };
      recordMutation('create:channel-draft');
      return '';
    }
    if (action === 'upload' && target === 'updater-channels') {
      if (options.failUpload) throw new Error('Synthetic upload failed');
      const path = args[3];
      state.uploadPaths.push(path);
      state.channel.assets.push(asset(basename(path), readFileSync(path)));
      recordMutation('upload:channel');
      options.afterUpload?.(state, bytes);
      return '';
    }
    if (action === 'upload' && target === tag) {
      const path = args.at(-1);
      assert.equal(basename(path), candidateFilename);
      assert.equal(state.product.draft, true);
      assert.equal(state.product.assets.some(value => value.name === candidateFilename), false);
      assert.equal(args.includes('--clobber'), false);
      const time = state.candidateUploadAt ?? '2026-10-21T01:05:00Z';
      state.product.assets.push({ ...asset(candidateFilename, readFileSync(path)), created_at: time, updated_at: time });
      recordMutation('upload:candidate');
      return '';
    }
    if (action === 'edit' && (target === tag || target === 'updater-channels')) {
      assert.ok(args.includes('--draft=false') && args.includes(target === tag && !state.product.prerelease ? '--latest' : '--latest=false'));
      const release = target === tag ? state.product : state.channel;
      release.draft = false;
      recordMutation(target === tag ? 'publish:product' : 'publish:channel');
      return '';
    }
    assert.fail('Unexpected fake release command: ' + args.join(' '));
  };
  state.runReads = 0;
  return { state, transport, config: { plugins: { updater: { pubkey: signingKey } } },
    replaceIndex: (name, value) => {
      const found = state.channel.assets.find(item => item.name === name);
      assert.ok(found);
      const raw = Buffer.from(JSON.stringify(value)); bytes.set(found.id, raw);
      found.size = raw.length; found.digest = `sha256:${createHash('sha256').update(raw).digest('hex')}`;
    },
    active: name => {
      const found = state.channel?.assets.find(value => value.name === name);
      return found ? JSON.parse(bytes.get(found.id)) : null;
    } };
}

test('one atomic channel index carries both verified desktop variants without Flatpak', () => {
  const version = '0.2.0-beta.4';
  const { state, config, transport, active } = publisherFixture({ version, sync: true, dual: true, running: true });
  const receipt = publishDual('publish-dual', version, config, 7001, 1, () => {}, transport);
  const manifest = active('preview.json');
  assert.equal(state.product.assets.length, 36);
  assert.equal(state.product.assets.filter(asset => asset.name.endsWith('.zip')).length, 2);
  assert(state.product.assets.filter(asset => asset.name.endsWith('.zip')).every(asset => asset.name.startsWith('dzc-')));
  assert.equal(receipt.signed_assets.length, 16);
  assert.equal(receipt.status, 'synchronized');
  assert.equal(receipt.workflow.run_started_at, '2026-10-21T00:00:00Z');
  assert.equal(Object.keys(manifest.mygo_platforms).length, 4);
  assert.match(manifest.platforms['linux-aarch64'].url, /DezirClip_.*_aarch64\.AppImage$/);
  assert.match(manifest.mygo_platforms['linux-aarch64'].url, /DezirClip-MyGo_.*_aarch64\.AppImage$/);
  assert.match(manifest.mygo_platforms['windows-aarch64'].url, /windows-arm64-MyGo-setup\.exe$/);
});

test('dual channel publication resumes the same assets after interruption at each remote transition', () => {
  const version = '0.2.0-beta.4';
  for (const [stopAfter, channel] of [
    ['publish:product', undefined], ['create:channel-draft', undefined],
    ['upload:channel', undefined], ['backup:preview', 'published'],
    ['rename:preview.json', undefined], ['publish:channel', undefined],
  ]) {
    const fixture = publisherFixture({ version, sync: true, dual: true, running: true, channel, stopAfter });
    const { state, config, transport, active } = fixture;
    const publish = mode => publishDual(mode, version, config, 7001, 1, () => {}, transport);
    assert.throws(() => publish('publish-dual'), /Synthetic publisher interruption/, stopAfter);
    const previouslyStaged = state.channel?.assets.find(value => value.name.startsWith('preview-pending-'));
    const previouslyActivated = state.channel?.assets.find(value => value.name === 'preview.json');
    state.interrupted = false;
    state.run.status = 'completed';
    state.run.conclusion = 'failure';
    Object.assign(state.jobs.at(-1), { status: 'completed', conclusion: 'failure' });
    const result = publish('sync-dual-channel');
    assert.equal(result.channel_version, version, stopAfter);
    assert.equal(state.product.draft, false);
    assert.equal(state.channel.draft, false);
    assert.equal(active('preview.json').version, version);
    assert.equal(state.mutations.filter(value => value === 'upload:channel').length, 1);
    assert.equal(state.mutations.filter(value => value === 'publish:product').length, 1);
    const activated = state.channel.assets.find(value => value.name === 'preview.json');
    if (previouslyStaged || (previouslyActivated && !channel)) {
      assert.equal(activated.id, (previouslyStaged ?? previouslyActivated).id, stopAfter);
    }
    const before = state.mutations.length;
    assert.equal(publish('sync-dual-channel').status, 'already_synchronized');
    assert.equal(state.mutations.length, before);
  }
});

test('dual channel writes refuse unexplained drafts, missing active manifests and foreign staging', () => {
  const version = '0.2.0-beta.4';
  for (const change of [
    state => { state.channel.draft = true; },
    state => { state.channel.assets.find(value => value.name === 'preview.json').name = 'preview-previous-89.json'; },
    state => { state.channel.assets.push({ ...state.channel.assets[0], name: 'preview-pending-foreign.json' }); },
  ]) {
    const { state, config, transport } = publisherFixture({ version, sync: true, dual: true, running: true, channel: 'published' });
    change(state);
    assert.throws(() => publishDual('publish-dual', version, config, 7001, 1, () => {}, transport),
      /ownership is unknown|no matching candidate|another candidate/);
    assert.deepEqual(state.mutations, []);
  }
});

test('dual channel resolves lost draft, upload and activation responses on the original IDs', () => {
  const version = '0.2.0-beta.4';
  for (const loseResponseAfter of ['create:channel-draft', 'upload:channel', 'rename:preview.json', 'publish:channel']) {
    const { state, config, transport, active } = publisherFixture({ version, sync: true, dual: true, running: true, loseResponseAfter });
    const result = publishDual('publish-dual', version, config, 7001, 1, () => {}, transport);
    assert.equal(result.status, 'synchronized', loseResponseAfter);
    assert.equal(state.channel.id, 20);
    assert.equal(state.mutations.filter(value => value === 'upload:channel').length, 1);
    assert.equal(active('preview.json').version, version);
  }
});

test('dual channel refuses to resume with modified staged bytes', () => {
  const version = '0.2.0-beta.4';
  const { state, config, transport, replaceIndex } = publisherFixture({
    version, sync: true, dual: true, running: true, channel: 'published', stopAfter: 'backup:preview',
  });
  const publish = mode => publishDual(mode, version, config, 7001, 1, () => {}, transport);
  assert.throws(() => publish('publish-dual'), /Synthetic publisher interruption/);
  state.interrupted = false;
  const staged = state.channel.assets.find(value => value.name.startsWith('preview-pending-'));
  replaceIndex(staged.name, { version });
  state.run.status = 'completed';
  state.run.conclusion = 'failure';
  Object.assign(state.jobs.at(-1), { status: 'completed', conclusion: 'failure' });
  const before = state.mutations.length;
  assert.throws(() => publish('sync-dual-channel'), /differs from its verified content/);
  assert.equal(state.mutations.length, before);
});

test('missing MyGo targets, wrong signatures and incomplete desktop jobs block release and channel writes', () => {
  const version = '0.2.0-beta.4';
  for (const modify of [
    state => state.product.assets.pop(),
    state => { state.jobs.find(job => job.name === 'Dual desktop release (linux-aarch64)').conclusion = 'failure'; },
    state => { state.product.assets.find(asset => asset.name.endsWith('windows-arm64-MyGo-setup.exe.sig')).digest = `sha256:${'0'.repeat(64)}`; },
  ]) {
    const { state, config, transport } = publisherFixture({ version, sync: true, dual: true, running: true });
    modify(state);
    assert.throws(() => publishDual('publish-dual', version, config, 7001, 1, () => {}, transport));
    assert.deepEqual(state.mutations, []);
  }
});

test('Arch packages and AUR recipes must be present before a Release with Arch packaging is promoted', () => {
  const version = '0.2.0-beta.4';
  const build = () => publisherFixture({ version, sync: true, dual: true, running: true, arch: true });
  const publish = ({ config, transport }) => publishDual('publish-dual', version, config, 7001, 1, () => {}, transport);
  const released = build();
  const { workflow } = publish(released);
  assert.equal(workflow.arch_packages, true);
  assert.equal(workflow.source_acceptance, true);
  assert.equal(released.state.product.assets.length, 40);

  const missingRecipe = build();
  missingRecipe.state.product.assets.pop();
  assert.throws(() => publish(missingRecipe), /All 40 release assets/);
  assert.deepEqual(missingRecipe.state.mutations, []);

  const failedStep = build();
  failedStep.state.jobs.find(job => job.steps).steps[0].conclusion = 'failure';
  assert.throws(() => publish(failedStep), /Arch Linux package verification/);
  assert.deepEqual(failedStep.state.mutations, []);
  const skippedArch = build();
  skippedArch.state.jobs.find(job => job.steps).steps = [];
  assert.throws(() => publish(skippedArch), /Arch Linux package verification/);
  assert.deepEqual(skippedArch.state.mutations, []);

  for (const conclusion of ['skipped', 'failure', 'cancelled', 'missing']) {
    const candidate = build();
    const jobs = candidate.state.jobs;
    const index = jobs.findIndex(job => job.name === 'Source acceptance / Bind candidate source');
    if (conclusion === 'missing') jobs.splice(index, 1);
    else jobs[index].conclusion = conclusion;
    assert.throws(() => publish(candidate), /gates/);
    assert.deepEqual(candidate.state.mutations, []);
  }
});

function currentDualFixture(version, native = false, linux = false, options = {}) {
  const tag = `v${version}`;
  const fixture = publisherFixture({ version, sync: true, dual: true, running: true, arch: true, ...options });
  const readbacks = { releaseId: String(fixture.state.product.id) };
  for (const kind of ['desktop', 'standalone']) {
    const names = fixture.state.product.assets.filter(asset => asset.name.startsWith('dzc-') === (kind === 'standalone'));
    readbacks[kind] = { schema_version: 1, kind, tag, source_revision: 'a'.repeat(40), release_id: readbacks.releaseId,
      run_id: 7001, run_attempt: 1, assets: names.map(asset => ({ id: asset.id, size: asset.size,
        name: asset.name, sha256: asset.digest.slice(7) })) };
  }
  const packages = options.dmg ? [...desktopReleaseTargets, 'darwin-x86_64', 'darwin-aarch64'] : options.mac ? [...desktopReleaseTargets, 'darwin-universal'] : desktopReleaseTargets;
  readbacks.desktop.archives = packages.flatMap(target =>
    expectedDesktopCandidateFiles(tag, target).filter(name => !name.endsWith('.sig') && !name.endsWith('.zsync')).map(name => ({
      name, target, sha256: readbacks.desktop.assets.find(asset => asset.name === name).sha256,
      members: name.endsWith('.src.tar.gz') ? {} : Object.fromEntries(
        (target.startsWith('darwin-') ? compareVersions(tag, '0.4.0-0') >= 0 ? ['desktop', 'helper', 'cli'] : ['desktop', 'helper']
          : ['desktop', 'cli', 'service']).map(role =>
        [role, { path: role, sha256: 'c'.repeat(64) }])),
    })));
  const bridge = compareVersions(tag, '0.4.0-0') >= 0;
  const predecessor = bridge ? { tag: 'v0.3.3', source_revision: '522da9db643d618a04cc9f2bb061d81eed27aae6' }
    : { tag: 'v0.2.0', source_revision: 'ba0ad71f7b9d8caddac45d0bc5588254a8273482' };
  if (native) {
    const variants = [
      { variant: 'tauri', current: `DezirClip_${version}_x64-setup.exe`,
        previous: 'DezirClip_0.2.0_x64-setup.exe', sha256: 'e9406e6da0ad5cbe64d1f45209ac82e34d8161d5d6ce2da50737f835c83e25dd' },
      { variant: 'mygo', current: `DezirClip-v${version}-windows-x64-MyGo-setup.exe`,
        previous: 'DezirClip-' + predecessor.tag + '-windows-x64-MyGo-setup.exe',
        sha256: bridge ? 'd05542d401ce26cc8ae3f597c4479d44e1e0b957fcd8c9b221773c121a3d2407' : 'f7d408f94eec8118767457db90c43ef5e232ae0b6cce63d8c80c0704c33fca92' },
    ];
    readbacks.windows = variants.filter(item => item.variant === 'mygo' || compareVersions(tag, '0.4.0-0') < 0).map(({ variant, current, previous, sha256 }) => {
      const jobs = fixture.state.jobs;
      jobs.push({ ...jobs[0], id: 8_000 + jobs.length, name: `Verify final Windows installer (${variant})` });
      const archive = readbacks.desktop.archives.find(item => item.name === current);
      return { schema_version: 1, origin: 'release-producer', status: 'passed', variant, tag, target: 'windows-x86_64',
        source_revision: 'a'.repeat(40), run_id: 7001, run_attempt: 1, producer_artifact_id: '925',
        current: { name: current, tag, source_revision: 'a'.repeat(40), sha256: archive.sha256 },
        previous: { name: previous, ...predecessor, sha256 },
        members: structuredClone(archive.members) };
    });
  }
  if (linux) {
    const targets = ['linux-x86_64', 'linux-aarch64'];
    const baselineHashes = {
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
    };
    const managed = name => /[.](deb|rpm|pkg[.]tar[.]zst)$/.test(name);
    const mygo = name => name.startsWith('DezirClip-MyGo') || name.startsWith('dezirclip-mygo-bin-');
    const manager = name => name.endsWith('.deb') ? 'dpkg' : name.endsWith('.rpm') ? 'rpm' : 'pacman';
    const kind = name => [mygo(name), manager(name)].join(':');
    fixture.state.artifacts = targets.map((target, index) => ({
      id: 950 + index, name: `release-desktop-${target}-1`, digest: 'sha256:' + 'd'.repeat(64),
      expired: false, workflow_run: { id: 7001, head_sha: 'a'.repeat(40), repository_id: 90, head_repository_id: 90 },
    }));
    readbacks.linux = targets.map((target, index) => {
      const jobs = fixture.state.jobs;
      jobs.push({ ...jobs[0], id: 8_000 + jobs.length, name: `Verify final Linux desktop runtime (${target})` });
      const packages = readbacks.desktop.archives.filter(archive => archive.target === target && !archive.name.endsWith('.src.tar.gz'))
        .map(({ name, sha256, members }) => ({ name, sha256, members: structuredClone(members),
          size: readbacks.desktop.assets.find(asset => asset.name === name).size,
          runtime: name.endsWith('.AppImage') ? 'appimage' : 'extracted-native-launcher',
          history_rendered: true, service_verified: true }));
      const baseline = expectedDesktopCandidateFiles(predecessor.tag, target).filter(managed);
      const previousIdentity = name => ({ name, ...predecessor,
        sha256: baselineHashes[name] ?? '0'.repeat(64), size: 2000 + baseline.indexOf(name),
        asset_id: 3000 + baseline.indexOf(name) });
      const transactions = packages.filter(item => managed(item.name)).map(({ name, sha256, size, members }) => {
        const old = baseline.find(asset => kind(asset) === kind(name));
        const previous = previousIdentity(old);
        if (manager(name) === 'pacman') {
          previous.debian_source = previousIdentity(baseline.find(asset => mygo(asset) === mygo(name) && asset.endsWith('.deb')));
        }
        return {
          package_manager: manager(name),
          current: { name, sha256, size, tag, source_revision: 'a'.repeat(40) },
          previous, previous_members: structuredClone(members),
          members: structuredClone(members),
          installed: true, upgraded: true, reinstalled: true, uninstalled: true, profile_retained: true,
        };
      });
      return { schema_version: 1, origin: 'release-producer', status: 'passed', tag, target,
        source_revision: 'a'.repeat(40), run_id: 7001, run_attempt: 1,
        producer_artifact_id: String(fixture.state.artifacts[index].id), packages, package_transactions: transactions };
    });
  }
  return { ...fixture, readbacks };
}

test('a current workflow publishes only the asset identities read back from its original draft', () => {
  const version = '0.2.1-beta.1';
  const tag = `v${version}`;
  const make = (native, linux) => currentDualFixture(version, native, linux);
  const publish = fixture => publishDual('publish-dual', version, fixture.config, 7001, 1, () => {},
    fixture.transport, fixture.readbacks);
  assert.equal(publish(make()).status, 'synchronized');
  assert.equal(publish(make(true)).status, 'synchronized');
  assert.equal(publish(make(true, true)).status, 'synchronized');
  const archTransactions = fixture => fixture.readbacks.linux[0].package_transactions.filter(item => item.package_manager === 'pacman');
  for (const change of [
    fixture => { delete fixture.readbacks.linux; },
    fixture => { fixture.readbacks.linux[1].origin = 'published-replay'; },
    fixture => { fixture.readbacks.linux[1].producer_artifact_id = '950'; },
    fixture => { fixture.readbacks.linux[0].packages.pop(); },
    fixture => { fixture.readbacks.linux[0].packages[0].history_rendered = false; },
    fixture => { fixture.readbacks.linux[1].packages[0].size += 1; },
    fixture => { fixture.readbacks.linux[1].packages[0].members.cli.sha256 = 'f'.repeat(64); },
    fixture => { delete fixture.readbacks.linux[0].package_transactions; },
    fixture => { fixture.readbacks.linux[0].package_transactions.pop(); },
    fixture => { fixture.readbacks.linux[0].package_transactions[0].previous.sha256 = 'f'.repeat(64); },
    fixture => { fixture.readbacks.linux[1].package_transactions[0].current.sha256 = 'f'.repeat(64); },
    fixture => { fixture.readbacks.linux[1].package_transactions[0].members.cli.sha256 = 'f'.repeat(64); },
    fixture => { fixture.readbacks.linux[1].package_transactions[0].uninstalled = false; },
    fixture => { fixture.readbacks.linux[0].package_transactions =
      fixture.readbacks.linux[0].package_transactions.filter(item => item.package_manager !== 'pacman'); },
    fixture => { archTransactions(fixture)[0].current.debian_source = archTransactions(fixture)[0].previous.debian_source; },
    fixture => { archTransactions(fixture)[0].previous.debian_source = archTransactions(fixture)[1].previous.debian_source; },
    fixture => { archTransactions(fixture)[0].previous_members.desktop.sha256 = '9'.repeat(64); },
    fixture => { archTransactions(fixture)[0].members.service.sha256 = '9'.repeat(64); },
    fixture => { fixture.state.jobs.at(-1).conclusion = 'failure'; },
  ]) {
    const fixture = make(true, true);
    change(fixture);
    assert.throws(() => publish(fixture), /Linux|gates|inventory differs/);
    assert.deepEqual(fixture.state.mutations, []);
  }
  for (const change of [
    fixture => { delete fixture.readbacks.desktop; },
    fixture => { fixture.readbacks.releaseId = '11'; },
    fixture => { fixture.readbacks.desktop.run_attempt = 2; },
    fixture => { fixture.readbacks.standalone.source_revision = 'b'.repeat(40); },
    fixture => { fixture.readbacks.standalone.assets.pop(); },
    fixture => { fixture.readbacks.desktop.assets[0].id += 900; },
    fixture => { fixture.readbacks.desktop.assets[0].sha256 = 'b'.repeat(64); },
  ]) {
    const fixture = make();
    change(fixture);
    assert.throws(() => publish(fixture), /readback/i);
    assert.deepEqual(fixture.state.mutations, []);
  }
  for (const change of [
    inspection => inspection.pop(),
    inspection => { inspection[0].target = 'windows-aarch64'; },
    inspection => { inspection[0].sha256 = 'd'.repeat(64); },
    inspection => { delete inspection[0].members.service; },
  ]) {
    const fixture = make();
    change(fixture.readbacks.desktop.archives);
    assert.throws(() => publish(fixture), /package inspection|packaged executable|inventory differs/i);
    assert.deepEqual(fixture.state.mutations, []);
  }
  for (const change of [
    fixture => { delete fixture.readbacks.windows; },
    fixture => { fixture.readbacks.windows[0].origin = 'published-replay'; },
    fixture => { fixture.readbacks.windows[0].current.sha256 = 'f'.repeat(64); },
    fixture => { fixture.readbacks.windows[0].previous.sha256 = 'f'.repeat(64); },
    fixture => { fixture.readbacks.windows[0].members.service.sha256 = 'f'.repeat(64); },
    fixture => { fixture.readbacks.windows[0].producer_artifact_id = '926'; },
    fixture => { fixture.state.jobs.pop(); },
  ]) {
    const fixture = make(true);
    change(fixture);
    assert.throws(() => publish(fixture), /Windows|gates/i);
    assert.deepEqual(fixture.state.mutations, []);
  }
});

const recoveryExpiry = '2099-01-01T00:00:00.000Z';

function sealFixture(options, version = '0.2.1-beta.1') {
  const tag = 'v' + version, source = 'a'.repeat(40);
  const fixture = currentDualFixture(version, true, true, options);
  const { state, readbacks, transport, config } = fixture;
  const publisher = state.jobs.find(job => job.name.startsWith('Verify signed artifacts'));
  publisher.status = 'queued';
  const seal = { ...state.jobs[0], name: candidateSealJob, id: 9000,
    status: 'in_progress', conclusion: null, started_at: '2026-10-21T01:01:00Z', completed_at: null };
  state.jobs.push(seal, ...[
    'Darwin native foundations',
    'Windows Surface comparison or crash diagnostics',
    'Diagnose Windows Service startup',
  ].map((name, index) => ({ ...state.jobs[0], name: `Source acceptance / ${name}`,
    id: 9001 + index, status: 'completed', conclusion: 'skipped' })));
  readbacks.source = { schema_version: 1, source_revision: source, run_id: 7001, run_attempt: 1,
    mode: 'source-acceptance', desktop_targets: ['linux-x86_64', 'windows-x86_64'],
    jobs: Object.fromEntries((compareVersions(tag, '0.4.0-0') >= 0
      ? ['contracts', 'rust-development', 'go-development', 'ci-desktop-plan', 'desktop']
      : ['frontend', 'rust-development', 'go-development', 'ci-desktop-plan', 'tauri'])
      .map(job => [job, 'success'])) };
  const reports = ['source-acceptance-1', 'verified-desktop-assets-1', 'verified-standalone-assets-1',
    ...(compareVersions(tag, '0.4.0-0') < 0 ? ['windows-candidate-tauri-1'] : []), 'windows-candidate-mygo-1', 'linux-runtime-linux-x86_64-1', 'linux-runtime-linux-aarch64-1'];
  const others = [
    'release-desktop-windows-x86_64-1', 'release-desktop-windows-aarch64-1',
    ...(options?.dmg ? ['release-desktop-darwin-x86_64-1', 'release-desktop-darwin-aarch64-1'] : []),
    ...(options?.mac ? ['release-desktop-darwin-universal-1'] : []),
    ...desktopReleaseTargets.map(target => 'release-cli-1-' + target),
  ];
  state.artifacts.push(...[...reports, ...others].map((name, index) => ({
    ...state.artifacts[0], id: 1000 + index, name,
  })));
  for (const artifact of state.artifacts) {
    Object.assign(artifact, { created_at: '2026-10-21T00:20:00Z', expires_at: recoveryExpiry, size_in_bytes: 1000 });
  }
  const windowsId = state.artifacts.find(artifact => artifact.name === others[0]).id;
  for (const report of readbacks.windows) report.producer_artifact_id = String(windowsId);
  const reportIds = reports.map(name => state.artifacts.find(artifact => artifact.name === name).id);
  const reviewSource = 'b'.repeat(40), reviewRunId = 7002;
  const reviewRun = { ...state.run, id: reviewRunId, event: 'workflow_dispatch', head_branch: 'master', head_sha: reviewSource };
  const reviewJob = { ...seal, id: 9100, name: 'Review interrupted release seal', run_id: reviewRunId,
    head_sha: reviewSource, status: 'completed', conclusion: 'success',
    started_at: '2026-10-21T03:00:00Z', completed_at: '2026-10-21T03:06:00Z' };
  const reviewArtifact = { ...state.artifacts[0], id: 1789, name: 'reviewed-seal-attempt-1',
    created_at: '2026-10-21T03:04:00Z',
    workflow_run: { ...state.artifacts[0].workflow_run, id: reviewRunId, head_sha: reviewSource } };
  const publishTransport = (args, binary) => {
    if (args[1] === `repos/${repository}/actions/runs/${reviewRunId}`) return JSON.stringify(reviewRun);
    if (args[1] === `repos/${repository}/actions/runs/${reviewRunId}/attempts/1/jobs?per_page=100`) {
      return JSON.stringify([{ total_count: 1, jobs: [reviewJob] }]);
    }
    if (args[1] === `repos/${repository}/actions/runs/${reviewRunId}/artifacts?per_page=100`) {
      return JSON.stringify([{ artifacts: [reviewArtifact] }]);
    }
    return transport(args, binary);
  };
  return { ...fixture, publisher, seal, reviewRun, reviewJob, reviewArtifact,
    cancelSeal() {
      Object.assign(state.run, { status: 'completed', conclusion: 'cancelled' });
      Object.assign(seal, { status: 'completed', conclusion: 'cancelled', completed_at: '2026-10-21T01:10:00Z' });
      Object.assign(publisher, { status: 'completed', conclusion: 'skipped' });
    },
    recoveryPlan: mode => releaseSealRecoveryPlan(tag, 7001, 1, transport, mode),
    reviewSeal: (ids = reportIds) => reviewInterruptedReleaseSeal(tag, 7001, 1, readbacks, ids.join(','), publishTransport,
      { runId: String(reviewRunId), attempt: '1', source: reviewSource }),
    reviewIdentity: receipt => ({ runId: String(reviewRunId), attempt: '1', source: reviewSource,
      artifactId: reviewArtifact.id, receipt }),
    inputIds: () => releaseSealInputIds(tag, source, 7001, 1, transport),
    recoveryId: () => releaseSealReceiptId(tag, 7001, 1, transport),
    reportIds,
    attach: (ids = reportIds) => sealReleaseCandidate(tag, 7001, 1, readbacks, ids.join(','), transport),
    verifyPublished: receipt => verifyPublishedReleaseSeal(tag, 7001, 1, readbacks, reportIds.join(','), receipt, transport),
    sealSucceeded() {
      Object.assign(seal, { status: 'completed', conclusion: 'success', completed_at: '2026-10-21T01:10:00Z' });
      publisher.status = 'in_progress';
      state.artifacts.push({ ...state.artifacts[0], name: 'release-seal-attempt-1',
        id: 1788, created_at: '2026-10-21T01:07:00Z' });
    },
    publish: (mode, identity, trace, review) => publishDual(mode, tag, config, 7001, 1, () => {}, publishTransport, undefined,
      identity && { id: identity.id, sha256: identity.sha256, releaseId: identity.release_id }, trace, review),
  };
}

// The tag run is still the sole source of compiled bytes. A fallback dispatch
// contributes only its desktop upload, seal and channel receipts.
const armMac = 'MyGo macOS / DMG (darwin-aarch64)';
const intelMac = 'MyGo macOS / DMG (darwin-x86_64)';
const desktopUpload = 'Upload verified desktop assets';
function selectiveFixture({ fallback = false, retryJobs = [armMac, desktopUpload],
  replace = ['release-desktop-darwin-aarch64-1', 'verified-desktop-assets-1'] } = {}) {
  const f = sealFixture({ dmg: true, channel: true }, '0.3.1-beta.1');
  const { state, readbacks, reportIds } = f;
  const { head_branch: tag, head_sha: source } = state.run;
  const runId = fallback ? 7003 : 7001, attempt = fallback ? 1 : 2;
  const run = { ...state.run, id: runId, run_attempt: attempt, event: fallback ? 'workflow_dispatch' : 'push' };
  Object.assign(state.run, { status: 'completed', conclusion: 'failure' });
  const names = new Set([...(fallback ? [desktopUpload] : retryJobs), f.seal.name, f.publisher.name]);
  const jobs = state.jobs.filter(j => names.has(j.name)).map(j => ({
    ...j, run_id: runId, run_attempt: attempt, id: j.id + 20000,
  }));
  for (const j of state.jobs) {
    if (names.has(j.name)) Object.assign(j, { status: 'completed',
      conclusion: [desktopUpload, f.seal.name, f.publisher.name].includes(j.name) ? 'skipped' : 'failure' });
    if ((fallback || retryJobs.includes(armMac)) && j.name === armMac) j.conclusion = 'cancelled';
  }
  const artifacts = fallback ? [] : state.artifacts;
  for (const name of fallback ? ['verified-desktop-assets-1'] : replace) {
    const original = state.artifacts.find(a => a.name === name);
    const updated = { ...original, name: name.replace(/-1(?=-|$)/, '-' + attempt), id: original.id + 20000,
      workflow_run: { ...original.workflow_run, id: runId } };
    artifacts.push(updated);
    const index = reportIds.indexOf(original.id);
    if (index !== -1) reportIds[index] = updated.id;
    if (name === 'verified-desktop-assets-1') Object.assign(readbacks.desktop, { run_id: runId, run_attempt: attempt });
    if (name === 'verified-standalone-assets-1') readbacks.standalone.run_attempt = attempt;
    for (const report of [...readbacks.linux, ...readbacks.windows]) {
      if (String(original.id) === report.producer_artifact_id) report.producer_artifact_id = String(updated.id);
      if (name === 'linux-runtime-' + report.target + '-1' || name === 'windows-candidate-' + report.variant + '-1') {
        report.run_attempt = attempt;
      }
    }
  }
  if (fallback) {
    jobs.find(j => j.name === desktopUpload).steps = [
      { name: 'Authorize preview without macOS from 7001/1', status: 'completed', conclusion: 'success' },
      { name: 'Resolve desktop producer artifact IDs including DMGs', status: 'completed', conclusion: 'skipped' },
    ];
    for (const key of ['assets', 'archives']) readbacks.desktop[key] = readbacks.desktop[key].filter(a => !a.name.includes('.dmg'));
    state.product.assets = state.product.assets.filter(a => !a.name.includes('.dmg'));
    state.artifacts = state.artifacts.filter(a => !a.name.includes('darwin') && !a.name.startsWith('verified-desktop-'));
  }
  const transport = (args, binary) => {
    const path = args[1]?.replace('repos/' + repository + '/', '');
    const root = 'actions/runs/' + runId;
    const current = root + '/attempts/' + attempt;
    if (path === root || path === current) return JSON.stringify(run);
    if (path === current + '/jobs?per_page=100') return JSON.stringify([{ total_count: jobs.length, jobs }]);
    if (path === root + '/artifacts?per_page=100') return JSON.stringify([{ artifacts }]);
    if (path === 'releases/10' && args[3] === 'PATCH') {
      assert.equal(args[5].startsWith('body='), true);
      state.product.body = args[5].slice(5);
      return JSON.stringify(state.product);
    }
    return f.transport(args, binary);
  };
  const candidate = { tag, source, runId: '7001', attempt: '1', releaseId: '10' };
  const builds = fallback ? candidate : { ...candidate, attempt: String(attempt), mac: 'dmg' };
  readbacks.desktop.producer_artifact_ids = desktopArtifactIds(builds, transport);
  readbacks.standalone.producer_artifact_ids = standaloneArtifactIds(builds, transport);
  return { ...f, tag, source, run, jobs, transport, artifacts,
    plan: () => releaseSealInputPlan(tag, source, runId, attempt, transport),
    authorize: () => previewWithoutMacPlan(tag, source, '7001', '1', transport),
    note: () => preparePreviewWithoutMac(candidate, readbacks.standalone, transport),
    attach: () => sealReleaseCandidate(tag, runId, attempt, readbacks, reportIds.join(','), transport),
    complete(receipt) {
      const seal = jobs.find(j => j.name === f.seal.name);
      const publisher = jobs.find(j => j.name === f.publisher.name);
      Object.assign(seal, { status: 'completed', conclusion: 'success', completed_at: '2026-10-21T01:10:00Z' });
      Object.assign(publisher, { status: 'in_progress', conclusion: null });
      artifacts.push({ ...artifacts[0], name: 'release-seal-attempt-' + attempt, id: 1788, created_at: '2026-10-21T01:07:00Z' });
      const result = publishDual('publish-dual', tag, f.config, runId, attempt, () => {}, transport, undefined,
        { id: receipt.id, sha256: receipt.sha256, releaseId: receipt.release_id });
      Object.assign(publisher, { status: 'completed', conclusion: 'success' });
      Object.assign(run, { status: 'completed', conclusion: 'success' });
      const plan = releaseSealRecoveryPlan(tag, runId, attempt, transport, 'verify-published-seal');
      assert.equal(plan.report_ids, reportIds.join(','));
      assert.equal(plan.original_receipt_id, 1788);
      assert.equal(verifyPublishedReleaseSeal(tag, runId, attempt, readbacks, plan.report_ids, receipt, transport).id, receipt.id);
      return { result, plan };
    },
  };
}

test('multiple targeted retries keep the last actual build of each Mac architecture, including failed replacements', () => {
  const source = 'b'.repeat(40);
  const branch = { source, runId: '771', attempt: '3' };
  const job = (id, run_attempt, arch, conclusion) => ({
    id, name: 'DMG (darwin-' + arch + ')', run_attempt, run_id: 771, head_sha: source, status: 'completed', conclusion,
  });
  const byAttempt = [
    null,
    [job(11, 1, 'x86_64', 'success'), job(12, 1, 'aarch64', 'cancelled')],
    [job(21, 2, 'aarch64', 'timed_out')],
    [job(31, 3, 'aarch64', 'success')],
  ];
  const artifacts = ['x86_64-1', 'aarch64-3', 'aarch64-2'].map((suffix, i) => ({
    name: 'release-desktop-darwin-' + suffix, id: 311 + i, expired: false, digest: 'sha256:' + 'a'.repeat(64),
    workflow_run: { id: 771, head_sha: source, repository_id: 96, head_repository_id: 96 },
  }));
  const transport = ([command, route]) => {
    assert.equal(command, 'api');
    if (route.endsWith('/artifacts?per_page=100')) return JSON.stringify([{ artifacts }]);
    const jobs = byAttempt[route.match(/\/attempts\/(\d+)\/jobs/)[1]];
    return JSON.stringify([{ jobs, total_count: jobs.length }]);
  };
  assert.deepEqual(branchDmgArtifactIds(branch, transport), [311, 312]);
  // GitHub also returns retained executions under a new check ID in every
  // attempt. The runner and the actual execution interval stay unchanged.
  const intel = byAttempt[1][0];
  Object.assign(intel, { runner_id: 451, created_at: '2026-12-16T09:40:23Z',
    started_at: '2026-12-16T09:40:27Z', completed_at: '2026-12-16T09:54:01Z' });
  byAttempt[2].push({ ...intel, id: 22, run_attempt: 2, created_at: '2026-12-16T10:57:21Z' });
  byAttempt[3].push({ ...intel, id: 32, run_attempt: 3, created_at: '2026-12-16T11:10:00Z' });
  assert.deepEqual(branchDmgArtifactIds(branch, transport), [311, 312]);
  byAttempt[3][1].runner_id++;
  assert.throws(() => branchDmgArtifactIds(branch, transport), /conflicts/);
  byAttempt[3].pop();
  byAttempt[2].pop();
  byAttempt[2].push(job(22, 2, 'x86_64', 'failure'));
  assert.throws(() => branchDmgArtifactIds(branch, transport), /has not succeeded/);
});

test('retry just Apple Silicon, seal the exact retained jobs and reconstruct the published release', () => {
  const f = selectiveFixture();
  for (const job of f.state.jobs.filter(j => j.conclusion === 'success')) {
    f.jobs.push({ ...job, run_attempt: 2, id: job.id + 50000, created_at: '2026-10-22T01:00:00Z' });
  }
  const ids = desktopArtifactIds({ source: f.source, runId: '7001', attempt: '2', mac: 'dmg' }, f.transport);
  assert.equal(ids.length, 6);
  assert.ok(ids.slice(0, 5).every(id => id < 20000));
  assert.ok(ids[5] > 20000);
  assert.deepEqual(f.plan(), { report_ids: f.reportIds.join(',') });
  const { result } = f.complete(f.attach());
  assert.equal(result.status, 'synchronized');
  assert.equal(f.state.product.assets.length, 49);
  assert.ok(f.active('preview.json').mygo_platforms['darwin-aarch64']);
  assert.equal(result.workflow.jobs.find(j => j.name === intelMac).run_attempt, 1);
});

test('Linux and Windows can retry only runtime acceptance against their original signed producers', () => {
  const f = selectiveFixture({
    retryJobs: ['Verify final Linux desktop runtime (linux-aarch64)', 'Verify final Windows installer (mygo)'],
    replace: ['linux-runtime-linux-aarch64-1', 'windows-candidate-mygo-1'],
  });
  const receipt = f.attach();
  assert.equal(f.complete(receipt).result.status, 'synchronized');
});

test('platform and CLI builds can independently replace failed producer jobs', () => {
  const f = selectiveFixture({
    retryJobs: ['Dual desktop release (linux-x86_64)', 'Verify final Linux desktop runtime (linux-x86_64)',
      'Build compatible standalone CLI / Standalone (windows-aarch64)', 'Publish verified standalone archives', desktopUpload],
    replace: ['release-desktop-linux-x86_64-1', 'linux-runtime-linux-x86_64-1',
      'release-cli-1-windows-aarch64', 'verified-standalone-assets-1', 'verified-desktop-assets-1'],
  });
  assert.equal(standaloneArtifactIds({ source: f.source, runId: '7001', attempt: '2' }, f.transport).filter(id => id >= 20000).length, 1);
  assert.equal(f.complete(f.attach()).result.status, 'synchronized');
});

test('source-only retry pins the reused source job IDs and does not rebuild packages', () => {
  const bind = 'Source acceptance / Bind candidate source', linux = 'Source acceptance / Tauri backend (linux-x86_64)';
  const f = selectiveFixture({ retryJobs: [linux, bind], replace: ['source-acceptance-1'] });
  const receipt = f.readbacks.source;
  receipt.run_attempt = 2;
  assert.throws(() => f.attach(), /source acceptance job origin/i);
  receipt.reused_jobs = Object.fromEntries(f.state.jobs.filter(j => j.name.startsWith('Source acceptance / ') &&
    j.conclusion === 'success').map(j => [j.name, { id: j.id, run_attempt: j.run_attempt }]));
  assert.equal(f.complete(f.attach()).result.status, 'synchronized');
});

test('partial retry never revives failed, stale, expired or transplanted evidence', () => {
  for (const change of [
    f => { f.jobs.find(j => j.name === armMac).conclusion = 'failure'; },
    f => { f.jobs.find(j => j.name === armMac).conclusion = 'cancelled'; },
    f => { f.state.jobs.find(j => j.name === intelMac).head_sha = 'e'.repeat(40); },
    f => { f.state.jobs.find(j => j.name === intelMac).run_id++; },
    f => { f.state.jobs.find(j => j.name === intelMac).conclusion = 'skipped'; },
    f => { f.state.artifacts.find(a => a.name === 'release-desktop-darwin-x86_64-1').expired = true; },
    f => { f.artifacts.splice(f.artifacts.findIndex(a => a.name === 'release-desktop-darwin-aarch64-2'), 1); },
    f => { f.readbacks.desktop.run_attempt = 1; },
    f => { delete f.readbacks.desktop.producer_artifact_ids; },
    f => { f.readbacks.desktop.producer_artifact_ids[5] -= 20000; },
    f => { f.readbacks.standalone.producer_artifact_ids[0]++; },
    f => { f.readbacks.standalone.run_attempt = 2; },
    f => { f.readbacks.linux[0].run_attempt = 2; },
    f => { f.readbacks.windows[0].producer_artifact_id = '7'; },
  ]) {
    const f = selectiveFixture();
    change(f);
    assert.throws(() => f.attach());
    assert.deepEqual(f.state.mutations, []);
  }
});

test('explicit preview without macOS verifies the failed tag, both report groups and the public manifest', () => {
  const f = selectiveFixture({ fallback: true });
  const plan = f.authorize();
  assert.equal(plan.release_id, f.readbacks.releaseId);
  assert.equal(plan.ids.split(',').length, 4);
  assert.equal(plan.standalone_id, f.reportIds[2]);
  assert.throws(() => f.attach(), /explicit release note/);
  f.note();
  f.note();
  assert.equal(f.state.product.body.match(/only\. On macOS/g).length, 1);
  const initial = f.plan();
  assert.equal(initial.upstream_run, 7001);
  assert.equal(initial.upstream_ids.split(',').length, 6);
  assert.equal(initial.local_ids, String(f.reportIds[1]));
  const { result, plan: recovery } = f.complete(f.attach());
  assert.equal(result.status, 'synchronized');
  assert.equal(recovery.upstream_ids, initial.upstream_ids);
  assert.equal(recovery.local_ids, initial.local_ids);
  assert.equal(f.state.product.assets.length, 45);
  assert.equal(f.state.product.assets.some(a => a.name.includes('.dmg')), false);
  assert.equal(result.workflow.preview_without_macos.run_id, 7001);
  assert.equal(result.workflow.preview_without_macos.omitted.find(job => job.name === armMac).conclusion, 'cancelled');
  assert.deepEqual(Object.keys(f.active('preview.json').mygo_platforms), [...desktopReleaseTargets]);
  assert.equal(f.active('stable.json').version, '0.1.20');
});

test('cancelling the last queued Mac is safe only before any dependent job starts', () => {
  for (const outcome of ['cancelled', 'timed_out']) {
    const f = selectiveFixture({ fallback: true });
    f.state.run.conclusion = outcome;
    f.state.jobs.find(j => j.name === armMac).conclusion = outcome;
    const upload = f.state.jobs.find(j => j.name === desktopUpload);
    Object.assign(upload, { conclusion: 'cancelled', steps: [], runner_id: null });
    assert.equal(f.authorize().release_id, '10');
    upload.runner_id = 123;
    assert.throws(f.authorize, /blocked exclusively/);
    upload.runner_id = null;
    upload.steps = [{ name: 'Already started' }];
    assert.throws(f.authorize, /blocked exclusively/);
  }
});

test('fallback preview cannot select a stable release, other commit, unrelated failure or incomplete evidence', () => {
  const sample = selectiveFixture({ fallback: true });
  assert.throws(() => previewWithoutMacPlan('v1.0.0', sample.source, '7001', '1', sample.transport));
  assert.throws(() => previewWithoutMacPlan(sample.tag, 'e'.repeat(40), '7001', '1', sample.transport), /tag changed/);
  for (const change of [
    f => { f.state.run.conclusion = 'success'; },
    f => { f.state.run.event = 'workflow_dispatch'; },
    f => { f.state.run.head_branch = 'v0.3.1-beta.100'; },
    f => { f.state.run.head_sha = 'c'.repeat(40); },
    f => { f.state.run.run_attempt = 2; },
    f => { f.state.product.draft = false; },
    f => { f.state.product.prerelease = false; },
    f => { f.state.product.assets.push({ name: 'dezirclip-candidate.json' }); },
    f => { f.state.product.assets.push({ name: 'leftover.dmg.sig' }); },
    f => { f.state.jobs.find(j => j.name === armMac).conclusion = 'success'; },
    f => { f.state.jobs.find(j => j.name === intelMac).conclusion = 'skipped'; },
    f => { f.state.jobs.find(j => j.name.includes('Windows installer')).conclusion = 'failure'; },
    f => { f.state.jobs.find(j => j.name === 'Source acceptance / Frontend').conclusion = 'cancelled'; },
    f => { f.state.jobs.find(j => j.name === 'Dual desktop release (linux-aarch64)').conclusion = 'failure'; },
    f => { f.state.artifacts.find(a => a.name === 'release-desktop-windows-x86_64-1').expired = true; },
    f => { f.readbacks.standalone.release_id = '300'; },
    f => { f.readbacks.standalone.assets[0].sha256 = 'f'.repeat(64); },
  ]) {
    const f = selectiveFixture({ fallback: true });
    change(f);
    assert.throws(() => f.note());
    assert.equal(f.state.product.body, 'Synthetic release notes');
    assert.deepEqual(f.state.mutations, []);
  }
});

test('a preview without macOS cannot silently substitute a push, branch or unapproved manual dispatch', () => {
  for (const change of [
    f => { f.run.event = 'push'; },
    f => { f.run.head_branch = 'master'; },
    f => { f.jobs.find(j => j.name === desktopUpload).steps[0].conclusion = 'skipped'; },
    f => { f.jobs.find(j => j.name === desktopUpload).steps[0].name = 'unrelated dispatch'; },
    f => { f.readbacks.desktop.run_id = 7001; },
    f => { f.readbacks.source.run_id = 7003; },
    f => { f.readbacks.windows[0].run_id = 7003; },
    f => { f.state.jobs.find(j => j.name === 'Publish verified standalone archives').conclusion = 'failure'; },
  ]) {
    const f = selectiveFixture({ fallback: true });
    f.note();
    change(f);
    assert.throws(() => f.attach());
    assert.deepEqual(f.state.mutations, []);
  }
});

test('the independent sealing job freezes 40 products and reuses its original attachment after a lost response', () => {
  const fixture = sealFixture({ loseResponseAfter: 'upload:candidate' });
  assert.deepEqual(fixture.inputIds(), fixture.reportIds);
  const first = fixture.attach();
  assert.deepEqual(fixture.attach(), first);
  assert.deepEqual(fixture.state.mutations, ['upload:candidate']);
  assert.equal(fixture.state.product.assets.length, 41);
  assert.equal(fixture.state.product.draft, true);
  fixture.sealSucceeded();
  const stages = [];
  const result = fixture.publish('publish-dual', first, stage => stages.push(stage));
  assert.equal(result.status, 'synchronized');
  assert.equal(result.sealed_candidate.id, first.id);
  assert.deepEqual(stages, ['candidate-verified', 'publish-product-requested', 'product-public-readback',
    'channel-observed', 'channel-staging-readback', 'channel-activation-requested',
    'channel-active-readback', 'channel-public-readback']);
});

test('a skipped branch readback cannot mask either missing DMG or a failed check', () => {
  for (const name of ['MyGo macOS / DMG (darwin-x86_64)', 'MyGo macOS / DMG (darwin-aarch64)',
    'Upload verified desktop assets', 'MyGo macOS / readback']) {
    const fixture = sealFixture({ dmg: true }, '0.3.0-beta.14');
    const job = fixture.state.jobs.find(job => job.name === name);
    job.conclusion = name.endsWith('readback') ? 'failure' : 'skipped';
    assert.throws(() => fixture.attach(), /have not succeeded/);
  }
});

test('both native DMGs, signatures and helper identities are mandatory and only MyGo gets Darwin updates', () => {
  const version = '0.3.0-beta.14';
  const fixture = sealFixture({ dmg: true }, version);
  const products = fixture.state.product.assets;
  const index = products.findIndex(asset => asset.name.endsWith('_x86_64.dmg.sig'));
  assert.ok(index >= 0);
  const [sig] = products.splice(index, 1);
  assert.throws(() => fixture.attach(), /release assets/);
  products.splice(index, 0, sig);
  const entry = fixture.readbacks.desktop.archives.find(item => item.target === 'darwin-aarch64');
  const helper = entry.members.helper;
  delete entry.members.helper;
  assert.throws(() => fixture.attach(), /aarch64.dmg/);
  entry.members.helper = helper;
  const identity = fixture.attach();
  fixture.sealSucceeded();
  assert.equal(fixture.publish('publish-dual', identity).status, 'synchronized');
  const manifest = fixture.active('preview.json');
  assert.equal(Object.keys(manifest.platforms).length, 4);
  assert.equal(Object.keys(manifest.mygo_platforms).length, 6);
  for (const arch of ['x86_64', 'aarch64']) {
    const item = manifest.mygo_platforms[`darwin-${arch}`];
    assert.ok(item.url.endsWith(`/v${version}/DezirClip-MyGo_${version}_${arch}.dmg`) && item.signature);
  }
});

test('macOS releases require the Universal app and its helper, without adding an updater target', () => {
  const fixture = sealFixture({ mac: true }, '0.3.0-beta.11');
  const products = fixture.state.product.assets;
  const index = products.findIndex(asset => asset.name.endsWith('_universal.app.zip'));
  assert.ok(index >= 0);
  const [app] = products.splice(index, 1);
  assert.throws(() => fixture.attach(), /45 release assets/);
  products.splice(index, 0, app);
  const archive = fixture.readbacks.desktop.archives.find(item => item.name === app.name);
  const helper = archive.members.helper;
  delete archive.members.helper;
  assert.throws(() => fixture.attach(), /universal.app.zip/);
  archive.members.helper = helper;
  const identity = fixture.attach();
  assert.equal(fixture.state.product.assets.length, 46);
  fixture.sealSucceeded();
  assert.equal(fixture.publish('publish-dual', identity).status, 'synchronized');
  assert.equal(Object.keys(fixture.active('preview.json').platforms).some(key => key.startsWith('darwin')), false);
});

test('new releases seal and publish the four RPM signatures with the other verified products', () => {
  const version = '0.3.0-alpha.4';
  const fixture = sealFixture(undefined, version);
  const removed = fixture.state.product.assets.findIndex(asset => asset.name.endsWith('.rpm.sig'));
  assert.ok(removed >= 0);
  const [signature] = fixture.state.product.assets.splice(removed, 1);
  assert.throws(() => fixture.attach(), /44 release assets/);
  fixture.state.product.assets.splice(removed, 0, signature);
  const identity = fixture.attach();
  assert.equal(fixture.state.product.assets.filter(asset => asset.name.endsWith('.rpm.sig')).length, 4);
  assert.equal(fixture.state.product.assets.length, 45);
  fixture.sealSucceeded();
  const result = fixture.publish('publish-dual', identity);
  assert.equal(result.status, 'synchronized');
  assert.equal(result.sealed_candidate.id, identity.id);
});

test('published seal verification reconstructs the original bytes and requires the original receipt without writing', () => {
  const fixture = sealFixture(undefined, '0.3.0-alpha.4');
  const receipt = fixture.attach();
  fixture.sealSucceeded();
  fixture.publish('publish-dual', receipt);
  Object.assign(fixture.state.run, { status: 'completed', conclusion: 'success' });
  Object.assign(fixture.publisher, { status: 'completed', conclusion: 'success' });
  const mutations = [...fixture.state.mutations];
  const plan = fixture.recoveryPlan('verify-published-seal');
  assert.equal(plan.release_id, String(receipt.release_id));
  assert.equal(plan.report_ids, fixture.reportIds.join(','));
  assert.equal(plan.original_receipt_id, 1788);
  assert.equal(fixture.verifyPublished(receipt).sha256, receipt.sha256);
  assert.throws(() => fixture.verifyPublished({ ...receipt, id: receipt.id + 1 }), /original successful seal receipt/);
  fixture.state.product.body += ' changed';
  assert.throws(() => fixture.verifyPublished(receipt), /Frozen candidate content/);
  fixture.state.product.draft = true;
  assert.throws(() => fixture.recoveryPlan('verify-published-seal'), /successful seal of a public release/);
  assert.deepEqual(fixture.state.mutations, mutations);
});

test('explicit Windows ARM64 replay reads both signed installers from the verified original seal', () => {
  const fixture = sealFixture(undefined, '0.3.3-beta.2');
  const original = fixture.attach();
  fixture.sealSucceeded();
  fixture.publish('publish-dual', original);
  Object.assign(fixture.state.run, { status: 'completed', conclusion: 'success' });
  Object.assign(fixture.publisher, { status: 'completed', conclusion: 'success' });
  const receipt = fixture.verifyPublished(original);
  const inputs = { tag: receipt.tag, originalRun: String(receipt.run_id), originalAttempt: String(receipt.run_attempt), receipt };
  const read = (variant, overrides = {}, transport = fixture.transport) =>
    sealedArmWindowsInstaller({ ...inputs, ...overrides }, variant, fixture.config.plugins.updater.pubkey, transport);
  const mutations = [...fixture.state.mutations];

  for (const [variant, name] of [
    ['tauri', 'DezirClip_0.3.3-beta.2_arm64-setup.exe'],
    ['mygo', 'DezirClip-v0.3.3-beta.2-windows-arm64-MyGo-setup.exe'],
  ]) {
    const { current, publishedSeal } = read(variant);
    const product = fixture.state.product.assets.find(asset => asset.name === name);
    assert.equal(current.name, name);
    assert.equal(current.tag, receipt.tag);
    assert.equal(current.source_revision, receipt.source_revision);
    assert.equal('sha256:' + current.sha256, product.digest);
    assert.equal(publishedSeal.id, receipt.id);
    assert.equal(publishedSeal.run_id, receipt.run_id);
    assert.equal(publishedSeal.run_attempt, receipt.run_attempt);
  }

  assert.throws(() => read('tauri', { originalAttempt: '2' }), /Invalid verified published Windows ARM64 seal/);
  assert.throws(() => sealedArmWindowsInstaller(inputs, 'tauri', publicKey, fixture.transport), /signing key|key identifier/);
  assert.throws(() => read('tauri', { originalAttempt: '2', receipt: { ...receipt, run_attempt: 2 } }),
    /seal identity differs from the original attempt/);
  assert.throws(() => read('tauri', { receipt: { ...receipt, sha256: '0'.repeat(64) } }), /asset differs from the verified seal/);
  const signature = fixture.state.product.assets.find(asset => asset.name === 'DezirClip_0.3.3-beta.2_arm64-setup.exe.sig');
  const tampered = (args, binary) => binary && args[1].endsWith('/releases/assets/' + signature.id)
    ? Buffer.alloc(signature.size) : fixture.transport(args, binary);
  assert.throws(() => read('tauri', {}, tampered), /asset bytes differ from the verified seal/);
  fixture.state.product.draft = true;
  assert.throws(() => read('tauri'), /release identity changed/);
  assert.deepEqual(fixture.state.mutations, mutations);
});

test('Native publisher resumes a single interrupted zsync move before activating the separate manifest', () => {
  const stop = 'rename:DezirClip-MyGo-preview-amd64.AppImage.zsync';
  const f = sealFixture({ dmg: true, channel: 'published', stopAfter: stop }, '0.4.0-rc.1');
  const original = structuredClone(f.state.channel.assets);
  assert.equal(f.state.product.assets.length, 32);
  const seal = f.attach();
  f.sealSucceeded();
  assert.throws(() => f.publish('publish-dual', seal), /Synthetic publisher interruption/);
  f.state.interrupted = false;
  assert.equal(f.active('native-preview.json'), null);
  Object.assign(f.publisher, { status: 'completed', conclusion: 'failure' });
  Object.assign(f.state.run, { status: 'completed', conclusion: 'failure' });
  assert.equal(f.publish('sync-dual-channel', seal).channel, 'native-preview');
  const current = f.active('native-preview.json');
  assert.deepEqual(current.platforms, {});
  assert.equal(Object.keys(current.mygo_platforms).length, 6);
  assert.equal(current.version, '0.4.0-rc.1');
  assert.deepEqual(f.state.channel.assets.slice(0, 2), original);
  for (const arch of ['amd64', 'aarch64']) {
    const alias = 'DezirClip-MyGo-preview-' + arch + '.AppImage.zsync';
    assert.equal(f.state.channel.assets.find(a => a.name === alias).digest,
      f.state.product.assets.find(a => a.name === alias.replace('-preview-', '_0.4.0-rc.1_')).digest);
  }
  const ops = f.state.mutations.length;
  assert.equal(f.publish('sync-dual-channel', seal).status, 'already_synchronized');
  assert.equal(f.state.mutations.length, ops);
});

test('Windows ARM64 replay selects the predecessor from the verified release tag', () => {
  for (const [version, previous] of [['0.3.3', 'v0.2.0'], ['0.4.0-rc.1', 'v0.3.3']]) {
    const f = sealFixture({ dmg: true, channel: 'published' }, version);
    const seal = f.attach();
    f.sealSucceeded();
    f.publish('publish-dual', seal);
    Object.assign(f.state.run, { status: 'completed', conclusion: 'success' });
    Object.assign(f.publisher, { status: 'completed', conclusion: 'success' });
    const receipt = f.verifyPublished(seal);
    const publishedReplay = { tag: receipt.tag, originalRun: String(receipt.run_id),
      originalAttempt: String(receipt.run_attempt), receipt };
    const mutations = [...f.state.mutations];
    // Only the candidate and channel exist. The missing signed predecessor
    // must be requested by its exact tag before any file is staged.
    assert.throws(() => stageWindowsCandidate({ replay: true, target: 'windows-aarch64',
      publishedReplay, variant: 'mygo', publicKey: f.config.plugins.updater.pubkey }, f.transport),
    { message: 'Missing or ambiguous GitHub release: ' + previous });
    assert.deepEqual(f.state.mutations, mutations);
  }
});

test('Native releases require the last shared release as the installed upgrade baseline', () => {
  for (const change of [
    f => { f.readbacks.windows[0].previous.tag = 'v0.2.0'; },
    f => { f.readbacks.linux[0].package_transactions[0].previous.source_revision = 'a'.repeat(40); },
    f => { f.readbacks.linux[1].package_transactions[0].previous.tag = 'v0.3.2'; },
  ]) {
    const f = sealFixture({ dmg: true, channel: 'published' }, '0.4.0-rc.1');
    change(f);
    assert.throws(() => f.attach(), /Windows|Linux/);
    assert.deepEqual(f.state.mutations, []);
  }
});

test('Native inventory rejects missing formats and any retired desktop assets', () => {
  for (const missing of ['amd64.AppImage.zsync', 'aarch64.dmg', 'x64-MyGo-setup.exe', 'arm64.deb', 'x86_64.rpm', 'x86_64.pkg.tar.zst']) {
    const f = sealFixture({ dmg: true, channel: 'published' }, '0.4.0-rc.1');
    f.state.product.assets = f.state.product.assets.filter(a => !a.name.endsWith(missing));
    assert.throws(() => f.attach());
  }
  const f = sealFixture({ dmg: true, channel: 'published' }, '0.4.0-rc.1');
  f.state.product.assets.push({ ...f.state.product.assets[0], id: 10000, name: 'DezirClip_0.4.0-rc.1_x64-setup.exe' });
  assert.throws(() => f.attach());
});

test('a successful seal permits publisher-only cancellation recovery', () => {
  const fixture = sealFixture();
  const original = fixture.attach();
  fixture.sealSucceeded();
  Object.assign(fixture.publisher, { status: 'completed', conclusion: 'cancelled' });
  Object.assign(fixture.state.run, { status: 'completed', conclusion: 'cancelled' });
  fixture.state.latestRun = { ...fixture.state.run, run_attempt: 2, conclusion: 'failure' };
  assert.equal(fixture.recoveryId(), 1788);
  assert.deepEqual(fixture.recoveryPlan('resume-dual-draft'), { original_receipt_id: 1788, recovery_expires_at: recoveryExpiry, evidence_count: 16 });
  assert.throws(() => fixture.publish('resume-dual-draft'), /original frozen candidate receipt/);
  assert.throws(() => fixture.publish('resume-dual-draft', { ...original, id: original.id + 1 }), /seal job outputs/);
  assert.equal(fixture.publish('resume-dual-draft', original).sealed_candidate.id, original.id);
  assert.equal(fixture.recoveryPlan('sync-dual-channel').original_receipt_id, 1788);
  assert.throws(() => fixture.recoveryPlan('resume-dual-draft'), /requires an unpublished release/);
  assert.equal(fixture.publish('sync-dual-channel', original).sealed_candidate.id, original.id);
});

test('an interrupted sealing process leaves the original bytes recoverable but grants no publication authority', () => {
  const fixture = sealFixture({ stopAfter: 'upload:candidate' });
  assert.throws(() => fixture.attach(), /Synthetic publisher interruption/);
  fixture.state.interrupted = false;
  const saved = fixture.state.product.assets.at(-1).id;
  assert.throws(() => fixture.publish('publish-dual'), /gates/);
  const checked = fixture.attach();
  assert.equal(checked.id, saved);
  assert.deepEqual(fixture.state.mutations, ['upload:candidate']);
  fixture.sealSucceeded();
  assert.equal(fixture.publish('publish-dual', checked).sealed_candidate.id, saved);
});

test('a cancelled seal can publish only through a new successful review of the original attachment', () => {
  const fixture = sealFixture({ stopAfter: 'upload:candidate' });
  assert.throws(() => fixture.attach(), /Synthetic publisher interruption/);
  fixture.state.interrupted = false;
  const saved = fixture.state.product.assets.at(-1);
  fixture.cancelSeal();
  assert.throws(() => fixture.recoveryId(), /gates/);
  assert.throws(() => fixture.publish('resume-dual-draft'), /gates/);
  assert.deepEqual(fixture.recoveryPlan(), { release_id: '10', report_ids: fixture.reportIds.join(','),
    recovery_expires_at: recoveryExpiry, evidence_count: 15 });
  const approval = fixture.reviewSeal();
  assert.deepEqual(fixture.reviewSeal(), approval);
  assert.equal(approval.id, saved.id);
  assert.equal(`sha256:${approval.sha256}`, saved.digest);
  assert.equal(approval.original_seal_job_id, fixture.seal.id);
  assert.equal(fixture.state.product.draft, true);
  assert.deepEqual(fixture.state.mutations, ['upload:candidate']);
  const review = fixture.reviewIdentity(approval);
  const result = fixture.publish('resume-dual-draft', undefined, undefined, review);
  assert.equal(result.status, 'synchronized');
  assert.equal(result.sealed_candidate.id, saved.id);
  assert.equal(result.seal_review.run_id, fixture.reviewRun.id);
  assert.equal(result.seal_review.producer_job_id, fixture.reviewJob.id);
  assert.equal(result.seal_review.artifact_id, fixture.reviewArtifact.id);
  const mutations = fixture.state.mutations.slice();
  const repeat = fixture.publish('sync-dual-channel', undefined, undefined, fixture.reviewIdentity(fixture.reviewSeal()));
  assert.equal(repeat.status, 'already_synchronized');
  assert.deepEqual(fixture.state.mutations, mutations);
  assert.equal(fixture.state.product.assets.length, 41);
});

function skipOriginalSeal(fixture) {
  Object.assign(fixture.state.run, { status: 'completed', conclusion: 'success' });
  Object.assign(fixture.seal, { status: 'completed', conclusion: 'skipped',
    started_at: null, completed_at: '2026-10-21T01:10:00Z' });
  Object.assign(fixture.publisher, { status: 'completed', conclusion: 'skipped' });
  Object.assign(fixture.reviewJob, { status: 'in_progress', conclusion: null, completed_at: null });
  fixture.state.candidateUploadAt = '2026-10-21T03:03:00Z';
}

test('an unsuccessful seal step can be independently reviewed after it uploaded the original attachment', () => {
  const fixture = sealFixture({ stopAfter: 'upload:candidate' });
  assert.throws(() => fixture.attach(), /Synthetic publisher interruption/);
  fixture.state.interrupted = false;
  const saved = fixture.state.product.assets.at(-1);
  fixture.cancelSeal();
  fixture.state.run.conclusion = fixture.seal.conclusion = 'failure';
  assert.throws(() => fixture.publish('resume-dual-draft'), /gates/);
  assert.deepEqual(fixture.recoveryPlan('resume-dual-draft'), { release_id: '10', report_ids: fixture.reportIds.join(','),
    recovery_expires_at: recoveryExpiry, evidence_count: 15 });
  const approval = fixture.reviewSeal();
  assert.equal(approval.id, saved.id);
  assert.equal('sha256:' + approval.sha256, saved.digest);
  assert.deepEqual(fixture.state.mutations, ['upload:candidate']);
  const result = fixture.publish('resume-dual-draft', undefined, undefined, fixture.reviewIdentity(approval));
  assert.equal(result.status, 'synchronized');
  assert.equal(result.sealed_candidate.id, saved.id);
  assert.equal(fixture.state.mutations.filter(mutation => mutation === 'upload:candidate').length, 1);
});

test('a seal step failure grants no authority to review missing bytes or failed original jobs', () => {
  const fixture = sealFixture();
  fixture.cancelSeal();
  fixture.state.run.conclusion = fixture.seal.conclusion = 'failure';
  assert.throws(() => fixture.reviewSeal(), /missing frozen candidate/);
  const prerequisite = fixture.state.jobs.find(job => job.name === 'Source acceptance / Bind candidate source');
  prerequisite.conclusion = 'failure';
  assert.throws(() => fixture.recoveryPlan('resume-dual-draft'), /gates/);
  assert.throws(() => fixture.reviewSeal(), /gates/);
  prerequisite.conclusion = 'success';
  fixture.publisher.conclusion = 'failure';
  assert.throws(() => fixture.recoveryPlan('resume-dual-draft'), /gates/);
  assert.deepEqual(fixture.state.mutations, []);
});

test('an independent job can seal an eligible draft when GitHub skipped both publication jobs', () => {
  const fixture = sealFixture({ loseResponseAfter: 'upload:candidate' });
  skipOriginalSeal(fixture);
  assert.throws(() => fixture.publish('resume-dual-draft'), /gates/);
  assert.deepEqual(fixture.recoveryPlan(), { release_id: '10', report_ids: fixture.reportIds.join(','),
    recovery_expires_at: recoveryExpiry, evidence_count: 15 });
  const approval = fixture.reviewSeal();
  assert.deepEqual(fixture.reviewSeal(), approval);
  assert.deepEqual(fixture.state.mutations, ['upload:candidate']);
  const review = fixture.reviewIdentity(approval);
  assert.throws(() => fixture.publish('resume-dual-draft', undefined, undefined, review), /successful producer job/);
  Object.assign(fixture.reviewJob, { status: 'completed', conclusion: 'success', completed_at: '2026-10-21T03:06:00Z' });
  const result = fixture.publish('resume-dual-draft', undefined, undefined, review);
  assert.equal(result.status, 'synchronized');
  assert.equal(result.sealed_candidate.id, approval.id);
  assert.equal(result.seal_review.producer_job_id, fixture.reviewJob.id);
  assert.equal(fixture.state.product.assets.length, 41);
});

test('a skipped seal cannot substitute for any missing original validation', () => {
  const fixture = sealFixture();
  skipOriginalSeal(fixture);
  fixture.state.jobs.find(job => job.name === 'Source acceptance / Bind candidate source').conclusion = 'skipped';
  assert.throws(() => fixture.recoveryPlan(), /gates/);
  assert.throws(() => fixture.reviewSeal(), /gates/);
  assert.deepEqual(fixture.state.mutations, []);
});

test('a published-channel request cannot send an unpublished release to seal review', () => {
  const fixture = sealFixture();
  skipOriginalSeal(fixture);
  assert.throws(() => fixture.recoveryPlan('sync-dual-channel'), /requires a public release/);
  assert.equal(fixture.recoveryPlan('resume-dual-draft').report_ids, fixture.reportIds.join(','));
  assert.deepEqual(fixture.state.mutations, []);
});

test('recovery uses the earliest expiry of the original archives, reports and receipt', () => {
  const fixture = sealFixture();
  const frozen = fixture.attach();
  fixture.sealSucceeded();
  Object.assign(fixture.state.run, { status: 'completed', conclusion: 'cancelled' });
  Object.assign(fixture.publisher, { status: 'completed', conclusion: 'cancelled' });
  const archive = fixture.state.artifacts.find(artifact => artifact.name === 'release-cli-1-linux-x86_64');
  const receipt = fixture.state.artifacts.find(artifact => artifact.id === 1788);
  archive.expires_at = '2098-12-26T00:00:00Z';
  assert.equal(fixture.recoveryPlan().recovery_expires_at, '2098-12-26T00:00:00.000Z');
  receipt.expires_at = '2098-12-25T00:00:00Z';
  assert.equal(fixture.recoveryPlan().recovery_expires_at, '2098-12-25T00:00:00.000Z');
  assert.deepEqual(fixture.state.mutations, ['upload:candidate']);
  const result = fixture.publish('resume-dual-draft', frozen);
  assert.equal(result.sealed_candidate.id, frozen.id);
  assert.equal(result.sealed_candidate.sha256, frozen.sha256);
});

for (const [name, change, error] of [
  ['only a replacement report from a later attempt', report => { report.name = 'windows-candidate-tauri-2'; }, /does not identify the candidate/],
  ['an expired report', report => { report.expired = true; }, /Producer artifact expired/],
  ['a passed expiry date even if the expired flag is stale', report => { report.expires_at = '2026-10-23T00:00:00Z'; }, /Producer artifact expired/],
  ['an invalid expiry date', report => { report.expires_at = null; }, /Invalid artifact expiration/],
  ['an artifact outside its own successful job', report => { report.created_at = '2026-10-21T01:15:00Z'; }, /outside its successful producer job/],
]) {
  test(`recovery refuses ${name} before downloading the seal receipt`, t => {
    t.mock.method(Date, 'now', () => Date.parse('2026-10-24T00:00:00Z'));
    const fixture = sealFixture();
    fixture.attach();
    fixture.sealSucceeded();
    Object.assign(fixture.state.run, { status: 'completed', conclusion: 'cancelled' });
    Object.assign(fixture.publisher, { status: 'completed', conclusion: 'cancelled' });
    change(fixture.state.artifacts.find(artifact => artifact.name === 'windows-candidate-tauri-1'));
    assert.throws(() => fixture.recoveryPlan(), error);
    assert.deepEqual(fixture.state.mutations, ['upload:candidate']);
  });
}

test('a valid review can recover a seal cancelled before a publisher job was scheduled', () => {
  const fixture = sealFixture();
  const original = fixture.attach();
  fixture.cancelSeal();
  fixture.state.jobs = fixture.state.jobs.filter(job => job !== fixture.publisher);
  const review = fixture.reviewIdentity(fixture.reviewSeal());
  assert.equal(fixture.publish('resume-dual-draft', undefined, undefined, review).sealed_candidate.id, original.id);
});

for (const [name, change, error] of [
  ['missing frozen attachment', fixture => fixture.state.product.assets.pop(), /missing frozen/],
  ['changed frozen attachment', fixture => { fixture.state.product.assets.at(-1).digest = 'sha256:' + 'f'.repeat(64); }, /content, asset identity/],
  ['attachment uploaded after cancellation', fixture => { fixture.state.product.assets.at(-1).updated_at = '2026-10-21T03:03:00Z'; }, /seal time/],
  ['missing cancellation time', fixture => { fixture.seal.completed_at = null; }, /bounded original job/],
  ['failed original gate', fixture => {
    fixture.state.jobs.find(job => job.name === 'Verify final Windows installer (tauri)').conclusion = 'cancelled';
  }, /gates/],
  ['changed producer artifact', fixture => { fixture.state.artifacts[0].id = 9999; }, /Linux runtime report does not identify/],
  ['missing validation report', fixture => { fixture.readbacks.linux.pop(); }, /Linux/],
  ['different release ID', fixture => { fixture.readbacks.releaseId = '23'; }, /different draft release/],
  ['changed release notes', fixture => { fixture.state.product.body = 'Different notes'; }, /Frozen candidate/],
]) {
  test('independent review refuses ' + name, () => {
    const fixture = sealFixture();
    fixture.attach();
    fixture.cancelSeal();
    change(fixture);
    assert.throws(() => fixture.reviewSeal(), error);
    assert.deepEqual(fixture.state.mutations, ['upload:candidate']);
    assert.equal(fixture.state.product.draft, true);
  });
}

for (const [name, change, error] of [
  ['a review job that failed', fixture => { fixture.reviewJob.conclusion = 'failure'; }, /successful producer job/],
  ['review from the wrong branch', fixture => { fixture.reviewRun.head_branch = 'unreviewed'; }, /current recovery workflow/],
  ['review from the wrong attempt', fixture => { fixture.reviewRun.run_attempt = 2; }, /current recovery workflow/],
  ['a review started before cancellation', fixture => { fixture.reviewJob.started_at = '2026-10-21T01:09:59Z'; }, /did not start after/],
  ['review artifact outside the successful job', fixture => { fixture.reviewArtifact.created_at = '2026-10-21T03:10:00Z'; }, /successful producer job/],
  ['wrong review artifact ID', (_, review) => { review.artifactId++; }, /review receipt/],
  ['a receipt for a different cancelled job', (_, review) => { review.receipt.original_seal_job_id++; }, /review receipt/],
  ['a receipt for a replaced candidate attachment', (_, review) => { review.receipt.id++; }, /review receipt/],
]) {
  test('interrupted seal publication rejects ' + name, () => {
    const fixture = sealFixture();
    fixture.attach();
    fixture.cancelSeal();
    const review = fixture.reviewIdentity(fixture.reviewSeal());
    change(fixture, review);
    assert.throws(() => fixture.publish('resume-dual-draft', undefined, undefined, review), error);
    assert.deepEqual(fixture.state.mutations, ['upload:candidate']);
    assert.equal(fixture.state.product.draft, true);
  });
}

for (const [name, change] of [
  ['bad source receipt', fixture => { fixture.readbacks.source.source_revision = 'f'.repeat(40); }],
  ['missing report', fixture => { fixture.state.artifacts = fixture.state.artifacts.filter(artifact => artifact.id !== fixture.reportIds[0]); }],
  ['wrong Windows producer', fixture => fixture.readbacks.windows.forEach(report => { report.producer_artifact_id = '1'; })],
  ['late producer artifact', fixture => { fixture.state.artifacts[0].created_at = '2026-10-21T01:15:00Z'; }],
  ['late standalone product', fixture => {
    fixture.state.jobs.find(job => job.name === 'Upload verified desktop assets').completed_at = '2026-10-21T01:20:00Z';
    fixture.state.product.assets.find(asset => asset.name.startsWith('dzc-')).updated_at = '2026-10-21T01:05:00Z';
  }],
  ['unverified native package', fixture => {
    fixture.state.jobs.find(job => job.name === 'Verify final Windows installer (tauri)').conclusion = 'failure';
  }],
]) {
  test('seal refuses ' + name, () => {
    const fixture = sealFixture();
    change(fixture);
    assert.throws(() => fixture.attach());
    assert.deepEqual(fixture.state.mutations, []);
  });
}

for (const [name, change] of [
  ['missing evidence', fixture => { fixture.state.product.assets.pop(); }],
  ['conflicting evidence bytes', fixture => {
    fixture.state.product.assets.at(-1).digest = 'sha256:' + 'f'.repeat(64);
  }],
  ['unknown extra attachment', fixture => {
    fixture.state.product.assets.push({ ...fixture.state.product.assets[0], id: 2222, name: 'other.json' });
  }],
  ['evidence moved after the seal', fixture => {
    fixture.state.product.assets.at(-1).updated_at = '2026-10-21T01:11:00Z';
  }],
  ['producer replaced after seal', fixture => { fixture.state.artifacts[0].id = 9999; }],
  ['cancelled seal', fixture => { fixture.seal.conclusion = 'cancelled'; }],
]) {
  test('publication refuses ' + name, () => {
    const fixture = sealFixture();
    fixture.attach();
    fixture.sealSucceeded();
    change(fixture);
    assert.throws(() => fixture.publish('publish-dual'));
    assert.deepEqual(fixture.state.mutations, ['upload:candidate']);
  });
}

test('desktop download resolves only unique artifacts from the exact candidate attempt', () => {
  const candidate = { source: 'a'.repeat(40), runId: '7001', attempt: '2' };
  const artifacts = desktopReleaseTargets.map((target, index) => ({
    id: 900 + index, name: `release-desktop-${target}-2`, expired: false,
    workflow_run: { id: 7001, head_sha: candidate.source, repository_id: 9, head_repository_id: 9 },
    digest: 'sha256:' + 'b'.repeat(64),
  }));
  const transport = entries => args => {
    if (args[1] === `repos/${repository}/actions/runs/7001/attempts/2/jobs?per_page=100`) {
      const names = [...desktopReleaseTargets.flatMap(target => [
        `Dual desktop release (${target})`, `Build compatible standalone CLI / Standalone (${target})`,
      ]), 'MyGo macOS / Universal app'];
      const jobs = names.map((name, index) => ({ name, id: 10 + index, run_id: 7001, run_attempt: 2,
        head_sha: candidate.source, status: 'completed', conclusion: 'success' }));
      return JSON.stringify([{ jobs, total_count: jobs.length }]);
    }
    assert.deepEqual(args, ['api', `repos/${repository}/actions/runs/7001/artifacts?per_page=100`, '--paginate', '--slurp']);
    return JSON.stringify([{ artifacts: entries.slice(0, 2) }, { artifacts: entries.slice(2) }]);
  };
  const [first, ...remaining] = artifacts;
  const ids = desktopArtifactIds(candidate, transport([
    { ...first, id: 42, name: first.name.replace(/-2$/, '-1') }, ...artifacts,
  ]));
  assert.deepEqual(ids, artifacts.map(artifact => artifact.id));
  const mac = { ...first, id: 905, name: 'release-desktop-darwin-universal-2' };
  assert.deepEqual(expectedDesktopCandidateFiles('v1.2.3', 'darwin-universal'), ['DezirClip-MyGo_1.2.3_universal.app.zip']);
  assert.throws(() => desktopArtifactIds({ ...candidate, mac: true }, transport(artifacts)), /missing/);
  assert.deepEqual(desktopArtifactIds({ ...candidate, mac: true }, transport([...artifacts, mac])), [...ids, mac.id]);
  const standalone = artifacts.map((artifact, index) => ({ ...artifact, name: `release-cli-2-${desktopReleaseTargets[index]}` }));
  assert.deepEqual(standaloneArtifactIds(candidate, transport(standalone)), ids);
  assert.throws(() => standaloneArtifactIds(candidate, transport(artifacts)), /missing/);
  assert.throws(() => desktopArtifactIds(candidate, transport(remaining)), /missing/);
  assert.throws(() => desktopArtifactIds(candidate, transport([...artifacts, first])), /does not identify/);
  assert.throws(() => desktopArtifactIds(candidate, transport([{ ...first, id: remaining[0].id }, ...remaining])), /not unique/);
  assert.throws(() => desktopArtifactIds(candidate, transport([{ ...first, expired: true }, ...remaining])), /Producer artifact expired/);
  for (const other of [
    { digest: null },
    { workflow_run: { ...first.workflow_run, head_sha: 'c'.repeat(40) } },
    { workflow_run: { ...first.workflow_run, id: 7002 } },
    { workflow_run: { ...first.workflow_run, head_repository_id: 11 } },
  ]) {
    assert.throws(() => desktopArtifactIds(candidate, transport([{ ...first, ...other }, ...remaining])), /does not identify/);
  }
});

test('native rehearsal binds only a successful manual run, verified jobs and same-attempt artifact IDs', () => {
  const source = 'a'.repeat(40);
  const branch = 'candidate';
  const run = { id: 7001, workflow_id: 10, path: '.github/workflows/release.yml', run_attempt: 1,
    event: 'workflow_dispatch', head_branch: branch, head_sha: source, status: 'completed', conclusion: 'success',
    repository: { full_name: repository }, head_repository: { full_name: repository } };
  const names = ['Verify rehearsed release archives',
    ...desktopReleaseTargets.flatMap(target => [
      `Dual desktop release (${target})`, `Build compatible standalone CLI / Standalone (${target})`,
    ])];
  const jobs = names.map((name, index) => ({ id: index + 1, name, run_id: 7001, run_attempt: 1,
    head_sha: source, status: 'completed', conclusion: 'success' }));
  const artifacts = [...desktopReleaseTargets.map(target => `desktop-rehearsal-${target}-1`), 'release-build-rehearsal-1']
    .map((name, index) => ({ id: index + 100, name, digest: 'sha256:' + 'b'.repeat(64), expired: false,
      workflow_run: { id: 7001, head_sha: source, repository_id: 14, head_repository_id: 14 } }));
  function transport({ original = run, latest = run, actualJobs = jobs, actualArtifacts = artifacts } = {}) {
    return args => {
      const route = args[1].replace(`repos/${repository}/`, '');
      if (route === 'actions/workflows/release.yml') return JSON.stringify({ id: 10, path: run.path, state: 'active' });
      if (route === 'actions/runs/7001/attempts/1') return JSON.stringify(original);
      if (route === 'actions/runs/7001') return JSON.stringify(latest);
      if (route.startsWith('actions/runs/7001/attempts/1/jobs?')) {
        return JSON.stringify([{ total_count: actualJobs.length, jobs: actualJobs }]);
      }
      if (route.startsWith('actions/runs/7001/artifacts?')) return JSON.stringify([{ artifacts: actualArtifacts }]);
      assert.fail(`Unexpected rehearsal API route: ${route}`);
    };
  }
  const plan = rehearsalRuntimePlan('7001', '1', branch, transport());
  assert.equal(plan.source_revision, source);
  assert.equal(plan.receipt, 104);
  assert.deepEqual(plan.producers, Object.fromEntries(desktopReleaseTargets.map((target, index) => [target, index + 100])));
  assert.throws(() => rehearsalRuntimePlan('7001', '1', 'other-branch', transport()), /original successful/);
  assert.throws(() => rehearsalRuntimePlan('7001', '1', branch, transport({
    original: { ...run, event: 'push' },
  })), /original successful/);
  assert.throws(() => rehearsalRuntimePlan('7001', '1', branch, transport({
    latest: { ...run, run_attempt: 2 },
  })), /original successful/);
  assert.throws(() => rehearsalRuntimePlan('7001', '1', branch, transport({
    actualJobs: jobs.slice(1),
  })), /successful rehearsal jobs/);
  assert.throws(() => rehearsalRuntimePlan('7001', '1', branch, transport({
    actualArtifacts: artifacts.slice(0, -1),
  })), /does not identify the candidate/);
});

test('isolated CLI sources cover the files embedded by Rust crates, including test fixtures', () => {
  const root = fileURLToPath(new URL('../../', import.meta.url));
  const manifest = 'crates/dzc-protocol/standalone-inputs.txt';
  const inputs = readFileSync(join(root, manifest), 'utf8').trimEnd().split('\n');
  const tracked = new Set(execFileSync('git', ['ls-files', '-z'], { cwd: root, encoding: 'utf8' }).split('\0'));
  const staged = name => inputs.some(entry => name === entry || name.startsWith(entry + '/'));
  const required = new Set([manifest, 'Cargo.toml', 'Cargo.lock', 'packaging/icons/icon.ico']);
  for (const name of tracked) {
    if (!name.startsWith('crates/') || !name.endsWith('.rs')) continue;
    const source = readFileSync(join(root, name), 'utf8');
    for (const [, path] of source.matchAll(/\binclude(?:_str|_bytes)?!\s*\(\s*"([^"]+)"/g)) {
      required.add(posix.join(posix.dirname(name), path));
    }
  }
  for (const name of required) {
    assert.ok(tracked.has(name), 'Untracked standalone input: ' + name);
    assert.ok(staged(name), 'Add the missing standalone input to ' + manifest + ': ' + name);
  }
});

test('standalone attachment requires the exact archives and matching checksums', t => {
  const directory = mkdtempSync(join(tmpdir(), 'dezirclip-cli-assets-'));
  t.after(() => rmSync(directory, { recursive: true, force: true }));
  const tag = 'v0.2.0-beta.4';
  const names = desktopReleaseTargets.map(target =>
    `dzc-0.2.0-beta.4-${target}.${target.startsWith('windows-') ? 'zip' : 'tar.gz'}`);
  for (const name of names) {
    const bytes = Buffer.from(name);
    const sha = createHash('sha256').update(bytes).digest('hex');
    writeFileSync(join(directory, name), bytes);
    const newline = name.endsWith('.zip') ? '\r\n' : '\n';
    writeFileSync(join(directory, `${name}.sha256`), `${sha}  ${name}${newline}`);
  }
  assert.deepEqual(readStandaloneCandidates(tag, directory).map(asset => asset.name),
    names.flatMap(name => [name, `${name}.sha256`]));
  writeFileSync(join(directory, names[0]), 'wrong payload');
  assert.throws(() => readStandaloneCandidates(tag, directory), /archive digest differs/);
  writeFileSync(join(directory, 'extra.txt'), 'untracked');
  assert.throws(() => readStandaloneCandidates(tag, directory), /inventory differs/);
});

test('upload reads the selected build receipts from mixed attempts and refuses a relabelled DMG', async t => {
  const f = selectiveFixture();
  const root = mkdtempSync(join(tmpdir(), 'dezirclip-retry-'));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const directory = join(root, 'artifacts');
  mkdirSync(directory);
  const candidate = { tag: f.tag, source: f.source, runId: '7001', attempt: '2', directory, releaseId: '10', mac: 'dmg' };
  for (const target of [...desktopReleaseTargets, 'darwin-x86_64', 'darwin-aarch64']) {
    const attempt = target === 'darwin-aarch64' ? '2' : '1';
    const files = expectedDesktopCandidateFiles(f.tag, target).map(name => {
      const file = join(root, name);
      writeFileSync(file, name);
      return file;
    });
    stageDesktopCandidate({ ...candidate, target, files, attempt,
      destination: join(directory, `release-desktop-${target}-${attempt}`) });
  }
  const inspected = new Error('Stop before upload');
  await assert.rejects(attachDesktopCandidates(candidate, f.transport, files => {
    assert.equal(files.length, 40);
    assert.equal(files.filter(file => file.name.endsWith('.dmg')).length, 2);
    throw inspected;
  }), error => error === inspected);
  const receipt = join(directory, 'release-desktop-darwin-x86_64-1', 'desktop-build.json');
  writeFileSync(receipt, JSON.stringify({ ...JSON.parse(readFileSync(receipt)), run_attempt: '2' }));
  await assert.rejects(attachDesktopCandidates(candidate, f.transport), /wrong provenance: darwin-x86_64/);
  assert.deepEqual(f.state.mutations, []);
});

test('the desktop consumer attaches verified producer bytes to the fixed draft and resumes matching bytes', async t => {
  const root = mkdtempSync(join(tmpdir(), 'dezirclip-desktop-assets-'));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const directory = join(root, 'artifacts');
  mkdirSync(directory);
  const candidate = { tag: 'v0.2.0-beta.4', source: 'a'.repeat(40), runId: '7001', attempt: '1', directory, releaseId: '10' };
  for (const target of desktopReleaseTargets) {
    const files = expectedDesktopCandidateFiles(candidate.tag, target).map(name => {
      const file = join(root, name);
      writeFileSync(file, `synthetic release byte stream for ${name}`);
      return file;
    });
    stageDesktopCandidate({ ...candidate, target, files, destination: join(directory, `release-desktop-${target}-1`) });
  }
  const assets = [];
  const bodies = new Map();
  let uploads = 0;
  const draft = { id: 10, tag_name: candidate.tag, draft: true };
  const fakeTransport = args => {
    const endpoint = args[1].replace(`repos/${repository}/`, '');
    if (args[0] === 'api') {
      if (endpoint === 'releases?per_page=100') return JSON.stringify([[draft]]);
      if (endpoint === 'releases/10') return JSON.stringify(draft);
      if (endpoint === 'releases/10/assets?per_page=100') return JSON.stringify([assets]);
      if (endpoint === `git/ref/tags/${candidate.tag}`) return JSON.stringify({ object: { type: 'commit', sha: candidate.source } });
      const match = /^releases\/assets\/(\d+)$/.exec(endpoint);
      assert(match, `Unexpected fixture endpoint: ${endpoint}`);
      return bodies.get(Number(match[1]));
    }
    assert.deepEqual(args.slice(0, 5), ['release', 'upload', candidate.tag, '--repo', repository]);
    uploads++;
    for (const file of args.slice(5)) {
      const body = readFileSync(file);
      const id = assets.length + 1;
      assets.push({ id, name: basename(file), state: 'uploaded', size: body.length,
        digest: 'sha256:' + createHash('sha256').update(body).digest('hex') });
      bodies.set(id, body);
    }
    return '';
  };
  await assert.rejects(() => attachDesktopCandidates({ ...candidate, releaseId: '11' }, fakeTransport), /original draft/);
  await assert.rejects(() => attachDesktopCandidates(candidate,
    () => assert.fail('package inspection must precede remote calls'),
    () => { throw new Error('package inspection failed'); }), /package inspection failed/);
  assert.equal(uploads, 0);
  const uploaded = await attachDesktopCandidates(candidate, fakeTransport);
  assert.equal(uploaded.length, 32);
  assert.equal(uploads, 1);
  assert.deepEqual(await attachDesktopCandidates(candidate, fakeTransport), uploaded);
  assert.equal(uploads, 1);
  const original = bodies.get(1);
  bodies.set(1, Buffer.from('different bytes despite stale metadata'));
  await assert.rejects(() => attachDesktopCandidates(candidate, fakeTransport), /Uploaded product bytes differ/);
  bodies.set(1, original);
  const windows = 'windows-x86_64';
  const path = join(directory, `release-desktop-${windows}-1`, expectedDesktopCandidateFiles(candidate.tag, windows)[0]);
  writeFileSync(path, 'altered bytes');
  await assert.rejects(() => attachDesktopCandidates(candidate, () => assert.fail('local digest mismatch must precede remote calls')), /digest differs/);
  assert.equal(uploads, 1);
});

test('disposable signatures cannot cross into the production artifact route', async t => {
  const root = mkdtempSync(join(tmpdir(), 'dezirclip-desktop-rehearsal-'));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const directory = join(root, 'artifacts');
  mkdirSync(directory);
  const candidate = { tag: 'v0.2.0', source: 'a'.repeat(40), runId: '7001', attempt: '1', directory };
  for (const target of desktopReleaseTargets) {
    const files = expectedDesktopCandidateFiles(candidate.tag, target).map(name => {
      const file = join(root, name);
      writeFileSync(file, `synthetic rehearsal bytes for ${name}`);
      return file;
    });
    stageDesktopCandidate({ ...candidate, target, files, rehearsalPublicKey: publicKey,
      destination: join(directory, `desktop-rehearsal-${target}-1`) });
  }
  const files = readDesktopCandidates({ ...candidate, rehearsal: true });
  assert.equal(files.length, 32);
  assert(files.every(file => file.rehearsalPublicKey === publicKey));
  await assert.rejects(() => attachDesktopCandidates({ ...candidate, rehearsal: true },
    () => assert.fail('rehearsal must never call release APIs')), /cannot be attached/);
  assert.throws(() => readDesktopCandidates(candidate), /producer artifacts/);
  for (const target of desktopReleaseTargets) {
    renameSync(join(directory, `desktop-rehearsal-${target}-1`), join(directory, `release-desktop-${target}-1`));
  }
  assert.throws(() => readDesktopCandidates(candidate), /wrong signing purpose/);
});

test('asset readback checks streamed size and hash with at most four active downloads', async () => {
  const bytes = Buffer.from('verified release bytes');
  const sha256 = createHash('sha256').update(bytes).digest('hex');
  const assets = Array.from({ length: 9 }, (_, i) => ({ id: i + 1, name: `archive-${i + 1}`, size: bytes.length, sha256 }));
  const completed = [];
  let active = 0, peak = 0;
  await verifyReleaseAssetDownloads(assets, async function* (asset) {
    peak = Math.max(peak, ++active);
    await nextTurn();
    yield bytes.subarray(0, 4);
    await nextTurn();
    yield bytes.subarray(4);
    active--;
    completed.push(asset.id);
  });
  assert.equal(peak, 4);
  assert.equal(active, 0);
  assert.deepEqual(completed.sort((a, b) => a - b), assets.map(asset => asset.id));

  for (const wrong of [bytes.subarray(1), Buffer.alloc(bytes.length), Buffer.concat([bytes, Buffer.of(0)])]) {
    await assert.rejects(verifyReleaseAssetDownloads(assets.slice(0, 1), () => [wrong]), /Uploaded product bytes differ/);
  }
  await assert.rejects(verifyReleaseAssetDownloads(assets.slice(0, 1), async function* () {
    yield bytes;
    throw new Error('download exited unsuccessfully');
  }), /download exited unsuccessfully/);
});

function withSynchronization(options, body) {
  const fixture = publisherFixture({ sync: true, ...options });
  const version = options.version ?? '0.2.0-alpha.1';
  const directory = mkdtempSync(join(tmpdir(), 'dezirclip-sync-test-'));
  const file = join(directory, 'windows-upgrade.json');
  const gate = { schema_version: 1, kind: 'windows_upgrade', status: 'passed', version,
    source_revision: 'a'.repeat(40), release_id: 10, policy_sha256: 'c'.repeat(64),
    signed_assets: fixture.state.product.assets.slice(0, 8).map(({ name, id, size, updated_at, digest }) =>
      ({ name, id, size, updated_at, sha256: digest.slice(7) })),
    checks: ['LegacyToAlpha2', 'PublishedAlphaToAlpha2', 'PublishedAlpha2ToRelease'].map(name =>
      ({ name, status: 'passed', report_sha256: 'd'.repeat(64), raw_native_sha256: 'e'.repeat(64) })) };
  const invoke = (mode = 'publish-and-sync', runId = '7001', attempt = '1') => {
    writeFileSync(file, JSON.stringify(gate));
    const synchronize = mode === 'resume-verified-draft' ? resumeVerifiedDraft
      : mode === 'sync-published' ? syncPublished : publishAndSync;
    return synchronize(version, fixture.config,
      runId, attempt, file, () => {}, fixture.transport);
  };
  try { return body(fixture, gate, invoke, file); }
  finally { assert.equal(dirname(resolve(directory)), resolve(tmpdir())); rmSync(directory, { recursive: true, force: true }); }
}

test('release synchronization accepts the complete paginated gates and the unique running publisher', () => {
  withSynchronization({ running: true }, (fixture, gate, invoke) => {
    const receipt = invoke();
    assert.equal(receipt.status, 'synchronized');
    assert.equal(receipt.source_revision, 'a'.repeat(40));
    assert.equal(receipt.workflow.run_id, 7001);
    assert.equal(receipt.workflow.run_attempt, 1);
    assert.equal(receipt.signed_assets.length, 8);
    assert.equal(receipt.windows_upgrade_gate_sha256, createHash('sha256').update(JSON.stringify(gate)).digest('hex'));
    assert.equal(fixture.state.product.assets.length, 24);
    assert.equal(fixture.state.product.draft, false);
    assert.equal(fixture.state.channel.draft, false);
    assert.equal(fixture.active('preview.json').version, receipt.version);
    assert.equal(fixture.state.runReads, 2);
  });
});

for (const [label, change] of [
  ['foreign repository', fixture => { fixture.state.run.repository.full_name = 'other/repo'; }],
  ['foreign head repository', fixture => { fixture.state.run.head_repository.full_name = 'other/repo'; }],
  ['wrong workflow', fixture => { fixture.state.run.path = '.github/workflows/ci.yml'; }],
  ['wrong workflow ID', fixture => { fixture.state.run.workflow_id++; }],
  ['dispatch event', fixture => { fixture.state.run.event = 'workflow_dispatch'; }],
  ['wrong tag', fixture => { fixture.state.run.head_branch = 'master'; }],
  ['wrong source', fixture => { fixture.state.run.head_sha = 'b'.repeat(40); }],
  ['wrong attempt', fixture => { fixture.state.run.run_attempt = 2; }],
  ['wrong job source', fixture => { fixture.state.jobs[0].head_sha = 'b'.repeat(40); }],
  ['wrong job run', fixture => { fixture.state.jobs[0].run_id++; }],
  ['wrong job attempt', fixture => { fixture.state.jobs[0].run_attempt++; }],
  ['missing aggregate', fixture => { fixture.state.jobs.splice(13, 1); }],
  ['missing actual upgrade', fixture => { fixture.state.jobs.splice(19, 1); }],
  ['duplicate job ID', fixture => { fixture.state.jobs[1].id = fixture.state.jobs[0].id; }],
  ['duplicate publisher', fixture => { fixture.state.jobs.push({ ...fixture.state.jobs.at(-1), id: 9001, name: 'Verify signed artifacts and publish before public acceptance' }); }],
  ['nonpublisher running', fixture => { Object.assign(fixture.state.jobs[0], { status: 'in_progress', conclusion: null }); }],
  ['failed prerequisite', fixture => { fixture.state.jobs[0].conclusion = 'failure'; }],
  ['cancelled prerequisite', fixture => { fixture.state.jobs[0].conclusion = 'cancelled'; }],
  ['skipped prerequisite', fixture => { fixture.state.jobs[0].conclusion = 'skipped'; }],
  ['missing identity time', fixture => { delete fixture.state.jobs.find(job => job.name.includes('Release identities (')).started_at; }],
]) {
  test(`synchronization rejects ${label} without publication or channel writes`, () => {
    withSynchronization({}, (fixture, gate, invoke) => {
      change(fixture); assert.throws(() => invoke());
      assert.deepEqual(fixture.state.mutations, []);
      assert(fixture.state.calls.every(args => !args.includes('Accept: application/octet-stream')));
    });
  });
}

test('alpha.9 publishes the separate MyGo ZIP and retains the eight signed updater assets', () => {
  withSynchronization({ version: '0.2.0-alpha.9', running: true }, (fixture, gate, invoke) => {
    assert.equal(fixture.state.product.assets.length, 25);
    assert.equal(invoke().signed_assets.length, 8);
    assert.equal(fixture.state.product.draft, false);
    assert.equal(fixture.active('preview.json').version, '0.2.0-alpha.9');
  });
});

for (const issue of ['missing ZIP', 'duplicate ZIP', 'unknown ZIP', 'late ZIP', 'missing job']) {
  test(`alpha.9 blocks publication with a ${issue}`, () => {
    withSynchronization({ version: '0.2.0-alpha.9', running: true }, (fixture, gate, invoke) => {
      const { product, jobs } = fixture.state;
      const zip = product.assets.find(asset => asset.name === 'DezirClip-v0.2.0-alpha.9-windows-x64-MyGo.zip');
      assert.ok(zip);
      if (issue === 'missing ZIP') product.assets.splice(product.assets.indexOf(zip), 1);
      if (issue === 'duplicate ZIP') product.assets.push({ ...zip, id: 9999 });
      if (issue === 'unknown ZIP') zip.name = 'other.zip';
      if (issue === 'late ZIP') zip.updated_at = '2026-10-22T00:00:00Z';
      if (issue === 'missing job') jobs.splice(jobs.findIndex(job => job.name === 'Windows x64 MyGo test download'), 1);
      assert.throws(() => invoke());
      assert.deepEqual(fixture.state.mutations, []);
    });
  });
}

test('only the exact conditional backfill job may be skipped on a push release', () => {
  withSynchronization({}, (fixture, gate, invoke) => {
    fixture.state.jobs.push({ ...fixture.state.jobs[0], id: 9001,
      name: 'Synchronize an already published update channel', conclusion: 'skipped' });
    assert.equal(invoke().status, 'synchronized');
  });
});

for (const name of ['Full source acceptance / Published Windows memory comparison',
  'Full source acceptance / native-file-drag',
  'Resume verified publication or synchronize update channel']) {
  for (const conclusion of ['skipped', 'failure', 'cancelled', null]) {
    test(`optional publication job ${name} accepts only success or intentional skip: ${conclusion}`, () => {
      withSynchronization({ version: '0.2.0-alpha.10', running: true }, (fixture, gate, invoke) => {
        fixture.state.jobs.push({ ...fixture.state.jobs[0], id: 9003, name,
          status: conclusion === null ? 'in_progress' : 'completed', conclusion });
        if (conclusion === 'skipped') assert.equal(invoke().status, 'synchronized');
        else { assert.throws(() => invoke(), /gates/); assert.deepEqual(fixture.state.mutations, []); }
      });
    });
  }
}

test('an incomplete paginated job listing or drifting gate source blocks every write', () => {
  for (const options of [{ incompleteJobs: true }, { changeRunAt: 2 }]) {
    withSynchronization(options, (fixture, gate, invoke) => {
      assert.throws(() => invoke()); assert.deepEqual(fixture.state.mutations, []);
    });
  }
});

for (const conclusion of ['success', 'skipped', 'failure']) {
  test(`beta.1 recovery with a manual-only native skip still requires the full Windows gate: ${conclusion}`, () => {
    withSynchronization({ version: '0.2.0-beta.1' }, (fixture, gate, invoke) => {
      fixture.state.run.conclusion = 'failure';
      fixture.state.jobs.at(-1).conclusion = 'failure';
      fixture.state.jobs.push({ ...fixture.state.jobs[0], id: 9004,
        name: 'Full source acceptance / native-file-drag', conclusion: 'skipped' });
      fixture.state.jobs.find(job => job.name === 'Full source acceptance / Tauri backend (windows-x86_64)').conclusion = conclusion;
      const assets = structuredClone(fixture.state.product.assets);
      if (conclusion === 'success') {
        assert.equal(invoke('resume-verified-draft').status, 'synchronized');
        assert.equal(fixture.active('preview.json').version, '0.2.0-beta.1');
        assert.deepEqual(fixture.state.product.assets, assets);
      } else {
        assert.throws(() => invoke('resume-verified-draft'), /gates/);
        assert.deepEqual(fixture.state.mutations, []);
      }
    });
  });
}

test('the optional native gate exemption does not accept a skipped matrix child', () => {
  withSynchronization({ version: '0.2.0-beta.1', running: true }, (fixture, gate, invoke) => {
    fixture.state.jobs.push({ ...fixture.state.jobs[0], id: 9004,
      name: 'Full source acceptance / native-file-drag (windows-latest)', conclusion: 'skipped' });
    assert.throws(() => invoke(), /gates/);
    assert.deepEqual(fixture.state.mutations, []);
  });
});

for (const [label, change] of [
  ['missing file', fixture => { fixture.state.product.assets.pop(); }],
  ['duplicate ID', fixture => { fixture.state.product.assets[1].id = fixture.state.product.assets[0].id; }],
  ['missing digest', fixture => { delete fixture.state.product.assets[0].digest; }],
  ['not uploaded', fixture => { fixture.state.product.assets[0].state = 'new'; }],
  ['post-gate replacement', fixture => { fixture.state.product.assets[0].updated_at = '2026-10-22T00:00:00Z'; }],
  ['wrong signed digest', fixture => { fixture.state.product.assets[0].digest = 'sha256:' + '0'.repeat(64); }],
]) {
  test(`all public release files are required: ${label}`, () => {
    withSynchronization({}, (fixture, gate, invoke) => {
      change(fixture); assert.throws(() => invoke()); assert.deepEqual(fixture.state.mutations, []);
    });
  });
}

for (const [label, change] of [
  ['failed gate', gate => { gate.status = 'failed'; }],
  ['other source', gate => { gate.source_revision = 'b'.repeat(40); }],
  ['other release', gate => { gate.release_id++; }],
  ['other signed bytes', gate => { gate.signed_assets[0].sha256 = '0'.repeat(64); }],
  ['other signed ID', gate => { gate.signed_assets[0].id++; }],
  ['missing native scenario', gate => { gate.checks.pop(); }],
  ['failed native scenario', gate => { gate.checks[0].status = 'failed'; }],
  ['missing original binding', gate => { delete gate.checks[0].report_sha256; }],
  ['missing native binding', gate => { delete gate.checks[0].raw_native_sha256; }],
]) {
  test(`the original Windows gate is mandatory: ${label}`, () => {
    withSynchronization({}, (fixture, gate, invoke) => {
      change(gate); assert.throws(() => invoke()); assert.deepEqual(fixture.state.mutations, []);
    });
  });
}

test('sync-published repairs the old successful publisher without republishing the product', () => {
  withSynchronization({ published: true, channel: 'published', oldPublisher: true }, (fixture, gate, invoke) => {
    const stable = fixture.active('stable.json');
    assert.equal(invoke('sync-published').status, 'synchronized');
    assert.deepEqual(fixture.active('stable.json'), stable);
    assert(fixture.state.mutations.every(value => !value.startsWith('publish:product')));
  });
});

test('sync-published permits only the unique publisher failure in an otherwise successful completed run', () => {
  withSynchronization({ published: true, channel: 'published' }, (fixture, gate, invoke) => {
    fixture.state.run.conclusion = 'failure'; fixture.state.jobs.at(-1).conclusion = 'failure';
    assert.throws(() => invoke(), /eligible/);
    assert.deepEqual(fixture.state.mutations, []);
    assert.equal(invoke('sync-published').status, 'synchronized');
  });
  for (const options of [{}, { published: true, running: true }]) {
    withSynchronization(options, (fixture, gate, invoke) => {
      assert.throws(() => invoke('sync-published'), /public release and completed/);
      assert.deepEqual(fixture.state.mutations, []);
    });
  }
  withSynchronization({ published: true }, (fixture, gate, invoke) => {
    fixture.state.run.conclusion = 'failure'; fixture.state.jobs[0].conclusion = 'failure';
    assert.throws(() => invoke('sync-published')); assert.deepEqual(fixture.state.mutations, []);
  });
});

test('verified draft recovery retains original signed bytes and accepts only a failed publisher', () => {
  withSynchronization({ version: '0.2.0-alpha.10' }, (fixture, gate, invoke) => {
    fixture.state.run.conclusion = 'failure'; fixture.state.jobs.at(-1).conclusion = 'failure';
    const assets = structuredClone(fixture.state.product.assets);
    const result = invoke('resume-verified-draft');
    assert.equal(result.status, 'synchronized');
    assert.equal(result.workflow.conclusion, 'failure');
    assert.equal(fixture.state.product.draft, false);
    assert.deepEqual(fixture.state.product.assets, assets);
    assert.equal(fixture.active('preview.json').version, '0.2.0-alpha.10');
  });
});

for (const [label, change] of [
  ['public release', fixture => { fixture.state.product.draft = false; }],
  ['successful run', fixture => { fixture.state.run.conclusion = 'success'; fixture.state.jobs.at(-1).conclusion = 'success'; }],
  ['running publisher', fixture => {
    Object.assign(fixture.state.run, { status: 'in_progress', conclusion: null });
    Object.assign(fixture.state.jobs.at(-1), { status: 'in_progress', conclusion: null });
  }],
  ['failed source gate', fixture => { fixture.state.jobs.find(job => job.name === 'Full source acceptance / Frontend').conclusion = 'failure'; }],
  ['skipped source gate', fixture => { fixture.state.jobs.find(job => job.name === 'Full source acceptance / Frontend').conclusion = 'skipped'; }],
  ['changed source', fixture => { fixture.state.run.head_sha = 'b'.repeat(40); }],
  ['replaced asset', fixture => { fixture.state.product.assets[0].updated_at = '2026-10-22T00:00:00Z'; }],
  ['changed asset bytes', fixture => { fixture.state.product.assets[0].digest = 'sha256:' + '0'.repeat(64); }],
  ['failed upgrade evidence', (fixture, gate) => { gate.status = 'failed'; }],
  ['changed upgrade source', (fixture, gate) => { gate.source_revision = 'b'.repeat(40); }],
]) {
  test(`verified draft recovery refuses ${label} before any writes`, () => {
    withSynchronization({ version: '0.2.0-alpha.10' }, (fixture, gate, invoke) => {
      fixture.state.run.conclusion = 'failure'; fixture.state.jobs.at(-1).conclusion = 'failure';
      change(fixture, gate);
      assert.throws(() => invoke('resume-verified-draft'));
      assert.deepEqual(fixture.state.mutations, []);
    });
  });
}

test('the same channel version is idempotent only for the complete verified manifest', () => {
  withSynchronization({ published: true, channel: 'published' }, (fixture, gate, invoke) => {
    assert.equal(invoke('sync-published').status, 'synchronized');
    fixture.state.mutations = [];
    assert.equal(invoke('sync-published').status, 'already_synchronized');
    assert.deepEqual(fixture.state.mutations, []);
    const corrupt = fixture.active('preview.json'); corrupt.platforms['windows-x86_64'].signature = 'wrong';
    fixture.replaceIndex('preview.json', corrupt);
    assert.throws(() => invoke('sync-published'), /Equal-version/);
    assert.deepEqual(fixture.state.mutations, []);
  });
});

test('newer Preview is retained and a formal release advances only Stable', () => {
  withSynchronization({ published: true, channel: 'published' }, (fixture, gate, invoke) => {
    fixture.replaceIndex('preview.json', { version: '0.2.0-alpha.2' });
    assert.equal(invoke().status, 'newer_channel_preserved');
    assert.deepEqual(fixture.state.mutations, []);
  });
  withSynchronization({ version: '0.2.0', channel: 'published' }, (fixture, gate, invoke) => {
    const preview = fixture.active('preview.json');
    assert.equal(invoke().channel, 'stable');
    assert.equal(fixture.active('stable.json').version, '0.2.0');
    assert.deepEqual(fixture.active('preview.json'), preview);
  });
});

test('channel failures retain the old index and a lost activation response resolves by exact readback', () => {
  for (const options of [{ failRename: true }, { lostOldRenameResponse: true }, { failUpload: true }]) {
    withSynchronization({ published: true, channel: 'published', ...options }, (fixture, gate, invoke) => {
      const preview = fixture.active('preview.json');
      assert.throws(() => invoke()); assert.deepEqual(fixture.active('preview.json'), preview);
      assert.equal(fixture.state.product.draft, false);
    });
  }
  withSynchronization({ published: true, channel: 'published', lostRenameResponse: true }, (fixture, gate, invoke) => {
    assert.equal(invoke().status, 'synchronized'); assert.equal(fixture.state.lostResponse, true);
  });
});

test('a newer index arriving during upload is preserved rather than overwritten by a stale old index', () => {
  withSynchronization({ published: true, channel: 'published', afterUpload(state, payloads) {
    const active = state.channel.assets.find(asset => asset.name === 'preview.json');
    const raw = Buffer.from('{"version":"0.2.0-alpha.9"}'); payloads.set(active.id, raw); active.size = raw.length;
  } }, (fixture, gate, invoke) => {
    assert.throws(() => invoke(), /changed during staging/);
    assert.equal(fixture.active('preview.json').version, '0.2.0-alpha.9');
    assert(fixture.state.mutations.every(value => !value.startsWith('rename:')));
  });
});

test('gate bytes, unsigned asset identities and the tag are rechecked before the first write', () => {
  for (const kind of ['gate', 'unsigned-asset', 'tag']) {
    let gatePath;
    withSynchronization({ onApi(route, state) {
      if (route !== 'actions/runs/7001/attempts/1' || state.runReads !== 1) return;
      if (kind === 'gate') writeFileSync(gatePath, '{}');
      if (kind === 'unsigned-asset') state.product.assets.at(-1).digest = 'sha256:' + '0'.repeat(64);
      if (kind === 'tag') state.run.head_sha = 'b'.repeat(40);
    } }, (fixture, gate, invoke, file) => {
      gatePath = file; assert.throws(() => invoke()); assert.deepEqual(fixture.state.mutations, []);
    });
  }
});

test('a successful run cannot conceal a failed publisher even in repair mode', () => {
  withSynchronization({ published: true }, (fixture, gate, invoke) => {
    fixture.state.jobs.at(-1).conclusion = 'failure';
    assert.throws(() => invoke('sync-published')); assert.deepEqual(fixture.state.mutations, []);
  });
});

test('assets cannot change between native identity collection and the later aggregate', () => {
  withSynchronization({}, (fixture, gate, invoke) => {
    fixture.state.jobs.find(job => job.name.includes('all fourteen')).started_at = '2026-10-22T00:00:00Z';
    fixture.state.jobs.find(job => job.name.includes('Bind all actual')).started_at = '2026-10-22T00:00:00Z';
    fixture.state.product.assets.at(-1).updated_at = '2026-10-21T00:00:01Z';
    assert.throws(() => invoke(), /pre-gate identities/); assert.deepEqual(fixture.state.mutations, []);
  });
});

test('an early Windows aggregate does not reject final uploads preceding all four identity collectors', () => {
  withSynchronization({}, (fixture, gate, invoke) => {
    fixture.state.jobs.find(job => job.name.includes('Bind all actual')).started_at = '2026-10-19T00:00:00Z';
    fixture.state.jobs.find(job => job.name.includes('all fourteen')).started_at = '2026-10-22T00:00:00Z';
    assert.equal(invoke().status, 'synchronized');
  });
});

test('normal channel reads may increase download counts without changing writer identity', () => {
  let reads = 0;
  withSynchronization({ published: true, channel: 'published', onApi(route, state) {
    if (route === 'releases/20' && ++reads === 2) {
      for (const asset of state.channel.assets) asset.download_count = (asset.download_count ?? 0) + 1;
    }
  } }, (fixture, gate, invoke) => {
    assert.equal(invoke().status, 'synchronized');
    assert.equal(fixture.active('preview.json').version, '0.2.0-alpha.1');
  });
});

for (const field of ['id', 'digest', 'updated_at']) {
  test(`a changed active channel ${field} still blocks the first write`, () => {
    let reads = 0;
    withSynchronization({ published: true, channel: 'published', onApi(route, state) {
      if (route !== 'releases/20' || ++reads !== 2) return;
      const active = state.channel.assets.find(asset => asset.name === 'preview.json');
      if (field === 'id') active.id++;
      if (field === 'digest') active.digest = 'sha256:' + 'f'.repeat(64);
      if (field === 'updated_at') active.updated_at = '2026-10-22T00:00:00Z';
    } }, (fixture, gate, invoke) => {
      assert.throws(() => invoke(), /Updater channel changed before synchronization/);
      assert.deepEqual(fixture.state.mutations, []);
    });
  });
}

test('publish verifies a product draft and a fresh channel draft through paginated lookup and release IDs', () => {
  const fixture = publisherFixture();
  publish('0.2.0-alpha.1', fixture.config, () => {}, fixture.transport);
  assert.equal(fixture.state.product.assets.length, 18);
  assert.equal(fixture.state.product.draft, false);
  assert.equal(fixture.state.channel.draft, false);
  assert.deepEqual(fixture.state.mutations, [
    'publish:product', 'create:channel-draft', 'upload:channel', 'rename:preview.json', 'publish:channel',
  ]);
  assert.ok(fixture.state.draftIdsRead.includes(10) && fixture.state.draftIdsRead.includes(20));
  assert.equal(fixture.active('preview.json').version, '0.2.0-alpha.1');
  assert.equal(Object.keys(fixture.active('preview.json').platforms).length, 4);
  assert.equal(fixture.active('stable.json'), null);
  assert.ok(fixture.state.uploadPaths.every(path => !existsSync(path)));
});

test('a published product and channel remain readable and promotion preserves Stable', () => {
  const fixture = publisherFixture({ published: true, channel: 'published' });
  const stable = fixture.active('stable.json');
  publish('0.2.0-alpha.1', fixture.config, () => {}, fixture.transport);
  assert.equal(fixture.active('preview.json').version, '0.2.0-alpha.1');
  assert.deepEqual(fixture.active('stable.json'), stable);
  assert.ok(fixture.state.mutations.every(value => !value.startsWith('publish:') && !value.startsWith('create:')));
});

test('a bad artifact signature leaves the product draft and does not create a channel', () => {
  const fixture = publisherFixture({ tampered: true });
  assert.throws(() => publish('0.2.0-alpha.1', fixture.config, () => {}, fixture.transport), /signature verification failed/);
  assert.equal(fixture.state.product.draft, true);
  assert.equal(fixture.state.channel, null);
  assert.deepEqual(fixture.state.mutations, []);
});

test('an existing draft channel blocks promotion after independent product publication', () => {
  const fixture = publisherFixture({ channel: 'draft' });
  assert.throws(() => publish('0.2.0-alpha.1', fixture.config, () => {}, fixture.transport), /channel release is still a draft/);
  assert.equal(fixture.state.product.draft, false);
  assert.equal(fixture.state.channel.draft, true);
  assert.deepEqual(fixture.state.mutations, ['publish:product']);
});

for (const failure of ['HTTP 403', 'HTTP 404', 'network unavailable']) {
  test(`optional channel lookup does not turn ${failure} into an absent channel`, () => {
    const error = new Error(failure);
    error.stderr = Buffer.from(`gh: ${failure}`);
    const fixture = publisherFixture({ listErrorAt: 5, apiError: error });
    assert.throws(() => publish('0.2.0-alpha.1', fixture.config, () => {}, fixture.transport), value => value === error);
    assert.equal(fixture.state.product.draft, false);
    assert.deepEqual(fixture.state.mutations, ['publish:product']);
  });
}

test('a release-ID lookup failure is not treated as an absent optional channel', () => {
  const error = new Error('HTTP 404 while reading an existing release ID');
  const fixture = publisherFixture({ channel: 'published', channelError: error });
  assert.throws(() => publish('0.2.0-alpha.1', fixture.config, () => {}, fixture.transport), value => value === error);
  assert.equal(fixture.state.product.draft, false);
  assert.deepEqual(fixture.state.mutations, ['publish:product']);
});

test('duplicate matching releases are rejected before publication', () => {
  const fixture = publisherFixture({ duplicate: true });
  assert.throws(() => publish('0.2.0-alpha.1', fixture.config, () => {}, fixture.transport), /ambiguous GitHub release/);
  assert.deepEqual(fixture.state.mutations, []);
});

test('a lost rename response resolves the fresh channel while it is still a draft', () => {
  const fixture = publisherFixture({ lostRenameResponse: true });
  publish('0.2.0-alpha.1', fixture.config, () => {}, fixture.transport);
  assert.equal(fixture.state.lostResponse, true);
  assert.equal(fixture.state.channel.draft, false);
  assert.equal(fixture.active('preview.json').version, '0.2.0-alpha.1');
});

test('a rejected rename restores the previous channel through draft-compatible metadata reads', () => {
  const fixture = publisherFixture({ channel: 'published', failRename: true });
  assert.throws(() => publish('0.2.0-alpha.1', fixture.config, () => {}, fixture.transport), /rename rejected/);
  assert.equal(fixture.active('preview.json').version, '0.2.0-alpha.0');
  assert.equal(fixture.active('stable.json').version, '0.1.20');
  assert.ok(fixture.state.uploadPaths.every(path => !existsSync(path)));
});

test('publish-only verifies and publishes without any channel lookup or mutation', () => {
  const fixture = publisherFixture({ channel: 'published', channelError: new Error('channel unavailable') });
  const receipt = publishOnly('0.2.0-alpha.1', fixture.config, () => {}, fixture.transport);
  assert.equal(receipt.status, 'awaiting_acceptance');
  assert.equal(receipt.signed_assets.length, 8);
  assert(receipt.signed_assets.every(asset => /^[a-f0-9]{64}$/.test(asset.sha256)));
  assert.deepEqual(fixture.state.mutations, ['publish:product']);
  assert(fixture.state.calls.every(args => !args.includes(`repos/${repository}/releases/20`)));
});

test('promotion refuses a draft product or incomplete public acceptance before channel writes', () => {
  const draft = publisherFixture();
  const draftReceipt = publishOnly('0.2.0-alpha.1', draft.config, () => {}, draft.transport);
  draft.state.product.draft = true;
  draft.state.mutations = [];
  assert.throws(() => promote('0.2.0-alpha.1', draft.config, accepted(draftReceipt), () => {}, draft.transport), /already published/);
  assert.deepEqual(draft.state.mutations, []);
  for (const change of [
    receipt => receipt,
    receipt => ({ ...accepted(receipt), source_revision: 'c'.repeat(40) }),
    receipt => ({ ...accepted(receipt), gates: { public_assets: 'b'.repeat(64) } }),
    receipt => ({ ...accepted(receipt), signed_assets: receipt.signed_assets.slice(1) }),
    receipt => ({ ...accepted(receipt), signed_assets: receipt.signed_assets.map((asset, index) => index ? asset : { ...asset, sha256: '0'.repeat(64) }) }),
  ]) {
    const fixture = publisherFixture({ published: true, channel: 'published' });
    const receipt = publishOnly('0.2.0-alpha.1', fixture.config, () => {}, fixture.transport);
    assert.throws(() => promote('0.2.0-alpha.1', fixture.config, change(receipt), () => {}, fixture.transport), /acceptance/);
    assert.deepEqual(fixture.state.mutations, []);
  }
});

test('promotion refuses changed accepted assets and preserves both channels', () => {
  const fixture = publisherFixture({ published: true, channel: 'published' });
  const receipt = publishOnly('0.2.0-alpha.1', fixture.config, () => {}, fixture.transport);
  const stable = fixture.active('stable.json');
  const preview = fixture.active('preview.json');
  fixture.state.product.assets[0].updated_at = '2026-10-21T00:00:00Z';
  assert.throws(() => promote('0.2.0-alpha.1', fixture.config, accepted(receipt), () => {}, fixture.transport), /completed public acceptance/);
  assert.deepEqual(fixture.state.mutations, []);
  assert.deepEqual(fixture.active('stable.json'), stable);
  assert.deepEqual(fixture.active('preview.json'), preview);
});

test('a lost old-index rename response restores the original active index', () => {
  const fixture = publisherFixture({ published: true, channel: 'published', lostOldRenameResponse: true });
  const preview = fixture.active('preview.json');
  const stable = fixture.active('stable.json');
  assert.throws(() => publish('0.2.0-alpha.1', fixture.config, () => {}, fixture.transport), /lost old rename response/);
  assert.equal(fixture.state.lostOldResponse, true);
  assert.deepEqual(fixture.active('preview.json'), preview);
  assert.deepEqual(fixture.active('stable.json'), stable);
});

test('asset rename during fresh verification prevents promotion even if other metadata is unchanged', () => {
  const fixture = publisherFixture({ published: true, channel: 'published', renameAssetAt: 6 });
  const preview = fixture.active('preview.json');
  assert.throws(() => publish('0.2.0-alpha.1', fixture.config, () => {}, fixture.transport), /assets changed during verification/);
  assert.deepEqual(fixture.state.mutations, []);
  assert.deepEqual(fixture.active('preview.json'), preview);
});

test('promotion reads gate files and rejects missing, tampered, failed or unbound reports', () => {
  for (const options of [{ missing: 'performance' }, { failed: 'appimage_updates' },
    { failed: 'windows_upgrade', rehash: true }, { wrongSource: 'public_assets', rehash: true }]) {
    const fixture = publisherFixture({ published: true, channel: 'published' });
    const receipt = accepted(publishOnly('0.2.0-alpha.1', fixture.config, () => {}, fixture.transport));
    assert.throws(() => promote('0.2.0-alpha.1', fixture.config, receipt, () => {}, fixture.transport, options));
    assert.deepEqual(fixture.state.mutations, []);
    assert.equal(fixture.active('preview.json').version, '0.2.0-alpha.0');
  }
});

test('promotion refuses hash-only declarations and paths outside the evidence bundle', () => {
  for (const reference of ['b'.repeat(64), { file: '../outside.json', sha256: 'b'.repeat(64) },
    ...['/outside.json', 'nested\\outside.json', 'nested/outside.json', 'C:outside.json',
      'performance.json:outside.json', '\\\\server\\outside.json', './performance.json', 'performance.json\u0000']
      .map(file => ({ file, sha256: 'b'.repeat(64) }))]) {
    const fixture = publisherFixture({ published: true, channel: 'published' });
    const receipt = accepted(publishOnly('0.2.0-alpha.1', fixture.config, () => {}, fixture.transport));
    receipt.gates.performance = reference;
    assert.throws(() => promote('0.2.0-alpha.1', fixture.config, receipt, () => {}, fixture.transport));
    assert.deepEqual(fixture.state.mutations, []);
  }
});

test('matching hashes cannot approve failed checks or a report for another release identity', () => {
  for (const changeReport of [
    report => { report.schema_version = 2; },
    report => { report.kind = 'public_assets'; },
    report => { report.version = '0.2.0-alpha.0'; },
    report => { report.release_id++; },
    report => { report.signed_assets = report.signed_assets.slice(1); },
    report => { report.signed_assets = report.signed_assets.map((asset, index) => index ? asset : { ...asset, sha256: '0'.repeat(64) }); },
    report => { report.checks = []; },
    report => { report.checks.push({ name: 'failed-native-check', status: 'failed' }); },
    report => { report.checks[0].status = 'running'; },
    report => { report.checks[0].name = ''; },
    report => { report.checks[0].name = '   '; },
  ]) {
    const fixture = publisherFixture({ published: true, channel: 'published' });
    const receipt = accepted(publishOnly('0.2.0-alpha.1', fixture.config, () => {}, fixture.transport));
    assert.throws(() => promote('0.2.0-alpha.1', fixture.config, receipt, () => {}, fixture.transport,
      { changeReport, rehash: true }), /matching passed public acceptance/);
    assert.deepEqual(fixture.state.mutations, []);
    assert.equal(fixture.active('preview.json').version, '0.2.0-alpha.0');
    assert.equal(fixture.active('stable.json').version, '0.1.20');
  }
});

test('promotion rejects malformed, oversized or non-file bundle evidence before remote calls', () => {
  const cases = [
    { rawReport: Buffer.from('{'), rehash: true },
    { rawReport: Buffer.from('null'), rehash: true },
    { rawReport: Buffer.alloc(8 * 1024 * 1024 + 1, 32), rehash: true },
    { setup: (directory, path) => writeFileSync(path, '{') },
    { setup: (directory, path) => rmSync(path) },
    { setup: directory => {
      const path = join(directory, 'performance.json');
      rmSync(path);
      mkdirSync(path);
    } },
  ];
  for (const options of cases) {
    const fixture = publisherFixture({ published: true, channel: 'published' });
    const receipt = accepted(publishOnly('0.2.0-alpha.1', fixture.config, () => {}, fixture.transport));
    fixture.state.calls = [];
    assert.throws(() => promote('0.2.0-alpha.1', fixture.config, receipt, () => {}, fixture.transport, options));
    assert.deepEqual(fixture.state.calls, []);
    assert.deepEqual(fixture.state.mutations, []);
  }
});

test('promotion rejects symbolic links for a gate report or the acceptance file', t => {
  for (const linkAcceptance of [false, true]) {
    const fixture = publisherFixture({ published: true, channel: 'published' });
    const receipt = accepted(publishOnly('0.2.0-alpha.1', fixture.config, () => {}, fixture.transport));
    fixture.state.calls = [];
    let unsupported = false;
    assert.throws(() => promote('0.2.0-alpha.1', fixture.config, receipt, () => {}, fixture.transport, {
      setup: (directory, acceptancePath) => {
        const path = linkAcceptance ? acceptancePath : join(directory, 'performance.json');
        const target = join(directory, 'linked-target.json');
        writeFileSync(target, readFileSync(path));
        rmSync(path);
        try { symlinkSync(target, path, 'file'); }
        catch (error) {
          if (process.platform === 'win32' && error.code === 'EPERM') unsupported = true;
          throw error;
        }
      },
    }));
    assert.deepEqual(fixture.state.calls, []);
    if (unsupported) { t.skip('Windows account cannot create file symbolic links; Linux runs this rejection check.'); return; }
  }
});

test('later MyGo releases require an installer rather than a ZIP', () => {
  withSynchronization({ version: '0.2.0-alpha.10', running: true }, (fixture, gate, invoke) => {
    assert.ok(fixture.state.product.assets.some(asset => asset.name.endsWith('MyGo-setup.exe')));
    assert.equal(invoke().status, 'synchronized');
  });
  withSynchronization({ version: '0.2.0-alpha.10', running: true }, (fixture, gate, invoke) => {
    fixture.state.product.assets.find(asset => asset.name.endsWith('MyGo-setup.exe')).name = 'DezirClip-v0.2.0-alpha.10-windows-x64-MyGo.zip';
    assert.throws(() => invoke());
  });
});

test('public alpha.9 can retain a later installer supplement without weakening original asset gates', () => {
  withSynchronization({ version: '0.2.0-alpha.9', published: true }, (fixture, gate, invoke) => {
    const original = fixture.state.product.assets.find(asset => asset.name.endsWith('MyGo.zip'));
    fixture.state.product.assets.push({ ...original, id: 9999,
      name: 'DezirClip-v0.2.0-alpha.9-windows-x64-MyGo-setup.exe', updated_at: '2026-11-09T12:00:00Z' });
    assert.equal(invoke('sync-published').status, 'synchronized');
  });
});

test('only the supplemental MyGo packaging job may additionally skip tag publication', () => {
  withSynchronization({}, (fixture, gate, invoke) => {
    fixture.state.jobs.push({ ...fixture.state.jobs[0], id: 9002,
      name: 'Supplement published MyGo installer', conclusion: 'skipped' });
    assert.equal(invoke().status, 'synchronized');
  });
});

for (const missing of ['Full source acceptance / Tauri backend (windows-x86_64)', 'Full source acceptance / Native NSIS (OwnedUpgrade)', 'Full source acceptance / Verified Flatpak / Flatpak (linux-aarch64)']) {
  test(`new releases refuse a missing full-source gate: ${missing}`, () => {
    withSynchronization({ version: '0.2.0-alpha.10', running: true }, (fixture, gate, invoke) => {
      fixture.state.jobs = fixture.state.jobs.filter(job => job.name !== missing);
      assert.throws(() => invoke(), /gates/);
      assert.deepEqual(fixture.state.mutations, []);
    });
  });
}

test('Native-only DMGs require a verified offline CLI on each architecture', () => {
  for (const arch of ['aarch64', 'x86_64']) {
    const f = sealFixture({ dmg: true, channel: 'published' }, '0.4.0-rc.1');
    const dmg = f.readbacks.desktop.archives.find(a => a.target === 'darwin-' + arch);
    assert.ok(dmg.members.cli);
    delete dmg.members.cli;
    assert.throws(() => f.attach(), new RegExp(arch + '[.]dmg'));
  }
});
