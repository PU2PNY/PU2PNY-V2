import { useEffect, useState } from 'preact/hooks';
import { api, postJSON } from '../api';

/** Potência do transmissor da placa MMDVM (RFLevel). Não mexe no TXLevel, que é o ajuste de áudio. */
export function PowerPanel() {
  const [saved, setSaved] = useState(0);
  const [level, setLevel] = useState(100);
  const [busy, setBusy] = useState(false);
  const [msg, setMsg] = useState<[string, string]>(['', '']);

  useEffect(() => {
    api('/api/config').then((d) => {
      const v = Number((d.config || d).rf_level) || 100;
      setSaved(v); setLevel(v);
    }).catch(() => {});
  }, []);

  async function apply() {
    setBusy(true); setMsg(['', '']);
    try {
      const r = await postJSON('/api/config', { rf_level: level }, 25000);
      if (r.ok === false) throw new Error(r.error);
      setSaved(level); setMsg(['ok', 'Potência aplicada. O rádio volta em alguns segundos.']);
    } catch (e: any) { setMsg(['err', e.message]); }
    setBusy(false);
  }

  return (
    <section class="panel">
      <div class="panel-head"><h2>Potência do rádio</h2><b class="mono">{level}%</b></div>
      <input type="range" class="power-range" aria-label="Potência do rádio" min={10} max={100} step={5} value={level}
        disabled={!saved || busy} onInput={(e: any) => setLevel(Number(e.currentTarget.value))} />
      <p class="dim">100% é o máximo da placa e o padrão. Abaixe se o rádio fica muito perto do hotspot ou para esquentar menos. Se a recepção falhar, aumente. A porcentagem é aproximada, e algumas placas ignoram este ajuste.</p>
      <div class="btn-row"><button type="button" class="btn primary" disabled={!saved || busy || level === saved} onClick={apply}>{busy ? 'Aplicando...' : 'Aplicar'}</button></div>
      {msg[1] && <p class={msg[0]} role="status">{msg[1]}</p>}
    </section>
  );
}
