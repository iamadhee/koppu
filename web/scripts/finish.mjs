// Runs after the build: adds the data files of the PDF viewer, and makes a Brotli copy of each text file.
import { cpSync, existsSync, readdirSync, readFileSync, rmSync, statSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { brotliCompressSync, constants } from 'node:zlib';

const pdf = 'node_modules/pdfjs-dist';
for (const [from, to] of [['cmaps', 'cmaps'], ['standard_fonts', 'fonts'], ['wasm', 'wasm']]) if (existsSync(join(pdf, from))) cpSync(join(pdf, from), join('dist/pdf', to), { recursive: true });
const walk = (d) => readdirSync(d).flatMap((n) => { const p = join(d, n); return statSync(p).isDirectory() ? walk(p) : [p]; });
let first = 0;
const html = readFileSync('dist/index.html', 'utf8');
for (const p of walk('dist')) {
  if (!/\.(js|mjs|css|html|svg|json|txt|webmanifest|wasm)$/.test(p)) continue;
  const b = readFileSync(p), c = brotliCompressSync(b, { params: { [constants.BROTLI_PARAM_QUALITY]: 11, [constants.BROTLI_PARAM_SIZE_HINT]: b.length } });
  if (c.length < b.length * 0.95) writeFileSync(p + '.br', c);
  if (/\.js$/.test(p) && html.includes(p.replace('dist/', '/'))) first += c.length;
}
writeFileSync('dist/README', 'The build puts the web app here.\n');
console.log(`JavaScript of the first page: ${(first / 1000).toFixed(1)} KB`);
if (first > 100_000) { console.error('The limit is 100 KB.'); process.exit(1); }
