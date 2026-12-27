import { useEffect, useState } from 'preact/hooks';
import { api, fmtDateTime, postJSON, startOp } from '../api';
import { shortVer } from '../update';

const TIMEZONES = [
  'America/Sao_Paulo', 'America/Manaus', 'America/Fortaleza', 'America/Belem',
  'UTC', 'Europe/Lisbon', 'Europe/Madrid', 'America/New_York', 'America/Chicago',
];

export function SystemView({ dash, onRefreshDash }: { dash: any; onRefreshDash: () => void }) {
  const [sys, setSys] = useState<any>({});
  const [tz, setTz] = useState('America/Sao_Paulo');

  async function load(first = false) {
    try {
      const s = await api('/api/system');
      setSys(s);
      if (first && s.timezone) setTz(s.timezone);
    } catch {}
  }

  useEffect(() => {
    load(true);
    const iv = window.setInterval(() => load(), 10000);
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

  return (
    <>
      <div class="grid-3">
        <section class="panel">
          <div class="panel-head">
            <h2>Rádio</h2>
            <span class={`chip ${sys.operational ? 'live-rx' : 'live-stby'}`}>{sys.operational ? 'Ligado' : 'Parado'}</span>
          </div>
          <div class="btn-row">
            <button type="button" class="btn good" disabled={!!sys.operational} onClick={() => runAction('operational-on', 'Ligando rádio', 'Ligando o rádio...')}>Ligar</button>
            <button type="button" class="btn danger" disabled={!sys.operational} onClick={() => runAction('operational-off', 'Parando rádio', 'Desligando o rádio...', null, 'Desligar o rádio? O painel continua funcionando.')}>Desligar</button>
          </div>
        </section>

        <section class="panel">
          <div class="panel-head"><h2>Equipamento</h2></div>
          <div class="kv-list">
            <div class="kv"><span>Versão</span><b class="mono">{shortVer(sys.version || dash?.version) || '—'}</b></div>
            <div class="kv"><span>Placa</span><b>{dash?.hardware?.model || 'Raspberry Pi'}</b></div>
            <div class="kv"><span>Processador / Temperatura</span><b class="mono">{tel.cpu_percent ?? '—'}% · {tel.temperature >= 0 ? `${tel.temperature} °C` : '—'}</b></div>
            <div class="kv">
              <span>Memória / Ligado há</span>
              <b class="mono">
                {tel.memory_percent != null
                  ? `${Number(tel.memory_percent).toFixed(1)}%`
                  : (tel.memory_total_mb ? `${((tel.memory_used_mb / tel.memory_total_mb) * 100).toFixed(1)}%` : '—')} · {upStr}
              </b>
            </div>
          </div>
        </section>

        <section class="panel">
          <div class="panel-head"><h2>Fuso horário e energia</h2></div>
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
          <div class="panel-head"><h2>Desligar o hotspot pelo rádio</h2></div>
          <p class="dim" style="margin:0 0 8px;font-size:12px">
            Só funciona com o rádio do dono ({dash?.config?.callsign || '—'}):
          </p>
          <div class="kv-list">
            <div class="kv"><span>D-Star (URCALL)</span><b class="mono">POWEROFF · SHUTDOWN · {(dash?.config?.callsign || 'PU2PNY')} P</b></div>
            <div class="kv"><span>DMR (Chamada Privada/TG)</span><b class="mono">9999999 ou 99999</b></div>
            <div class="kv"><span>YSF / C4FM</span><b class="mono">DG-ID 99</b></div>
            <div class="kv"><span>P25 / NXDN / M17</span><b class="mono">TG 9999999 ou POWEROFF</b></div>
          </div>
        </section>

        <section class="panel">
          <div class="panel-head"><h2>Avisos de voz e listas</h2></div>
          <div class="kv-list">
            <div class="kv"><span>Avisos de conexão</span><b class="mono">DMR, D-Star, P25, NXDN e M17</b></div>
            <div class="kv"><span>Hora certa</span><b class="mono">A cada hora</b></div>
            <div class="kv"><span>Listas de servidores</span><b class="mono">Atualização automática</b></div>
            <div class="kv"><span>Última atualização</span><b class="mono">{dash?.hosts_last_sync ? fmtDateTime(dash.hosts_last_sync) : 'Ainda não atualizada'}</b></div>
          </div>
        </section>
      </div>
    </>
  );
}
