import { Fragment } from 'preact';
import { useState } from 'preact/hooks';
import { fmtTime } from '../api';
import { Lang, tr } from '../i18n';
import { normalizeCall, useQrzPhotoMap } from '../qrzPhoto';
import { Flag } from './Flag';
import { OperatorLinks } from './OperatorLinks';
import { SaveContact, useContacts } from './SaveContact';

const DAY_MS = 24 * 3600 * 1000;
const MAX_OPERATORS = 15;
const LABELS: Record<string, string> = { DSTAR: 'D-Star', YSF: 'C4FM / YSF' };

const modeLabel = (m?: string) => {
  const k = String(m || '').toUpperCase().replace('-', '');
  return LABELS[k] || k || '—';
};
const dur = (sec?: number) => {
  const s = Math.max(0, Math.round(Number(sec || 0)));
  return `${String(Math.floor(s / 60)).padStart(2, '0')}:${String(s % 60).padStart(2, '0')}`;
};

// Uma linha por operador (o mais recente em cima). Ao abrir, a linha 1 mostra 1-1, 1-2...
export function ActivityByOperator({ lang, history, mine, onNavigate }: { lang: Lang; history: any[]; mine?: string; onNavigate: (r: string) => void }) {
  const [open, setOpen] = useState<Record<string, boolean>>({});
  const book = useContacts();
  const since = Date.now() - DAY_MS;
  const groups = new Map<string, any[]>();
  for (const ev of history) {
    const at = Date.parse(ev.timestamp || '');
    if (at && at < since) continue;
    const key = normalizeCall(ev.callsign) || String(ev.dmr_id || '');
    if (!key) continue;
    if (!groups.has(key)) groups.set(key, []);
    groups.get(key)!.push(ev);
  }
  const rows = [...groups.entries()].slice(0, MAX_OPERATORS);
  const photos = useQrzPhotoMap(rows.map(([k]) => k));

  const status = (ev: any) => (
    <span class={`st-pill ${ev.direction === 'RF' ? 'rf' : 'net'}`}>{ev.direction === 'RF' ? 'Meu rádio' : 'Rede'}</span>
  );

  return (
    <section class="panel">
      <div class="panel-head">
        <h2>{tr(lang, 'recentQso')}</h2>
        <button type="button" class="btn sm" onClick={() => onNavigate('/history')}>Ver histórico completo</button>
      </div>
      {rows.length === 0 ? (
        <div class="dim" style="padding:10px 0">{tr(lang, 'noActivity')}</div>
      ) : (
        <div class="table-wrap">
          <table class="data">
            <thead>
              <tr>
                <th>Nº</th><th>País</th><th>Indicativo</th><th>Perfil</th><th>Nome</th><th>Cidade</th><th>Status</th>
                <th>Origem</th><th>Protocolo</th><th>Módulo</th><th>Horário</th><th>Tempo</th>
              </tr>
            </thead>
            <tbody>
              {rows.map(([key, evs], i) => {
                const ev = evs[0];
                const isOpen = Boolean(open[key]);
                const photo = photos[key] || ev.photo_url || '';
                const toggle = () => setOpen({ ...open, [key]: !isOpen });
                return (
                  <Fragment key={key}>
                    <tr>
                      <td><span class="row-num">{i + 1}</span></td>
                      <td>{ev.country_code ? <Flag code={ev.country_code} size={20} /> : '—'}</td>
                      <td>
                        <button type="button" class="op-toggle" aria-expanded={isOpen} onClick={toggle}
                          title={isOpen ? 'Fechar histórico' : 'Ver histórico deste operador'}>
                          <span class="op-arrow" aria-hidden="true">›</span>
                          {photo && <img class="mini-av" style="margin:0" src={photo} alt="" onError={(e: any) => { e.currentTarget.style.display = 'none'; }} />}
                          <b class="mono">{[ev.callsign, ev.call_module].filter(Boolean).join(' ')}</b>
                          <span class="dim">({evs.length})</span>
                        </button>
                      </td>
                      <td><span class="op-cell"><OperatorLinks callsign={ev.callsign} id={ev.dmr_id} /><SaveContact callsign={ev.callsign} name={ev.name || ev.talker_alias} mine={mine} book={book} /></span></td>
                      <td data-raw>{ev.name || ev.talker_alias || '—'}</td>
                      <td class="dim" data-raw>{[ev.city, ev.state_region].filter(Boolean).join(', ') || '—'}</td>
                      <td>{status(ev)}</td>
                      <td class="mono">{ev.gateway || '—'}</td>
                      <td>{modeLabel(ev.mode)}</td>
                      <td class="mono">{ev.module || ev.target || '—'}</td>
                      <td class="mono dim">{fmtTime(ev.timestamp)}</td>
                      <td class="mono">{dur(ev.duration)}</td>
                    </tr>
                    {isOpen && evs.map((e, n) => (
                      <tr key={`${key}-${n}`} class="sub">
                        <td colSpan={6}>{i + 1}-{n + 1}</td>
                        <td>{status(e)}</td>
                        <td class="mono">{e.gateway || '—'}</td>
                        <td>{modeLabel(e.mode)}</td>
                        <td class="mono">{e.module || e.target || '—'}</td>
                        <td class="mono">{fmtTime(e.timestamp)}</td>
                        <td class="mono">{dur(e.duration)}</td>
                      </tr>
                    ))}
                  </Fragment>
                );
              })}
            </tbody>
          </table>
        </div>
      )}
    </section>
  );
}
