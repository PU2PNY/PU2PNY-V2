import { useEffect, useState } from 'preact/hooks';
import { api, hzToMHz, postJSON, startOp } from '../api';

const DISPLAY_TYPES = [
  { id: 'none', label: 'Desativado' },
  { id: 'nextion', label: 'Nextion' },
  { id: 'oled', label: 'OLED I2C' },
  { id: 'led', label: 'LEDs' },
  { id: 'hd44780', label: 'HD44780' },
  { id: 'lcdproc', label: 'LCDproc' },
  { id: 'tft', label: 'TFT' },
];

const SCREEN_TIMES: [number, string][] = [[30, '30 segundos'], [600, '10 minutos'], [1800, '30 minutos'], [3600, '1 hora'], [0, 'Sempre ligada']];

/** Tempo de tela escolhido pela pessoa: de 10 segundos a 24 horas. Tudo em segundos. */
function OwnTime({ now, onSave }: { now: number; onSave: (seconds: number) => void }) {
  const [unit, setUnit] = useState(now >= 3600 && now % 3600 === 0 ? 3600 : now % 60 === 0 && now ? 60 : now ? 1 : 60);
  const [n, setN] = useState(String(now ? now / unit : 5));
  const total = Number(n) * unit;
  const ok = /^\d+$/.test(n) && total >= 10 && total <= 86400;
  return (
    <form class="own-time" onSubmit={(e) => { e.preventDefault(); if (ok) onSave(total); }}>
      <input type="number" inputMode="numeric" min={unit === 1 ? 10 : 1} max={86400 / unit} step={1} value={n} aria-label="Quanto tempo" aria-invalid={!ok} onInput={(e: any) => setN(e.currentTarget.value)} />
      <select value={unit} aria-label="Segundos, minutos ou horas" onChange={(e: any) => setUnit(Number(e.currentTarget.value))}>
        <option value={1}>segundos</option>
        <option value={60}>minutos</option>
        <option value={3600}>horas</option>
      </select>
      <button type="submit" class="btn primary" disabled={!ok}>Aplicar</button>
      {!ok && <span class="dim" role="alert">Escolha de 10 segundos a 24 horas.</span>}
    </form>
  );
}

export function DisplayView({ dash, onRefreshDash }: { dash: any; onRefreshDash: () => void }) {
  const [det, setDet] = useState<any>({});
  const [testRes, setTestRes] = useState<any>(null);
  const [cfg, setCfg] = useState<any>({
    type: 'nextion', connection: 'modem', port: 'modem', speed: 9600, layout: 3,
    use_nextion_drv: true, brightness: 80, idle_brightness: 25, rotation: 0,
    invert: false, oled_type: 3, scroll: false, logo_saver: true, mmdvm_info: true, show_cpu_info: true,
    hd44780_rows: 2, hd44780_cols: 16, hd44780_addr: '0x27', lcdproc_host: 'localhost', lcdproc_port: 13666, tft_layout: 0,
  });

  async function load() {
    try {
      const [d, o] = await Promise.all([api('/api/display/detection'), api('/api/display/override')]);
      setDet(d);
      if (o.config) setCfg({ ...cfg, ...o.config, renderer: 'mmdvmhost-native' });
    } catch {}
  }

  useEffect(() => { load(); }, []);

  async function detectHardware() {
    const op = startOp('Procurando a tela', 'Perguntando para as telas ligadas ao hotspot. Leva alguns segundos...');
    try {
      const d = await postJSON('/api/display/detection', { action: 'detect' }, 25000);
      setDet(d);
      const nx = d.nextion_modem || {};
      let next: any = null;
      if (nx.found && nx.has_page) next = { type: 'nextion', connection: 'modem', port: 'modem', speed: 9600, layout: nx.layout };
      else if (!nx.found && d.oled?.detected) next = { type: 'oled', connection: 'i2c' };
      if (!next) { op.error(nx.message || 'Nenhuma tela encontrada.'); return; }
      const name = next.type === 'oled' ? `Achei uma tela OLED (${d.oled.address}).` : nx.message;
      op.step(`${name} Aplicando...`);
      await apply({ ...cfg, ...next }, op, name);
    } catch (e: any) { op.error(e.message); }
  }

  async function apply(c: any, op: any, prefix = '') {
    setCfg(c);
    await postJSON('/api/display/override', {
      ...c,
      screen_type: c.type,
      renderer: 'mmdvmhost-native',
      enabled: c.type !== 'none',
      use_nextion_drv: c.type === 'nextion' && (c.layout === 3 || c.connection === 'usb'),
      rotate: c.rotation === 180 || c.rotation === 270,
    }, 30000);
    op.done(`${prefix} Tela aplicada.`.trim(), prefix ? 3000 : 1000);
    load();
    onRefreshDash();
  }

  async function saveDisplay() {
    const op = startOp('Aplicando a tela', 'Salvando...');
    try { await apply(cfg, op); } catch (e: any) { op.error(e.message); }
  }

  async function testDisplay() {
    const op = startOp('Testando Display', 'Enviando teste para a tela...');
    try {
      const r = await postJSON('/api/display/test', {}, 15000);
      setTestRes(r);
      op.done(r.message || 'Teste concluído.');
      load();
    } catch (e: any) { op.error(e.message); }
  }

  const [pickTime, setPickTime] = useState(false);
  async function screenTime(seconds?: number) {
    const op = startOp('Tempo de tela ligada', 'Aplicando...');
    try {
      const r = await postJSON('/api/display/screen-on', seconds === undefined ? {} : { seconds }, 15000);
      setCfg((c: any) => ({ ...c, screen_on_min: r.screen_on_min, screen_on_sec: r.screen_on_sec || 0 }));
      op.done(r.message, 1500);
    } catch (e: any) { op.error(e.message); }
  }

  const lit = cfg?.screen_on_sec || (cfg?.screen_on_min || 0) * 60; // segundos
  const other = pickTime || !SCREEN_TIMES.some(([m]) => m === lit);

  const usbPorts: string[] = det?.nextion?.usb_ports || [];
  const radioCfg = dash?.config || {};
  const tel = dash?.telemetry || {};
  const conn = dash?.connectivity || {};
  const ipNow = (conn.ipv4 || [])[0] || '10.43.0.1';

  return (
    <div class="grid-live">
      {/* Left column: Simple 3-step Display setup */}
      <section class="panel">
        <div class="panel-head">
          <h2>Tela do hotspot</h2>
          <div class="btn-row">
            <span class={`chip mono ${det?.runtime?.active ? 'live-rx' : 'live-stby'}`}>
              <span class={`led ${det?.runtime?.active ? 'g' : 'm'}`} />
              {det?.runtime?.active ? 'Ligada' : 'Desligada'}
            </span>
            <button type="button" class="btn sm" onClick={detectHardware}>Detectar e aplicar</button>
          </div>
        </div>


        {/* Step 1: Screen type */}
        <div class="profile-strip" style="margin-bottom:14px">
          {DISPLAY_TYPES.map((dt) => (
            <button
              key={dt.id}
              type="button"
              class={`prof-btn ${cfg.type === dt.id ? 'active' : ''}`}
              onClick={() => setCfg({ ...cfg, type: dt.id })}
            >
              <span class={`led ${cfg.type === dt.id ? 'g' : 'm'}`} />
              <span>{dt.label}</span>
            </button>
          ))}
        </div>

        {/* Step 2: Essential fields */}
        {cfg.type === 'nextion' && (
          <>
            <div class="grid-3" style="margin-bottom:12px">
              <div class="field">
                <label>Onde está ligada</label>
                <select
                  value={cfg.connection}
                  onChange={(e: any) => {
                    const c = e.currentTarget.value;
                    setCfg({ ...cfg, connection: c, port: c === 'modem' ? 'modem' : (usbPorts[0] || '/dev/ttyUSB0'), use_nextion_drv: c === 'usb' || cfg.layout === 3 });
                  }}
                >
                  <option value="modem">Na placa MMDVM (9600 bps)</option>
                  <option value="usb">Cabo USB-TTL ({usbPorts[0] || '/dev/ttyUSB0'})</option>
                </select>
              </div>
              <div class="field">
                <label>Modelo de Tela (Layout)</label>
                <select value={cfg.layout} onChange={(e: any) => setCfg({ ...cfg, layout: Number(e.currentTarget.value) })}>
                  <option value={3}>ON7LDS L3</option>
                  <option value={2}>ON7LDS L2</option>
                  {cfg.layout === 0 && <option value={0}>Layout atual (G4KLX)</option>}
                </select>
              </div>
              <div class="field">
                <label>Brilho da Tela (%)</label>
                <input type="number" min={10} max={100} value={cfg.brightness} onInput={(e: any) => setCfg({ ...cfg, brightness: Number(e.currentTarget.value) })} />
              </div>
            </div>

            <p class="dim" style="margin:0 0 12px;font-size:12px">O layout precisa ser o mesmo desenho gravado na Nextion. Na dúvida, toque em <b>Detectar e aplicar</b>.</p>

            {cfg.connection === 'usb' && (
              <div class="grid-2" style="margin-bottom:12px">
                <div class="field">
                  <label>Porta USB</label>
                  <input value={cfg.port} onInput={(e: any) => setCfg({ ...cfg, port: e.currentTarget.value })} placeholder="/dev/ttyUSB0" />
                </div>
                <div class="field">
                  <label>Velocidade (Baud)</label>
                  <select value={cfg.speed} onChange={(e: any) => setCfg({ ...cfg, speed: Number(e.currentTarget.value) })}>
                    <option value={9600}>9600</option>
                    <option value={115200}>115200</option>
                  </select>
                </div>
              </div>
            )}

            <div class="btn-row" style="margin-bottom:12px">
              <label style="display:inline-flex;align-items:center;gap:6px;font-size:12px;cursor:pointer">
                <input type="checkbox" checked={!!cfg.dual_oled} onChange={(e: any) => setCfg({ ...cfg, dual_oled: e.currentTarget.checked })} />
                Usar display OLED I2C funcionando junto com o Nextion
              </label>
            </div>
          </>
        )}

        {cfg.type === 'oled' && (
          <div class="grid-2" style="margin-bottom:12px">
            <div class="field">
              <label>Modelo OLED</label>
              <select value={cfg.oled_type} onChange={(e: any) => setCfg({ ...cfg, oled_type: Number(e.currentTarget.value) })}>
                <option value={3}>SSD1306 0.96"</option>
                <option value={6}>SH1106 1.3"</option>
              </select>
            </div>
            <div class="field">
              <label>Rotação</label>
              <select value={cfg.rotation} onChange={(e: any) => setCfg({ ...cfg, rotation: Number(e.currentTarget.value) })}>
                <option value={0}>0° Normal</option>
                <option value={180}>180° Invertido</option>
              </select>
            </div>
            <div class="field">
              <label>Brilho (%)</label>
              <input type="number" min={10} max={100} value={cfg.brightness} onInput={(e: any) => setCfg({ ...cfg, brightness: Number(e.currentTarget.value) })} />
            </div>
            <div class="field">
              <label>Imagem em espera</label>
              <select value={cfg.motion ? 1 : 0} onChange={(e: any) => setCfg({ ...cfg, motion: e.currentTarget.value === '1' })}>
                <option value={0}>Parada</option>
                <option value={1}>Com movimento</option>
              </select>
            </div>
          </div>
        )}

        {cfg.type === 'hd44780' && (
          <div class="grid-3" style="margin-bottom:12px">
            <div class="field"><label>Linhas</label><select value={cfg.hd44780_rows} onChange={(e: any) => setCfg({ ...cfg, hd44780_rows: Number(e.currentTarget.value) })}><option value={2}>2</option><option value={4}>4</option></select></div>
            <div class="field"><label>Colunas</label><select value={cfg.hd44780_cols} onChange={(e: any) => setCfg({ ...cfg, hd44780_cols: Number(e.currentTarget.value) })}><option value={16}>16</option><option value={20}>20</option></select></div>
            <div class="field"><label>Endereço I2C</label><input value={cfg.hd44780_addr} onInput={(e: any) => setCfg({ ...cfg, hd44780_addr: e.currentTarget.value })} /></div>
          </div>
        )}

        {cfg.type === 'lcdproc' && (
          <div class="grid-2" style="margin-bottom:12px">
            <div class="field"><label>Servidor</label><input value={cfg.lcdproc_host} onInput={(e: any) => setCfg({ ...cfg, lcdproc_host: e.currentTarget.value })} /></div>
            <div class="field"><label>Porta</label><input type="number" value={cfg.lcdproc_port} onInput={(e: any) => setCfg({ ...cfg, lcdproc_port: Number(e.currentTarget.value) })} /></div>
          </div>
        )}

        {cfg.type === 'tft' && (
          <div class="grid-2" style="margin-bottom:12px">
            <div class="field"><label>Porta</label><input value={cfg.port} onInput={(e: any) => setCfg({ ...cfg, port: e.currentTarget.value })} /></div>
            <div class="field"><label>Brilho (%)</label><input type="number" min={10} max={100} value={cfg.brightness} onInput={(e: any) => setCfg({ ...cfg, brightness: Number(e.currentTarget.value) })} /></div>
          </div>
        )}

        {(cfg.type === 'nextion' || cfg.type === 'oled') && (
          <div class="field" style="margin-bottom:14px">
            <label>Tempo de tela ligada</label>
            <div style="display:flex;gap:8px;flex-wrap:wrap;align-items:center">
              <div class="seg" role="group" aria-label="Tempo de tela ligada">
                {(SCREEN_TIMES).map(([m, t]) => (
                  <button key={m} type="button" class={!other && lit === m ? 'active' : ''} aria-pressed={!other && lit === m} onClick={() => { setPickTime(false); screenTime(m); }}>{t}</button>
                ))}
                <button type="button" class={other ? 'active' : ''} aria-pressed={other} onClick={() => setPickTime(true)}>Outro tempo</button>
              </div>
              {lit > 0 && <button type="button" class="btn sm" onClick={() => screenTime()}>Acender agora</button>}
            </div>
            {other && <OwnTime key={lit} now={lit} onSave={(m) => { setPickTime(false); screenTime(m); }} />}
            <p class="dim" style="margin:6px 0 0;font-size:12px">Conta a partir da última conversa. A tela acende sozinha quando alguém transmite. Vale na hora, sem reiniciar o rádio.</p>
          </div>
        )}

        {/* Step 3: Save & Test */}
        <div class="btn-row">
          <button type="button" class="btn primary" onClick={saveDisplay}>Salvar e Aplicar</button>
          <button type="button" class="btn" onClick={testDisplay}>Testar tela</button>
        </div>

        {testRes && (
          <div style="margin-top:12px;padding-top:10px;border-top:1px solid var(--border)">
            <div class="btn-row" style="margin-bottom:6px">
              <span class={`chip mono ${testRes.mmdvm_host_active ? 'live-rx' : 'live-tx'}`}>MMDVM-Host: {testRes.mmdvm_host_active ? 'ON' : 'OFF'}</span>
              <span class={`chip mono ${testRes.mmdvm_display_active ? 'live-rx' : 'live-tx'}`}>MMDVM-Display: {testRes.mmdvm_display_active ? 'ON' : 'OFF'}</span>
              <span class={`chip mono ${testRes.nextion_drv_active ? 'live-rx' : 'live-stby'}`}>NextionDriver: {testRes.nextion_drv_active ? 'ON' : 'OFF'}</span>
            </div>
            <div class="dim" style="font-size:12px;margin-bottom:6px">{testRes.message}</div>
            <pre class="term-box term-out" style="margin:0;block-size:170px">{[
              testRes.nextion_drv_log ? `--- NextionDriver ---\n${testRes.nextion_drv_log}` : '',
              testRes.display_log ? `--- MMDVM-Display ---\n${testRes.display_log}` : '--- MMDVM-Display (vazio) ---',
              testRes.host_log ? `--- MMDVM-Host ---\n${testRes.host_log}` : '',
            ].filter(Boolean).join('\n\n')}</pre>
          </div>
        )}
      </section>

      {/* Right column: Hardware Detection + Live Screen Data Preview */}
      <div style="display:flex;flex-direction:column;gap:12px">
        <section class="panel">
          <div class="panel-head">
            <h2>O que aparece na tela</h2>
            <span class="proto-pill">{cfg.type === 'nextion' ? `Nextion L${cfg.layout}` : cfg.type.toUpperCase()}</span>
          </div>
          <div class="disp-mock">
            <div style="display:flex;justify-content:space-between;font-size:11px;color:#9fb4c7;margin-bottom:6px">
              <span>{radioCfg.callsign || 'PU2PNY'} / {radioCfg.dmr_id || '—'}</span>
              <span>{radioCfg.protocol || 'MMDVM'}</span>
            </div>
            <div style="font-size:17px;font-weight:800;letter-spacing:0.04em;margin-bottom:6px;color:#e8e6e1">
              {radioCfg.rx_hz ? `${hzToMHz(radioCfg.rx_hz)} MHz` : '—'}
            </div>
            <div style="display:grid;grid-template-columns:1fr 1fr;gap:4px;font-size:11px;color:#cbd5e1;border-top:1px solid #33373b;padding-top:6px">
              <span>IP: {ipNow}</span>
              <span>CPU: {tel.cpu_percent ?? '—'}%</span>
              <span>TEMP: {tel.temperature >= 0 ? `${tel.temperature} °C` : '—'}</span>
              <span>RAM: {tel.memory_percent != null ? `${Number(tel.memory_percent).toFixed(1)}%` : '—'}</span>
            </div>
          </div>
        </section>

        <section class="panel">
          <div class="panel-head"><h2>Telas encontradas</h2></div>
          <div class="kv-list">
            <div class="kv">
              <span>Nextion na placa MMDVM</span>
              <b class={det?.nextion_modem?.found ? 'ok' : 'dim'}>{det?.nextion_modem?.found ? `${det.nextion_modem.size || det.nextion_modem.model}` : det?.nextion_modem ? 'Não respondeu' : 'Toque em Detectar'}</b>
            </div>
            <div class="kv">
              <span>Nextion por USB</span>
              <b class="mono">{usbPorts.length > 0 ? usbPorts.join(', ') : 'Nenhuma conectada'}</b>
            </div>
            <div class="kv">
              <span>OLED</span>
              <b class={det?.oled?.detected ? 'ok' : 'dim'}>
                {det?.oled?.detected ? `Detectado (${det.oled.address})` : 'Não detectado'}
              </b>
            </div>
          </div>
        </section>
      </div>
    </div>
  );
}
