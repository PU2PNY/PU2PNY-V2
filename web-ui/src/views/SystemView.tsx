import { useEffect, useState } from 'preact/hooks';
import { api, postJSON, startOp } from '../api';

const TIMEZONES = [
  'America/Sao_Paulo', 'America/Manaus', 'America/Fortaleza', 'America/Belem',
  'UTC', 'Europe/Lisbon', 'Europe/Madrid', 'America/New_York', 'America/Chicago',
];

export function SystemView({ dash, onRefreshDash }: { dash: any; onRefreshDash: () => void }) {
  const [sys, setSys] = useState<any>({});
  const [tz, setTz] = useState('America/Sao_Paulo');

  async function load() {
    try {
      const s = await api('/api/system');
      setSys(s);
      if (s.timezone) setTz(s.timezone);
    } catch {}
  }

  useEffect(() => {
    load();
    const iv = window.setInterval(load, 10000);
    return () => clearInterval(iv);
  }, []);

  async function runAction(action: string, title: string, msg: string, extra?: any, confirmText?: string) {
    if (confirmText && !confirm(confirmText)) return;
    const op = startOp(title, msg);
    try {
      const r = await postJSON('/api/system', { action, ...extra }, 35000);
      op.done(r.message || 'Concluído.');
      load();
      onRefreshDash();
    } catch (e: any) { op.error(e.message); }
  }

  const tel = dash?.telemetry || {};
  const upSec = Number(sys.uptime_sec || 0);
  const upStr = `${Math.floor(upSec / 3600)}h ${Math.floor((upSec % 3600) / 60)}m ${upSec % 60}s`;

  const services = [
    ['MMDVM-Host', dash?.radio_active],
    ['DMRGateway', dash?.dmrgateway_active],
    ['YSF / DGId', dash?.ysfgateway_active],
    ['DStarGateway', dash?.dstargateway_active],
    ['P25 / NXDN', dash?.p25gateway_active || dash?.nxdngateway_active],
    ['MQTT Broker', dash?.mqtt_active],
    ['mDNS (.local)', dash?.mdns_active],
    ['Display Core', dash?.display_core_active],
  ];

  return (
    <>
      <div class="grid-3">
        <section class="panel">
          <div class="panel-head">
            <h2>Operacional Rádio</h2>
            <span class={`chip ${sys.operational ? 'live-rx' : 'live-stby'}`}>{sys.operational ? 'Ligado' : 'Parado'}</span>
          </div>
          <p class="dim" style="margin:0 0 10px;font-size:12px">
            Para MMDVM-Host e gateways sem derrubar o painel web ou a rede.
          </p>
          <div class="btn-row">
            <button type="button" class="btn good" disabled={!!sys.operational} onClick={() => runAction('operational-on', 'Ligando rádio', 'Iniciando MMDVM-Host e gateways...')}>Ligar</button>
            <button type="button" class="btn danger" disabled={!sys.operational} onClick={() => runAction('operational-off', 'Parando rádio', 'Desligando MMDVM-Host e gateways...', null, 'Desligar MMDVM-Host e gateways?')}>Desligar</button>
          </div>
        </section>

        <section class="panel">
          <div class="panel-head"><h2>Hardware & Kernel</h2></div>
          <div class="kv-list">
            <div class="kv"><span>Versão</span><b class="mono">{sys.version || dash?.version || '—'}</b></div>
            <div class="kv"><span>Placa</span><b>{dash?.hardware?.model || 'Raspberry Pi'}</b></div>
            <div class="kv"><span>Kernel / Arch</span><b class="mono">{tel.kernel || '—'} ({tel.arch || '—'})</b></div>
            <div class="kv"><span>CPU / Temp</span><b class="mono">{tel.cpu_percent ?? '—'}% · {tel.temperature >= 0 ? `${tel.temperature} °C` : '—'}</b></div>
            <div class="kv">
              <span>RAM / Uptime</span>
              <b class="mono">
                {tel.memory_percent != null
                  ? `${Number(tel.memory_percent).toFixed(1)}%`
                  : (tel.memory_total_mb ? `${((tel.memory_used_mb / tel.memory_total_mb) * 100).toFixed(1)}%` : '—')} · {upStr}
              </b>
            </div>
          </div>
        </section>

        <section class="panel">
          <div class="panel-head"><h2>Fuso Horário & Energia</h2></div>
          <div class="field" style="margin-bottom:10px">
            <label>Fuso horário</label>
            <div class="inline-input">
              <select value={tz} onChange={(e: any) => setTz(e.currentTarget.value)}>
                {TIMEZONES.map((z) => <option key={z} value={z}>{z}</option>)}
              </select>
              <button type="button" class="btn sm" onClick={() => runAction('timezone', 'Salvando fuso horário', `Aplicando ${tz}...`, { timezone: tz })}>Aplicar</button>
            </div>
          </div>
          <div class="btn-row" style="margin-top:10px">
            <button type="button" class="btn" onClick={() => runAction('reboot', 'Reiniciando', 'Reiniciando o Raspberry Pi...', null, 'Reiniciar o hotspot agora?')}>Reiniciar</button>
            <button type="button" class="btn danger" onClick={() => runAction('poweroff', 'Desligando', 'Encerrando sistema com segurança. Aguarde o LED apagar.', null, 'Desligar completamente o hotspot? Será necessário religar a energia manualmente.')}>Desligar</button>
          </div>
        </section>
      </div>

      <div class="grid-2">
        <section class="panel">
          <div class="panel-head"><h2>Desligar Hotspot pelo Rádio (RF)</h2></div>
          <p class="dim" style="margin:0 0 8px;font-size:12px">
            Aceito <b>apenas via RF</b> do indicativo/DMR ID do proprietário ({dash?.config?.callsign || '—'}):
          </p>
          <div class="kv-list">
            <div class="kv"><span>D-Star (URCALL)</span><b class="mono">POWEROFF · SHUTDOWN · {(dash?.config?.callsign || 'PU2PNY')} P</b></div>
            <div class="kv"><span>DMR (Chamada Privada/TG)</span><b class="mono">9999999 ou 99999</b></div>
            <div class="kv"><span>YSF / C4FM</span><b class="mono">DG-ID 99</b></div>
            <div class="kv"><span>P25 / NXDN / M17</span><b class="mono">TG 9999999 ou POWEROFF</b></div>
          </div>
        </section>

        <section class="panel">
          <div class="panel-head"><h2>Áudio MMDVM & Sincronização Automática</h2></div>
          <div class="kv-list">
            <div class="kv"><span>Anúncios de voz MMDVM</span><b class="mono">Ativo (DMR · D-Star · P25 · NXDN · M17)</b></div>
            <div class="kv"><span>Áudio de Hora Cheia</span><b class="mono">Ativo (a cada hora em :00 + CW ID)</b></div>
            <div class="kv"><span>Listas de refletores & contatos</span><b class="mono">Automático no boot e a cada 12h</b></div>
            <div class="kv"><span>Última sincronização</span><b class="mono">{dash?.hosts_last_sync || 'Aguardando primeira sincronização'}</b></div>
          </div>
        </section>
      </div>

      <section class="panel">
        <div class="panel-head">
          <h2>Serviços do Sistema</h2>
          <span class="dim" style="font-size:11.5px">Atualizações e Terminal ficam disponíveis no menu <b>Expert</b>.</span>
        </div>
        <div class="grid-4">
          {services.map(([name, active]) => (
            <div key={String(name)} class="stat-box" style="display:flex;justify-content:space-between;align-items:center">
              <span style="font-weight:700;font-size:12px">{name}</span>
              <span class={`chip mono ${active ? 'live-rx' : 'live-stby'}`}>
                <span class={`led ${active ? 'g' : 'm'}`} />
                {active ? 'ON' : 'OFF'}
              </span>
            </div>
          ))}
        </div>
      </section>
    </>
  );
}
