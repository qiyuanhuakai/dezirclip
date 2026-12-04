import assert from 'node:assert/strict';
import test from 'node:test';
import { readFileSync } from 'node:fs';
import { MYGO_TOOLKIT } from '../mygo-surface-patch.mjs';

test('Go module locks match the reviewed MyGo toolkit manifest', () => {
  const { version, module, module_sum: moduleSum, module_go_mod_sum: goModSum } = MYGO_TOOLKIT;
  for (const directory of ['frontends/dzc-surface']) {
    const read = file => readFileSync(new URL(`../../${directory}/${file}`, import.meta.url), 'utf8');
    const requirements = read('go.mod').split(/\r?\n/).map(line => line.trim().replace(/^require\s+/, ''));
    assert(requirements.includes(`${module} ${version}`), `${directory}/go.mod needs ${module} ${version}`);
    const sums = read('go.sum').split(/\r?\n/);
    assert(sums.includes(`${module} ${version} ${moduleSum}`), `${directory}/go.sum has a different MyGo module checksum`);
    assert(sums.includes(`${module} ${version}/go.mod ${goModSum}`), `${directory}/go.sum has a different MyGo go.mod checksum`);
  }
});
