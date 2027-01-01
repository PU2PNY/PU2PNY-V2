import { useEffect, useRef, useState } from 'preact/hooks';
import { api, fmtTime, postJSON, startOp } from '../api';
import { AprsMap } from '../components/AprsMap';
import { formatGeo, GEO_FORMATS, type GeoFormat, type GeoPoint, parseGeo } from '../geo';

const MSG_STATUS: Record<string, string> = { ack: 'entregue', no_ack: 'sem confirmação', waiting_ack: 'aguardando confirmação', rejected: 'recusada' };

const MSG_MAX = 60;
// A rede conta bytes: letra com acento ocupa 2. É a mesma conta que o hotspot faz ao enviar.
const size = (s: string) => new TextEncoder().encode(s).length;
const fit = (s: string) => { const c = [...s]; while (size(c.join('')) > MSG_MAX) c.pop(); return c.join(''); };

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
  // texto da localização enquanto a pessoa digita; null = mostrar a que está no formulário
  const [locText, setLocText] = useState<string | null>(null);
  const before = useRef<GeoPoint | null>(null);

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
    if (locError) { op.error(locError); return; }
    try {
      const r = await postJSON('/api/aprs', {
        ...settings,
        latitude: String(settings.latitude ?? '').trim(),
        longitude: String(settings.longitude ?? '').trim(),
      });
      dirty.current = false;
      setLocText(null);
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
  const fmt: GeoFormat = GEO_FORMATS.find(([id]) => id === settings.location_format)?.[0] || 'dd';
  const typed = locText?.trim() ? parseGeo(fmt, locText, before.current) : null;
  const locError = typed && 'error' in typed ? typed.error : '';
  const locNote = typed && 'note' in typed ? typed.note : '';
  function typeLoc(text: string, kind = fmt) {
    if (locText === null) before.current = hasCoords ? { lat: rawLat, lon: rawLon } : null;
    setLocText(text);
    const p = text.trim() ? parseGeo(kind, text, before.current) : null;
    const next = { ...settings, location_format: kind };
    if (!text.trim()) Object.assign(next, { latitude: '', longitude: '' });
    else if (p && !('error' in p)) Object.assign(next, { latitude: p.lat, longitude: p.lon });
    setSettings(next);
  }
  function pickFormat(kind: GeoFormat) {
    // texto que ainda não foi entendido é lido de novo no formato escolhido; o resto só muda de aparência
    if (locError && locText) { typeLoc(locText, kind); return; }
    setLocText(null);
    setSettings({ ...settings, location_format: kind });
  }
  function replyTo(call: string) { setMsgTo(call); document.getElementById('aprs-text')?.focus(); }
  const left = MSG_MAX - size(msgText);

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
          ? <AprsMap me={mapCall} lat={rawLat} lon={rawLon} km={Number(settings.map_range_km) || 50} find={wanted} onMessage={replyTo} />
          : <p class="dim ap-empty">{!settings.enabled ? 'Ligue o APRS abaixo para ver as estações em volta de você.' : 'Informe a localização do hotspot abaixo e salve. O mapa mostra as estações em volta desse ponto.'}</p>}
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

          <div class="grid-2" style="margin-bottom:4px">
            <div class="field"><label for="aprs-fmt">Formato da localização</label>
              <select id="aprs-fmt" value={fmt} onChange={(e: any) => pickFormat(e.currentTarget.value)}>
                {GEO_FORMATS.map(([id, name]) => <option key={id} value={id}>{name}</option>)}
              </select></div>
            <div class="field"><label for="aprs-loc">Localização do hotspot</label>
              <input id="aprs-loc" value={locText ?? (hasCoords ? formatGeo(fmt, rawLat, rawLon) : '')} onInput={(e: any) => typeLoc(e.currentTarget.value)} placeholder={formatGeo(fmt, -23.5505, -46.6333)} autocomplete="off" spellcheck={false} aria-invalid={!!locError} aria-describedby="aprs-loc-info" /></div>
          </div>
          <p id="aprs-loc-info" class="dim ap-loc" role="status">
            {locError ? <span class="err">{locError}</span> : hasCoords ? <>
              {locNote && <span>{locNote}</span>}
              <span data-raw>{formatGeo('dd', rawLat, rawLon)}</span>
              <a href={`https://www.openstreetmap.org/?mlat=${rawLat}&mlon=${rawLon}#map=15/${rawLat}/${rawLon}`} target="_blank" rel="noopener">Conferir no mapa ↗</a>
            </> : 'Escolha o formato e digite ou cole a localização.'}
          </p>

          <div class="grid-3" style="margin-bottom:10px">
            <div class="field"><label>Comentário da Estação</label><input value={settings.comment ?? 'PU2PNY-V2 Hotspot'} onInput={(e: any) => setSettings({ ...settings, comment: e.currentTarget.value })} maxLength={43} /></div>
            <div class="field"><label>Mostrar no mapa até</label>
              <select value={String(settings.map_range_km || 50)} onChange={(e: any) => setSettings({ ...settings, map_range_km: Number(e.currentTarget.value) })}>
                {[25, 50, 100, 200].map((k) => <option key={k} value={String(k)}>{k} km</option>)}
              </select></div>
            <div class="field"><label>Intervalo (min)</label><input type="number" min={10} max={240} value={settings.beacon_interval_min ?? 30} onInput={(e: any) => setSettings({ ...settings, beacon_interval_min: e.currentTarget.value })} /></div>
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
            <div class="field"><label for="aprs-text">Mensagem</label>
              <div class="ap-msg"><input id="aprs-text" value={msgText} onInput={(e: any) => { const v = fit(e.currentTarget.value); if (v !== e.currentTarget.value) e.currentTarget.value = v; setMsgText(v); }} placeholder="73 de PU2PNY!" aria-describedby="aprs-left" />
                <span id="aprs-left" class={`mono ${left <= 10 ? 'err' : 'dim'}`} title="Caracteres restantes. Letra com acento vale 2.">{left}</span></div></div>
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
                      <td class="mono">{m.direction === 'out' ? 'Para ' : 'De '}{m.station ? <button type="button" class="ap-reply" title="Responder" onClick={() => replyTo(m.station)}>{m.station}</button> : <b>—</b>}</td>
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
