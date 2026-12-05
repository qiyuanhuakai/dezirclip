import { readFileSync } from 'node:fs';
import { parseVersion } from './release-semver.mjs';

export const managedDesktopVersion = parseVersion(
  JSON.parse(readFileSync(new URL('../package.json', import.meta.url), 'utf8')).version,
).value;

export function validateNativeGuiVersion(expectedVersion, expectedBuildInfo) {
  // The shared debug installer job builds both synthetic labels.
  if (![managedDesktopVersion, '0.2.0-alpha.1', '0.2.0-alpha.2'].includes(expectedVersion)) {
    throw new Error('Native GUI version must match the managed release or an explicit installer fixture');
  }
  if (expectedBuildInfo?.component_version !== expectedVersion) {
    throw new Error('Native GUI expectation differs from its independently verified packaged CLI');
  }
}

export function mainWebviewTargets(targets) {
  if (!Array.isArray(targets) || targets.length > 256) {
    throw new Error('A bounded Desktop target list is required');
  }
  return targets.filter(target => {
    if (!target || target.type !== 'page' || typeof target.url !== 'string'
      || typeof target.webSocketDebuggerUrl !== 'string' || !target.webSocketDebuggerUrl) return false;
    try {
      const url = new URL(target.url);
      const localApp = (['http:', 'https:'].includes(url.protocol) && url.hostname === 'tauri.localhost')
        || (url.protocol === 'tauri:' && url.hostname === 'localhost');
      return localApp && !url.username && !url.password
        && ['', '/', '/index.html'].includes(url.pathname) && !url.searchParams.has('window');
    } catch { return false; }
  });
}
