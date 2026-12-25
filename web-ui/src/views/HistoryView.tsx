import { useState } from 'preact/hooks';
import { flagEmoji, fmtDateTime } from '../api';

const FILTERS = ['ALL', 'DMR', 'DSTAR', 'YSF', 'P25', 'NXDN', 'POCSAG', 'M17', 'FM'];
const FLABELS: Record<string, string> = {
  ALL: 'Todos', DMR: 'DMR', DSTAR: 'D-Star', YSF: 'YSF/C4FM',
  P25: 'P25', NXDN: 'NXDN', POCSAG: 'POCSAG', M17: 'M17', FM: 'FM',
};

export function HistoryView({ live }: { live: { active: any; history: any[] } }) {
  const [proto, setProto] = useState('ALL');
  const [query, setQuery] = useState('');

  const history = Array.isArray(live?.history) ? live.history : [];
  const counts: Record<string, number> = { ALL: history.length };
  history.forEach((ev) => {
    const m = String(ev.mode || '').toUpperCase().replace('-', '');
    counts[m] = (counts[m] || 0) + 1;
  });

  const rows = history.filter((ev) => {
    const m = String(ev.mode || '').toUpperCase().replace('-', '');
    if (proto !== 'ALL' && m !== proto) return false;
    if (query.trim()) {
      const q = query.trim().toLowerCase();
      const hay = `${ev.callsign || ''} ${ev.name || ''} ${ev.target || ''} ${ev.talker_alias || ''} ${ev.mode || ''}`.toLowerCase();
      if (!hay.includes(q)) return false;
    }
    return true;
  });

  const uniqueCalls = new Set(rows.map((r) => r.callsign).filter(Boolean)).size;

  return (
    <section class="panel">
      <div class="panel-head">
        <h2>Histórico de Transmissões ({rows.length} · {uniqueCalls} indicativos)</h2>
        <input
          style="padding:4px 9px;border-radius:5px;border:1px solid var(--border-strong);background:var(--surface-2);font-size:12px;inline-size:210px"
          value={query}
          onInput={(e: any) => setQuery(e.currentTarget.value)}
          placeholder="Buscar indicativo, nome ou TG..."
        />
      </div>

      {/* Protocol Filter Bar */}
      <div class="profile-strip" style="margin-bottom:12px">
        {FILTERS.map((f) => (
          <button
            key={f}
            type="button"
            class={`prof-btn ${proto === f ? 'active' : ''}`}
            onClick={() => setProto(f)}
          >
            <span>{FLABELS[f]}</span>
            <small>{counts[f] || 0}</small>
          </button>
        ))}
      </div>

      {rows.length === 0 ? (
        <div class="dim" style="padding:12px 0">Nenhum registro encontrado para este filtro.</div>
      ) : (
        <div class="table-wrap">
          <table class="data">
            <thead>
              <tr>
                <th>Data / Hora</th><th>Operador</th><th>Protocolo</th><th>Dir</th><th>Destino / TG</th><th>Slot</th><th>BER</th><th>RSSI</th><th>Duração</th>
              </tr>
            </thead>
            <tbody>
              {rows.map((ev, i) => (
                <tr key={i}>
                  <td class="mono dim">{fmtDateTime(ev.timestamp)}</td>
                  <td>
                    {ev.photo_url && <img class="mini-av" src={ev.photo_url} alt="" />}
                    <b class="mono">{ev.callsign}</b>
                    {ev.name ? <span class="dim"> · {ev.name}</span> : null}
                    {ev.country_code ? ` ${flagEmoji(ev.country_code)}` : ''}
                  </td>
                  <td class="mono">{ev.mode}</td>
                  <td><span class={`chip mono ${ev.direction === 'RF' ? 'live-rx' : ''}`}>{ev.direction || 'NET'}</span></td>
                  <td class="mono">{ev.target || '—'}</td>
                  <td class="mono">{ev.slot ? `TS${ev.slot}` : '—'}</td>
                  <td class="mono">{ev.ber != null ? `${Number(ev.ber).toFixed(1)}%` : '—'}</td>
                  <td class="mono">{ev.rssi ? `${ev.rssi} dBm` : '—'}</td>
                  <td class="mono">{ev.duration ? `${Number(ev.duration).toFixed(1)}s` : '—'}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  );
}
