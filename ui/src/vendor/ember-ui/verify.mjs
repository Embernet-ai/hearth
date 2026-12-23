// Checks a vendored copy of @embernet-ai/ui against the MANIFEST.sha256 that vendor.mjs wrote beside it.
// It needs no credential and no checkout of the library, so an app's CI can run it anywhere:
//   node verify.mjs            (vendor.mjs copies this file next to the manifest as verify.mjs)
// A hand edit, a deleted file or a stray file inside the vendored folder fails the check.
import { readFileSync, readdirSync, statSync, existsSync } from 'node:fs';
import { createHash } from 'node:crypto';
import { join, relative, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';

const dir = dirname(fileURLToPath(import.meta.url));
const manifestPath = join(dir, 'MANIFEST.sha256');
if (!existsSync(manifestPath)) { console.error('MANIFEST.sha256 is missing: re-vendor with scripts/vendor.mjs'); process.exit(1); }
const want = new Map(readFileSync(manifestPath, 'utf8').split('\n').filter(Boolean).map((l) => { const [h, ...p] = l.split('  '); return [p.join('  '), h]; }));
const files = (p) => (statSync(p).isDirectory() ? readdirSync(p).flatMap((n) => files(join(p, n))) : [p]);
const skip = new Set(['MANIFEST.sha256', 'VENDORED_FROM', 'verify.mjs']);
const have = files(dir).map((f) => relative(dir, f)).filter((f) => !skip.has(f));
let bad = 0;
for (const [f, h] of want) {
  const p = join(dir, f);
  if (!existsSync(p)) { console.error(`missing: ${f}`); bad++; continue; }
  if (createHash('sha256').update(readFileSync(p)).digest('hex') !== h) { console.error(`edited: ${f}`); bad++; }
}
for (const f of have) if (!want.has(f)) { console.error(`stray: ${f}`); bad++; }
if (bad) { console.error('vendored ui library differs from its manifest. Do not edit it by hand: change @embernet-ai/ui and re-vendor.'); process.exit(1); }
console.log(`vendored ui library matches its manifest (${want.size} files)`);
