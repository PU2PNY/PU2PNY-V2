// O navegador pode perder o hotspot de dois jeitos: o roteador deu outro endereço, ou o nome
// pu2pny-v2.local parou de ser encontrado. Aqui ele é procurado pelo nome e pelo último IP
// conhecido. O id garante que quem respondeu é este hotspot, não outro da mesma rede.
const NAME_URL = 'http://pu2pny-v2.local';
let id = '';
let ip = '';
let found = NAME_URL;
export function rememberDevice(v?: string, addr?: string) {
  if (v) id = v;
  if (addr && /^\d+\.\d+\.\d+\.\d+$/.test(addr)) ip = addr;
}
export const movedUrl = () => found;

async function ask(url: string): Promise<{ run: string; url: string }> {
  const ctl = new AbortController();
  const t = setTimeout(() => ctl.abort(), 4000);
  try {
    const d = await (await fetch(`${url}/healthz`, { cache: 'no-store', signal: ctl.signal })).json();
    if (d.id !== id) throw new Error('outro hotspot');
    return { run: d.run_id || '', url };
  } finally { clearTimeout(t); }
}

export async function findMoved(): Promise<{ run: string } | null> {
  if (!id) return null;
  const urls = [NAME_URL, 'http://pu2pny.local', ip && `http://${ip}`].filter((u) => u && u !== location.origin) as string[];
  try {
    const m = await Promise.any(urls.map(ask));
    found = m.url;
    return { run: m.run };
  } catch { return null; }
}
export const openMoved = () => location.replace(found + location.pathname);
