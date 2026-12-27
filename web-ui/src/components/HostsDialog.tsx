import { useEffect, useRef, useState } from 'preact/hooks';
import { api } from '../api';

export const HOSTS_EVENT = 'pny-hosts-ready';

/** Aviso enquanto as listas de servidores são baixadas: ao ligar o hotspot ou pelo botão. */
export function HostsDialog({ sync, hold }: { sync: any; hold: boolean }) {
  const ref = useRef<HTMLDialogElement>(null);
  const [st, setSt] = useState<any>(null);
  const [hidden, setHidden] = useState(false);
  const running = Boolean(st?.running);

  useEffect(() => { if (sync) setSt((o: any) => (o?.running && !sync.running && sync.ended === o.ended ? o : sync)); }, [sync]);
  useEffect(() => {
    const go = (e: any) => { setHidden(false); setSt(e.detail); };
    window.addEventListener('pny-hosts-start', go);
    return () => window.removeEventListener('pny-hosts-start', go);
  }, []);
  useEffect(() => {
    if (!running) return;
    const iv = window.setInterval(() => {
      api('/api/servers?protocol=FM', { timeoutMs: 5000 }).then((d) => d.hosts_sync && setSt(d.hosts_sync)).catch(() => {});
    }, 1500);
    return () => { clearInterval(iv); window.dispatchEvent(new Event(HOSTS_EVENT)); };
  }, [running]);

  const [linger, setLinger] = useState(false);
  useEffect(() => {
    if (running) { setLinger(true); return; }
    const t = window.setTimeout(() => { setLinger(false); setHidden(false); }, st?.ok === 0 ? 4000 : 1200);
    return () => clearTimeout(t);
  }, [running]);

  const open = (running || linger) && !hidden && !hold && Boolean(st);
  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    if (open && !el.open) el.showModal();
    if (!open && el.open) el.close();
  }, [open]);

  const pct = st?.total ? Math.round((st.done / st.total) * 100) : 0;
  return (
    <dialog ref={ref} class="pny-dialog" aria-labelledby="hosts-title" onCancel={(e) => { e.preventDefault(); setHidden(true); }}>
      <h1 id="hosts-title">{running ? 'Atualizando a lista de servidores' : st?.ok ? 'Lista atualizada' : 'Não deu para atualizar agora'}</h1>
      <div class="prog-track"><div class={`prog-bar ${running ? '' : st?.ok ? 'done' : 'err'}`} style={running ? { inlineSize: `${Math.max(4, pct)}%` } : undefined} /></div>
      <p>{running
        ? `Aguarde um momento, baixando as listas de todos os protocolos (${st.done} de ${st.total}).`
        : st?.ok ? 'Tudo pronto.' : 'Os sites das listas não responderam. A lista que já estava no hotspot continua valendo.'}</p>
      {running && <div class="btn-row end"><button type="button" class="btn sm" onClick={() => setHidden(true)}>Continuar sem esperar</button></div>}
    </dialog>
  );
}
