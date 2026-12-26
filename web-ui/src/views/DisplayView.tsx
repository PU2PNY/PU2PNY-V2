import { useEffect, useState } from 'preact/hooks';
import { api, postJSON, startOp } from '../api';

const DISPLAY_TYPES = [
  { id: 'none', label: 'Desativado', desc: 'Sem display físico' },
  { id: 'oled', label: 'OLED I2C (Oficial / Genérico)', desc: 'SSD1306 0.96" · SH1106 1.3" · 0.91" via /dev/i2c-1' },
  { id: 'nextion', label: 'Nextion (Padrão MMDVM / ON7LDS)', desc: '2.4" a 7.0" via Modem UART ou USB-TTL' },
  { id: 'led', label: 'LEDs de Status', desc: 'LEDs MMDVM_HS / Raspberry Pi' },
  { id: 'hd44780', label: 'HD44780 (Genérico I2C)', desc: 'LCD 16×2 ou 20×4 padrão I2C' },
  { id: 'lcdproc', label: 'LCDproc (Genérico)', desc: 'Servidor LCDd local ou rede' },
  { id: 'tft', label: 'TFT Serial / SPI (Genérico)', desc: 'TFTSurenoo / módulos TFT compatíveis' },
];

export function DisplayView({ dash, onRefreshDash }: { dash: any; onRefreshDash: () => void }) {
  const [det, setDet] = useState<any>({});
  const [testRes, setTestRes] = useState<any>(null);
  const [cfg, setCfg] = useState<any>({
    type: 'none', connection: 'modem', port: 'modem', speed: 9600, layout: 2,
    use_nextion_drv: false, brightness: 80, idle_brightness: 20, rotation: 0,
    invert: false, oled_type: 3, scroll: true, logo_saver: true, mmdvm_info: true, show_cpu_info: true,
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
    const op = startOp('Detectando displays', 'Carregando I2C (i2c-bcm2835) e verificando portas sem disputar o modem...');
    try {
      const d = await postJSON('/api/display/detection', { action: 'detect' }, 15000);
      setDet(d);
      op.done('Detecção de hardware concluída.');
    } catch (e: any) { op.error(e.message); }
  }

  async function saveDisplay() {
    const op = startOp('Aplicando Display (Padrão MMDVM)', 'Gravando MMDVM-Display.ini / NextionDriver.ini e reiniciando serviço...');
    try {
      const r = await postJSON('/api/display/override', {
        ...cfg,
        screen_type: cfg.type,
        renderer: 'mmdvmhost-native',
        enabled: cfg.type !== 'none',
        rotate: cfg.rotation === 180 || cfg.rotation === 270,
      }, 20000);
      op.done(r.message || 'Display aplicado.');
      load();
      onRefreshDash();
    } catch (e: any) { op.error(e.message); }
  }

  async function testDisplay() {
    const op = startOp('Testando Display', 'Enviando wakeup/flush para Nextion e coletando log do MMDVM-Display...');
    try {
      const r = await postJSON('/api/display/test', {}, 15000);
      setTestRes(r);
      op.done(r.message || 'Teste concluído.');
      load();
    } catch (e: any) { op.error(e.message); }
  }

  const tel = dash?.telemetry || {};
  const rCfg = dash?.config || {};
  const conn = dash?.connectivity || {};
  const usbPorts: string[] = det?.nextion?.usb_ports || [];

  return (
    <>
      <div class="grid-live">
        <section class="panel">
          <div class="panel-head">
            <h2>Display — Padrão MMDVM</h2>
            <button type="button" class="btn sm" onClick={detectHardware}>Detectar hardware</button>
          </div>
          <p class="dim" style="margin:0 0 10px;font-size:12px">
            Usa exclusivamente o padrão nativo <b>MMDVM-Display</b> + <b>ON7LDS NextionDriver</b> (sem disputar a porta serial do modem), exibindo dados de <b>CPU, Temperatura, IP e MMDVM</b> de forma adaptada a cada tela oficial ou genérica.
          </p>

          <div class="profile-strip" style="margin-bottom:12px">
            {DISPLAY_TYPES.map((dt) => (
              <button
                key={dt.id}
                type="button"
                class={`prof-btn ${cfg.type === dt.id ? 'active' : ''}`}
                onClick={() => setCfg({ ...cfg, type: dt.id })}
                title={dt.desc}
              >
                <span class={`led ${cfg.type === dt.id ? 'g' : 'm'}`} />
                <span>{dt.label}</span>
              </button>
            ))}
          </div>

          {/* Responsive per-display configuration */}
          {cfg.type === 'oled' && (
            <div class="grid-3" style="margin-bottom:10px">
              <div class="field">
                <label>Controlador OLED</label>
                <select value={cfg.oled_type} onChange={(e: any) => setCfg({ ...cfg, oled_type: Number(e.currentTarget.value) })}>
                  <option value={3}>SSD1306 128×64 (0.96" / Genérico)</option>
                  <option value={6}>SH1106 128×64 (1.3" / Genérico)</option>
                </select>
              </div>
              <div class="field">
                <label>Rotação</label>
                <select value={cfg.rotation} onChange={(e: any) => setCfg({ ...cfg, rotation: Number(e.currentTarget.value) })}>
                  <option value={0}>0° (Normal)</option>
                  <option value={180}>180° (Invertido)</option>
                </select>
              </div>
              <div class="field">
                <label>Brilho (%)</label>
                <input type="number" min={10} max={100} value={cfg.brightness} onInput={(e: any) => setCfg({ ...cfg, brightness: Number(e.currentTarget.value) })} />
              </div>
            </div>
          )}

          {cfg.type === 'oled' && (
            <div class="btn-row" style="margin-bottom:12px">
              <label style="display:inline-flex;align-items:center;gap:5px;font-size:12px"><input type="checkbox" checked={!!cfg.scroll} onChange={(e: any) => setCfg({ ...cfg, scroll: e.currentTarget.checked })} /> Scroll de texto</label>
              <label style="display:inline-flex;align-items:center;gap:5px;font-size:12px"><input type="checkbox" checked={!!cfg.logo_saver} onChange={(e: any) => setCfg({ ...cfg, logo_saver: e.currentTarget.checked })} /> Protetor de tela</label>
              <label style="display:inline-flex;align-items:center;gap:5px;font-size:12px"><input type="checkbox" checked={!!cfg.invert} onChange={(e: any) => setCfg({ ...cfg, invert: e.currentTarget.checked })} /> Inverter cores</label>
            </div>
          )}

          {cfg.type === 'nextion' && (
            <>
              <div class="grid-3" style="margin-bottom:10px">
                <div class="field">
                  <label>Conexão física</label>
                  <select value={cfg.connection} onChange={(e: any) => {
                    const c = e.currentTarget.value;
                    setCfg({ ...cfg, connection: c, port: c === 'modem' ? 'modem' : (usbPorts[0] || '/dev/ttyUSB0'), use_nextion_drv: c === 'usb' });
                  }}>
                    <option value="modem">Modem UART (via MQTT · sem conflito)</option>
                    <option value="usb">USB-TTL dedicado (ON7LDS NextionDriver)</option>
                  </select>
                </div>
                <div class="field">
                  <label>Layout MMDVM / Nextion</label>
                  <select value={cfg.layout} onChange={(e: any) => setCfg({ ...cfg, layout: Number(e.currentTarget.value) })}>
                    <option value={2}>ON7LDS L2 (CPU, Temp, IP + MMDVM)</option>
                    <option value={3}>ON7LDS L3 DIY (Estendido)</option>
                    <option value={0}>G4KLX Padrão (L0)</option>
                  </select>
                </div>
                <div class="field">
                  <label>Tamanho / Modelo</label>
                  <select value={cfg.resolution || 'auto'} onChange={(e: any) => setCfg({ ...cfg, resolution: e.currentTarget.value })}>
                    <option value="auto">Auto (2.4"–7.0")</option>
                    <option value="320x240">2.4" / 2.8" (320×240)</option>
                    <option value="400x240">3.2" (400×240)</option>
                    <option value="480x320">3.5" (480×320)</option>
                    <option value="480x272">4.3" (480×272)</option>
                    <option value="800x480">5.0" / 7.0" (800×480)</option>
                  </select>
                </div>
              </div>
              <div class="grid-3" style="margin-bottom:10px">
                {cfg.connection === 'usb' && (
                  <div class="field">
                    <label>Porta USB</label>
                    <input value={cfg.port} onInput={(e: any) => setCfg({ ...cfg, port: e.currentTarget.value })} placeholder="/dev/ttyUSB0" />
                  </div>
                )}
                <div class="field">
                  <label>Velocidade (baud)</label>
                  <select value={cfg.speed} onChange={(e: any) => setCfg({ ...cfg, speed: Number(e.currentTarget.value) })}>
                    <option value={9600}>9600</option>
                    <option value={115200}>115200</option>
                  </select>
                </div>
                <div class="field">
                  <label>Brilho ativo / idle (%)</label>
                  <div class="inline-input">
                    <input type="number" min={10} max={100} value={cfg.brightness} onInput={(e: any) => setCfg({ ...cfg, brightness: Number(e.currentTarget.value) })} />
                    <input type="number" min={0} max={100} value={cfg.idle_brightness} onInput={(e: any) => setCfg({ ...cfg, idle_brightness: Number(e.currentTarget.value) })} />
                  </div>
                </div>
              </div>
              <div class="btn-row" style="margin-bottom:12px">
                <label style="display:inline-flex;align-items:center;gap:6px;font-size:12px">
                  <input type="checkbox" checked={!!cfg.dual_oled} onChange={(e: any) => setCfg({ ...cfg, dual_oled: e.currentTarget.checked })} />
                  Ativar OLED I2C simultâneo com Nextion (sem conflito de porta)
                </label>
              </div>
            </>
          )}

          {cfg.type === 'hd44780' && (
            <div class="grid-3" style="margin-bottom:10px">
              <div class="field"><label>Linhas</label><select value={cfg.hd44780_rows} onChange={(e: any) => setCfg({ ...cfg, hd44780_rows: Number(e.currentTarget.value) })}><option value={2}>2 linhas</option><option value={4}>4 linhas</option></select></div>
              <div class="field"><label>Colunas</label><select value={cfg.hd44780_cols} onChange={(e: any) => setCfg({ ...cfg, hd44780_cols: Number(e.currentTarget.value) })}><option value={16}>16 colunas</option><option value={20}>20 colunas</option></select></div>
              <div class="field"><label>Endereço I2C</label><input value={cfg.hd44780_addr} onInput={(e: any) => setCfg({ ...cfg, hd44780_addr: e.currentTarget.value })} placeholder="0x27" /></div>
            </div>
          )}

          {cfg.type === 'lcdproc' && (
            <div class="grid-2" style="margin-bottom:10px">
              <div class="field"><label>Servidor LCDproc</label><input value={cfg.lcdproc_host} onInput={(e: any) => setCfg({ ...cfg, lcdproc_host: e.currentTarget.value })} /></div>
              <div class="field"><label>Porta</label><input type="number" value={cfg.lcdproc_port} onInput={(e: any) => setCfg({ ...cfg, lcdproc_port: Number(e.currentTarget.value) })} /></div>
            </div>
          )}

          {cfg.type === 'tft' && (
            <div class="grid-2" style="margin-bottom:10px">
              <div class="field"><label>Porta TFT</label><input value={cfg.port} onInput={(e: any) => setCfg({ ...cfg, port: e.currentTarget.value })} placeholder="modem ou /dev/ttyUSB0" /></div>
              <div class="field"><label>Brilho (%)</label><input type="number" min={10} max={100} value={cfg.brightness} onInput={(e: any) => setCfg({ ...cfg, brightness: Number(e.currentTarget.value) })} /></div>
            </div>
          )}

          <div class="btn-row" style="margin-top:8px">
            <button type="button" class="btn primary" onClick={saveDisplay}>Salvar e Aplicar Display</button>
            <button type="button" class="btn" onClick={testDisplay}>Testar Display / Ver Log</button>
          </div>
          {testRes && (
            <div style="margin-top:10px;padding-top:8px;border-top:1px solid var(--border)">
              <div class="btn-row" style="margin-bottom:6px">
                <span class={`chip mono ${testRes.mmdvm_host_active ? 'live-rx' : 'live-tx'}`}>MMDVM-Host: {testRes.mmdvm_host_active ? 'ON' : 'OFF'}</span>
                <span class={`chip mono ${testRes.mmdvm_display_active ? 'live-rx' : 'live-tx'}`}>MMDVM-Display: {testRes.mmdvm_display_active ? 'ON' : 'OFF'}</span>
                {testRes.nextion_drv_active && <span class="chip mono live-rx">NextionDriver: ON</span>}
              </div>
              <div class="dim" style="font-size:12px;margin-bottom:6px">{testRes.message}</div>
              <pre class="term-box term-out" style="margin:0;block-size:160px">{[
                testRes.display_log ? `--- /var/log/mmdvm-display.log ---\n${testRes.display_log}` : '--- /var/log/mmdvm-display.log (vazio) ---',
                testRes.host_log ? `--- /var/log/mmdvmhost.log ---\n${testRes.host_log}` : '',
              ].filter(Boolean).join('\n\n')}</pre>
            </div>
          )}
        </section>

        {/* Right column: Hardware Detection + Telemetry sent to Display */}
        <div style="display:flex;flex-direction:column;gap:12px">
          <section class="panel">
            <div class="panel-head"><h2>Hardware detectado</h2></div>
            <div class="kv-list">
              <div class="kv"><span>Barramento I2C</span><b class="mono">{det?.oled?.detected ? `OLED em ${det.oled.bus} (${det.oled.address})` : 'Nenhum OLED detectado em /dev/i2c-1'}</b></div>
              <div class="kv"><span>Portas USB Serial</span><b class="mono">{usbPorts.length ? usbPorts.join(', ') : 'Nenhuma'}</b></div>
              <div class="kv"><span>Driver ativo</span><b class="mono">{det?.runtime?.driver || 'MMDVM-Display'}</b></div>
              <div class="kv"><span>Renderizador</span><b class="mono">Padrão MMDVM</b></div>
            </div>
          </section>

          <section class="panel">
            <div class="panel-head"><h2>Dados CPU & MMDVM enviados à tela</h2></div>
            <div class="kv-list">
              <div class="kv"><span>Indicativo / Modo</span><b class="mono">{rCfg.callsign || '—'} · {rCfg.protocol || '—'}</b></div>
              <div class="kv"><span>Frequência</span><b class="mono">{rCfg.rx_hz ? `${(rCfg.rx_hz / 1e6).toFixed(4)} MHz` : '—'}</b></div>
              <div class="kv"><span>CPU / Temp</span><b class="mono">{tel.cpu_percent ?? '—'}% · {tel.temperature >= 0 ? `${tel.temperature} °C` : '—'}</b></div>
              <div class="kv"><span>IP / Rede</span><b class="mono">{(conn.ipv4 || [])[0] || '—'} ({conn.wifi_ssid || 'AP'})</b></div>
            </div>
          </section>
        </div>
      </div>
    </>
  );
}
