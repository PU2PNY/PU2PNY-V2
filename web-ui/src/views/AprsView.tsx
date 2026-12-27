import { useEffect, useRef, useState } from 'preact/hooks';
import { api, fmtTime, postJSON, startOp } from '../api';

const MSG_STATUS: Record<string, string> = { ack: 'entregue', no_ack: 'sem confirmação', waiting_ack: 'aguardando confirmação', rejected: 'recusada' };

export function AprsView({ dash }: { dash: any }) {
  const [settings, setForm] = useState<any>({});
  // enquanto houver algo digitado e não salvo, a atualização automática não mexe no formulário
  const dirty = useRef(false);
  const setSettings = (next: any) => { dirty.current = true; setForm(next); };
  const [status, setStatus] = useState<any>({});
  const [servers, setServers] = useState<any[]>([]);
  const [mapCall, setMapCall] = useState('PU2PNY-10');
  const [mapInput, setMapInput] = useState('');
  const [zoomSpan, setZoomSpan] = useState(0.18);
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
      if (d.map_call && !mapInput) setMapCall(d.map_call);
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

  const targetTrack = (mapInput.trim().toUpperCase() || mapCall || dash?.config?.callsign || 'PU2PNY').replace(/[^A-Z0-9-]/g, '');
  const rawLat = Number(String(settings.latitude ?? '').replace(',', '.') || NaN);
  const rawLon = Number(String(settings.longitude ?? '').replace(',', '.') || NaN);
  const hasCoords = Number.isFinite(rawLat) && Number.isFinite(rawLon) && (rawLat !== 0 || rawLon !== 0);
  // Default to São Paulo, Brasil (-23.5505, -46.6333) when coordinates have not been filled yet
  const lat = hasCoords ? rawLat : -23.5505;
  const lon = hasCoords ? rawLon : -46.6333;
  const minLon = (lon - zoomSpan).toFixed(5);
  const minLat = (lat - zoomSpan * 0.65).toFixed(5);
  const maxLon = (lon + zoomSpan).toFixed(5);
  const maxLat = (lat + zoomSpan * 0.65).toFixed(5);
  // Verified HTTP 200 OpenStreetMap embed (same reliable engine used in PU2PNY/XLX-APRS-DPRS)
  const osmEmbedSrc = `https://www.openstreetmap.org/export/embed.html?bbox=${minLon}%2C${minLat}%2C${maxLon}%2C${maxLat}&layer=mapnik&marker=${lat.toFixed(5)}%2C${lon.toFixed(5)}`;
  const messages: any[] = Array.isArray(status.messages) ? status.messages : [];

  return (
    <>
      {/* Live OpenStreetMap APRS Position Map (always loads, zero 404/X-Frame block) */}
      <section class="panel">
        <div class="panel-head">
          <h2>Mapa da Estação APRS — {targetTrack}</h2>
          <div class="btn-row">
            <input
              style="padding:5px 9px;border-radius:6px;border:1px solid var(--border-strong);background:var(--surface-2);font-size:12px;inline-size:145px"
              value={mapInput}
              onInput={(e: any) => setMapInput(e.currentTarget.value.toUpperCase())}
              placeholder={`Ex.: ${mapCall}`}
            />
            <button type="button" class="btn sm" onClick={() => setZoomSpan((z) => Math.max(0.02, z * 0.55))} title="Aproximar">+</button>
            <button type="button" class="btn sm" onClick={() => setZoomSpan((z) => Math.min(4.0, z * 1.8))} title="Afastar">−</button>
            <a class="btn sm primary" href={`https://aprs.fi/#!call=${encodeURIComponent(targetTrack)}`} target="_blank" rel="noopener">
              Ver tráfego no aprs.fi ↗
            </a>
          </div>
        </div>
        <iframe
          class="map-frame"
          title="Mapa OpenStreetMap APRS"
          src={osmEmbedSrc}
          loading="lazy"
          referrerPolicy="no-referrer-when-downgrade"
        />
        <div class="dim" style="font-size:11.5px;margin-top:6px">
          Posição no mapa: <b class="mono">{lat.toFixed(4)}, {lon.toFixed(4)}</b>
          {!hasCoords && ' (exemplo; informe sua latitude e longitude abaixo)'}.
          {' '}Para rastrear estações móveis ao redor, clique em <b>Ver tráfego no aprs.fi ↗</b>.
        </div>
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
            <div class="field"><label>Mensagem (até 60 caracteres)</label><input value={msgText} onInput={(e: any) => setMsgText(e.currentTarget.value)} maxLength={60} placeholder="73 de PU2PNY!" /></div>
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
                      <td style="white-space:normal">{m.text || ''}{m.direction === 'out' && <span class="dim"> · {MSG_STATUS[m.status] || ''}</span>}</td>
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
