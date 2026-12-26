import { useEffect, useState } from 'preact/hooks';
import { api, postJSON, startOp } from '../api';

const DISPLAY_TYPES = [
  { id: 'none', label: 'Desativado' },
  { id: 'nextion', label: 'Nextion' },
  { id: 'oled', label: 'OLED I2C' },
  { id: 'led', label: 'LEDs' },
  { id: 'hd44780', label: 'HD44780' },
  { id: 'lcdproc', label: 'LCDproc' },
  { id: 'tft', label: 'TFT' },
];

export function DisplayView({ dash, onRefreshDash }: { dash: any; onRefreshDash: () => void }) {
  const [det, setDet] = useState<any>({});
  const [testRes, setTestRes] = useState<any>(null);
  const [cfg, setCfg] = useState<any>({
    type: 'none', connection: 'modem', port: 'modem', speed: 9600, layout: 3,
    use_nextion_drv: true, brightness: 80, idle_brightness: 25, rotation: 0,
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
    const op = startOp('Detectando display', 'Verificando I2C e portas USB...');
    try {
      const d = await postJSON('/api/display/detection', { action: 'detect' }, 15000);
      setDet(d);
      op.done('Detecção concluída.');
    } catch (e: any) { op.error(e.message); }
  }

  async function saveDisplay() {
    const op = startOp('Aplicando Display', 'Gravando configuração MMDVM-Display / NextionDriver e reiniciando rádio...');
    try {
      const r = await postJSON('/api/display/override', {
        ...cfg,
        screen_type: cfg.type,
        renderer: 'mmdvmhost-native',
        enabled: cfg.type !== 'none',
        use_nextion_drv: cfg.type === 'nextion' && (cfg.layout === 3 || cfg.connection === 'usb'),
        rotate: cfg.rotation === 180 || cfg.rotation === 270,
      }, 20000);
      op.done(r.message || 'Display aplicado.');
      load();
      onRefreshDash();
    } catch (e: any) { op.error(e.message); }
  }

  async function testDisplay() {
    const op = startOp('Testando Display', 'Enviando comando de teste e coletando log...');
    try {
      const r = await postJSON('/api/display/test', {}, 15000);
      setTestRes(r);
      op.done(r.message || 'Teste concluído.');
      load();
    } catch (e: any) { op.error(e.message); }
  }

  const usbPorts: string[] = det?.nextion?.usb_ports || [];

  return (
    <section class="panel" style="max-inline-size:900px">
      <div class="panel-head">
        <h2>Display — Padrão MMDVM</h2>
        <div class="btn-row">
          <span class={`chip mono ${det?.runtime?.active ? 'live-rx' : 'live-stby'}`}>
            {det?.runtime?.active ? `Ativo (${det.runtime.driver})` : 'Parado'}
          </span>
          <button type="button" class="btn sm" onClick={detectHardware}>Detectar</button>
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

      {/* Step 2: Essential fields only */}
      {cfg.type === 'nextion' && (
        <>
          <div class="grid-3" style="margin-bottom:12px">
            <div class="field">
              <label>Conexão</label>
              <select
                value={cfg.connection}
                onChange={(e: any) => {
                  const c = e.currentTarget.value;
                  setCfg({ ...cfg, connection: c, port: c === 'modem' ? 'modem' : (usbPorts[0] || '/dev/ttyUSB0'), use_nextion_drv: c === 'usb' || cfg.layout === 3 });
                }}
              >
                <option value="modem">Modem MMDVM (9600 bps)</option>
                <option value="usb">USB-TTL ({usbPorts[0] || '/dev/ttyUSB0'})</option>
              </select>
            </div>
            <div class="field">
              <label>Layout da Tela</label>
              <select value={cfg.layout} onChange={(e: any) => setCfg({ ...cfg, layout: Number(e.currentTarget.value) })}>
                <option value={3}>ON7LDS L3 / PD0DIB (Recomendado)</option>
                <option value={2}>ON7LDS L2 (Direto)</option>
                <option value={0}>G4KLX Padrão (L0)</option>
              </select>
            </div>
            <div class="field">
              <label>Brilho (%)</label>
              <input type="number" min={10} max={100} value={cfg.brightness} onInput={(e: any) => setCfg({ ...cfg, brightness: Number(e.currentTarget.value) })} />
            </div>
          </div>
          {cfg.connection === 'usb' && (
            <div class="grid-2" style="margin-bottom:12px">
              <div class="field">
                <label>Porta USB</label>
                <input value={cfg.port} onInput={(e: any) => setCfg({ ...cfg, port: e.currentTarget.value })} placeholder="/dev/ttyUSB0" />
              </div>
              <div class="field">
                <label>Baud</label>
                <select value={cfg.speed} onChange={(e: any) => setCfg({ ...cfg, speed: Number(e.currentTarget.value) })}>
                  <option value={9600}>9600</option>
                  <option value={115200}>115200</option>
                </select>
              </div>
            </div>
          )}
          <div class="btn-row" style="margin-bottom:12px">
            <label style="display:inline-flex;align-items:center;gap:6px;font-size:12px">
              <input type="checkbox" checked={!!cfg.dual_oled} onChange={(e: any) => setCfg({ ...cfg, dual_oled: e.currentTarget.checked })} />
              Usar OLED I2C junto com Nextion
            </label>
          </div>
        </>
      )}

      {cfg.type === 'oled' && (
        <div class="grid-3" style="margin-bottom:12px">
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
        </div>
      )}

      {cfg.type === 'hd44780' && (
        <div class="grid-3" style="margin-bottom:12px">
          <div class="field"><label>Linhas</label><select value={cfg.hd44780_rows} onChange={(e: any) => setCfg({ ...cfg, hd44780_rows: Number(e.currentTarget.value) })}><option value={2}>2</option><option value={4}>4</option></select></div>
          <div class="field"><label>Colunas</label><select value={cfg.hd44780_cols} onChange={(e: any) => setCfg({ ...cfg, hd44780_cols: Number(e.currentTarget.value) })}><option value={16}>16</option><option value={20}>20</option></select></div>
          <div class="field"><label>I2C</label><input value={cfg.hd44780_addr} onInput={(e: any) => setCfg({ ...cfg, hd44780_addr: e.currentTarget.value })} /></div>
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

      {/* Step 3: Save & Test */}
      <div class="btn-row">
        <button type="button" class="btn primary" onClick={saveDisplay}>Salvar e Aplicar</button>
        <button type="button" class="btn" onClick={testDisplay}>Testar Display / Ver Log</button>
      </div>

      {testRes && (
        <div style="margin-top:12px;padding-top:10px;border-top:1px solid var(--border)">
          <div class="btn-row" style="margin-bottom:6px">
            <span class={`chip mono ${testRes.mmdvm_host_active ? 'live-rx' : 'live-tx'}`}>MMDVM-Host: {testRes.mmdvm_host_active ? 'ON' : 'OFF'}</span>
            <span class={`chip mono ${testRes.mmdvm_display_active ? 'live-rx' : 'live-tx'}`}>MMDVM-Display: {testRes.mmdvm_display_active ? 'ON' : 'OFF'}</span>
            <span class={`chip mono ${testRes.nextion_drv_active ? 'live-rx' : 'live-stby'}`}>NextionDriver: {testRes.nextion_drv_active ? 'ON' : 'OFF'}</span>
          </div>
          <div class="dim" style="font-size:12px;margin-bottom:6px">{testRes.message}</div>
          <pre class="term-box term-out" style="margin:0;block-size:180px">{[
            testRes.nextion_drv_log ? `--- NextionDriver ---\n${testRes.nextion_drv_log}` : '',
            testRes.display_log ? `--- MMDVM-Display ---\n${testRes.display_log}` : '--- MMDVM-Display (vazio) ---',
            testRes.host_log ? `--- MMDVM-Host ---\n${testRes.host_log}` : '',
          ].filter(Boolean).join('\n\n')}</pre>
        </div>
      )}
    </section>
  );
}
