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

async function ask(url: string): Promise<{ run: string; url: string; host: string }> {
  const ctl = new AbortController();
  const t = setTimeout(() => ctl.abort(), 4000);
  try {
    const d = await (await fetch(`${url}/healthz`, { cache: 'no-store', signal: ctl.signal })).json();
    if (d.id !== id) throw new Error('outro hotspot');
    return { run: d.run_id || '', url, host: typeof d.host === 'string' ? d.host : '' };
  } finally { clearTimeout(t); }
}

export async function findMoved(): Promise<{ run: string } | null> {
  if (!id) return null;
  const other = (l: string[]) => [...new Set(l)].filter((u) => u !== location.origin);
  try {
    // O nome vem primeiro, porque continua valendo se o roteador trocar o endereço. O IP
    // responde mais rápido, então só entra se nenhum nome responder.
    const names = [`http://${host}`, 'http://pu2pny-v2.local', 'http://pu2pny.local', ...[2, 3, 4, 5, 6, 7, 8, 9].map((n) => `http://pu2pny-v2-${n}.local`)];
    const m = await Promise.any(other(names).map(ask));
    found = m.url;
    return { run: m.run };
  } catch {
    if (!ip) return null;
    try {
      const m = await ask(`http://${ip}`);
      if (m.host && /^[a-z0-9-]+\.local$/.test(m.host)) {
        host = m.host;
        const nameUrl = `http://${m.host}`;
        if (nameUrl !== location.origin) {
          try {
            const byName = await ask(nameUrl);
            found = nameUrl;
            return { run: byName.run };
          } catch {}
        } else {
          // O próprio nome .local desta aba pode ter falhado por um instante; confirma antes de sugerir o IP.
          try {
            await ask(location.origin);
            return null;
          } catch {}
        }
      }
      found = m.url;
      return { run: m.run };
    } catch { return null; }
  }
}
export const openMoved = () => location.replace(found + location.pathname);

// Quem digita o IP vai para o endereço com nome, que continua valendo se o roteador trocar o IP.
// Só vai se o nome abrir neste aparelho, duas vezes seguidas, e for este mesmo hotspot. Senão
// fica no IP: há celulares que não acham nomes .local, e ninguém pode ficar sem painel.
let byNameTried = false;
let touched = false;
for (const e of ['pointerdown', 'keydown', 'input']) window.addEventListener(e, () => { touched = true; }, { capture: true, passive: true });
/** A página foi aberta pelo IP da rede da casa? A rede própria do hotspot (10.43.0.1) não conta. */
export const openedByIp = (host_: string, port: string) => /^\d+\.\d+\.\d+\.\d+$/.test(host_) && !host_.startsWith('10.43.0.') && !host_.startsWith('127.') && !port;
export async function goByName(allowed: () => boolean) {
  if (byNameTried || touched || !id || location.protocol !== 'http:' || !openedByIp(location.hostname, location.port)) return;
  byNameTried = true;
  const url = `http://${host}`;
  try {
    await ask(url);
    await new Promise((r) => setTimeout(r, 700));
    await ask(url);
  } catch { return; }
  if (!touched && allowed()) location.replace(url + location.pathname + location.search + location.hash);
}
