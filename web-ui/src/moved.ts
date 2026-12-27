// O roteador pode dar outro endereço ao hotspot. O nome pu2pny.local continua valendo,
// e o id garante que quem respondeu é este mesmo hotspot, não outro da mesma rede.
export const LOCAL_URL = 'http://pu2pny.local';
let id = '';
export const rememberDevice = (v?: string) => { if (v) id = v; };

export async function findMoved(): Promise<{ version: string } | null> {
  if (!id || location.hostname === 'pu2pny.local') return null;
  const ctl = new AbortController();
  const t = setTimeout(() => ctl.abort(), 4000);
  try {
    const d = await (await fetch(`${LOCAL_URL}/healthz`, { cache: 'no-store', signal: ctl.signal })).json();
    return d.id === id ? { version: d.version || '' } : null;
  } catch { return null; } finally { clearTimeout(t); }
}
export const openMoved = () => location.replace(LOCAL_URL + location.pathname);
