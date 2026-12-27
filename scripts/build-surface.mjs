import { execFileSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { mkdirSync, readFileSync, renameSync, rmSync, writeFileSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { MYGO_PATCH_ID, MYGO_TOOLKIT, prepareMyGoPatch } from './mygo-surface-patch.mjs';

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const identityPackage = 'github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/buildinfo';
const targets = {
  'aarch64-apple-darwin': { GOOS: 'darwin', GOARCH: 'arm64' },
  'x86_64-apple-darwin': { GOOS: 'darwin', GOARCH: 'amd64' },
  'x86_64-pc-windows-msvc': { GOOS: 'windows', GOARCH: 'amd64' },
  'aarch64-pc-windows-msvc': { GOOS: 'windows', GOARCH: 'arm64' },
  'x86_64-unknown-linux-gnu': { GOOS: 'linux', GOARCH: 'amd64' },
  'aarch64-unknown-linux-gnu': { GOOS: 'linux', GOARCH: 'arm64' },
};
const sha256 = bytes => createHash('sha256').update(bytes).digest('hex');

export function verifySurfaceIdentity(info, expected, component = 'surface') {
  for (const field of ['component_version', 'source_revision', 'source_state', 'build_id', 'target', 'toolkit_patch_id']) {
    if (info[field] !== expected[field]) throw new Error(`Surface identity differs: ${field}`);
  }
  if (info.component !== component || info.mygo_version !== MYGO_TOOLKIT.version
    || info.mygo_source_revision !== MYGO_TOOLKIT.source_revision || info.toolkit_patch_id !== MYGO_PATCH_ID
    || info.protocol_version?.major !== 1 || info.protocol_version?.minor !== 0) throw new Error('Surface runtime identity is incompatible');
}

function publishBinary(temporary, executable) {
  const retryable = ['EBUSY', 'EPERM', 'EACCES'];
  for (let attempt = 0; ; attempt++) {
    try {
      renameSync(temporary, executable);
      return;
    } catch (error) {
      // Windows scanners can briefly hold the verified executable after it exits.
      if (process.platform !== 'win32' || attempt === 12 || !retryable.includes(error.code)) throw error;
      Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0, 200);
    }
  }
}

export function buildSurface(args = process.argv.slice(2), env = process.env) {
  const run = (command, argv, options = {}) => execFileSync(command, argv, { cwd: root, encoding: 'utf8', ...options });
  const host = run('rustc', ['--print', 'host-tuple']).trim();
  let target = env.DZC_TARGET || host;
  let destination;
  let component = 'surface';
  for (let index = 0; index < args.length; index++) {
    if (args[index] === '--target' && args[index + 1]) target = args[++index];
    else if (args[index] === '--out-dir' && args[index + 1]) destination = resolve(root, args[++index]);
    else if (args[index] === '--desktop') component = 'mygo-desktop';
    else throw new Error(`Unknown MyGo build option: ${args[index]}`);
  }
  if (!Object.hasOwn(targets, target) || (targets[target].GOOS === 'darwin' && component !== 'mygo-desktop')) throw new Error('Unsupported MyGo component or target');
  const go = env.DZC_GO || 'go';
  const goVersion = run(go, ['version']).trim();
  if (!/^go version go1\.27\.3 (windows|linux|darwin)\/(amd64|arm64)$/.test(goVersion)) throw new Error('Surface requires the pinned Go 1.27.3 toolchain');
  run(process.execPath, ['scripts/set-release-version.mjs', '--check'], { stdio: 'inherit' });
  run(process.execPath, ['scripts/generate-surface-tokens.mjs', '--check']);
  if (component === 'mygo-desktop') {
    run(process.execPath, ['scripts/generate-mygo-main-messages.mjs', '--check'], { stdio: 'inherit' });
    run(process.execPath, ['scripts/emoji-catalog/sync-embed.mjs', '--check'], { stdio: 'inherit' });
  }
  const version = JSON.parse(readFileSync(join(root, 'package.json'), 'utf8')).version;
  const revision = run('git', ['rev-parse', 'HEAD']).trim();
  if (!/^[a-f0-9]{40}$/.test(revision) || (env.DZC_BUILD_REVISION && env.DZC_BUILD_REVISION.toLowerCase() !== revision)) throw new Error('Surface build revision must match the checkout');
  const sourceStatus = () => run('git', ['status', '--porcelain=v1', '--untracked-files=normal']).trim();
  const initialStatus = sourceStatus();
  const sourceState = initialStatus ? 'modified_checkout' : 'verified_checkout';
  const expected = { component_version: version, source_revision: revision, source_state: sourceState, build_id: `${version}@${revision}`, target, toolkit_patch_id: MYGO_PATCH_ID };
  const moduleRoot = join(root, 'frontends/dzc-surface');
  const module = readFileSync(join(moduleRoot, 'go.mod'), 'utf8');
  const dependency = MYGO_TOOLKIT.module + ' ' + MYGO_TOOLKIT.version;
  const moduleLines = module.split(/\r?\n/).map(line => line.trim().replace(/^require\s+/, ''));
  if (!/^go 1\.27\.3\s*$/m.test(module) || !moduleLines.includes(dependency)
    || /replace\s+(?:\([^)]*)?github\.com\/egoist\/mygo/m.test(module)) throw new Error('Surface dependency pin differs');
  const fingerprint = () => {
    const paths = run('git', ['ls-files', '-z', '--cached', '--others', '--exclude-standard', '--',
      'frontends/dzc-surface', 'clients/go', 'design', 'package.json', 'Cargo.toml', 'Cargo.lock', 'packaging/desktop.json',
      ...(component === 'mygo-desktop' ? ['design/locales', 'packaging/icons/icon.ico', 'scripts/build-windows-icon.py',
        'scripts/generate-mygo-main-messages.mjs', 'protocol/settings.catalog.json', 'assets/catalogs', 'scripts/emoji-catalog/sync-embed.mjs'] : []),
      'scripts/set-release-version.mjs', 'scripts/release-semver.mjs', 'scripts/build-surface.mjs', 'scripts/mygo-surface-patch.mjs', 'scripts/generate-surface-tokens.mjs'])
      .split('\0').filter(Boolean).sort();
    return paths.map(path => ({ path, sha256: sha256(readFileSync(join(root, path))) }));
  };
  const inputs = fingerprint();
  const binaryName = component === 'surface' ? 'dzc-surface' : 'dzc-desktop';
  const outDir = destination || join(root, 'artifacts', binaryName, target);
  mkdirSync(outDir, { recursive: true });
  const executable = join(outDir, binaryName + (targets[target].GOOS === 'windows' ? '.exe' : ''));
  const temporary = executable + `.building-${process.pid}${targets[target].GOOS === 'windows' ? '.exe' : ''}`;
  const goEnv = { ...env, ...targets[target], CGO_ENABLED: targets[target].GOOS === 'darwin' ? '1' : '0', GOTOOLCHAIN: 'local', GOWORK: 'off', GOFLAGS: '' };
  const patch = prepareMyGoPatch({ run, go, moduleRoot, outputRoot: outDir, env: goEnv });
  const values = { Version: version, SourceRevision: revision, SourceState: sourceState, BuildID: expected.build_id, Target: target, ToolkitPatch: MYGO_PATCH_ID };
  // We invoke Go directly, so apply the production defaults of mygo build.
  // Leave ordinary go test/go run and the development helper untouched.
  const desktop = component === 'mygo-desktop';
  const desktopLink = desktop
    ? ['-X', `${MYGO_TOOLKIT.module}.production=1`, `-X main.nativeUpdaterPublicKey=${JSON.parse(readFileSync(join(root, 'packaging/desktop.json'), 'utf8')).plugins.updater.pubkey}`]
    : [];
  // linuxdeploy cannot grow the dynamic section of some AArch64 Go binaries
  // (patchelf: virtual address space underrun). Emit its final RUNPATH when
  // linking so dlopen finds the private GTK stack on both architectures.
  const appImagePaths = component === 'mygo-desktop' && targets[target].GOOS === 'linux' && env.DZC_APPIMAGE_BUILDER
    ? ['-r=$ORIGIN/..:$ORIGIN'] : [];
  const ldflags = ['-s', '-w', ...(targets[target].GOOS === 'windows' ? ['-H=windowsgui'] : []),
    ...appImagePaths, ...desktopLink, ...Object.entries(values).flatMap(([name, value]) => ['-X', `${identityPackage}.${name}=${value}`])].join(' ');
  const goArgs = ['build', '-mod=readonly', `-modfile=${patch.modfile}`, '-trimpath', '-buildvcs=false',
    ...(desktop ? ['-tags=mygo_nodownload,mygo_noinspector'] : []), '-ldflags', ldflags, '-o', temporary, './cmd/' + binaryName];
  const compile = () => {
    if (component !== 'mygo-desktop' || targets[target].GOOS !== 'windows') return run(go, goArgs, { cwd: moduleRoot, env: goEnv, stdio: 'inherit' });
    const resource = join(moduleRoot, 'cmd', binaryName, `dzc_icon_windows_${targets[target].GOARCH}.syso`);
    run(env.PYTHON || (process.platform === 'win32' ? 'python' : 'python3'), [join(root, 'scripts/build-windows-icon.py'),
      '--icon', join(root, 'packaging/icons/icon.ico'), '--output', resource, '--arch', targets[target].GOARCH]);
    try { return run(go, goArgs, { cwd: moduleRoot, env: goEnv, stdio: 'inherit' }); }
    finally { rmSync(resource); }
  };
  compile();
  patch.verifyUnchanged();
  if (JSON.stringify(fingerprint()) !== JSON.stringify(inputs) || sourceStatus() !== initialStatus
    || run('git', ['rev-parse', 'HEAD']).trim() !== revision) throw new Error('Surface inputs changed while building; unpublished output retained for diagnosis');
  let buildInfo = null;
  if (target === host) {
    buildInfo = JSON.parse(run(temporary, ['--build-info'], { timeout: 5000 }));
    verifySurfaceIdentity(buildInfo, expected, component);

  }
  publishBinary(temporary, executable);
  const proof = { schema_version: 1, kind: component + '-build', created_at: new Date().toISOString(),
    executable, sha256: sha256(readFileSync(executable)), expected, build_info: buildInfo,
    identity_verification: buildInfo ? 'executed_native_build_info' : 'cross_target_not_executed',
    toolchain: goVersion, command: [go, ...goArgs], inputs, toolkit_patch: patch.proof };
  writeFileSync(executable + '.proof.json', JSON.stringify(proof, null, 2) + '\n');
  console.log(`Built ${binaryName}: ${executable}`);
  return proof;
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) buildSurface();
