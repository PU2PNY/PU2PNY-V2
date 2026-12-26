import { useEffect, useState } from 'preact/hooks';
import { api, flagEmoji, fmtTime, hzToMHz, postJSON, startOp } from '../api';
import { Lang, tr } from '../i18n';

const ORDER = ['DMR', 'DSTAR', 'YSF', 'P25', 'NXDN', 'POCSAG', 'M17', 'FM'];
const LABELS: Record<string, string> = {
  DMR: 'DMR', DSTAR: 'D-Star', YSF: 'YSF/C4FM', P25: 'P25',
  NXDN: 'NXDN', POCSAG: 'POCSAG', M17: 'M17', FM: 'FM',
};

function SMeter({ rssi }: { rssi?: number }) {
  const val = rssi ?? -130;
  const bars = Math.max(0, Math.min(10, Math.round((val + 125) / 7)));
  return (
    <span class="smeter" title={rssi ? `${rssi} dBm` : '—'}>
      {Array.from({ length: 10 }, (_, i) => {
        const cls = i < bars ? (i >= 8 ? 'on pk' : i >= 6 ? 'on hi' : 'on') : '';
        return <i key={i} class={cls} style={{ blockSize: `${4 + i}px` }} />;
      })}
    </span>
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
  }, [active?.callsign, active?.timestamp]);

  async function switchProfile(proto: string) {
    const prof = profiles[proto];
    if (!prof || !prof.rx_hz) {
      onNavigate(`/protocols?protocol=${proto}`);
      return;
    }
    if (String(cfg.protocol || '').toUpperCase() === proto) return;
    const srvLabel = [prof.server_name, prof.module].filter(Boolean).join(' ');
    const op = startOp(
      `Conectando ao ${LABELS[proto]}`,
      `Conectando ao protocolo ${LABELS[proto]}${srvLabel ? ` (${srvLabel})` : ''}... Aguardando áudio de conexão no rádio.`
    );
    try {
      const r = await postJSON('/api/protocol/profiles', { action: 'activate', protocol: proto }, 30000);
      op.step(`Iniciando gateway ${LABELS[proto]} e conectando em ${srvLabel || LABELS[proto]}...`, 60);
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
  const shownPhoto = active?.photo_url || shownOp?.photo_url || '';
  const shownName = active?.name || shownOp?.name || active?.talker_alias || cfg.operator_name || '';
  const shownQth = [active?.city || shownOp?.city, active?.state_region || shownOp?.state, active?.country || shownOp?.country].filter(Boolean).join(', ');
  const shownFlag = flagEmoji(active?.country_code || shownOp?.country_code);
  const activeProto = String(cfg.protocol || '').toUpperCase();
  const isRF = active && String(active.direction || '').toUpperCase() === 'RF';

  return (
    <>
      {/* Quick Profile Switcher directly on Ao Vivo (replaces history filter buttons) */}
      <section class="panel">
        <div class="panel-head">
          <h2>{tr(lang, 'profilesQuick')}</h2>
          <span class="mono dim" style="font-size:11.5px">
            {cfg.rx_hz ? `${hzToMHz(cfg.rx_hz)} MHz · ${cfg.use_mode === 'repeater' ? 'Duplex' : 'Simplex'}` : 'Sem perfil ativo'}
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
        {/* Live Operator Card with REAL PHOTO & ALL DATA */}
        <section class="panel">
          <div class="panel-head">
            <h2>{active ? (isRF ? 'Recepção RF em andamento' : 'Transmissão de Rede em andamento') : 'Estação em Standby'}</h2>
            <span class={`chip mono ${active ? (isRF ? 'live-rx' : 'live-tx') : 'live-stby'}`}>
              <span class={`led ${active ? (isRF ? 'g' : 'r') : 'm'}`} />
              {active ? `${active.direction || 'NET'} · ${String(Math.floor(elapsed / 60)).padStart(2, '0')}:${String(elapsed % 60).padStart(2, '0')}` : tr(lang, 'standby')}
            </span>
          </div>

          <div class="op-card">
            <div class="op-avatar">
              {shownPhoto ? (
                <img src={shownPhoto} alt={shownCall} onError={(e: any) => { e.currentTarget.style.display = 'none'; }} />
              ) : (
                <span>{shownCall.slice(0, 6)}</span>
              )}
            </div>
            <div style="min-inline-size:0">
              <div class="op-call">
                {shownCall}{' '}
                {shownFlag && <span style="font-size:18px;vertical-align:middle">{shownFlag}</span>}
              </div>
              {shownName && <div style="font-weight:700;margin-top:2px">{shownName}</div>}
              {shownQth && <div class="dim" style="font-size:12px">{shownQth}</div>}
              <div class="op-meta">
                <span class="chip mono">ID: {active?.dmr_id || shownOp?.id || cfg.dmr_id || '—'}</span>
                <span class="chip mono">{active?.mode || LABELS[activeProto] || '—'}</span>
                {active?.slot ? <span class="chip mono">TS{active.slot}</span> : null}
                {active?.target ? <span class="chip mono">TG/Dst: {active.target}</span> : null}
                {active?.talker_alias ? <span class="chip">Alias: {active.talker_alias}</span> : null}
              </div>
            </div>
          </div>

          <div class="grid-4" style="margin-top:12px">
            <div class="stat-box">
              <small>Frequência RX</small>
              <strong>{cfg.rx_hz ? `${(cfg.rx_hz / 1e6).toFixed(4)}` : '—'}</strong>
            </div>
            <div class="stat-box">
              <small>BER</small>
              <strong class={active?.ber > 5 ? 'err' : active?.ber > 2 ? 'warn' : 'ok'}>
                {active?.ber != null ? `${Number(active.ber).toFixed(1)}%` : '—'}
              </strong>
            </div>
            <div class="stat-box">
              <small>RSSI / Sinal</small>
              <div style="display:flex;align-items:center;gap:6px;margin-top:3px">
                <strong style="font-size:14px;margin:0">{active?.rssi ? `${active.rssi}` : '—'}</strong>
                <SMeter rssi={active?.rssi} />
              </div>
            </div>
            <div class="stat-box">
              <small>Perda</small>
              <strong>{active?.loss != null ? `${Number(active.loss).toFixed(1)}%` : '—'}</strong>
            </div>
          </div>
        </section>

        {/* Compact RF / Gateway / System Telemetry + Auto-BER */}
        <section class="panel">
          <div class="panel-head">
            <h2>Telemetria RF & Sistema</h2>
            <span class={`chip ${dash?.radio_active ? 'live-rx' : 'live-stby'}`}>
              <span class={`led ${dash?.radio_active ? 'g' : 'y'}`} />
              {dash?.radio_active ? 'MMDVM Ativo' : 'MMDVM Parado'}
            </span>
          </div>
          <div class="kv-list">
            <div class="kv">
              <span>Servidor / Módulo</span>
              <b class="mono">
                {dash?.network_runtime?.linked_to || cfg.server_name || '—'}
                {cfg.module && (activeProto === 'DSTAR' || activeProto === 'M17' || cfg.network_kind === 'XLX') ? ` · Mod ${cfg.module}` : ''}
              </b>
            </div>
            <div class="kv">
              <span>Rede / Acesso</span>
              <b>
                {cfg.network_kind || activeProto || '—'} · {cfg.public === false ? 'Privado' : 'Público'}
                {activeProto === 'DMR' ? ` · CC${cfg.color_code ?? 1} · TS${cfg.dmr_slot || '2'}` : ''}
                {activeProto === 'YSF' && cfg.dgid ? ` · DG-ID ${cfg.dgid}` : ''}
              </b>
            </div>
            <div class="kv"><span>Modem / Offset</span><b class="mono">{cfg.modem_port || '/dev/serial0'} · RX/TX {cfg.rx_offset ?? 0} Hz</b></div>
            <div class="kv"><span>Wi-Fi / IP</span><b class="mono">{conn.wifi_ssid ? `${conn.wifi_ssid} (${conn.wifi_signal ?? '—'}%)` : conn.ethernet ? 'Ethernet' : 'AP'} · {(conn.ipv4 || [])[0] || '—'}</b></div>
            <div class="kv">
              <span>CPU / Temp / RAM</span>
              <b class="mono">
                {tel.cpu_percent ?? '—'}% · {tel.temperature >= 0 ? `${tel.temperature} °C` : '—'} ·{' '}
                {tel.memory_percent != null
                  ? `${Number(tel.memory_percent).toFixed(1)}%`
                  : (tel.memory_total_mb ? `${((tel.memory_used_mb / tel.memory_total_mb) * 100).toFixed(1)}%` : '—')}
              </b>
            </div>
            <div class="kv">
              <span>Serviços & Áudio</span>
              <b class="mono">
                GW:{(dash?.dmrgateway_active || dash?.ysfgateway_active || dash?.dstargateway_active || dash?.p25gateway_active || dash?.nxdngateway_active || dash?.m17gateway_active || dash?.dapnetgateway_active || dash?.fmgateway_active) ? 'ON' : 'OFF'} ·
                DISP:{dash?.display_core_active ? 'ON' : 'OFF'} ·
                VOZ:{dash?.audio_enabled !== false ? 'ON' : 'OFF'} ·
                HORA:{dash?.hourly_time_enabled !== false ? 'ON' : 'OFF'}
              </b>
            </div>
            {dash?.hosts_last_sync && (
              <div class="kv"><span>Listas & Contatos (12h)</span><b class="mono">{fmtTime(dash.hosts_last_sync)}</b></div>
            )}
          </div>

          {/* Automatic BER detection & calibration bar */}
          <div style="margin-top:10px;padding-top:8px;border-top:1px solid var(--border)">
            <div style="display:flex;align-items:center;justify-content:space-between;gap:6px;flex-wrap:wrap;margin-bottom:5px">
              <span style="font-size:11.5px;font-weight:700">
                Auto-BER RF{' '}
                <span class={`chip mono ${dash?.ber_auto?.status === 'optimal' ? 'live-rx' : dash?.ber_auto?.status === 'tuning' ? 'live-tx' : ''}`}>
                  {dash?.ber_auto?.enabled === false ? 'OFF' : dash?.ber_auto?.avg_ber ? `${dash.ber_auto.avg_ber}%` : 'ATIVO'}
                </span>
              </span>
              <div class="btn-row">
                <button
                  type="button"
                  class="btn sm"
                  onClick={async () => {
                    await postJSON('/api/rf/ber-auto', { action: 'toggle', enabled: !(dash?.ber_auto?.enabled !== false) }).catch(() => {});
                    onRefreshDash();
                  }}
                >
                  {dash?.ber_auto?.enabled === false ? 'Ativar' : 'Pausar'}
                </button>
                <button
                  type="button"
                  class="btn sm primary"
                  onClick={async () => {
                    const op = startOp('Auto-BER', 'Aplicando próximo passo de calibração de offset RX/TX...');
                    try {
                      const r = await postJSON('/api/rf/ber-auto', { action: 'step_now' });
                      op.done(r.message || 'Offset ajustado.');
                      onRefreshDash();
                    } catch (e: any) { op.error(e.message); }
                  }}
                >
                  Auto-ajustar BER
                </button>
              </div>
            </div>
            <div class="dim" style="font-size:11.5px">
              {dash?.ber_auto?.message || 'Monitorando BER de RF automaticamente (limite 1.2%).'}
            </div>
          </div>
        </section>
      </div>

      {/* Dense Recent Activity Table */}
      <section class="panel">
        <div class="panel-head">
          <h2>{tr(lang, 'recentQso')}</h2>
          <button type="button" class="btn sm" onClick={() => onNavigate('/history')}>Ver histórico completo →</button>
        </div>
        {history.length === 0 ? (
          <div class="dim" style="padding:8px 0">{tr(lang, 'noActivity')}</div>
        ) : (
          <div class="table-wrap">
            <table class="data">
              <thead>
                <tr>
                  <th>Hora</th><th>Operador</th><th>Modo</th><th>Dir</th><th>Destino / TG</th><th>Slot</th><th>BER</th><th>RSSI</th><th>Dur.</th>
                </tr>
              </thead>
              <tbody>
                {history.slice(0, 12).map((ev, i) => (
                  <tr key={i}>
                    <td class="mono dim">{fmtTime(ev.timestamp)}</td>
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
    </>
  );
}
