import { useEffect, useState } from 'preact/hooks';
import { api, hzToMHz, postJSON, startOp } from '../api';
import { countryName, Flag } from '../components/Flag';
import { Lang, tr } from '../i18n';
import { useQrzPhoto } from '../qrzPhoto';
import { accessName } from '../components/AccessPanel';
import { radioBusyNow } from '../watch';
import { LinkBar } from '../components/LinkBar';
import { ActivityByOperator } from '../components/ActivityByOperator';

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

// Onde a conversa está: no D-Star o módulo do refletor, no DMR o TG, no C4FM o DG-ID.
function destination(ev: any, link: any): [string, string] {
  const mode = String(ev?.mode || '').toUpperCase().replace('-', '');
  const tg = String(ev?.target || '').replace(/^TG\s*/i, '');
  if (mode === 'DSTAR' || mode === 'M17') return ['Módulo do refletor', ev?.module || '—'];
  if (mode === 'YSF') return ['DG-ID', String(ev?.module || '').replace(/^DG-/, '') || '—'];
  if (mode === 'DMR') {
    const mod = /^XLX/i.test(link?.server || '') && link?.dest_kind === 'module' && link.dest ? ` · módulo ${link.dest}` : '';
    return ['TG', tg ? `${tg}${mod}` : '—'];
  }
  if (mode === 'P25' || mode === 'NXDN') return ['TG', tg || '—'];
  return ['Destino', ev?.target || ev?.module || '—'];
}

function PowerBars({ level, on }: { level: number; on: boolean }) {
  return (
    <span class="smeter" aria-hidden="true">
      {Array.from({ length: 10 }, (_, i) => (
        <i key={i} class={on && i < Math.round(level / 10) ? 'on tx' : ''} style={{ blockSize: `${4 + i}px` }} />
      ))}
    </span>
  );
}

function SMeter({ rssi }: { rssi?: number }) {
  const val = rssi || -130;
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

  const healthColor = netQ?.health === 'best' ? 'ok' : netQ?.health === 'good' ? 'ok' : netQ?.health === 'poor' ? 'warn' : netQ?.health === 'terrible' ? 'err' : conn?.internet ? 'ok' : 'err';

  return (
    <div class="net-graph-box">
      <div class="net-graph-metrics">
        <span style="font-weight:800;font-size:11.5px">
          Internet:{' '}
          <span class={healthColor}>{netQ?.quality_label || (conn?.internet ? 'Conectada' : 'Offline')}</span>
        </span>
        <span class="mono dim" style="font-size:11px">
          Resposta <b style="color:var(--text)">{lat != null ? `${lat.toFixed(0)} ms` : '—'}</b>
          {loss ? <> · Perda <b style="color:var(--text)">{loss}%</b></> : null}
        </span>
      </div>
      <div class="net-grad-bar" title="Verde = ótima rota · Amarelo = atenção · Vermelho = instável">
        <span class="net-grad-pin" style={{ left: `${pinPct}%` }} />
      </div>
      <svg class="spark-svg" viewBox={`0 0 ${W} ${H}`} preserveAspectRatio="none" aria-label="Gráfico Internet e Wi-Fi">
        <line x1="0" y1={H / 2} x2={W} y2={H / 2} stroke="rgba(148,163,184,0.16)" stroke-dasharray="3 3" />
        {wifiPath && (
          <polyline fill="none" stroke="var(--accent)" stroke-width="1.6" stroke-opacity="0.7" points={wifiPath} />
        )}
        {latPath && (
          <polyline fill="none" stroke="var(--green)" stroke-width="2" points={latPath} />
        )}
      </svg>
      <div style="display:flex;justify-content:space-between;gap:8px;font-size:10.5px;margin-top:3px" class="dim mono">
        <span><i style="display:inline-block;width:8px;height:2px;background:var(--green);vertical-align:middle;margin-right:4px" />Internet</span>
        <span>
          <i style="display:inline-block;width:8px;height:2px;background:var(--accent);vertical-align:middle;margin-right:4px" />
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

  const shownOp = active ? (activeOp || {}) : {};
  const shownCall = active?.callsign || '';
  const xlxPhoto = useQrzPhoto(shownCall);
  const shownPhoto = xlxPhoto || active?.photo_url || shownOp?.photo_url || '';
  const photoVisible = Boolean(shownPhoto) && shownPhoto !== imgErrUrl;
  // o GIF só entra quando já se sabe que o operador não tem foto
  const noPhoto = active && !photoVisible && (active.photo_state === 'none' || elapsed >= 12 || shownPhoto === imgErrUrl && Boolean(shownPhoto));
  const shownName = active?.name || shownOp?.name || active?.talker_alias || '';
  const shownCityState = [active?.city || shownOp?.city, active?.state_region || shownOp?.state].filter(Boolean).join(', ');
  const shownCC = active?.country_code || shownOp?.country_code || '';
  const shownCountry = countryName(shownCC, active?.country || shownOp?.country);
  const activeProto = String(cfg.protocol || '').toUpperCase();
  const isRF = Boolean(active && String(active.direction || '').toUpperCase() === 'RF');
  const ownerCall = String(cfg.callsign || '').toUpperCase().trim();
  const isOwnerTX = Boolean(isRF && ownerCall && String(active?.callsign || '').toUpperCase().trim() === ownerCall);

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

  const heroClass = `panel live-hero ${active ? (isRF ? 'state-rf' : 'state-net') : 'state-wait'} ${totClass}`;
  const gwDisplay = active?.gateway || '—';
  const [destLabel, destValue] = destination(active, dash?.link);
  const radioOff = dash?.link?.reason === 'radio_off';
  async function turnRadioOn() {
    radioBusyNow();
    const op = startOp(tr(lang, 'radioOn'), 'Ligando a placa MMDVM...');
    try {
      const r = await postJSON('/api/system', { action: 'operational-on' }, 35000);
      op.done(r.message || 'Rádio ligado.');
      onRefreshDash();
    } catch (e: any) { op.error(e.message); }
  }
  const rfLevel = Number(cfg.rf_level) || 100;
  const hotspotTX = Boolean(active && !isRF);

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

      <LinkBar link={dash?.link} />

      <div class="grid-live">
        {/* Live Operator Broadcast Console Card (with circular glowing QRZ photo & TOT 180s neon) */}
        <section class={heroClass}>
          <div class="panel-head">
            <div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap">
              <span class={`chip mono ${active ? (isRF ? 'live-rx' : 'live-tx') : 'live-stby'}`}>
                <span class={`led ${active ? (isRF ? 'g' : 'r') : 'm'}`} />
                {active ? (isRF ? tr(lang, 'fromRadio') : tr(lang, 'fromNet')) : tr(lang, radioOff ? 'radioOff' : 'ready')}
              </span>
              <span class="proto-pill">{active?.mode || LABELS[activeProto] || '—'}</span>
              {active?.slot ? <span class="chip mono">Slot {active.slot}</span> : null}
            </div>
            <span class="mono" style={`font-size:13px;font-weight:800;color:${totClass === 'tot-warn' ? 'var(--neon-yellow)' : totClass ? 'var(--neon-red)' : 'var(--text)'}`}>
              {active ? fmtDur(elapsed) : ''}
            </span>
          </div>

          {!active && radioOff ? (
            <div class="wait-box off" role="status">
              <span class="wait-tile" aria-hidden="true">
                <svg viewBox="0 0 48 48" width="52" height="52" fill="none" stroke="currentColor" stroke-width="2.6" stroke-linecap="round">
                  <path d="M24 8v16M14.500 14a14 14 0 1 0 19 0" />
                </svg>
              </span>
              <div>
                <div class="wait-title">{tr(lang, 'radioOff')}</div>
                <div class="wait-sub">{tr(lang, 'radioOffText')}</div>
                <button type="button" class="btn good" style="margin-top:10px" onClick={turnRadioOn}>{tr(lang, 'radioOn')}</button>
              </div>
            </div>
          ) : !active ? (
            <div class="wait-box" role="status">
              <span class="wait-tile" aria-hidden="true">
                <svg viewBox="0 0 48 48" width="52" height="52" fill="none" stroke="currentColor" stroke-width="2.6" stroke-linecap="round">
                  <path d="M24 22v20M17 42h14" />
                  <circle cx="24" cy="18" r="3.4" fill="currentColor" stroke="none" />
                  <path d="M16.5 25.5a10.6 10.6 0 0 1 0-15M31.500 10.500a10.600 10.600 0 0 1 0 15M11.300 30.700a18 18 0 0 1 0-25.400M36.700 5.300a18 18 0 0 1 0 25.400" />
                </svg>
              </span>
              <div>
                <div class="wait-title">{tr(lang, 'waiting')}</div>
                <div class="wait-sub">
                  {[LABELS[activeProto], cfg.rx_hz ? `${(cfg.rx_hz / 1e6).toFixed(3)} MHz` : ''].filter(Boolean).join(' · ')}
                </div>
              </div>
            </div>
          ) : (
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
              ) : noPhoto ? (
                <img
                  class="tx-qrz-photo-target"
                  src="/talking-radio.gif"
                  alt=""
                  loading="eager"
                  decoding="async"
                />
              ) : (
                <span class="operator-visual-fallback">{shownCall.slice(0, 7)}</span>
              )}
              <span class="signal-ring" />
            </div>
            <div style="min-inline-size:0">
              <div class="op-call">
                {shownCall}
                {active.call_module && <span class="op-letter" title="Letra (sufixo) usada no rádio D-Star">{active.call_module}</span>}
              </div>
              {shownName && <div class="op-name">{shownName}</div>}
              {(shownCityState || shownCountry) && (
                <div class="op-qth">
                  {shownCC && <Flag code={shownCC} size={20} />}
                  <span>{[shownCityState, shownCountry].filter(Boolean).join(' · ')}</span>
                </div>
              )}
              <div class="op-meta">
                <span class="chip mono">ID {active?.dmr_id || shownOp?.id || '—'}</span>
                {active?.target ? <span class="chip mono">{active.target}</span> : null}
                {active?.talker_alias && active.talker_alias !== shownName ? <span class="chip">{active.talker_alias}</span> : null}
              </div>
            </div>
          </div>
          )}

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
          {active && <div class="grid-4 hero-stats" style="margin-top:12px">
            <div class="stat-box">
              <small>Origem</small>
              <strong style="font-size:13.5px">{gwDisplay}</strong>
            </div>
            <div class="stat-box">
              <small>{destLabel}</small>
              <strong style="font-size:13.5px">{destValue}</strong>
            </div>
            <div class="stat-box">
              <small>Qualidade (BER)</small>
              <strong class={active?.ber > 5 ? 'err' : active?.ber > 1.5 ? 'warn' : active?.ber != null ? 'ok' : ''}>
                {active?.ber != null ? `${Number(active.ber).toFixed(1)}%` : '—'}
              </strong>
            </div>
            <div class="stat-box">
              <small>{tr(lang, 'signal')}</small>
              <div class="sig-row" title="RX: força com que o hotspot recebe o seu rádio">
                <b class="mono">RX</b><SMeter rssi={isRF ? active?.rssi : undefined} />
                <span class="mono">{isRF && active?.rssi ? `${active.rssi} dBm` : '—'}</span>
              </div>
              <div class="sig-row" title="TX: potência ajustada no hotspot. A placa não mede o sinal que chega ao seu rádio.">
                <b class="mono">TX</b><PowerBars level={rfLevel} on={hotspotTX} />
                <span class="mono">{hotspotTX ? `${rfLevel}%` : '—'}</span>
              </div>
            </div>
          </div>}
        </section>

        {/* Right column: Station Status + Live Internet & Wi-Fi Quality Graph */}
        <section class="panel" style="display:flex;flex-direction:column;justify-content:space-between">
          <div>
            <div class="panel-head">
              <h2>Hotspot</h2>
              <span class={`chip ${dash?.radio_active ? 'live-rx' : 'live-stby'}`}>
                <span class={`led ${dash?.radio_active ? 'g' : 'y'}`} />
                {dash?.radio_active ? 'Rádio ligado' : 'MMDVM desligada'}
              </span>
            </div>
            <div class="kv-list">
              <div class="kv">
                <span>Frequência / Acesso</span>
                <b class="mono">
                  {cfg.rx_hz ? `${(cfg.rx_hz / 1e6).toFixed(4)} MHz` : '—'} · {accessName(cfg)}
                </b>
              </div>
              <div class="kv">
                <span>Processador / Temperatura</span>
                <b class="mono">
                  {tel.cpu_percent ?? '—'}% · {tel.temperature >= 0 ? `${tel.temperature} °C` : '—'}
                </b>
              </div>
              <div class="kv">
                <span>Endereço na rede</span>
                <b class="mono">{(conn.ipv4 || [])[0] || '—'} · {conn.mdns_host || 'pu2pny-v2.local'}</b>
              </div>
            </div>
          </div>

          <NetQualityGraph netQ={dash?.net_quality} conn={conn} />
        </section>
      </div>

      <ActivityByOperator lang={lang} history={history} onNavigate={onNavigate} />
    </>
  );
}
