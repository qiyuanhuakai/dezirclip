// Type 2 runtimes reserve a zero-padded ELF section. Fill it before signing,
// without objcopy (which would discard the appended SquashFS filesystem).
import { createHash } from 'node:crypto';
import { execFileSync } from 'node:child_process';
import { closeSync, openSync, readFileSync, writeSync } from 'node:fs';
import { basename, dirname, resolve } from 'node:path';
import { pathToFileURL } from 'node:url';
import { parseVersion } from './release-semver.mjs';

const download = 'https://github.com/qiyuanhuakai/dezirclip/releases/download/';
export function imageUpdateInfo(name, tag) {
  const { value, pre } = parseVersion(tag);
  const match = /^(DezirClip(?:-MyGo)?)_([^_]+)_(amd64|aarch64)\.AppImage$/.exec(name);
  if (!match || match[2] !== value) throw Error('AppImage target does not match tag');
  const [, product, , arch] = match;
  const url = download + 'v' + value + '/' + name;
  // The final WebView version is intentionally pinned. A Native image
  // must never be installed over it by an external delta updater.
  const alias = product + '-preview-' + arch + '.AppImage.zsync';
  const info = product === 'DezirClip' ? 'zsync|' + url + '.zsync' : pre.length
    ? 'zsync|' + download + 'updater-channels/' + alias
    : 'gh-releases-zsync|qiyuanhuakai|dezirclip|latest|' + product + '_*_' + arch + '.AppImage.zsync';
  return { info, url, alias, machine: arch === 'amd64' ? 62 : 183 };
}

function section(bytes, machine) {
  if (bytes.readUInt32BE(0) !== 0x7f454c46 || bytes[4] !== 2 || bytes[5] !== 1 ||
      bytes.readUIntBE(8, 3) !== 0x414902 || bytes.readUInt16LE(18) !== machine ||
      bytes.readUInt16LE(58) !== 64) throw Error('Expected a matching ELF64 Type 2 AppImage');
  const offset = n => Number(bytes.readBigUInt64LE(n));
  const table = offset(40), count = bytes.readUInt16LE(60), strings = bytes.readUInt16LE(62);
  if (table < 64 || table + count * 64 > bytes.length || strings >= count) throw Error('Invalid ELF section table');
  const names = offset(table + strings * 64 + 24);
  const hits = [];
  for (let i = 0; i < count; i++) {
    const base = table + i * 64;
    const name = names + bytes.readUInt32LE(base);
    if (bytes.toString('latin1', name, name + 10) !== '.upd_info\0') continue;
    const start = offset(base + 24), size = offset(base + 32);
    if (bytes.readUInt32LE(base + 4) !== 1 || start < 64 || start + size > table ||
        size !== 1024) throw Error('Invalid AppImage update section');
    hits.push(bytes.subarray(start, start + size));
  }
  if (hits.length !== 1) throw Error('Expected exactly one .upd_info section');
  return hits[0];
}

export function verifyImageUpdate(name, tag, bytes, control) {
  const { info, machine, url } = imageUpdateInfo(name, tag);
  const field = section(bytes, machine);
  if (!field.equals(Buffer.from(info.padEnd(field.length, '\0')))) throw Error('Wrong AppImage update information');
  const end = control.indexOf('\n\n');
  if (end <= 0 || end > 2048) throw Error('Invalid zsync header');
  const lines = control.toString('latin1', 0, end).split('\n');
  const header = new Map(lines.map(line => {
    const pair = /^([A-Za-z0-9-]+): (.+)$/.exec(line);
    if (!pair) throw Error('Malformed zsync field');
    return pair.slice(1);
  }));
  const lengths = /^([12]),([1-4]),([1-9]|1[0-6])$/.exec(header.get('Hash-Lengths'));
  const block = Number(header.get('Blocksize'));
  // SHA-1 is the zsync file identifier. Release authentication still uses
  // the detached signature and the candidate's SHA-256 digest.
  if (header.size !== lines.length || header.size !== 8 || !header.has('MTime') ||
      !/^0\.6\.\d+$/.test(header.get('zsync')) || header.get('Filename') !== name ||
      header.get('Length') !== String(bytes.length) || header.get('URL') !== url ||
      header.get('SHA-1') !== createHash('sha1').update(bytes).digest('hex') ||
      !lengths || ![2048,4096].includes(block) ||
      control.length - end - 2 !== Math.ceil(bytes.length / block) * (+lengths[2] + +lengths[3])) {
    throw Error('zsync metadata does not match ' + name);
  }
}

export function prepareImage(path, tag) {
  path = resolve(path);
  const name = basename(path);
  const { info, url, machine } = imageUpdateInfo(name, tag);
  const bytes = readFileSync(path);
  const field = section(bytes, machine);
  field.fill(0);
  field.write(info);
  const file = openSync(path, 'r+');
  try {
    if (writeSync(file, field, 0, field.length, field.byteOffset - bytes.byteOffset) !== field.length) {
      throw Error('Incomplete update information');
    }
  } finally { closeSync(file); }
  const actual = execFileSync(path, ['--appimage-updateinfo'], { encoding: 'utf8', timeout: 10000 }).trim();
  if (actual !== info) throw Error('AppImage runtime did not report the embedded update information');
  execFileSync('zsyncmake', ['-u', url, '-o', name + '.zsync', name], { cwd: dirname(path), timeout: 60000 });
  verifyImageUpdate(name, tag, readFileSync(path), readFileSync(path + '.zsync'));
  console.log('Verified', name, info);
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  const [tag, path] = process.argv.slice(2);
  prepareImage(path, tag);
}
