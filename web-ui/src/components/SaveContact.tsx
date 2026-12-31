import { useEffect, useRef, useState } from 'preact/hooks';
import { api } from '../api';
import { act, MODE } from '../direct';
import { normalizeCall } from '../qrzPhoto';
import { PhoneIcon } from './DirectRing';

/** Quem já está nos contatos da chamada privada. Uma consulta só para a tabela inteira. */
export function useContacts() {
  const [list, setList] = useState<Set<string> | null>(null);
  const [d, setD] = useState<any>(null);
  const load = () => api('/api/direct').then((d: any) => { setD(d); setList(new Set((d.contacts || []).map((c: any) => normalizeCall(c.callsign)))); }).catch(() => {});
  useEffect(() => { load(); window.addEventListener('pny-direct', load); return () => window.removeEventListener('pny-direct', load); }, []);
  return { list, load, d };
}

/** O ícone do Ao Vivo: chamar no privado ou guardar nos contatos. */
export function SaveContact({ callsign, name, mine, book }: { callsign?: string; name?: string; mine?: string; book: ReturnType<typeof useContacts> }) {
  const [busy, setBusy] = useState(false);
  const call = normalizeCall(callsign);
  if (!book.list || !/^[A-Z0-9]{1,3}[0-9][A-Z0-9]{0,4}$/.test(call) || call.length < 3 || !/[A-Z]/.test(call) || call === normalizeCall(mine)) return null;
  const saved = book.list.has(call);
  const [ask, setAsk] = useState(false);
  const [err, setErr] = useState('');
  const d = book.d || {};
  const known = (d.contacts || []).find((c: any) => normalizeCall(c.callsign) === call);
  const why = !d.enabled ? 'Primeiro fique disponível, na página Direct.' : !d.can_call ? 'Ative DMR, D-Star ou C4FM em Protocolos.' : ['calling', 'active'].includes(d.state) ? 'Você já está em uma chamada.' : !d.available ? 'Conectando a chamada direta. Tente em instantes.' : '';
  const other = known?.online && known.protocol && known.protocol !== d.current_protocol ? MODE[known.protocol] || known.protocol : '';
  async function ring() {
    setBusy(true); setErr('');
    try { await act('call', { callsign: known?.callsign || call }); window.dispatchEvent(new Event('pny-direct')); setAsk(false); }
    catch (e: any) { setErr(e.message); }
    setBusy(false);
  }
  async function save() {
    setBusy(true); setErr('');
    try { await act('add', { callsign: call, name: name || '' }); await book.load(); setAsk(false); }
    catch (e: any) { setErr(e.message); }
    setBusy(false);
  }
  const label = `Chamar ou adicionar ${call}`;
  return (
    <>
    <button type="button" class={`op-save ${saved ? 'saved' : ''}`} onClick={() => { setErr(''); setAsk(true); book.load(); }} title={label} aria-label={label}>
      <svg viewBox="0 0 24 24" width="17" height="17" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
        <circle cx="9.500" cy="8" r="3.500" /><path d="M3 20c.6-4 3-6 6.500-6 1.500 0 2.800.4 3.900 1.100" />
        {saved ? <path d="m14.500 18.500 2.300 2.300 4.200-4.800" /> : <path d="M18 14.500v6.500M14.750 17.750h6.500" />}
      </svg>
    </button>
    {ask && (
      <Ask title={call} name={name} onClose={() => setAsk(false)}>
        <button type="button" class="dx-opt" disabled={busy || Boolean(why)} onClick={ring}>
          <PhoneIcon /><span><b>Chamar no privado</b><small>{why || (other ? `Esta estação está em ${other}. Combinem o mesmo protocolo.` : 'Só vocês dois. A outra estação precisa usar PU2PNY-V2.')}</small></span>
        </button>
        <button type="button" class="dx-opt" disabled={busy || saved} onClick={save}>
          <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true">{saved ? <path d="m5 12.500 4.500 4.500L19 7.500" /> : <path d="M12 5v14M5 12h14" />}</svg>
          <span><b>{saved ? 'Já está nos contatos' : 'Adicionar aos contatos'}</b><small>{saved ? 'Veja na página Direct' : 'Guarda o indicativo e o nome na página Direct'}</small></span>
        </button>
        {err && <p class="err" role="alert">{err}</p>}
      </Ask>
    )}
    </>
  );
}

function Ask({ title, name, onClose, children }: { title: string; name?: string; onClose: () => void; children: any }) {
  const ref = useRef<HTMLDialogElement>(null);
  useEffect(() => { ref.current?.showModal(); }, []);
  return (
    <dialog ref={ref} class="pny-dialog dx-sheet dx-ask" aria-label={title} onCancel={(e) => { e.preventDefault(); onClose(); }} onClick={(e) => { e.stopPropagation(); if (e.target === ref.current) onClose(); }}>
      <div class="dx-sheet-in">
        <header><h1><span data-raw>{title}</span>{name && <small data-raw>{name}</small>}</h1><button type="button" class="btn sm" onClick={onClose}>Fechar</button></header>
        {children}
      </div>
    </dialog>
  );
}
