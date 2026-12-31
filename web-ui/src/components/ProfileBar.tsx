import { useEffect, useState } from 'preact/hooks';
import { api, hzToMHz, postJSON, startOp } from '../api';
import { confirmLink } from '../linkwait';
import { radioBusyNow } from '../watch';
import { memCmd } from './RadioCommands';

export const PROFILES_EVENT = 'pny-profiles';
export const SLOT_MODES = ['DMR', 'DSTAR', 'YSF', 'P25', 'NXDN'];

/** Perfis do protocolo: cada um guarda o seu servidor e pode ser chamado pelo rádio. */
export function ProfileBar({ proto, label, editing, onEdit, onLeave, onUsed }: { proto: string; label: string; editing: number; onEdit: (n: number, slot: any) => void; onLeave: () => void; onUsed: () => void }) {
  const [d, setD] = useState<any>(null);
  const [adding, setAdding] = useState(false);
  const load = () => api('/api/rf/commands').then(setD).catch(() => {});
  useEffect(() => { load(); window.addEventListener(PROFILES_EVENT, load); return () => window.removeEventListener(PROFILES_EVENT, load); }, []);
  if (!d) return null;
  const all: any[] = d.slots || [];
  const mine = all.filter((s) => s.protocol === proto);
  const free = Array.from({ length: d.max || 9 }, (_, i) => i + 1).filter((n) => !all.some((s) => s.n === n));

  async function use(s: any) {
    const op = startOp(`Ativando o perfil ${s.n}`, s.server);
    try {
      radioBusyNow();
      setD(await postJSON('/api/rf/commands', { action: 'use', n: s.n }, 30000));
      await confirmLink(op, `${label} · ${s.server}`);
      onUsed(); window.dispatchEvent(new Event(PROFILES_EVENT));
    } catch (e: any) { op.error(e.message); }
  }
  async function drop(s: any) {
    if (!confirm(`Apagar o perfil ${s.n} (${s.name})?`)) return;
    try { await postJSON('/api/rf/commands', { action: 'delete', n: s.n }); if (editing === s.n) onLeave(); window.dispatchEvent(new Event(PROFILES_EVENT)); }
    catch (e: any) { startOp('Apagar perfil', '').error(e.message); }
  }

  return (
    <section class="panel">
      <div class="panel-head">
        <h2>Perfis {label}</h2>
        {editing > 0
          ? <button type="button" class="btn sm" onClick={() => { setAdding(false); onLeave(); }}>Sair do perfil {editing}</button>
          : free.length > 0 && <button type="button" class="btn sm" aria-expanded={adding} onClick={() => setAdding(!adding)}>Novo perfil</button>}
      </div>
      <p class="dim" style="margin:0 0 10px;font-size:12px">Guarde um servidor em cada perfil e troque com um toque ou pelo rádio. Os números de 1 a 9 valem para todos os protocolos.{d.enabled ? '' : ' A troca pelo rádio está desligada: ligue em Comandos pelo rádio.'}</p>
      {adding && !editing && (
        <div class="slot-pick" role="group" aria-label="Número do novo perfil">
          <span>Qual número?</span>
          {free.map((n) => <button type="button" class="btn sm" key={n} onClick={() => { setAdding(false); onEdit(n, null); }}>{n}</button>)}
        </div>
      )}
      {mine.length === 0 && !adding && <p class="dim" style="margin:0">Nenhum perfil em {label} ainda.</p>}
      <div class="slots">
        {mine.map((s) => (
          <article key={s.n} class={`slot ${s.active ? 'on' : ''} ${editing === s.n ? 'edit' : ''}`}>
            <header><span class="slot-n">{s.n}</span><div><b data-raw>{s.name}</b><small data-raw>{s.server} · {hzToMHz(s.rx_hz)} MHz</small></div>{s.active && <span class="chip live-rx">Em uso</span>}</header>
            <p><span>Pelo rádio</span><b class="mono">{memCmd(proto, s.n)}</b></p>
            <div class="btn-row">
              <button type="button" class="btn sm primary" disabled={s.active} onClick={() => use(s)}>Ativar</button>
              <button type="button" class="btn sm" onClick={() => onEdit(s.n, s)}>Editar</button>
              <button type="button" class="btn sm danger" onClick={() => drop(s)}>Apagar</button>
            </div>
          </article>
        ))}
      </div>
    </section>
  );
}
