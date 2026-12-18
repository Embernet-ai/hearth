// Builds the emoji pictures Hearth ships, from a checkout of Microsoft's Fluent Emoji (MIT, github.com/microsoft/fluentui-emoji): the 3D
// set, which is the one that looks closest to the glossy iPhone look. Each picture becomes a 96 pixel WebP in public/emoji/img named by
// its code points (1f44b-1f3fd.webp, no variation selectors), and src/lib/emoji/have.json lists every name that exists so the page knows
// which emoji have a picture and which fall back to the bundled Noto font.
//
// Run: node scripts/emoji-images.mjs <path to the fluentui-emoji checkout>
import { readdirSync, readFileSync, writeFileSync, mkdirSync, rmSync, existsSync, statSync } from 'node:fs';
import { join, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';
import sharp from 'sharp';

const here = dirname(fileURLToPath(import.meta.url));
const src = process.argv[2];
if (!src || !existsSync(join(src, 'assets'))) { console.error('usage: node scripts/emoji-images.mjs <fluentui-emoji checkout>'); process.exit(1); }
const out = join(here, '..', 'public', 'emoji', 'img');
rmSync(out, { recursive: true, force: true });
mkdirSync(out, { recursive: true });

const TONES = ['Default', 'Light', 'Medium-Light', 'Medium', 'Medium-Dark', 'Dark'];
const key = (u) => u.toLowerCase().split(/\s+/).filter((c) => c && c !== 'fe0f').join('-');
const png = (dir) => { const d = join(dir, '3D'); return existsSync(d) ? readdirSync(d).filter((f) => f.endsWith('.png')).map((f) => join(d, f))[0] : null; };

const jobs = [];
for (const name of readdirSync(join(src, 'assets'))) {
  const dir = join(src, 'assets', name);
  const meta = JSON.parse(readFileSync(join(dir, 'metadata.json'), 'utf8'));
  const tones = meta.unicodeSkintones ?? [];
  if (TONES.every((t) => existsSync(join(dir, t))) && tones.length === 6) {
    TONES.forEach((t, i) => { const f = png(join(dir, t)); if (f) jobs.push([key(tones[i]), f]); });
  } else {
    const f = png(dir);
    if (f) jobs.push([key(meta.unicode), f]);
  }
}
const have = new Set();
let bytes = 0;
for (const [k, f] of jobs) {
  if (have.has(k)) continue;
  const buf = await sharp(f).resize(96, 96, { fit: 'contain', background: { r: 0, g: 0, b: 0, alpha: 0 } }).webp({ quality: 82, alphaQuality: 90, effort: 6 }).toBuffer();
  writeFileSync(join(out, k + '.webp'), buf);
  bytes += buf.length;
  have.add(k);
}
const keys = [...have].sort();
writeFileSync(join(here, '..', 'src', 'lib', 'emoji', 'have.json'), JSON.stringify(keys) + '\n');
console.log(`${keys.length} pictures, ${(bytes / 1048576).toFixed(1)} MB`);
