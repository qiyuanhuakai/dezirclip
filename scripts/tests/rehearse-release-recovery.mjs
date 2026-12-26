// Replay an interrupted seal and channel transition with public Alpha.6-style evidence.
// Only GET requests reach GitHub. Writes and abrupt exits affect the disposable directory.
import assert from 'node:assert/strict';
import { execFileSync, spawnSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { existsSync, mkdtempSync, readFileSync, renameSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { basename, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { releaseAssetDownloadArgs } from '../release-asset-readback.mjs';
import { candidateFilename, candidateSealJob } from '../release-candidate.mjs';
import { dualChannelUpdate } from '../release-channel.mjs';
import {
  channelTag, compareVersions, readSealReadbacks, releaseSealRecoveryPlan, repository,
  reviewInterruptedReleaseSeal, sealReleaseCandidate,
} from '../updater-release.mjs';

const ownFile = fileURLToPath(import.meta.url);
const abruptExit = 86;
const hash = contents => createHash('sha256').update(contents).digest('hex');
const json = path => JSON.parse(readFileSync(path, 'utf8'));
const apiPath = suffix => 'repos/' + repository + '/' + suffix;
const cache = new Map();

function readPublic(args, binary = false) {
  const suffix = args.slice(2).join('\0');
  assert.equal(args[0], 'api');
  assert.ok(args[1]?.startsWith(apiPath('')));
  assert.ok(['', '--paginate\0--slurp', '-H\0Accept: application/octet-stream'].includes(suffix));
  const key = JSON.stringify(args);
  if (!cache.has(key)) {
    cache.set(key, execFileSync('gh', args, {
      encoding: binary ? undefined : 'utf8', timeout: 30_000, maxBuffer: 16 * 1024 * 1024,
      stdio: ['ignore', 'pipe', 'pipe'],
    }));
  }
  return cache.get(key);
}

const publicJson = (suffix, paged = false) => JSON.parse(readPublic(['api', apiPath(suffix),
  ...(paged ? ['--paginate', '--slurp'] : [])]));
const releaseAssets = id => publicJson('releases/' + id + '/assets?per_page=100', true).flat();

function assetBytes(asset) {
  const bytes = readPublic(releaseAssetDownloadArgs(repository, asset.id), true);
  assert.equal(bytes.length, asset.size, asset.name);
  assert.equal('sha256:' + hash(bytes), asset.digest, asset.name);
  return bytes;
}

function saveState(path, value) {
  writeFileSync(path + '.next', JSON.stringify(value) + '\n', { flag: 'wx' });
  renameSync(path + '.next', path);
}

function draftTransport(context, directory, sealing) {
  const { tag, runId, attempt, product, asset } = context;
  const state = join(directory, 'candidate.json');
  const listed = 'releases?per_page=100';
  const release = 'releases/' + product.id;
  const assets = release + '/assets?per_page=100';
  const attachment = 'releases/assets/' + asset.id;
  const run = 'actions/runs/' + runId;
  const attemptRoute = run + '/attempts/' + attempt;
  const jobRoute = attemptRoute + '/jobs?per_page=100';
  const draft = { ...product, draft: true };
  const publisherName = 'Verify signed artifacts, publish and synchronize update channel';
  return (args, binary) => {
    if (args[0] === 'release') {
      assert.ok(sealing);
      assert.deepEqual(args.slice(0, 5), ['release', 'upload', tag, '--repo', repository]);
      assert.equal(args.length, 6);
      assert.equal(basename(args[5]), candidateFilename);
      assert.ok(!existsSync(state));
      const uploaded = readFileSync(args[5]);
      assert.equal(hash(uploaded), context.expected.sha256);
      saveState(state, { attachment: asset, bytes: uploaded.toString('base64') });
      process.exit(abruptExit);
    }
    switch (args[1]) {
      case apiPath(listed): return JSON.stringify([[{ id: product.id, tag_name: tag, draft: true }]]);
      case apiPath(release): return JSON.stringify(draft);
      case apiPath(assets): return JSON.stringify([existsSync(state)
        ? [...product.assets, json(state).attachment] : product.assets]);
      case apiPath(attachment): return Buffer.from(json(state).bytes, 'base64');
      case apiPath(run):
      case apiPath(attemptRoute): {
        const original = JSON.parse(readPublic(args));
        assert.equal(original.run_attempt, Number(attempt));
        assert.equal(original.status, 'completed');
        assert.equal(original.conclusion, 'success');
        return JSON.stringify({ ...original, status: sealing ? 'in_progress' : 'completed',
          conclusion: sealing ? null : 'failure' });
      }
      case apiPath(jobRoute): {
        const pages = JSON.parse(readPublic(args));
        const jobs = pages.flatMap(page => page.jobs);
        const seal = jobs.find(job => job.name === candidateSealJob);
        const publisher = jobs.find(job => job.name === publisherName);
        assert.equal(seal?.conclusion, 'success');
        assert.equal(publisher?.conclusion, 'success');
        Object.assign(seal, sealing ? { status: 'in_progress', conclusion: null, completed_at: null }
          : { conclusion: 'failure' });
        Object.assign(publisher, sealing ? { status: 'queued', conclusion: null } : { conclusion: 'skipped' });
        return JSON.stringify(pages);
      }
      default: return readPublic(args, binary);
    }
  };
}

function readChannelState(directory) {
  const state = json(join(directory, 'channel.json'));
  return {
    ...state.release,
    assets: state.assets.map(({ metadata }) => metadata),
  };
}

function channelSession(context, directory, interrupt) {
  const path = join(directory, 'channel.json');
  const current = () => readChannelState(directory);
  const client = {
    releaseByTag: tag => { assert.equal(tag, channelTag); return current(); },
    downloadAsset: asset => {
      const value = json(path).assets.find(entry => entry.metadata.id === asset.id);
      return Buffer.from(value.bytes, 'base64');
    },
    moveAsset: (asset, name) => {
      const state = json(path);
      const stored = state.assets.find(entry => entry.metadata.id === asset.id);
      assert.equal(stored.metadata.name, asset.name);
      assert.ok(!state.assets.some(entry => entry.metadata.name === name));
      stored.metadata.name = name;
      saveState(path, state);
      if (interrupt) {
        assert.equal(asset.name, context.candidate.channel.asset_name);
        process.exit(abruptExit);
      }
    },
  };
  const writes = args => {
    assert.equal(args.length, 6);
    assert.deepEqual(args.slice(0, 3), ['release', 'upload', channelTag]);
    assert.deepEqual(args.slice(4), ['--repo', repository]);
    assert.ok(interrupt, 'Recovery must reuse the already uploaded staging asset');
    const name = basename(args[3]);
    assert.ok(name.startsWith(context.candidate.channel.name + '-pending-'));
    const bytes = readFileSync(args[3]);
    assert.equal(hash(bytes), context.candidate.channel.sha256);
    const state = json(path);
    assert.ok(!state.assets.some(entry => entry.metadata.id === context.index.id || entry.metadata.name === name));
    state.assets.push({ metadata: { ...context.index, name }, bytes: bytes.toString('base64') });
    saveState(path, state);
  };
  const original = context.candidate.original_run;
  const update = dualChannelUpdate({
    channel: context.candidate.channel.name, manifest: context.manifest, sameManifest: (a, b) => {
      assert.deepEqual(a, b);
      return true;
    },
    identity: { releaseId: context.product.id, source: context.candidate.source_revision, runId: original.run_id,
      attempt: original.run_attempt, assets: JSON.stringify(context.candidate.products) },
  });
  const stages = [];
  const outcome = update.synchronize({ client, tag: channelTag, repository, release: current(), transport: writes,
    log: () => {}, trace: (stage, detail) => stages.push({ stage, ...detail }) });
  return { ...outcome, stages };
}

function interrupted(phase, directory) {
  const child = spawnSync(process.execPath, [ownFile, phase, directory], { stdio: 'inherit' });
  if (child.error) throw child.error;
  assert.equal(child.status, abruptExit, 'The process did not stop at ' + phase);
}

function loadContext(tag, runId, attempt, receiptPath, reports, reportIds) {
  const expected = json(receiptPath);
  assert.equal(expected.tag, tag);
  assert.equal(expected.run_id, Number(runId));
  assert.equal(expected.run_attempt, Number(attempt));
  const product = publicJson('releases/' + expected.release_id);
  assert.equal(product.tag_name, tag);
  assert.equal(product.draft, false);
  product.assets = releaseAssets(product.id);
  const asset = product.assets.find(entry => entry.name === candidateFilename);
  assert.equal(asset?.id, expected.id);
  const candidate = JSON.parse(assetBytes(asset));
  assert.equal(asset.digest, 'sha256:' + expected.sha256);
  product.assets = product.assets.filter(entry => entry.id !== asset.id);
  const channels = publicJson('releases/tags/' + channelTag);
  assert.equal(channels.draft, false);
  const indexes = releaseAssets(channels.id);
  const index = indexes.find(entry => entry.digest === 'sha256:' + candidate.channel.sha256
    && entry.name.startsWith(candidate.channel.name));
  assert.ok(index, 'The published channel no longer retains these verified manifest bytes');
  const manifest = JSON.parse(assetBytes(index));
  assert.equal('v' + manifest.version, tag);
  const previousCandidates = indexes.filter(entry => entry.name.startsWith(candidate.channel.name + '-previous-')
    && entry.id < index.id).sort((a, b) => b.id - a.id);
  for (const previous of previousCandidates) {
    const data = assetBytes(previous);
    if (compareVersions(JSON.parse(data).version, manifest.version) < 0) {
      const other = indexes.find(entry => entry.name === (candidate.channel.name === 'preview' ? 'stable.json' : 'preview.json'));
      assert.ok(other, 'The unrelated public index must be available');
      const stored = (metadata, bytes) => ({ metadata, bytes: bytes.toString('base64') });
      const channel = { release: { id: channels.id, draft: false, prerelease: true }, assets: [
        stored({ ...previous, name: candidate.channel.asset_name }, data), stored(other, assetBytes(other)),
      ] };
      return { tag, runId, attempt, product, asset, candidate, expected, manifest, index, reports, reportIds, channel };
    }
  }
  throw new Error('No retained earlier public index exists for this rehearsal');
}

function rehearse(context, directory) {
  const { tag, runId, attempt, reports, expected, reportIds, channel, index, candidate } = context;
  const readbacks = readSealReadbacks(reports, String(context.product.id), tag);
  const recover = draftTransport(context, directory, false);
  assert.throws(() => reviewInterruptedReleaseSeal(tag, runId, attempt, readbacks, reportIds, recover),
    /missing frozen candidate attachment/);
  interrupted('interrupt-seal', directory);
  const plan = releaseSealRecoveryPlan(tag, runId, attempt, recover, 'resume-dual-draft');
  assert.equal(plan.report_ids, reportIds);
  const review = reviewInterruptedReleaseSeal(tag, runId, attempt, readbacks, reportIds, recover);
  assert.deepEqual(review, expected);
  const copyPath = join(directory, 'candidate.json');
  const copy = json(copyPath);
  const modified = Buffer.from(copy.bytes, 'base64');
  modified[modified.length - 1] ^= 1;
  saveState(copyPath, { ...copy, bytes: modified.toString('base64') });
  assert.throws(() => reviewInterruptedReleaseSeal(tag, runId, attempt, readbacks, reportIds, recover),
    /Frozen candidate content, asset identity or seal time differs/);
  saveState(copyPath, copy);
  assert.throws(() => reviewInterruptedReleaseSeal(tag, runId, attempt, readbacks,
    reportIds.split(',').reverse().join(','), recover), /expected producer artifacts/);
  saveState(join(directory, 'channel.json'), channel);
  interrupted('interrupt-channel', directory);
  const waiting = readChannelState(directory).assets;
  assert.ok(!waiting.some(entry => entry.name === candidate.channel.asset_name));
  assert.ok(waiting.some(entry => entry.id === index.id && entry.name.startsWith(candidate.channel.name + '-pending-')));
  const channelResult = channelSession(context, directory, false);
  assert.equal(channelResult.status, 'synchronized');
  assert.equal(channelResult.channel_version, context.manifest.version);
  const final = readChannelState(directory).assets;
  const active = final.find(entry => entry.name === candidate.channel.asset_name);
  assert.equal(active.id, index.id);
  assert.equal(active.digest, index.digest);
  const untouched = channel.assets[1].metadata;
  assert.deepEqual(final.find(entry => entry.id === untouched.id), untouched);
  assert.equal(channelSession(context, directory, false).status, 'already_synchronized');
  assert.ok(!readChannelState(directory).assets.some(entry => entry.name.startsWith(candidate.channel.name + '-pending-')));
  return { source: 'public-release-evidence', state: 'disposable-local-copy', interruption_exit_code: abruptExit,
    original: candidate.original_run, seal: review, original_producer_evidence: plan, channel: channelResult,
    rejected: ['missing-seal', 'changed-seal-bytes', 'reordered-original-report-ids'],
    stable_or_preview_preserved: { id: untouched.id, digest: untouched.digest }, active_index: { id: active.id, digest: active.digest } };
}

const [mode, ...args] = process.argv.slice(2);
if (mode === 'rehearse') {
  assert.equal(args.length, 6);
  const context = loadContext(...args);
  const directory = mkdtempSync(join(tmpdir(), 'dezirclip-recovery-check-'));
  saveState(join(directory, 'context.json'), context);
  console.log(JSON.stringify(rehearse(context, directory)));
} else {
  const [directory] = args;
  const context = json(join(directory, 'context.json'));
  if (mode === 'interrupt-seal') {
    const { tag, runId, attempt, reports, reportIds, product } = context;
    sealReleaseCandidate(tag, runId, attempt, readSealReadbacks(reports, String(product.id), tag), reportIds,
      draftTransport(context, directory, true));
  } else if (mode === 'interrupt-channel') {
    channelSession(context, directory, true);
  } else {
    throw new Error('Unknown recovery rehearsal phase');
  }
  throw new Error('Expected the child to exit at the simulated interruption');
}
