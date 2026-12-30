// Lists every text of the panel that can appear on screen. Used by ci/test-i18n.mjs.
// JSX text, texts in quotes and templates: `${x} está falando` becomes "{0} está falando".
import { createRequire } from 'node:module';
import { readdirSync, readFileSync, statSync } from 'node:fs';
import { join, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';
const root = join(dirname(fileURLToPath(import.meta.url)), '..');
const ts = createRequire(join(root, 'web-ui/package.json'))('typescript');
const ATTR_SKIP = new Set(['class', 'style', 'href', 'src', 'key', 'd', 'type', 'id', 'for', 'name', 'rel', 'target', 'role', 'value', 'loading', 'fill', 'stroke', 'viewBox', 'autocapitalize', 'autocomplete', 'inputMode', 'referrerPolicy', 'pattern', 'tone', 's', 'transform']);
const squash = (s) => s.replace(/\s+/g, ' ').trim();
export function files(dir = join(root, 'web-ui/src')) {
  return readdirSync(dir).flatMap((f) => { const p = join(dir, f); return statSync(p).isDirectory() ? (f === 'i18n' ? [] : files(p)) : /\.tsx?$/.test(f) && !/^i18n/.test(f) ? [p] : []; });
}
export function extract() {
  const out = new Map();
  const add = (s, where) => { s = squash(s); if (s && !out.has(s)) out.set(s, where); };
  for (const file of files()) {
    const sf = ts.createSourceFile(file, readFileSync(file, 'utf8'), ts.ScriptTarget.Latest, true, ts.ScriptKind.TSX);
    const where = file.slice(root.length + 1);
    const visit = (n) => {
      if (ts.isImportDeclaration(n) || ts.isTypeNode(n)) return;
      if (ts.isJsxAttribute(n) && ATTR_SKIP.has(n.name.getText())) { if (n.initializer && ts.isJsxExpression(n.initializer)) return; return; }
      if (ts.isJsxText(n)) add(n.text, where);
      else if (ts.isStringLiteral(n) || ts.isNoSubstitutionTemplateLiteral(n)) add(n.text, where);
      else if (ts.isTemplateExpression(n)) { let i = 0; add(n.head.text + n.templateSpans.map((s) => `{${i++}}` + s.literal.text).join(''), where); }
      ts.forEachChild(n, visit);
    };
    visit(sf);
  }
  return out;
}
if (process.argv[1] === fileURLToPath(import.meta.url)) for (const [s, w] of extract()) console.log(JSON.stringify(s), w);
