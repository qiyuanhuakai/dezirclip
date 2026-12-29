// The Go tool owns isolated module preparation. Keep the historical build
// proof order and post-build verification until the Node callers retire.
import { createHash } from 'node:crypto';
import { readFileSync, readdirSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';

export const MYGO_TOOLKIT_PATH = 'frontends/dzc-surface/internal/buildinfo/mygo-toolkit.json';
export const MYGO_TOOLKIT = JSON.parse(readFileSync(new URL('../' + MYGO_TOOLKIT_PATH, import.meta.url), 'utf8'));
export const MYGO_PATCH_ID = MYGO_TOOLKIT.id;
const sha256 = bytes => createHash('sha256').update(bytes).digest('hex');

function treeFiles(directory, prefix = '') {
  return readdirSync(join(directory, prefix), { withFileTypes: true }).sort((a, b) => a.name.localeCompare(b.name, 'en')).flatMap(entry => {
    const path = prefix ? `${prefix}/${entry.name}` : entry.name;
    if (entry.isDirectory()) return treeFiles(directory, path);
    if (!entry.isFile()) throw new Error(`MyGo module contains a non-regular entry: ${path}`);
    return [{ path, sha256: sha256(readFileSync(join(directory, path))) }];
  });
}

export function prepareMyGoPatch({ run, go, moduleRoot, outputRoot, env }) {
  const root = resolve(moduleRoot, '../..');
  const { upstream, patchedModule, modfile, outputs } = JSON.parse(run(go,
    ['-C', join(root, 'tools'), 'run', '-mod=readonly', './cmd/dzc-dev', 'mygo', 'prepare', resolve(outputRoot)],
    { cwd: root, encoding: 'utf8', env: { ...env, DZC_GO: go, GOOS: '', GOARCH: '', CGO_ENABLED: '0', GOFLAGS: '', GOWORK: 'off' } }));
  const originalFiles = treeFiles(upstream);
  const patchedFiles = treeFiles(patchedModule);
  const expected = new Map(originalFiles.map(file => [file.path, file.sha256]));
  for (const path of MYGO_TOOLKIT.changed_files) expected.set(path, outputs[path]);
  if (expected.size !== patchedFiles.length || patchedFiles.some(file => file.sha256 !== expected.get(file.path))) {
    throw new Error('MyGo patch changed unexpected module files');
  }
  const sumfile = join(dirname(modfile), 'surface.sum');
  const modfileHash = sha256(readFileSync(modfile));
  const sumfileHash = sha256(readFileSync(sumfile));
  return {
    modfile, patchedModule,
    proof: {
      ...MYGO_TOOLKIT,
      upstream_tree_sha256: sha256(JSON.stringify(originalFiles)), patched_tree_sha256: sha256(JSON.stringify(patchedFiles)),
      file_count: patchedFiles.length,
    },
    verifyUnchanged() {
      if (JSON.stringify(treeFiles(patchedModule)) !== JSON.stringify(patchedFiles)
        || JSON.stringify(treeFiles(upstream)) !== JSON.stringify(originalFiles)
        || sha256(readFileSync(modfile)) !== modfileHash || sha256(readFileSync(sumfile)) !== sumfileHash) {
        throw new Error('MyGo module inputs changed while building; unpublished output retained for diagnosis');
      }
    },
  };
}
