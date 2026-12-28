import { useEffect, useRef, useState } from 'preact/hooks';
import { act, MODE, useDirect } from '../direct';
import { Orbit } from './Orbit';

/** Chamada tocando: aparece em qualquer página do painel. */
export function DirectRing({ onOpen }: { onOpen: () => void }) {
  const { d, load } = useDirect(20000);
  const ref = useRef<HTMLDialogElement>(null);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState('');
  const inc = d?.state === 'incoming' ? d.incoming : null;

  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    if (inc && !el.open) { setErr(''); setBusy(false); el.showModal(); }
    if (!inc && el.open) el.close();
    const old = document.title;
    if (inc) document.title = `Chamada de ${inc.from}`;
    return () => { document.title = old; };
  }, [inc?.from]);

  async function answer(action: string, body: any = {}) {
    setBusy(true);
    try { await act(action, body); if (action === 'answer') onOpen(); } catch (e: any) { setErr(e.message); }
    setBusy(false); load();
  }
  const mode = inc && MODE[inc.protocol];
  const change = inc && d.current_protocol !== inc.protocol;
  return (
    <dialog ref={ref} class="pny-dialog dx-ring" aria-labelledby="dx-ring-title" onCancel={(e) => e.preventDefault()}>
      {inc && (
        <>
          <Orbit call={inc.group || inc.from} size={132} tone="ring" group={Boolean(inc.group)} />
          <h1 id="dx-ring-title">{inc.group || inc.from}</h1>
          <p>{inc.group ? `${inc.from} chama o grupo · ${inc.people} pessoas · ${mode}` : `Chamada direta em ${mode}`}</p>
          {change && <p class="dx-note">Ao atender, seu hotspot muda para {mode} e volta sozinho no fim. Mude também o seu rádio.</p>}
          {err && <p class="err">{err}</p>}
          <div class="dx-ring-btns">
            <button type="button" class="dx-round no" disabled={busy} onClick={() => answer('refuse')}><PhoneIcon down /><span>Recusar</span></button>
            <button type="button" class="dx-round yes" disabled={busy} onClick={() => answer('answer')}><PhoneIcon /><span>Atender</span></button>
          </div>
          <button type="button" class="dx-link" disabled={busy} onClick={() => { if (confirm(`Bloquear ${inc.from}? Ele não poderá mais chamar nem escrever para você.`)) answer('block', { callsign: inc.from }); }}>Bloquear {inc.from}</button>
        </>
      )}
    </dialog>
  );
}

export function PhoneIcon({ down = false }: { down?: boolean }) {
  return (
    <svg viewBox="0 0 24 24" width="22" height="22" fill="currentColor" aria-hidden="true" style={down ? 'transform:rotate(135deg)' : ''}>
      <path d="M6.6 10.8a15 15 0 0 0 6.6 6.6l2.2-2.2a1 1 0 0 1 1-.25 11.4 11.4 0 0 0 3.6.58 1 1 0 0 1 1 1V20a1 1 0 0 1-1 1A17 17 0 0 1 3 4a1 1 0 0 1 1-1h3.5a1 1 0 0 1 1 1c0 1.25.2 2.45.57 3.57a1 1 0 0 1-.25 1z" />
    </svg>
  );
}
