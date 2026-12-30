import { useEffect, useRef, useState } from 'preact/hooks';
import { api, fmtTime, postJSON, startOp } from '../api';
import { AprsMap } from '../components/AprsMap';

const MSG_STATUS: Record<string, string> = { ack: 'entregue', no_ack: 'sem confirmação', waiting_ack: 'aguardando confirmação', rejected: 'recusada' };

export function AprsView() {
  const [settings, setForm] = useState<any>({});
  // enquanto houver algo digitado e não salvo, a atualização automática não mexe no formulário
  const dirty = useRef(false);
  const setSettings = (next: any) => { dirty.current = true; setForm(next); };
  const [status, setStatus] = useState<any>({});
  const [servers, setServers] = useState<any[]>([]);
  const [mapCall, setMapCall] = useState('PU2PNY-10');
  const [mapInput, setMapInput] = useState('');
  const [msgTo, setMsgTo] = useState('');
  const [msgText, setMsgText] = useState('');

  async function load() {
    try {
      const [d, s] = await Promise.all([
        api('/api/aprs'),
        api('/api/servers?protocol=APRS').catch(() => ({ servers: [] })),
      ]);
      if (!dirty.current) setForm(d.settings || {});
      setStatus(d.status || {});
      setServers(Array.isArray(s.servers) ? s.servers : []);
      if (d.map_call) setMapCall(d.map_call);
    } catch {}
  }

  useEffect(() => {
    load();
    const iv = window.setInterval(load, 15000);
    return () => clearInterval(iv);
  }, []);

  async function saveAprs() {
    const op = startOp('Salvando APRS', 'Gravando...');
    try {
      const r = await postJSON('/api/aprs', {
        ...settings,
        latitude: String(settings.latitude ?? '').trim(),
        longitude: String(settings.longitude ?? '').trim(),
      });
      dirty.current = false;
      if (r.settings) setForm(r.settings);
      op.done(r.message || 'APRS salvo.');
      load();
    } catch (e: any) { op.error(e.message); }
  }

  async function sendMsg() {
    if (!msgTo.trim() || !msgText.trim()) return;
    const op = startOp('Enviando mensagem APRS', `Enviando mensagem para ${msgTo.trim().toUpperCase()}...`);
    try {
      const r = await postJSON('/api/aprs/message', { to: msgTo.trim().toUpperCase(), text: msgText.trim() });
      op.done(r.message || 'Mensagem enviada.');
      setMsgText('');
      load();
    } catch (e: any) { op.error(e.message); }
  }

  const rawLat = Number(String(settings.latitude ?? '').replace(',', '.') || NaN);
  const rawLon = Number(String(settings.longitude ?? '').replace(',', '.') || NaN);
  const hasCoords = Number.isFinite(rawLat) && Number.isFinite(rawLon) && Math.abs(rawLat) <= 90 && Math.abs(rawLon) <= 180 && (rawLat !== 0 || rawLon !== 0);
  const wanted = mapInput.trim().toUpperCase().replace(/[^A-Z0-9-]/g, '');
  const messages: any[] = Array.isArray(status.messages) ? status.messages : [];

  return (
    <>
      {/* Estações ouvidas pelo hotspot na rede APRS, em volta da posição informada */}
      <section class="panel">
        <div class="panel-head">
          <h2>Estações APRS ao vivo</h2>
          <div class="btn-row">
            <input class="ap-find" value={mapInput} onInput={(e: any) => setMapInput(e.currentTarget.value.toUpperCase())} placeholder="Procurar no mapa" aria-label="Procurar no mapa" maxLength={9} />
            <a class="btn sm" href={`https://aprs.fi/#!call=${encodeURIComponent(wanted || mapCall)}`} target="_blank" rel="noopener">Abrir no aprs.fi ↗</a>
          </div>
        </div>
        {settings.enabled && hasCoords
          ? <AprsMap me={mapCall} lat={rawLat} lon={rawLon} km={Number(settings.map_range_km) || 50} find={wanted} onMessage={(c) => { setMsgTo(c); document.getElementById('aprs-text')?.focus(); }} />
          : <p class="dim ap-empty">{!settings.enabled ? 'Ligue o APRS abaixo para ver as estações em volta de você.' : 'Informe a latitude e a longitude do hotspot abaixo e salve. O mapa mostra as estações em volta desse ponto.'}</p>}
      </section>

      <div class="grid-2">
        {/* APRS-IS Configuration */}
        <section class="panel">
          <div class="panel-head">
            <h2>Configuração APRS</h2>
            <span class={`chip ${status.connected ? 'live-rx' : 'live-stby'}`}>
              <span class={`led ${status.connected ? 'g' : 'm'}`} />
              {status.connected ? 'Conectado' : settings.enabled ? 'Conectando...' : 'Desligado'}
            </span>
          </div>

          <label style="display:inline-flex;align-items:center;gap:6px;margin-bottom:10px;font-weight:700;cursor:pointer">
            <input type="checkbox" checked={!!settings.enabled} onChange={(e: any) => setSettings({ ...settings, enabled: e.currentTarget.checked })} />
            Ligar APRS
          </label>

          <div class="grid-2" style="margin-bottom:8px">
            <div class="field">
              <label>Servidor APRS-IS</label>
              <select value={settings.server || 'soam.aprs2.net'} onChange={(e: any) => setSettings({ ...settings, server: e.currentTarget.value })}>
                {servers.length === 0 && <option value="soam.aprs2.net">soam.aprs2.net</option>}
                {servers.map((s, i) => <option key={i} value={s.address}>{s.name} ({s.address})</option>)}
              </select>
            </div>
            <div class="field">
              <label>Final do indicativo / Porta</label>
              <div class="inline-input">
                <input value={settings.ssid ?? '10'} onInput={(e: any) => setSettings({ ...settings, ssid: e.currentTarget.value })} placeholder="10" style="max-inline-size:70px" />
                <input type="number" value={settings.port ?? 14580} onInput={(e: any) => setSettings({ ...settings, port: e.currentTarget.value })} />
              </div>
            </div>
          </div>

          <div class="grid-3" style="margin-bottom:8px">
            <div class="field"><label>Latitude</label><input value={settings.latitude ?? ''} onInput={(e: any) => setSettings({ ...settings, latitude: e.currentTarget.value })} placeholder="-23.5505" /></div>
            <div class="field"><label>Longitude</label><input value={settings.longitude ?? ''} onInput={(e: any) => setSettings({ ...settings, longitude: e.currentTarget.value })} placeholder="-46.6333" /></div>
            <div class="field"><label>Intervalo (min)</label><input type="number" min={10} max={240} value={settings.beacon_interval_min ?? 30} onInput={(e: any) => setSettings({ ...settings, beacon_interval_min: e.currentTarget.value })} /></div>
          </div>

          <div class="grid-2" style="margin-bottom:10px">
            <div class="field"><label>Comentário da Estação</label><input value={settings.comment ?? 'PU2PNY-V2 Hotspot'} onInput={(e: any) => setSettings({ ...settings, comment: e.currentTarget.value })} maxLength={43} /></div>
            <div class="field"><label>Mostrar no mapa até</label>
              <select value={String(settings.map_range_km || 50)} onChange={(e: any) => setSettings({ ...settings, map_range_km: Number(e.currentTarget.value) })}>
                {[25, 50, 100, 200].map((k) => <option key={k} value={String(k)}>{k} km</option>)}
              </select></div>
          </div>

          <label style="display:inline-flex;align-items:center;gap:6px;margin-bottom:10px;font-size:12px;cursor:pointer">
            <input type="checkbox" checked={!!settings.position_enabled} onChange={(e: any) => setSettings({ ...settings, position_enabled: e.currentTarget.checked })} />
            Mostrar minha posição no mapa APRS
          </label>

          <div class="btn-row">
            <button type="button" class="btn primary" onClick={saveAprs}>Salvar APRS</button>
          </div>
        </section>

        {/* APRS Messaging & Inbox */}
        <section class="panel">
          <div class="panel-head">
            <h2>Mensagens APRS ({messages.length})</h2>
            {status.unread > 0 && <span class="chip live-rx">{status.unread} nova(s)</span>}
          </div>
          <div class="grid-2" style="margin-bottom:8px">
            <div class="field"><label>Destinatário</label><input value={msgTo} onInput={(e: any) => setMsgTo(e.currentTarget.value.toUpperCase())} placeholder="Ex.: PU2PNY-7" maxLength={10} /></div>
            <div class="field"><label>Mensagem (até 60 caracteres)</label><input id="aprs-text" value={msgText} onInput={(e: any) => setMsgText(e.currentTarget.value)} maxLength={60} placeholder="73 de PU2PNY!" /></div>
          </div>
          <button type="button" class="btn primary sm" onClick={sendMsg} style="margin-bottom:10px">Enviar mensagem</button>

          {messages.length === 0 ? (
            <div class="dim" style="padding:8px 0">Nenhuma mensagem APRS recebida ou enviada ainda.</div>
          ) : (
            <div class="table-wrap">
              <table class="data">
                <thead><tr><th>Hora</th><th>Estação</th><th>Texto</th></tr></thead>
                <tbody>
                  {[...messages].reverse().slice(0, 20).map((m, i) => (
                    <tr key={i}>
                      <td class="mono dim">{fmtTime(m.timestamp || m.at)}</td>
                      <td class="mono">{m.direction === 'out' ? 'Para ' : 'De '}<b>{m.station || '—'}</b></td>
                      <td style="white-space:normal"><span data-raw>{m.text || ''}</span>{m.direction === 'out' && <span class="dim"> · {MSG_STATUS[m.status] || ''}</span>}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </section>
      </div>
    </>
  );
}
