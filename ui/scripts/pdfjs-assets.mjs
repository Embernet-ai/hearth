// Copies the pdf.js data files (image decoders, character maps, standard fonts) from the installed pdfjs-dist (Apache-2.0) into
// public/pdfjs, so the PDF viewer loads them from Hearth itself and never from outside. Runs before every build (npm run build).
import { cpSync, mkdirSync, existsSync, copyFileSync } from 'node:fs';
import { createRequire } from 'node:module';
import { dirname, join } from 'node:path';
const require = createRequire(import.meta.url);
const root = dirname(require.resolve('pdfjs-dist/package.json'));
const out = new URL('../public/pdfjs/', import.meta.url).pathname;
mkdirSync(out, { recursive: true });
for (const dir of ['wasm', 'cmaps', 'standard_fonts']) {
  if (!existsSync(join(root, dir))) throw new Error(`pdfjs-dist has no ${dir} folder`);
  cpSync(join(root, dir), join(out, dir), { recursive: true });
}
// The viewer's stylesheet is served from here too (not bundled), so it is on the page only while a PDF is open.
copyFileSync(join(root, 'web', 'pdf_viewer.css'), join(out, 'pdf_viewer.css'));
if (existsSync(join(root, 'web', 'images'))) cpSync(join(root, 'web', 'images'), join(out, 'images'), { recursive: true });
