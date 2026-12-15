// Writes public/licenses.txt: the licenses of all packages that are in the Koppu program.
// Run it with "make licenses" after each change of the packages.
import { execFileSync } from 'node:child_process';
import { existsSync, readdirSync, readFileSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';

const web = dirname(import.meta.dirname), mods = join(web, 'node_modules');
// Only the build and the tests use these packages. They are not in the program.
const TOOLS = new Set(['@playwright/test', '@sveltejs/vite-plugin-svelte', 'svelte-check', 'typescript', 'vite', 'vitest']);
const json = (p) => JSON.parse(readFileSync(p, 'utf8'));
const texts = (d) => readdirSync(d).filter((n) => /^(licen[cs]e|copying|notice)/i.test(n)).sort().map((n) => readFileSync(join(d, n), 'utf8').trim());
const out = [];

const todo = Object.keys(json(join(web, 'package.json')).devDependencies).filter((n) => !TOOLS.has(n)), seen = new Set();
for (let n; (n = todo.pop()); ) {
  if (seen.has(n) || !existsSync(join(mods, n))) continue;
  seen.add(n);
  const p = json(join(mods, n, 'package.json'));
  out.push([`${n} ${p.version}`, p.license, texts(join(mods, n))]);
  todo.push(...Object.keys(p.dependencies ?? {}));
}
for (const d of ['wasm', 'standard_fonts', 'cmaps']) out.push([`pdfjs-dist, files in ${d}`, 'see the text', texts(join(mods, 'pdfjs-dist', d))]);
out.push(['Anek fonts', 'OFL-1.1', [readFileSync(join(web, 'src/fonts/OFL.txt'), 'utf8').trim()]]);

const go = (...a) => execFileSync('go', a, { cwd: dirname(web), encoding: 'utf8', env: { ...process.env, GOOS: 'linux', GOARCH: 'amd64' } }).trim();
const list = new Set(go('list', '-deps', '-f', '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}}|{{.Dir}}{{end}}{{end}}', './cmd/koppu').split('\n').filter(Boolean));
for (const l of list) { const [n, d] = l.split('|'); out.push([n, 'see the text', texts(d)]); }
out.push(['Go standard library', 'BSD-3-Clause', texts(go('env', 'GOROOT')).length ? texts(go('env', 'GOROOT')) : [readFileSync(join(list.values().find((l) => l.startsWith('golang.org/x/sys')).split('|')[1], 'LICENSE'), 'utf8').trim()]]);

const bad = out.filter((x) => !x[2].length && !x[1]);
if (bad.length) { console.error('No license found:', bad.map((x) => x[0]).join(', ')); process.exit(1); }
out.sort((a, b) => (a[0] < b[0] ? -1 : 1));
const line = '\n\n' + '-'.repeat(72) + '\n\n';
writeFileSync(join(web, 'public/licenses.txt'), [
  'Koppu\nCopyright (C) 2026 the Koppu authors\nLicense: GNU Affero General Public License, version 3\nSource code: https://github.com/iamadhee/koppu\n\nKoppu includes the packages below.',
  ...out.map(([n, l, t]) => `${n}\nLicense: ${l}${t.length ? '\n\n' + t.join('\n\n') : ''}`),
].join(line) + '\n');
console.log(out.map((x) => `${x[0]} | ${x[1]} | ${x[2].length} texts`).join('\n'));
