import { useEffect, useState } from 'preact/hooks';
import { api, fmtTime, hzToMHz, postJSON, startOp } from '../api';
import { countryName, Flag } from '../components/Flag';
import { Lang, tr } from '../i18n';
import { normalizeCall, useQrzPhoto, useQrzPhotoMap } from '../qrzPhoto';

const ORDER = ['DMR', 'DSTAR', 'YSF', 'P25', 'NXDN', 'POCSAG', 'M17', 'FM'];
const LABELS: Record<string, string> = {
  DMR: 'DMR', DSTAR: 'D-Star', YSF: 'C4FM / YSF', P25: 'P25',
  NXDN: 'NXDN', POCSAG: 'POCSAG', M17: 'M17', FM: 'FM',
};
const TOT_LIMIT_SEC = 180;

function fmtDur(sec?: number): string {
  const s = Math.max(0, Math.round(Number(sec || 0)));
  const mm = String(Math.floor(s / 60)).padStart(2, '0');
  const ss = String(s % 60).padStart(2, '0');
  return `${mm}:${ss}`;
}

function SMeter({ rssi }: { rssi?: number }) {
  const val = rssi ?? -130;
  const bars = Math.max(0, Math.min(10, Math.round((val + 125) / 7)));
  return (
    <span class="smeter" title={rssi ? `${rssi} dBm` : 'Sem leitura RF'}>
      {Array.from({ length: 10 }, (_, i) => {
        const cls = i < bars ? (i >= 8 ? 'on pk' : i >= 6 ? 'on hi' : 'on') : '';
        return <i key={i} class={cls} style={{ blockSize: `${4 + i}px` }} />;
      })}
    </span>
  );
}

function NetQualityGraph({ netQ, conn }: { netQ: any; conn: any }) {
  const hist: any[] = Array.isArray(netQ?.history) ? netQ.history : [];
  const cur = netQ?.current || hist[hist.length - 1] || null;
  const lat = cur?.latency_ms != null ? Number(cur.latency_ms) : null;
  const loss = cur?.loss_pct != null ? Number(cur.loss_pct) : null;
  const jit = cur?.jitter_ms != null ? Number(cur.jitter_ms) : null;
  const wifiPct = conn?.wifi_signal ?? cur?.wifi_signal ?? null;
  const wifiDbm = conn?.wifi_rssi_dbm ?? cur?.wifi_rssi_dbm ?? null;

  // Map latency + loss to 0..100 position along the green -> yellow -> red bar
  let pinPct = 14;
  if (!conn?.internet || (loss != null && loss >= 30)) {
    pinPct = 94;
  } else if (lat != null) {
    pinPct = Math.max(6, Math.min(92, (lat / 160) * 85 + (loss || 0) * 1.5));
  }

  const pts = hist.length >= 2 ? hist : (cur ? [cur, cur] : []);
  const W = 280;
  const H = 44;
  const maxLat = Math.max(80, ...pts.map((p) => Number(p.latency_ms || 0)));
  const latPath = pts.map((p, i) => {
    const x = pts.length > 1 ? (i / (pts.length - 1)) * W : W / 2;
    const y = H - 4 - (Math.min(maxLat, Number(p.latency_ms || 0)) / maxLat) * (H - 10);
    return `${x.toFixed(1)},${y.toFixed(1)}`;
  }).join(' ');
  const wifiPath = pts.map((p, i) => {
    const x = pts.length > 1 ? (i / (pts.length - 1)) * W : W / 2;
    const y = H - 4 - (Math.min(100, Math.max(0, Number(p.wifi_signal || wifiPct || 0))) / 100) * (H - 10);
    return `${x.toFixed(1)},${y.toFixed(1)}`;
  }).join(' ');

  const healthColor = netQ?.health === 'best' ? 'ok' : netQ?.health === 'good' ? 'ok' : netQ?.health === 'poor' ? 'warn' : conn?.internet ? 'ok' : 'err';

  return (
    <div class="net-graph-box">
      <div class="net-graph-metrics">
        <span style="font-weight:800;font-size:11.5px">
          Qualidade Internet & Wi-Fi ·{' '}
          <span class={healthColor}>{netQ?.quality_label || (conn?.internet ? 'Conectada' : 'Offline')}</span>
        </span>
        <span class="mono dim" style="font-size:11px">
          LAT <b style="color:var(--text)">{lat != null ? `${lat.toFixed(1)} ms` : '—'}</b> ·
          PERDA <b style="color:var(--text)">{loss != null ? `${loss}%` : '—'}</b> ·
          JIT <b style="color:var(--text)">{jit != null ? `${jit.toFixed(1)} ms` : '—'}</b>
        </span>
      </div>
      <div class="net-grad-bar" title="Verde = ótima rota · Amarelo = atenção · Vermelho = instável">
        <span class="net-grad-pin" style={{ left: `${pinPct}%` }} />
      </div>
      <svg class="spark-svg" viewBox={`0 0 ${W} ${H}`} preserveAspectRatio="none" aria-label="Gráfico Internet e Wi-Fi">
        <line x1="0" y1={H / 2} x2={W} y2={H / 2} stroke="rgba(148,163,184,0.16)" stroke-dasharray="3 3" />
        {wifiPath && (
          <polyline fill="none" stroke="#38bdf8" stroke-width="1.6" stroke-opacity="0.7" points={wifiPath} />
        )}
        {latPath && (
          <polyline fill="none" stroke="#10b981" stroke-width="2" points={latPath} />
        )}
      </svg>
      <div style="display:flex;justify-content:space-between;gap:8px;font-size:10.5px;margin-top:3px" class="dim mono">
        <span><i style="display:inline-block;width:8px;height:2px;background:#10b981;vertical-align:middle;margin-right:4px" />Latência Internet</span>
        <span>
          <i style="display:inline-block;width:8px;height:2px;background:#38bdf8;vertical-align:middle;margin-right:4px" />
          Wi-Fi: {conn?.wifi_ssid ? `${conn.wifi_ssid} (${wifiPct ?? '—'}%${wifiDbm ? ` · ${wifiDbm} dBm` : ''})` : conn?.ethernet ? 'Cabo Ethernet' : 'Modo AP'}
        </span>
      </div>
    </div>
  );
}

interface Props {
  lang: Lang;
  dash: any;
  live: { active: any; history: any[] };
  onNavigate: (route: string) => void;
  onRefreshDash: () => void;
}

export function LiveView({ lang, dash, live, onNavigate, onRefreshDash }: Props) {
  const [profiles, setProfiles] = useState<Record<string, any>>({});
  const [ownOp, setOwnOp] = useState<any>(null);
  const [activeOp, setActiveOp] = useState<any>(null);
  const [elapsed, setElapsed] = useState(0);
  const [imgErrUrl, setImgErrUrl] = useState('');

  const cfg = dash?.config || {};
  const conn = dash?.connectivity || {};
  const tel = dash?.telemetry || {};
  const active = live?.active || null;
  const history = Array.isArray(live?.history) ? live.history : [];

  const loadProfiles = () => {
    api('/api/protocol/profiles').then((d) => setProfiles(d.profiles || {})).catch(() => {});
  };

  useEffect(() => {
    loadProfiles();
  }, [cfg.protocol]);

  useEffect(() => {
    if (cfg.callsign) {
      api(`/api/operator/lookup?q=${encodeURIComponent(cfg.callsign)}`)
        .then((d) => setOwnOp(d.operator || null))
        .catch(() => {});
    }
  }, [cfg.callsign]);

  useEffect(() => {
    if (!active?.callsign) {
      setActiveOp(null);
      setElapsed(0);
      return;
    }
    if (active.photo_url || active.name) {
      setActiveOp({
        callsign: active.callsign, name: active.name, id: active.dmr_id,
        city: active.city, state: active.state_region, country: active.country,
        country_code: active.country_code, photo_url: active.photo_url,
      });
    } else {
      api(`/api/operator/lookup?q=${encodeURIComponent(active.callsign)}`)
        .then((d) => setActiveOp(d.operator || null))
        .catch(() => {});
    }
    const startMs = Date.parse(active.timestamp || '') || Date.now();
    const tick = () => setElapsed(Math.max(0, Math.floor((Date.now() - startMs) / 1000)));
    tick();
    const iv = window.setInterval(tick, 1000);
    return () => clearInterval(iv);
  }, [active?.callsign, active?.timestamp, active?.photo_url]);

  async function switchProfile(proto: string) {
    const prof = profiles[proto];
    if (!prof || !prof.rx_hz) {
      onNavigate(`/protocols?protocol=${proto}`);
      return;
    }
    if (String(cfg.protocol || '').toUpperCase() === proto) return;
    const srvLabel = [prof.server_name, prof.module].filter(Boolean).join(' ');
    const op = startOp(
      `Conectando em ${LABELS[proto]}`,
      `Trocando para ${LABELS[proto]}${srvLabel ? ` (${srvLabel})` : ''}... Aguarde o aviso de voz no rádio.`
    );
    try {
      const r = await postJSON('/api/protocol/profiles', { action: 'activate', protocol: proto }, 30000);
      op.step(`Ligando servidor ${srvLabel || LABELS[proto]} e confirmando conexão...`, 60);
      for (let i = 0; i < 15; i++) {
        await new Promise((res) => setTimeout(res, 1000));
        const st = await api('/api/protocol/status').catch(() => null);
        if (st?.connected) {
          op.done(`Conectado em ${LABELS[proto]}${srvLabel ? ` · ${srvLabel}` : ''}!`, 900);
          onRefreshDash();
          loadProfiles();
          return;
        }
      }
      op.done(r.message || `${LABELS[proto]} ativado.`, 1200);
      onRefreshDash();
      loadProfiles();
    } catch (e: any) {
      op.error(e.message);
    }
  }

  const shownOp = active ? (activeOp || { callsign: active.callsign, name: active.name || active.talker_alias, photo_url: active.photo_url }) : ownOp;
  const shownCall = active?.callsign || cfg.callsign || 'PU2PNY';
  const xlxPhoto = useQrzPhoto(shownCall);
  const rowPhotos = useQrzPhotoMap(history.slice(0, 12).map((ev) => ev.callsign || ''));
  const shownPhoto = xlxPhoto || active?.photo_url || shownOp?.photo_url || '';
  const photoVisible = Boolean(shownPhoto) && shownPhoto !== imgErrUrl;
  const shownName = active?.name || shownOp?.name || active?.talker_alias || cfg.operator_name || '';
  const shownCityState = [active?.city || shownOp?.city, active?.state_region || shownOp?.state].filter(Boolean).join(', ');
  const shownCC = active?.country_code || shownOp?.country_code || '';
  const shownCountry = countryName(shownCC, active?.country || shownOp?.country);
  const activeProto = String(cfg.protocol || '').toUpperCase();
  const isRF = Boolean(active && String(active.direction || '').toUpperCase() === 'RF');
  const ownerCall = String(cfg.callsign || '').toUpperCase().trim();
  const isOwnerTX = Boolean(isRF && ownerCall && String(active?.callsign || '').toUpperCase().trim() === ownerCall);
  const boardLabel = dash?.hardware?.mmdvm?.board_label || '';

  // TOT 180s neon escalation strictly for hotspot owner's RF TX:
  // 150-169s: amarelo neon | 170-174s: vermelho neon aceso | 175-180s: piscando vermelho neon
  const totRemaining = Math.max(0, TOT_LIMIT_SEC - elapsed);
  const totPct = Math.min(100, (elapsed / TOT_LIMIT_SEC) * 100);
  let totClass = '';
  let totBanner = '';
  if (isOwnerTX) {
    if (elapsed >= 175) {
      totClass = 'tot-flash';
      totBanner = `TOT CRÍTICO: desconectando em ${totRemaining}s!`;
    } else if (elapsed >= 170) {
      totClass = 'tot-crit';
      totBanner = `ATENÇÃO TOT: faltam ${totRemaining}s para o limite de 3 min!`;
    } else if (elapsed >= 150) {
      totClass = 'tot-warn';
      totBanner = `Aviso de tempo (TOT): faltam ${totRemaining}s para completar 3 min`;
    }
  }

  const heroClass = `panel live-hero ${active ? (isRF ? 'state-rf' : 'state-net') : ''} ${totClass}`;
  const gwDisplay = active?.gateway || (cfg.callsign ? `${cfg.callsign} ${cfg.dstar_local_module || 'B'}` : '—');
  const modDisplay = active?.module || active?.target || (cfg.module ? `Módulo ${cfg.module}` : cfg.server_name || '—');

  return (
    <>
      {/* Quick Mode Switcher */}
      <section class="panel" style="padding:10px 14px">
        <div class="panel-head" style="margin-bottom:8px;padding-bottom:6px">
          <h2>{tr(lang, 'profilesQuick')}</h2>
          <span class="mono dim" style="font-size:11.5px">
            {cfg.rx_hz ? `${hzToMHz(cfg.rx_hz)} MHz · ${cfg.use_mode === 'repeater' ? 'Repetidora (Duplex)' : 'Hotspot (Simplex)'}` : 'Nenhum modo configurado'}
          </span>
        </div>
        <div class="profile-strip">
          {ORDER.map((p) => {
            const prof = profiles[p];
            const configured = !!(prof && prof.rx_hz);
            const isActive = activeProto === p;
            return (
              <button
                key={p}
                type="button"
                class={`prof-btn ${isActive ? 'active' : configured ? '' : 'unconf'}`}
                onClick={() => switchProfile(p)}
                title={configured ? `Trocar para ${LABELS[p]} (${(prof.rx_hz / 1e6).toFixed(4)} MHz)` : `Configurar ${LABELS[p]}`}
              >
                <span class={`led ${isActive ? 'g' : configured ? 'y' : 'm'}`} />
                <span>{LABELS[p]}</span>
                {configured ? <small>{(prof.rx_hz / 1e6).toFixed(3)}</small> : <small>+</small>}
              </button>
            );
          })}
        </div>
      </section>

      <div class="grid-live">
        {/* Live Operator Broadcast Console Card (with circular glowing QRZ photo & TOT 180s neon) */}
        <section class={heroClass}>
          <div class="panel-head">
            <div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap">
              <span class={`chip mono ${active ? (isRF ? 'live-rx' : 'live-tx') : 'live-stby'}`}>
                <span class={`led ${active ? (isRF ? 'g' : 'r') : 'm'}`} />
                {active ? (isRF ? 'NO AR · SEU RÁDIO (RF)' : 'NO AR · RECEBENDO DA REDE') : tr(lang, 'standby')}
              </span>
              <span class="proto-pill">{active?.mode || LABELS[activeProto] || '—'}</span>
              {active?.slot ? <span class="chip mono">Slot {active.slot}</span> : null}
            </div>
            <span class="mono" style={`font-size:13px;font-weight:800;color:${totClass === 'tot-warn' ? 'var(--neon-yellow)' : totClass ? 'var(--neon-red)' : 'var(--text)'}`}>
              {active ? fmtDur(elapsed) : '00:00'}
            </span>
          </div>

          <div class="op-hero-grid xlx-hero">
            <div class={`operator-visual ${photoVisible ? 'qrz-photo-active' : ''}`}>
              {photoVisible ? (
                <img
                  key={shownPhoto}
                  class="tx-qrz-photo-target is-qrz-photo"
                  src={shownPhoto}
                  alt={shownCall}
                  loading="eager"
                  decoding="async"
                  onError={() => setImgErrUrl(shownPhoto)}
                />
              ) : active ? (
                <img
                  class="tx-qrz-photo-target"
                  src="/talking-radio.gif"
                  alt="Transmitindo agora"
                  loading="eager"
                  decoding="async"
                />
              ) : (
                <span class="operator-visual-fallback">{shownCall.slice(0, 6)}</span>
              )}
              <span class="signal-ring" />
            </div>
            <div style="min-inline-size:0">
              <div class="op-call">{shownCall}</div>
              {shownName && <div class="op-name">{shownName}</div>}
              {(shownCityState || shownCountry) && (
                <div class="op-qth">
                  {shownCC && <Flag code={shownCC} size={20} />}
                  <span>{[shownCityState, shownCountry].filter(Boolean).join(' · ')}</span>
                </div>
              )}
              <div class="op-meta">
                <span class="chip mono">ID {active?.dmr_id || shownOp?.id || cfg.dmr_id || '—'}</span>
                {active?.target ? <span class="chip mono">{active.target}</span> : null}
                {active?.talker_alias && active.talker_alias !== shownName ? <span class="chip">{active.talker_alias}</span> : null}
              </div>
            </div>
          </div>

          {/* TOT 180s live bar when owner transmits on RF */}
          {isOwnerTX && (
            <div class="tot-bar-wrap">
              <div class="tot-bar-head">
                <span style={totClass === 'tot-warn' ? 'color:var(--neon-yellow)' : totClass ? 'color:var(--neon-red)' : 'color:var(--green)'}>
                  {totBanner || `Tempo limite de transmissão (TOT 3 min) · restam ${fmtDur(totRemaining)}`}
                </span>
                <span class="mono">{fmtDur(elapsed)} / 03:00</span>
              </div>
              <div class="tot-track">
                <div class="tot-fill" style={{ inlineSize: `${totPct}%` }} />
              </div>
            </div>
          )}

          {/* Dense 3-box console strip (XLX-Modern-Dashboard style) + RF stats */}
          <div class="grid-4" style="margin-top:12px">
            <div class="stat-box">
              <small>Gateway / Repetidora</small>
              <strong style="font-size:13.5px">{gwDisplay}</strong>
            </div>
            <div class="stat-box">
              <small>Módulo / Destino</small>
              <strong style="font-size:13.5px">{modDisplay}</strong>
            </div>
            <div class="stat-box">
              <small>Qualidade (BER)</small>
              <strong class={active?.ber > 5 ? 'err' : active?.ber > 1.5 ? 'warn' : 'ok'}>
                {active?.ber != null ? `${Number(active.ber).toFixed(1)}%` : '0.0%'}
              </strong>
            </div>
            <div class="stat-box">
              <small>{tr(lang, 'signal')}</small>
              <div style="display:flex;align-items:center;gap:6px;margin-top:4px">
                <strong style="font-size:13.5px;margin:0">{active?.rssi ? `${active.rssi} dBm` : '—'}</strong>
                <SMeter rssi={active?.rssi} />
              </div>
            </div>
          </div>
        </section>

        {/* Right column: Station Status + Live Internet & Wi-Fi Quality Graph */}
        <section class="panel" style="display:flex;flex-direction:column;justify-content:space-between">
          <div>
            <div class="panel-head">
              <h2>Status do Hotspot</h2>
              <span class={`chip ${dash?.radio_active ? 'live-rx' : 'live-stby'}`}>
                <span class={`led ${dash?.radio_active ? 'g' : 'y'}`} />
                {dash?.radio_active ? 'Rádio Online' : 'Rádio Parado'}
              </span>
            </div>
            <div class="kv-list">
              <div class="kv">
                <span>Servidor conectado</span>
                <b class="mono">
                  {dash?.network_runtime?.linked_to || cfg.server_name || '—'}
                  {cfg.module && (activeProto === 'DSTAR' || activeProto === 'M17' || cfg.network_kind === 'XLX') ? ` · Mod ${cfg.module}` : ''}
                </b>
              </div>
              <div class="kv">
                <span>Frequência / Acesso</span>
                <b class="mono">
                  {cfg.rx_hz ? `${(cfg.rx_hz / 1e6).toFixed(4)} MHz` : '—'} · {cfg.public === false ? 'Privado' : 'Público'}
                </b>
              </div>
              <div class="kv">
                <span>Sintonia (BER)</span>
                <b class={dash?.ber_auto?.status === 'tuning' ? 'warn' : 'ok'}>
                  {dash?.ber_auto?.status === 'tuning' ? `Ajustando (${cfg.rx_offset ?? 0} Hz)` : `Alinhado (${cfg.rx_offset ?? 0} Hz)`}
                  {dash?.ber_auto?.avg_ber ? ` · ${dash.ber_auto.avg_ber}%` : ''}
                </b>
              </div>
              <div class="kv">
                <span>Processador / Temp / RAM</span>
                <b class="mono">
                  {tel.cpu_percent ?? '—'}% · {tel.temperature >= 0 ? `${tel.temperature} °C` : '—'} ·{' '}
                  {tel.memory_percent != null ? `${Number(tel.memory_percent).toFixed(1)}%` : '—'}
                </b>
              </div>
              <div class="kv">
                <span>Endereço IP / Listas</span>
                <b class="mono">{(conn.ipv4 || [])[0] || '—'}{dash?.hosts_last_sync ? ` · Sync ${fmtTime(dash.hosts_last_sync)}` : ''}</b>
              </div>
              {boardLabel && (
                <div class="kv">
                  <span>Placa MMDVM</span>
                  <b class="mono ok">{boardLabel}</b>
                </div>
              )}
            </div>
          </div>

          <NetQualityGraph netQ={dash?.net_quality} conn={conn} />
        </section>
      </div>

      {/* Recent Activity Table (XLX-Modern-Dashboard full columns) */}
      <section class="panel">
        <div class="panel-head">
          <h2>{tr(lang, 'recentQso')}</h2>
          <button type="button" class="btn sm" onClick={() => onNavigate('/history')}>Ver histórico completo →</button>
        </div>
        {history.length === 0 ? (
          <div class="dim" style="padding:10px 0">{tr(lang, 'noActivity')}</div>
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
                  <th>Tempo TX</th>
                </tr>
              </thead>
              <tbody>
                {history.slice(0, 12).map((ev, i) => {
                  const gwBase = String(ev.gateway || '').split(' ')[0].toUpperCase();
                  const callBase = String(ev.callsign || '').split('/')[0].toUpperCase();
                  const gwDiff = Boolean(gwBase && callBase && gwBase !== callBase);
                  const cityStr = [ev.city, ev.state_region].filter(Boolean).join(', ');
                  const avUrl = rowPhotos[normalizeCall(ev.callsign)] || ev.photo_url || '';
                  return (
                    <tr key={`${ev.timestamp}-${i}`}>
                      <td><span class="row-num">{i + 1}</span></td>
                      <td>{ev.country_code ? <Flag code={ev.country_code} size={20} /> : '—'}</td>
                      <td>
                        <span class={`st-pill ${ev.direction === 'RF' ? 'rf' : 'net'}`}>
                          {ev.direction === 'RF' ? 'RF Local' : 'Rede'}
                        </span>
                      </td>
                      <td>
                        {avUrl && <img class="mini-av" src={avUrl} alt="" onError={(e: any) => { e.currentTarget.style.display = 'none'; }} />}
                        <b class="mono">{ev.callsign}</b>
                      </td>
                      <td class="mono dim">{ev.suffix || ev.mode || '—'}</td>
                      <td>{ev.name || ev.talker_alias || '—'}</td>
                      <td class={`mono ${gwDiff ? 'gw-diff' : ''}`} title={gwDiff ? 'Transmitido via repetidora ou gateway diferente do indicativo' : ''}>
                        {ev.gateway || '—'}
                      </td>
                      <td class="dim">{cityStr || '—'}</td>
                      <td><span class="proto-pill">{LABELS[String(ev.mode || '').toUpperCase().replace('-', '')] || ev.mode || '—'}</span></td>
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
    </>
  );
}
