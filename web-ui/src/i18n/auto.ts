import { Fragment, options } from 'preact';
import type { Lang } from './index';
import { PHRASES } from './phrases';

// O painel é escrito em português. Aqui cada texto é trocado pelo idioma escolhido, na hora em que
// vai para a tela, inclusive as mensagens que chegam do hotspot. Texto de pessoas (conversa, nomes,
// terminal) fica em um elemento com data-raw e nunca é traduzido.
let col: 0 | 1 | -1 = -1;
let cache = new Map<string, string>();
const esc = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
const RULES = Object.keys(PHRASES)
  .filter((k) => /\{\d\}/.test(k))
  .sort((a, b) => b.replace(/\{\d\}/g, '').length - a.replace(/\{\d\}/g, '').length)
  .map((k) => {
    const order: number[] = [];
    const rx = k.split(/(\{\d\})/).map((p) => { const m = /^\{(\d)\}$/.exec(p); if (!m) return esc(p); order.push(Number(m[1])); return '(.*?)'; }).join('');
    return { key: k, order, rx: new RegExp(`^${rx}$`, 's') };
  });

export function setUiLang(lang: Lang) {
  const next = lang === 'en' ? 0 : lang === 'es' ? 1 : -1;
  if (next !== col) { col = next; cache = new Map(); }
}

function whole(s: string): string | null {
  if (Object.prototype.hasOwnProperty.call(PHRASES, s)) return PHRASES[s][col as 0 | 1];
  for (const r of RULES) {
    const m = r.rx.exec(s);
    if (!m) continue;
    let out = PHRASES[r.key][col as 0 | 1];
    r.order.forEach((n, i) => { const v = m[i + 1]; out = out.replace(`{${n}}`, () => (Object.prototype.hasOwnProperty.call(PHRASES, v) ? PHRASES[v][col as 0 | 1] : v)); });
    return out;
  }
  return null;
}

/** Texto em português para o idioma escolhido. O que não é frase do painel volta igual. */
export function t(text: string): string {
  if (col < 0 || !text || !/[a-zà-ú]/.test(text)) return text;
  const hit = cache.get(text);
  if (hit !== undefined) return hit;
  const [, a, body, z] = /^(\s*)([\s\S]*?)(\s*)$/.exec(text)!;
  const flat = body.replace(/\s+/g, ' ');
  let out = whole(flat);
  if (out === null && /^\(.+\)$/.test(flat)) { const inner = whole(flat.slice(1, -1)); if (inner !== null) out = `(${inner})`; }
  if (out === null && flat.includes('; ')) out = flat.split('; ').map((p) => whole(p) ?? p).join('; ');
  const res = out === null ? text : a + out + z;
  if (cache.size > 1500) cache = new Map();
  cache.set(text, res);
  return res;
}

const ATTRS = ['title', 'placeholder', 'aria-label', 'alt', 'label'];
const old = options.vnode;
options.vnode = (v: any) => {
  if (col >= 0 && (typeof v.type === 'string' || v.type === Fragment)) {
    const p = v.props;
    if (typeof v.type === 'string') for (const k of ATTRS) if (typeof p[k] === 'string') p[k] = t(p[k]);
    if (p['data-raw'] === undefined) {
      const c = p.children;
      if (typeof c === 'string') p.children = t(c);
      else if (Array.isArray(c) && c.some((x) => typeof x === 'string')) p.children = c.map((x) => (typeof x === 'string' ? t(x) : x));
    }
  }
  old?.(v);
};

const ask = window.confirm.bind(window);
window.confirm = (m?: string) => ask(m === undefined ? m : t(m));
