import { useEffect, useRef, useState } from 'preact/hooks';
import { OpState, subscribeOp } from '../api';

const LIMIT_MS = 60000;
const OK = ['connected', 'running'];

/** Aviso enquanto a parte de rádio reinicia. Fica até conectar de novo ao servidor. */
export function RadioDialog({ dash, hold, refresh, onOpen }: { dash: any; hold: boolean; refresh: () => void; onOpen: (v: boolean) => void }) {
  const ref = useRef<HTMLDialogElement>(null);
  const [since, setSince] = useState(0);
  const [phase, setPhase] = useState<'off' | 'wait' | 'ok' | 'late'>('off');
  const [opOpen, setOpOpen] = useState(false);
  const link = dash?.link || {};
  const seen = useRef(false); // já vimos o rádio desligado desde o aviso?

  useEffect(() => subscribeOp((s: OpState) => setOpOpen(s.open)), []);
  const start = () => { seen.current = false; setSince(Date.now()); setPhase('wait'); refresh(); };
  useEffect(() => {
    window.addEventListener('pny-radio-restart', start);
    return () => window.removeEventListener('pny-radio-restart', start);
  }, []);

  useEffect(() => {
    if (link.reason === 'restarting') { seen.current = true; if (phase === 'off') start(); return; }
    if (phase !== 'wait' && phase !== 'late') return;
    if (!seen.current && Date.now() - since < 4000) return;
    if (OK.includes(link.state) || link.reason === 'not_configured') setPhase('ok');
    else if (Date.now() - since > LIMIT_MS) setPhase('late');
  }, [dash]);

  useEffect(() => {
    if (phase === 'wait') { const iv = window.setInterval(refresh, 1500); return () => clearInterval(iv); }
    if (phase === 'ok') { const t = window.setTimeout(() => setPhase('off'), 1800); return () => clearTimeout(t); }
  }, [phase]);

  // O servidor caiu enquanto o aviso dizia conectado: volta a esperar.
  useEffect(() => { if (phase === 'ok' && !OK.includes(link.state) && link.reason !== 'not_configured') setPhase('wait'); }, [link.state]);

  const open = phase !== 'off' && !hold && !opOpen;
  useEffect(() => {
    onOpen(phase === 'wait');
    const el = ref.current;
    if (!el) return;
    if (open && !el.open) el.showModal();
    if (!open && el.open) el.close();
  }, [open, phase]);

  const server = [link.server, link.dest_kind === 'module' && link.dest].filter(Boolean).join(' ');
  const text = phase === 'ok' ? (link.reason === 'not_configured' ? 'Pronto.' : link.state === 'running' ? 'Rádio ligado. Este modo não informa se o servidor aceitou a conexão.' : `Conectado${server ? ` em ${server}` : ''}.`)
    : phase === 'late' ? (link.reason === 'radio_off' ? 'O rádio não ligou. Confira a placa MMDVM e veja o Gerar relatório em Expert.' : 'O rádio ligou, mas o servidor ainda não respondeu. O hotspot continua tentando sozinho.')
      : `Só a parte de rádio reinicia, o hotspot continua ligado. Aguarde até conectar${server ? ` em ${server}` : ''}.`;
  return (
    <dialog ref={ref} class="pny-dialog" aria-labelledby="radio-title" onCancel={(e) => { e.preventDefault(); setPhase('off'); }}>
      <h1 id="radio-title">{phase === 'ok' ? 'Rádio pronto' : phase === 'late' ? 'Está demorando' : 'Reiniciando o rádio'}</h1>
      <div class="prog-track"><div class={`prog-bar ${phase === 'ok' ? 'done' : phase === 'late' ? 'err' : 'indet'}`} /></div>
      <p>{text}</p>
      {phase !== 'ok' && <div class="btn-row end"><button type="button" class="btn sm" onClick={() => setPhase('off')}>{phase === 'late' ? 'Fechar' : 'Continuar sem esperar'}</button></div>}
    </dialog>
  );
}
