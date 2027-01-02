import { useEffect, useState } from 'preact/hooks';
import { postJSON, startOp } from '../api';
import { Info } from './Info';

const NAMES: Record<string, string> = { public: 'Público', semi: 'Semipúblico', private: 'Privado' };
export const accessName = (cfg: any) => NAMES[cfg?.access || (cfg?.public === false ? 'private' : 'public')];

/** Quem pode falar por este hotspot. */
export function AccessPanel({ cfg, onSaved }: { cfg: any; onSaved: () => void }) {
  const current = cfg.access || (cfg.public === false ? 'private' : 'public');
  const [mode, setMode] = useState(current);
  const [calls, setCalls] = useState('');
  const nxdn = cfg.protocol === 'NXDN';
  const [nxdnId, setNxdnId] = useState('');
  useEffect(() => { setNxdnId(cfg.nxdn_id ? String(cfg.nxdn_id) : ''); }, [cfg.nxdn_id]);
  useEffect(() => { setMode(current); }, [current]);
  useEffect(() => { setCalls(cfg.allowed_calls || ''); }, [cfg.allowed_calls]);

  async function save(next: string) {
    const op = startOp('Alterando o acesso', `Aplicando o modo ${NAMES[next]}...`);
    try {
      const r = await postJSON('/api/config', { access: next, ...(next === 'semi' ? { allowed_calls: calls } : {}), ...(nxdn && next !== 'public' && nxdnId ? { nxdn_id: Number(nxdnId) } : {}) }, 30000);
      const miss: string[] = r.unresolved || [];
      op.done(miss.length ? `Salvo. No DMR ainda não achei o ID de: ${miss.join(', ')}. Se preferir, digite o número do ID.` : `Modo ${NAMES[next]} aplicado.`, miss.length ? 7000 : 1200);
      onSaved();
    } catch (e: any) { op.error(e.message); setMode(current); }
  }
  const pick = (m: string) => { setMode(m); if (m !== 'semi' && m !== current && !(nxdn && m === 'private' && !nxdnId)) save(m); };

  return (
    <div class="access">
      <div class="access-row">
        <span class="access-label">Quem pode usar
          <Info label="Quem pode usar">
            <b>Público:</b> qualquer rádio perto do hotspot pode falar.<br />
            <b>Semipúblico:</b> só você e os indicativos da sua lista.<br />
            <b>Privado:</b> só o seu indicativo.<br />
            Todos continuam ouvindo. A regra vale para quem transmite pelo rádio.
          </Info>
        </span>
        <div class="seg" role="group" aria-label="Quem pode usar">
          {['public', 'semi', 'private'].map((m) => (
            <button key={m} type="button" class={mode === m ? 'active' : ''} aria-pressed={mode === m} onClick={() => pick(m)}>{NAMES[m]}</button>
          ))}
        </div>
      </div>
      {nxdn && mode !== 'public' && (
        <div class="field">
          <label for="nxdn-id">Seu ID NXDN</label>
          <input id="nxdn-id" type="number" inputMode="numeric" min={1} max={65519} value={nxdnId} onInput={(e: any) => setNxdnId(e.currentTarget.value)} />
          <p class="dim">No NXDN, a placa reconhece você por este número, e não pelo indicativo. Sem ele, ninguém consegue falar neste modo. Se você ainda não tem um, use Público ou peça em radioid.net.</p>
          {mode === 'private' && <div class="btn-row"><button type="button" class="btn primary" disabled={!nxdnId} onClick={() => save('private')}>Salvar ID NXDN</button></div>}
        </div>
      )}
      {mode === 'semi' && (
        <div class="field">
          <label for="allowed-calls">Indicativos autorizados, além do seu</label>
          <textarea id="allowed-calls" rows={2} value={calls} placeholder="PY2ABC, PU2XYZ" onInput={(e: any) => setCalls(e.currentTarget.value.toUpperCase())} />
          <p class="dim">Separe por vírgula ou espaço. Funciona em D-Star e DMR. Nos outros modos, só o seu indicativo é aceito.</p>
          <div class="btn-row"><button type="button" class="btn primary" disabled={!calls.trim() || (nxdn && !nxdnId)} onClick={() => save('semi')}>Salvar lista</button></div>
        </div>
      )}
    </div>
  );
}
