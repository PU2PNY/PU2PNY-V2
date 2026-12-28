// O navegador pode perder o hotspot de dois jeitos: o roteador deu outro endereço, ou o nome
// pu2pny-v2.local parou de ser encontrado. Aqui ele é procurado pelo nome e pelo último IP
// conhecido. O id garante que quem respondeu é este hotspot, não outro da mesma rede.
let host = 'pu2pny-v2.local'; // muda quando há mais de um hotspot na mesma casa
let id = '';
let ip = '';
let found = `http://${host}`;
export const panelHost = () => host;
export function rememberDevice(v?: string, addr?: string, name?: string) {
  if (name && /^[a-z0-9-]+\.local$/.test(name)) host = name;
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
  const other = (l: string[]) => [...new Set(l)].filter((u) => u !== location.origin);
  try {
    // O nome vem primeiro, porque continua valendo se o roteador trocar o endereço. O IP
    // responde mais rápido, então só entra se nenhum nome responder.
    const m = await Promise.any(other([`http://${host}`, 'http://pu2pny-v2.local', 'http://pu2pny.local']).map(ask))
      .catch(() => Promise.any(other(ip ? [`http://${ip}`] : []).map(ask)));
    found = m.url;
    return { run: m.run };
  } catch { return null; }
}
export const openMoved = () => location.replace(found + location.pathname);
