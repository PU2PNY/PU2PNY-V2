// Stops the publication when a text of the panel or of the hotspot has no English and Spanish.
// Fix: add the text to web-ui/src/i18n/phrases.ts, or to ci/i18n-same.json when it is a name,
// a command or a word that is equal in the three languages.
import { readdirSync, readFileSync } from 'node:fs';
import { join, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';
import { extract } from './i18n-extract.mjs';
const root = join(dirname(fileURLToPath(import.meta.url)), '..');
const src = readFileSync(join(root, 'web-ui/src/i18n/phrases.ts'), 'utf8');
const phrases = JSON.parse(src.slice(src.indexOf('= {') + 2, src.lastIndexOf('}') + 1).replace(/,(\s*[}\]])/g, '$1'));
const same = new Set(JSON.parse(readFileSync(join(root, 'ci/i18n-same.json'), 'utf8')));
const isCode = (s) => !/[A-Za-zÀ-ú]{2}/.test(s.replace(/\{\d\}/g, '')) || /^(\/api|https?:|M\d|--|\.|#|application\/|<(?:path|g|circle|svg) |fill=|url\()/.test(s) || /^[a-z0-9_\-./:#?=&{}%]+$/.test(s);
const bad = [];
const holes = (s) => (s.match(/\{\d\}/g) || []).sort().join();
for (const [k, v] of Object.entries(phrases)) if (v.length !== 2 || v.some((x) => !x || holes(x) !== holes(k))) bad.push(`tradução incompleta: ${k}`);
for (const [s, where] of extract()) if (!isCode(s) && !phrases[s] && !same.has(s)) bad.push(`${where}: ${s}`);
// Messages of the hotspot that go whole to the screen
const dir = join(root, 'buildroot/v2-universal/daemon');
const rx = /(?:errors\.New\(|fmt\.Errorf\(|"(?:error|message)":\s*(?:fmt\.Sprintf\()?|fail\(\d+,\s*|\bmsg = (?:fmt\.Sprintf\()?|setErr\(|setOta\("\w+",\s*)"((?:[^"\\]|\\.)*)"(?!\s*\+)/g;
for (const f of readdirSync(dir)) {
  if (!f.endsWith('.go') || f.endsWith('_test.go')) continue;
  for (const m of readFileSync(join(dir, f), 'utf8').matchAll(rx)) {
    let i = 0;
    const s = m[1].replace(/%[-+.\d]*[a-z]/g, () => `{${i++}}`).replace(/%%/g, '%').replace(/\\"/g, '"');
    if (!isCode(s) && !phrases[s] && !same.has(s)) bad.push(`daemon/${f}: ${s}`);
  }
}
const notes = JSON.parse(readFileSync(join(root, 'ota-notas.json'), 'utf8'));
for (const c of notes.mudancas) for (const l of ['en', 'es']) if (!c[l] || c[l].length > 140) bad.push(`ota-notas.json: falta "${l}" (até 140 letras) em: ${c.texto}`);
if (bad.length) { console.error(bad.join('\n')); console.error(`\n${bad.length} texto(s) sem tradução`); process.exit(1); }
console.log(`PASS: ${Object.keys(phrases).length} textos em português, inglês e espanhol`);
