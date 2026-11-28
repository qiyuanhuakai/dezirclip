import { createHash } from 'node:crypto';
import { mkdirSync, readFileSync, readdirSync, writeFileSync } from 'node:fs';

const source = new URL('../../assets/catalogs/', import.meta.url);
const embedded = new URL('../../frontends/dzc-surface/internal/characterassets/', import.meta.url);
const sourcePreviews = new URL('character-previews/', source);
const embeddedPreviews = new URL('previews/', embedded);
const hash = data => createHash('sha256').update(data).digest('hex');

const [option, extra] = process.argv.slice(2);
if (extra !== undefined || (option !== undefined && option !== '--check')) {
  throw new Error('Usage: node scripts/emoji-catalog/sync-embed.mjs [--check]');
}
const check = option === '--check';
const previews = readdirSync(sourcePreviews).sort();
if (check) {
  const actual = readdirSync(embeddedPreviews).sort();
  if (previews.length !== actual.length || previews.some((name, index) => name !== actual[index])) {
    throw new Error('Embedded preview file list differs from assets/catalogs/character-previews.');
  }
} else {
  mkdirSync(embeddedPreviews, { recursive: true });
}

function syncFile(input, destination) {
  const data = readFileSync(input);
  if (check) {
    if (hash(readFileSync(destination)) !== hash(data)) {
      throw new Error(`Embedded character asset differs: ${destination.pathname}. Run node scripts/emoji-catalog/sync-embed.mjs.`);
    }
  } else {
    writeFileSync(destination, data);
  }
}

syncFile(new URL('emoji.json', source), new URL('emoji.json', embedded));
for (const name of previews) {
  syncFile(new URL(name, sourcePreviews), new URL(name, embeddedPreviews));
}
