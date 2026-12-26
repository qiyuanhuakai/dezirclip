// One Cargo graph builds the Rust binaries. Only MyGo owns the desktop.
import { execFileSync } from 'node:child_process';
import { buildSurface } from './build-surface.mjs';
import { mkdirSync, copyFileSync } from 'node:fs';
import { join } from 'node:path';
import { parseArgs } from 'node:util';
const { values } = parseArgs({ options: {
  target: { type: 'string' }, debug: { type: 'boolean' }, 'helpers-only': { type: 'boolean' },
} });
const host = execFileSync('rustc', ['--print','host-tuple'], {encoding:'utf8'}).trim();
const target = values.target || host;
if (!/^(x86_64|aarch64)-(pc-windows-msvc|unknown-linux-gnu|apple-darwin)$/.test(target)) throw Error('Unsupported desktop target');
const mac = target.endsWith('apple-darwin');
const profile = values.debug ? 'debug' : 'release';
const flags = mac ? ['-p','dzc-host','-p','dzc-cli','--bin','dzc-darwin-host','--bin','dzc-offline',
  '--features','dzc-host/darwin-helper,dzc-cli/offline-tools'] :
  ['-p','dzc-cli','-p','dzc-service','--bin','dzc','--bin','dzc-service',
   '--no-default-features','--features','dzc-cli/native-screen,dzc-service/native-screen'];
execFileSync(process.execPath, ['scripts/set-release-version.mjs','--check'], { stdio: 'inherit' });
execFileSync('cargo', ['build','--locked','--target',target,...(values.debug ? [] : ['--release']), ...flags], { stdio: 'inherit' });
if (!values['helpers-only']) {
  const dest = join('artifacts','dzc-desktop',target);
  buildSurface(['--desktop','--target',target]);
  if (!mac) {
    const metadata = JSON.parse(execFileSync('cargo',['metadata','--no-deps','--locked','--format-version','1']));
    mkdirSync(dest, {recursive:true});
    for (const name of ['dzc','dzc-service']) {
      const filename = target.includes('windows') ? name + '.exe' : name;
      copyFileSync(join(metadata.target_directory,target,profile,filename),join(dest,filename));
    }
  } else {
    console.log('Use scripts/bundle-macos.sh to sign the UI, helper and offline tools together before launching.');
  }
}
