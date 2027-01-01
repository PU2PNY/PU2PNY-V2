import { ComponentChildren, Fragment } from 'preact';
import { useEffect, useRef, useState } from 'preact/hooks';
import { api, fmtDateTime, fmtTime } from '../api';
import { normalizeCall, useQrzPhotoMap } from '../qrzPhoto';
import { Flag } from './Flag';
import { OperatorLinks } from './OperatorLinks';
import { SaveContact, useContacts } from './SaveContact';

const FILTERS = ['ALL', 'DMR', 'DSTAR', 'YSF', 'P25', 'NXDN', 'POCSAG', 'M17', 'FM'];
const LABELS: Record<string, string> = { ALL: 'Todos', DSTAR: 'D-STAR', YSF: 'C4FM/YSF' };
const PAGE = 25;
const EVENTS = 50;

const modeLabel = (m?: string) => {
  const k = String(m || '').toUpperCase().replace('-', '');
  return LABELS[k] || k || '—';
};
const dur = (sec?: number) => {
  const s = Math.max(0, Math.round(Number(sec || 0)));
  return `${String(Math.floor(s / 60)).padStart(2, '0')}:${String(s % 60).padStart(2, '0')}`;
};
/** Hoje mostra só a hora; antes disso, a data também. */
const when = (iso?: string) => (iso && new Date(iso).toDateString() !== new Date().toDateString() ? fmtDateTime(iso) : fmtTime(iso));

export interface StationList { rows: any[]; stations: number; total: number; counts: Record<string, number>; bytes: number; loading: boolean }
interface Opened { events: any[]; more: boolean; limit: number }

/**
 * Uma linha por estação, a mais recente em cima. O + abre as transmissões dela (1.1, 1.2...) e o − fecha.
 * scope "day" são as últimas 24 horas; "all" é tudo o que está guardado no hotspot.
 */
export function StationTable({ scope, title, note, actions, live, dash, version = 0 }: {
  scope: 'day' | 'all'; title: string; note?: (l: StationList) => string; actions?: (l: StationList) => ComponentChildren;
  live: { active: any; history: any[] }; dash?: any; version?: number;
}) {
  const [mode, setMode] = useState('ALL');
  const [query, setQuery] = useState('');
  const [limit, setLimit] = useState(PAGE);
  const [list, setList] = useState<StationList | null>(null);
  const [open, setOpen] = useState<Record<string, Opened>>({});
  const [failed, setFailed] = useState(false);
  const book = useContacts();
  const turn = useRef(0);
  const openRef = useRef(open);
  openRef.current = open;

  const q = query.trim();
  // Muda quando termina uma transmissão ou quando chegam nome e foto de alguém.
  const beat = (live?.history || []).slice(0, 12).map((e) => `${e.timestamp}${e.callsign}${e.name || ''}${e.photo_url || ''}`).join('|');

  const loadEvents = (key: string, max: number, m = mode) =>
    api(`/api/history/events?scope=${scope}&mode=${m}&key=${encodeURIComponent(key)}&limit=${max}`)
      .then((d) => ({ events: d.events || [], more: Boolean(d.more) && max < 1000, limit: max } as Opened));

  useEffect(() => {
    const mine = ++turn.current;
    const load = () => {
      api<StationList>(`/api/history/stations?scope=${scope}&mode=${mode}&limit=${limit}&q=${encodeURIComponent(q)}`)
        .then((d) => { if (mine === turn.current) { setList(d); setFailed(false); } })
        .catch(() => { if (mine === turn.current) setFailed(true); });
      Object.entries(openRef.current).forEach(([key, o]) => {
        loadEvents(key, o.limit).then((n) => { if (mine === turn.current) setOpen((x) => (x[key] ? { ...x, [key]: n } : x)); }).catch(() => {});
      });
    };
    const timer = window.setTimeout(load, 250);
    return () => clearTimeout(timer);
  }, [scope, mode, limit, q, beat, version, list?.loading]);

  // Enquanto o hotspot ainda lê o cartão, logo depois de ligar, a lista cresce sozinha.
  const [, again] = useState(0);
  useEffect(() => {
    if (!list?.loading && !failed) return;
    const iv = window.setInterval(() => {
      api<StationList>(`/api/history/stations?scope=${scope}&mode=${mode}&limit=${limit}&q=${encodeURIComponent(q)}`)
        .then((d) => { setList(d); setFailed(false); again((n) => n + 1); }).catch(() => {});
    }, 3000);
    return () => clearInterval(iv);
  }, [list?.loading, failed, scope, mode, limit, q]);

  const toggle = (key: string) => {
    if (open[key]) { const { [key]: _, ...rest } = open; setOpen(rest); return; }
    setOpen({ ...open, [key]: { events: [], more: false, limit: EVENTS } });
    loadEvents(key, EVENTS).then((n) => setOpen((x) => (x[key] ? { ...x, [key]: n } : x))).catch(() => {});
  };
  const moreEvents = (key: string, max: number) =>
    loadEvents(key, max).then((n) => setOpen((x) => (x[key] ? { ...x, [key]: n } : x))).catch(() => {});

  const rows = list?.rows || [];
  // A foto só é pedida quando a linha chega perto da tela.
  const body = useRef<HTMLTableSectionElement>(null);
  const [seen, setSeen] = useState<Set<string>>(() => new Set());
  const keys = rows.map((r) => r.key).join(',');
  useEffect(() => {
    if (!body.current) return;
    const io = new IntersectionObserver((list) => {
      const near = list.filter((x) => x.isIntersecting).map((x) => (x.target as HTMLElement).dataset.key || '');
      if (near.length) setSeen((old) => (near.every((k) => old.has(k)) ? old : new Set([...old, ...near])));
    }, { rootMargin: '200px' });
    for (const tr of Array.from(body.current.rows)) if (tr.dataset.key) io.observe(tr);
    return () => io.disconnect();
  }, [keys]);
  const photos = useQrzPhotoMap(rows.map((r) => r.key).filter((k) => seen.has(k)));
  const onAir = normalizeCall(live?.active?.callsign);
  const cfg = dash?.config || {};
  const ownGateway = cfg.callsign ? `${cfg.callsign} ${cfg.dstar_local_module || 'B'}` : '—';

  const status = (ev: any, air = false) => (
    <span class={`st-pill ${air ? 'tx' : ev.direction === 'RF' ? 'rf' : 'net'}`}>{air ? 'No ar' : ev.direction === 'RF' ? 'Meu rádio' : 'Rede'}</span>
  );
  const origin = (ev: any) => {
    const gw = String(ev.gateway || '').split(' ')[0].toUpperCase();
    const other = Boolean(gw && ev.callsign && gw !== String(ev.callsign).split('/')[0].toUpperCase());
    return <td class={`mono ${other ? 'gw-diff' : ''}`} title={other ? 'Gateway / Repetidora diferente do indicativo que transmitiu' : ''}>{ev.gateway || ownGateway}</td>;
  };
  const tail = (ev: any) => (
    <>
      <td><span class="proto-pill">{modeLabel(ev.mode)}</span></td>
      <td class="mono">{ev.module || ev.target || '—'}</td>
      <td class="mono dim">{when(ev.timestamp)}</td>
      <td class="mono">{dur(ev.duration)}</td>
    </>
  );

  return (
    <section class="panel">
      <div class="panel-head">
        <div>
          <h2>{title}</h2>
          {list && <div class="dim st-count">{`${list.total} transmissões · ${list.stations} indicativos`}{note && note(list) ? ` · ${note(list)}` : ''}</div>}
        </div>
        <div class="st-tools">
          <input
            type="search"
            class="st-search"
            value={query}
            onInput={(e: any) => { setQuery(e.currentTarget.value); setLimit(PAGE); }}
            placeholder="Buscar indicativo, nome, cidade ou gateway..."
            aria-label="Buscar indicativo, nome, cidade ou gateway..."
          />
          {list && actions?.(list)}
        </div>
      </div>

      <div class="profile-strip" style="margin-bottom:12px">
        {FILTERS.map((f) => (
          <button key={f} type="button" class={`prof-btn ${mode === f ? 'active' : ''}`} aria-pressed={mode === f}
            onClick={() => { setMode(f); setLimit(PAGE); setOpen({}); }}>
            <span>{LABELS[f] || f}</span>
            <small>{list?.counts?.[f] || 0}</small>
          </button>
        ))}
      </div>

      {rows.length === 0 ? (
        <div class="dim" style="padding:14px 0" role="status">
          {!list || list.loading ? 'Lendo o histórico...' : q || mode !== 'ALL' ? 'Nenhum registro encontrado para este filtro.' : 'Nenhuma transmissão registrada ainda.'}
          {(!list || list.loading) && <div class="skel" aria-hidden="true"><i /><i /><i /><i /><i /></div>}
        </div>
      ) : (
        <div class="table-wrap">
          <table class="data">
            <thead>
              <tr>
                <th>Nº</th><th>País</th><th>Status</th><th>Indicativo</th><th>Perfil</th><th>Nome</th>
                <th>Origem</th><th>Cidade</th><th>Protocolo</th><th>Módulo</th><th>Horário</th><th>Tempo</th>
              </tr>
            </thead>
            <tbody ref={body}>
              {rows.map((r, i) => {
                const ev = r.last;
                const o = open[r.key];
                const photo = photos[r.key] || (seen.has(r.key) && ev.photo_url) || '';
                const label = o ? 'Fechar histórico' : 'Ver histórico deste operador';
                return (
                  <Fragment key={r.key}>
                    <tr data-key={r.key} class={o ? 'opened' : ''}>
                      <td>
                        <span class="st-num">
                          <span class="row-num">{i + 1}</span>
                          <button type="button" class="st-toggle" aria-expanded={Boolean(o)} aria-label={`${label}: ${r.key}`} title={label} onClick={() => toggle(r.key)}>{o ? '−' : '+'}</button>
                        </span>
                      </td>
                      <td>{ev.country_code ? <Flag code={ev.country_code} size={22} /> : '—'}</td>
                      <td>{status(ev, onAir !== '' && onAir === r.key)}</td>
                      <td>
                        {photo && <img class="mini-av" src={photo} alt="" width={24} height={24} decoding="async" onError={(e: any) => { e.currentTarget.style.display = 'none'; }} />}
                        <b class="mono">{[ev.callsign || r.key, ev.call_module].filter(Boolean).join(' ')}</b>
                        {ev.dmr_id ? <span class="mono dim st-id">{ev.dmr_id}</span> : null}
                        <span class="dim st-id" data-raw>({r.count})</span>
                      </td>
                      <td><span class="op-cell"><OperatorLinks callsign={ev.callsign} id={ev.dmr_id} /><SaveContact callsign={ev.callsign} name={ev.name || ev.talker_alias} mine={cfg.callsign} book={book} /></span></td>
                      <td data-raw style="white-space:normal;max-inline-size:210px">{ev.name || ev.talker_alias || '—'}</td>
                      {origin(ev)}
                      <td class="dim" data-raw>{[ev.city, ev.state_region].filter(Boolean).join(', ') || '—'}</td>
                      {tail(ev)}
                    </tr>
                    {o && !o.events.length && <tr class="sub"><td colSpan={12}>Lendo o histórico...</td></tr>}
                    {o && o.events.map((e, n) => (
                      <tr key={`${r.key}-${n}`} class="sub">
                        <td colSpan={2}><span class="st-branch" aria-hidden="true">↳</span>{`${i + 1}.${n + 1}`}</td>
                        <td>{status(e)}</td>
                        <td class="mono" colSpan={3}>{[e.callsign || r.key, e.call_module].filter(Boolean).join(' ')}{e.talker_alias ? <span class="st-id" data-raw title="Talker Alias">{e.talker_alias}</span> : null}</td>
                        {origin(e)}
                        <td />
                        {tail(e)}
                      </tr>
                    ))}
                    {o?.more && (
                      <tr class="sub"><td colSpan={12}><button type="button" class="btn sm" onClick={() => moreEvents(r.key, Math.min(1000, o.limit * 2))}>Mostrar mais</button></td></tr>
                    )}
                  </Fragment>
                );
              })}
            </tbody>
          </table>
        </div>
      )}
      {list && list.stations > rows.length && limit < 1000 && (
        <div class="btn-row" style="justify-content:center;margin-top:12px">
          <button type="button" class="btn" onClick={() => setLimit(Math.min(1000, limit * 2))}>Mostrar mais</button>
        </div>
      )}
    </section>
  );
}
