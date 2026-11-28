import { spawn } from 'node:child_process';
import { createHash } from 'node:crypto';
import { once } from 'node:events';

const downloadsPerBatch = 4;

export function releaseAssetDownloadArgs(repository, id) {
  if (!Number.isSafeInteger(id) || id <= 0) throw new Error('Invalid release asset ID');
  return ['api', `repos/${repository}/releases/assets/${id}`, '-H', 'Accept: application/octet-stream'];
}

export async function* streamReleaseAsset(repository, asset) {
  const child = spawn('gh', releaseAssetDownloadArgs(repository, asset.id), {
    stdio: ['ignore', 'pipe', 'pipe'], timeout: 120_000, windowsHide: true,
  });
  const closed = once(child, 'close');
  closed.catch(() => {});
  child.stderr.resume();
  try {
    yield* child.stdout;
    const [code] = await closed;
    if (code !== 0) throw new Error('Release asset download failed: ' + asset.name);
  } finally {
    if (child.exitCode === null && child.signalCode === null) child.kill();
    await closed.catch(() => {});
  }
}

async function verifyAsset(asset, read) {
  const hash = createHash('sha256');
  let size = 0;
  for await (const chunk of read(asset)) {
    size += chunk.length;
    if (size > asset.size) throw new Error('Uploaded product bytes differ: ' + asset.name);
    hash.update(chunk);
  }
  if (size !== asset.size || hash.digest('hex') !== asset.sha256) {
    throw new Error('Uploaded product bytes differ: ' + asset.name);
  }
}

export async function verifyReleaseAssetDownloads(assets, read) {
  for (let offset = 0; offset < assets.length; offset += downloadsPerBatch) {
    const results = await Promise.allSettled(assets.slice(offset, offset + downloadsPerBatch)
      .map(asset => verifyAsset(asset, read)));
    const failure = results.find(result => result.status === 'rejected');
    if (failure) throw failure.reason;
  }
}
