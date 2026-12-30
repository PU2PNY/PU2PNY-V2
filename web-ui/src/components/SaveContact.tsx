import { useEffect, useState } from 'preact/hooks';
import { api, startOp } from '../api';
import { act } from '../direct';
import { normalizeCall } from '../qrzPhoto';

/** Quem já está nos contatos da chamada privada. Uma consulta só para a tabela inteira. */
export function useContacts() {
  const [list, setList] = useState<Set<string> | null>(null);
  const load = () => api('/api/direct').then((d: any) => setList(new Set((d.contacts || []).map((c: any) => normalizeCall(c.callsign))))).catch(() => {});
  useEffect(() => { load(); window.addEventListener('pny-direct', load); return () => window.removeEventListener('pny-direct', load); }, []);
  return { list, load };
}

/** Um toque guarda o indicativo e o nome do operador nos contatos da chamada privada. */
export function SaveContact({ callsign, name, mine, book }: { callsign?: string; name?: string; mine?: string; book: ReturnType<typeof useContacts> }) {
  const [busy, setBusy] = useState(false);
  const call = normalizeCall(callsign);
  if (!book.list || !/^[A-Z0-9]{1,3}[0-9][A-Z0-9]{0,4}$/.test(call) || call.length < 3 || !/[A-Z]/.test(call) || call === normalizeCall(mine)) return null;
  const saved = book.list.has(call);
  async function save() {
    setBusy(true);
    try { await act('add', { callsign: call, name: name || '' }); await book.load(); }
    catch (e: any) { startOp('Salvar contato', '').error(e.message); }
    setBusy(false);
  }
  const label = saved ? `${call} já está nos contatos da chamada privada` : `Salvar ${call} nos contatos da chamada privada`;
  return (
    <button type="button" class={`op-save ${saved ? 'saved' : ''}`} disabled={saved || busy} onClick={save} title={label} aria-label={label}>
      <svg viewBox="0 0 24 24" width="17" height="17" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
        <circle cx="9.500" cy="8" r="3.500" /><path d="M3 20c.6-4 3-6 6.500-6 1.500 0 2.800.4 3.900 1.100" />
        {saved ? <path d="m14.500 18.500 2.300 2.300 4.200-4.800" /> : <path d="M18 14.500v6.500M14.750 17.750h6.500" />}
      </svg>
    </button>
  );
}
