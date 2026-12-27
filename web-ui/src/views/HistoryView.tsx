import { useState } from 'preact/hooks';
import { fmtTime } from '../api';
import { Flag } from '../components/Flag';
import { Lang, tr } from '../i18n';
import { normalizeCall, useQrzPhotoMap } from '../qrzPhoto';

const FILTERS = ['ALL', 'DMR', 'DSTAR', 'YSF', 'P25', 'NXDN', 'POCSAG', 'M17', 'FM'];
const FLABELS: Record<string, string> = {
  ALL: 'Todos', DMR: 'DMR', DSTAR: 'D-STAR', YSF: 'C4FM/YSF',
  P25: 'P25', NXDN: 'NXDN', POCSAG: 'POCSAG', M17: 'M17', FM: 'FM',
};

function fmtDur(sec?: number): string {
  const s = Math.max(0, Math.round(Number(sec || 0)));
  const mm = String(Math.floor(s / 60)).padStart(2, '0');
  const ss = String(s % 60).padStart(2, '0');
  return `${mm}:${ss}`;
}

export function HistoryView({ lang, dash, live }: { lang: Lang; dash?: any; live: { active: any; history: any[] } }) {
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
      const hay = `${ev.callsign || ''} ${ev.name || ''} ${ev.city || ''} ${ev.gateway || ''} ${ev.module || ''} ${ev.target || ''} ${ev.talker_alias || ''} ${ev.mode || ''}`.toLowerCase();
      if (!hay.includes(q)) return false;
    }
    return true;
  });

  const qrzPhotos = useQrzPhotoMap(rows.slice(0, 24).map((r) => r.callsign || ''));
  const uniqueCalls = new Set(rows.map((r) => r.callsign).filter(Boolean)).size;
  const activeCall = String(live?.active?.callsign || '').toUpperCase();

  return (
    <section class="panel">
      <div class="panel-head">
        <div>
          <h2 style="font-size:15px">{tr(lang, 'recentQso')}</h2>
          <div class="dim" style="font-size:11.5px;margin-top:2px">
            {rows.length} transmissões · {uniqueCalls} indicativos
          </div>
        </div>
        <input
          style="padding:6px 10px;border-radius:7px;border:1px solid var(--border-strong);background:var(--surface-2);font-size:12px;inline-size:230px"
          value={query}
          onInput={(e: any) => setQuery(e.currentTarget.value)}
          placeholder="Buscar indicativo, nome, cidade ou gateway..."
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
        <div class="dim" style="padding:14px 0">Nenhum registro encontrado para este filtro.</div>
      ) : (
        <div class="table-wrap">
          <table class="data">
            <thead>
              <tr>
                <th>Nº</th>
                <th>País</th>
                <th>Status</th>
                <th>Indicativo</th>
                <th>Sufixo</th>
                <th>Nome</th>
                <th>Gateway / Repetidora</th>
                <th>Cidade</th>
                <th>Protocolo</th>
                <th>Módulo</th>
                <th>Horário TX</th>
                <th>Tempo de TX</th>
              </tr>
            </thead>
            <tbody>
              {rows.map((ev, i) => {
                const modeKey = String(ev.mode || '').toUpperCase().replace('-', '');
                const gwBase = String(ev.gateway || '').split(' ')[0].toUpperCase();
                const callBase = String(ev.callsign || '').split('/')[0].toUpperCase();
                const gwDiff = Boolean(gwBase && callBase && gwBase !== callBase);
                const isLiveNow = activeCall && activeCall === String(ev.callsign || '').toUpperCase() && i === 0;
                const cityStr = [ev.city, ev.state_region].filter(Boolean).join(', ');
                const avUrl = qrzPhotos[normalizeCall(ev.callsign)] || ev.photo_url || '';
                return (
                  <tr key={`${ev.timestamp}-${i}`}>
                    <td><span class="row-num">{i + 1}</span></td>
                    <td>{ev.country_code ? <Flag code={ev.country_code} size={22} /> : '—'}</td>
                    <td>
                      <span class={`st-pill ${isLiveNow ? 'tx' : ev.direction === 'RF' ? 'rf' : 'net'}`}>
                        {isLiveNow ? '● TX' : ev.direction === 'RF' ? 'Online · RF' : 'Online'}
                      </span>
                    </td>
                    <td>
                      {avUrl && (
                        <img
                          class="mini-av"
                          src={avUrl}
                          alt=""
                          onError={(e: any) => { e.currentTarget.style.display = 'none'; }}
                        />
                      )}
                      <b class="mono" style="text-decoration:underline;text-underline-offset:3px">{ev.callsign}</b>
                      {ev.dmr_id ? <span class="mono dim" style="font-size:10.5px;margin-left:5px">{ev.dmr_id}</span> : null}
                    </td>
                    <td class="mono dim">{ev.suffix || modeKey || '—'}</td>
                    <td style="white-space:normal;max-inline-size:210px">{ev.name || ev.talker_alias || '—'}</td>
                    <td class={`mono ${gwDiff ? 'gw-diff' : ''}`} title={gwDiff ? 'Gateway / Repetidora diferente do indicativo que transmitiu' : ''}>
                      {ev.gateway || (dash?.config?.callsign ? `${dash.config.callsign} ${dash.config.dstar_local_module || 'B'}` : '—')}
                      {gwDiff && <span class="chip warn-chip" style="margin-left:6px;padding:1px 6px;font-size:9.5px">RPT/GW</span>}
                    </td>
                    <td class="dim">{cityStr || '—'}</td>
                    <td><span class="proto-pill">{FLABELS[modeKey] || ev.mode || '—'}</span></td>
                    <td class="mono">{ev.module || ev.target || '—'}</td>
                    <td class="mono dim">{fmtTime(ev.timestamp)}</td>
                    <td class="mono">{fmtDur(ev.duration)}</td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}
    </section>
  );
}
