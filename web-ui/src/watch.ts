// Vigia a ligação com o hotspot e percebe a queda na hora, sem esperar a próxima consulta:
//  - a conexão contínua (/api/live/events) avisa assim que é cortada;
//  - se o Wi-Fi some sem avisar, a falta do sinal enviado a cada 2 s denuncia.
// Depois da queda, pergunta a cada segundo até ele responder.
interface Handlers {
  onChange: (down: boolean) => void;
  onInternet: (up: boolean) => void;
  listen: (es: EventSource) => void;
}

const SILENCE_MS = 4500;
// Ligar ou desligar o rádio ocupa a Raspberry por alguns segundos, principalmente a Pi Zero.
// Nesse período, demora para responder não é queda do hotspot.
const RADIO_MS = 40000;
let radioUntil = 0;
export const radioBusyNow = () => { radioUntil = Date.now() + RADIO_MS; };
window.addEventListener('pny-radio-restart', radioBusyNow);

const wait = (ms: number) => new Promise((r) => setTimeout(r, ms));

async function alive(ms: number) {
  const ctl = new AbortController();
  const t = setTimeout(() => ctl.abort(), ms);
  try { return (await fetch('/healthz', { cache: 'no-store', signal: ctl.signal })).ok; } catch { return false; } finally { clearTimeout(t); }
}

export function watchHotspot(h: Handlers) {
  let es: EventSource | null = null;
  let lastBeat = 0;
  let busy = false;
  let stopped = false;

  function connect() {
    es?.close();
    lastBeat = 0;
    es = new EventSource('/api/live/events');
    es.addEventListener('beat', (e: any) => {
      lastBeat = Date.now();
      try { h.onInternet(Boolean(JSON.parse(e.data).internet)); } catch {}
    });
    es.addEventListener('error', () => check());
    h.listen(es);
  }

  async function answers(silent: boolean) {
    if (await alive(2000)) return true;
    if (!silent) { await wait(250); if (await alive(2000)) return true; }
    for (let i = 0; i < 4 && Date.now() < radioUntil; i++) if (await alive(3000)) return true; else await wait(500);
    return false;
  }

  async function check(silent = false) {
    if (busy || stopped) return;
    busy = true;
    // duas tentativas: um hotspot só ocupado não deve abrir o aviso (o silêncio já vale por uma)
    if (!(await answers(silent))) {
      h.onChange(true);
      while (!stopped && !(await alive(2000))) await wait(800);
      if (!stopped) { connect(); h.onChange(false); }
    } else if (!stopped && es?.readyState === EventSource.CLOSED) connect();
    busy = false;
  }

  connect();
  const iv = window.setInterval(() => {
    if (!document.hidden && lastBeat && Date.now() - lastBeat > SILENCE_MS) { lastBeat = Date.now(); check(true); }
  }, 1000);
  const recheck = () => { check(); };
  const now = () => { if (!document.hidden) check(); };
  document.addEventListener('visibilitychange', now);
  window.addEventListener('offline', recheck);
  window.addEventListener('online', recheck);
  window.addEventListener('pny-unreachable', recheck);
  return () => {
    stopped = true;
    es?.close();
    clearInterval(iv);
    document.removeEventListener('visibilitychange', now);
    window.removeEventListener('offline', recheck);
    window.removeEventListener('online', recheck);
    window.removeEventListener('pny-unreachable', recheck);
  };
}
