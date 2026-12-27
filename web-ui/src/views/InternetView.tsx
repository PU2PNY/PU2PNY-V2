import { useEffect, useState } from 'preact/hooks';
import { api, postJSON, startOp } from '../api';

export function InternetView({ dash, onRefreshDash }: { dash: any; onRefreshDash: () => void }) {
  const [diag, setDiag] = useState<any>({});
  const [profiles, setProfiles] = useState<any>({});
  const [scanRows, setScanRows] = useState<any[]>([]);
  const [scanning, setScanning] = useState(false);
  const [formMode, setFormMode] = useState<'none' | 'primary' | 'backup'>('none');
  const [ssidSel, setSsidSel] = useState('');
  const [ssidManual, setSsidManual] = useState('');
  const [pass, setPass] = useState('');
  const [showPass, setShowPass] = useState(false);

  async function loadNet() {
    const [d, p] = await Promise.all([
      api('/api/netdiag').catch(() => ({})),
      api('/api/network/wifi/profiles').catch(() => ({})),
    ]);
    setDiag(d);
    setProfiles(p);
  }

  useEffect(() => {
    loadNet();
    const iv = window.setInterval(loadNet, 15000);
    return () => clearInterval(iv);
  }, []);

  async function scanWifi() {
    setScanning(true);
    try {
      const r = await api('/api/wifi/scan?refresh=1', { timeoutMs: 12000 });
      setScanRows(Array.isArray(r.networks) ? r.networks : []);
    } catch {}
    setScanning(false);
  }

  async function submitWifi() {
    const ssid = ssidManual.trim() || ssidSel;
    if (!ssid) return;
    if (formMode === 'primary') {
      if (!confirm(`O hotspot vai desconectar da rede atual (ou AP PU2PNY-V2) e conectar em "${ssid}". Conecte seu aparelho na mesma rede e aguarde o retorno em http://pu2pny.local. Continuar?`)) return;
      const op = startOp(`Conectando em ${ssid}`, 'Trocando rede Wi-Fi. Se falhar, a rede anterior ou o AP PU2PNY-V2 retorna automaticamente...');
      try {
        await postJSON('/api/network/connect', { ssid, password: pass }, 10000).catch(() => ({}));
        for (let i = 0; i < 45; i++) {
          await new Promise((r) => setTimeout(r, 1000));
          try {
            const st = await api('/api/network/connect/status', { timeoutMs: 3000 });
            if (st.state === 'connected') {
              op.done(st.message || `Conectado em ${ssid}.`);
              setFormMode('none'); setPass(''); setSsidManual('');
              loadNet(); onRefreshDash();
              return;
            }
            if (st.state === 'error' || st.state === 'recovery_ap') throw new Error(st.message || 'Falha ao conectar; rede anterior restaurada.');
          } catch (e: any) {
            if (/Falha|restaurada/i.test(e?.message || '')) throw e;
            op.step(`Aguardando o hotspot reaparecer em http://pu2pny.local (${ssid})...`);
            try {
              await fetch(`http://pu2pny.local/healthz?ts=${Date.now()}`, { mode: 'no-cors', cache: 'no-store' });
              op.done('Conexão restabelecida em http://pu2pny.local!');
              window.setTimeout(() => location.replace('http://pu2pny.local/internet'), 900);
              return;
            } catch {}
          }
        }
        op.error('Verifique se o seu dispositivo voltou à rede Wi-Fi e acesse http://pu2pny.local.');
      } catch (e: any) {
        op.error(e.message);
      }
    } else if (formMode === 'backup') {
      const op = startOp('Salvando Wi-Fi backup', `Gravando perfil secundário ${ssid}...`);
      try {
        await postJSON('/api/network/wifi/profiles', { action: 'save-secondary', ssid, password: pass });
        op.done(`Rede backup ${ssid} salva.`);
        setFormMode('none'); setPass(''); setSsidManual('');
        loadNet();
      } catch (e: any) {
        op.error(e.message);
      }
    }
  }

  async function promoteBackup() {
    if (!confirm('Promover a rede backup para rede principal?')) return;
    const op = startOp('Trocando para backup', 'Conectando na rede secundária...');
    try {
      const r = await postJSON('/api/network/wifi/profiles', { action: 'switch' });
      op.done(r.message || 'Troca iniciada.');
      window.setTimeout(() => { loadNet(); onRefreshDash(); }, 2500);
    } catch (e: any) { op.error(e.message); }
  }

  async function removeBackup() {
    if (!confirm('Remover a rede Wi-Fi de backup?')) return;
    const op = startOp('Removendo backup', 'Apagando rede secundária...');
    try {
      await postJSON('/api/network/wifi/profiles', { action: 'remove-secondary' });
      op.done('Rede backup removida.');
      loadNet();
    } catch (e: any) { op.error(e.message); }
  }

  const conn = dash?.connectivity || {};
  const eth = dash?.telemetry?.network?.ethernet || {};
  const m = diag?.metrics || {};
  const healthCls = diag.health === 'best' || diag.health === 'good' ? 'ok' : diag.health === 'poor' ? 'warn' : 'err';

  return (
    <>
      <div class="grid-3">
        <section class="panel">
          <div class="panel-head">
            <h2>Conexão ativa</h2>
            <span class={`chip ${conn.internet ? 'live-rx' : 'live-tx'}`}>{conn.internet ? 'Online' : 'Offline'}</span>
          </div>
          <div class="kv-list">
            <div class="kv"><span>Interface</span><b class="mono">{conn.default_interface || '—'}</b></div>
            <div class="kv"><span>Rede Wi-Fi</span><b class="mono">{conn.wifi_ssid || '—'}</b></div>
            <div class="kv"><span>Sinal</span><b class="mono">{conn.wifi_signal != null ? `${conn.wifi_signal}% (${conn.wifi_rssi_dbm} dBm)` : '—'}</b></div>
            <div class="kv"><span>IP</span><b class="mono">{(conn.ipv4 || []).join(', ') || '—'}</b></div>
            <div class="kv"><span>Endereço do painel</span><b class="mono">http://pu2pny.local</b></div>
          </div>
        </section>

        <section class="panel">
          <div class="panel-head">
            <h2>Ethernet (Cabo)</h2>
            <span class={`chip ${eth.carrier ? 'live-rx' : 'live-stby'}`}>{eth.carrier ? 'Link ativo' : 'Sem cabo'}</span>
          </div>
          <div class="kv-list">
            <div class="kv"><span>Interface</span><b class="mono">{eth.interface || 'eth0'}</b></div>
            <div class="kv"><span>Velocidade</span><b class="mono">{eth.speed_mbps ? `${eth.speed_mbps} Mbps` : '—'}</b></div>
            <div class="kv"><span>Duplex</span><b class="mono">{eth.duplex && eth.duplex !== 'unknown' ? eth.duplex : '—'}</b></div>
            <div class="kv"><span>Prioridade</span><b>Automática sobre Wi-Fi</b></div>
          </div>
        </section>

        <section class="panel">
          <div class="panel-head">
            <h2>Qualidade da internet</h2>
            <span class={`mono ${healthCls}`} style="font-weight:800">{diag.quality_label || '—'}</span>
          </div>
          <div class="kv-list">
            <div class="kv"><span>Resposta</span><b class="mono">{m.latency_ms != null ? `${m.latency_ms} ms` : '—'}</b></div>
            <div class="kv"><span>Perda</span><b class="mono">{m.loss_pct != null ? `${m.loss_pct}%` : '—'}</b></div>
            <div class="kv"><span>Variação</span><b class="mono">{m.jitter_ms != null ? `${m.jitter_ms} ms` : '—'}</b></div>
            <div class="kv"><span>Roteador</span><b class="mono">{diag.gateway || '—'}</b></div>
            <div class="kv"><span>DNS</span><b class="mono">{(diag.dns_servers || []).join(' · ') || '—'}</b></div>
          </div>
        </section>
      </div>

      <section class="panel">
        <div class="panel-head">
          <h2>Redes Wi-Fi salvas (principal e reserva)</h2>
          <div class="btn-row">
            <button type="button" class="btn sm" disabled={scanning} onClick={scanWifi}>{scanning ? 'Buscando...' : '↻ Buscar redes'}</button>
            <button type="button" class="btn sm primary" onClick={() => { setFormMode('backup'); if (!scanRows.length) scanWifi(); }}>+ Backup Wi-Fi</button>
          </div>
        </div>

        <div class="grid-2">
          <div class="stat-box" style="display:flex;justify-content:space-between;align-items:center;gap:8px">
            <div>
              <small>Principal</small>
              <strong style="font-size:14px">{profiles.primary?.ssid || 'Não configurada'}</strong>
            </div>
            <button type="button" class="btn sm" onClick={() => { setFormMode('primary'); if (!scanRows.length) scanWifi(); }}>Substituir</button>
          </div>

          <div class="stat-box" style="display:flex;justify-content:space-between;align-items:center;gap:8px">
            <div>
              <small>Reserva (entra sozinha se a principal cair)</small>
              <strong style="font-size:14px">{profiles.secondary?.ssid || 'Não configurada'}</strong>
            </div>
            <div class="btn-row">
              {profiles.secondary?.ssid && <button type="button" class="btn sm" onClick={promoteBackup}>Usar</button>}
              {profiles.secondary?.ssid && <button type="button" class="btn sm danger" onClick={removeBackup}>Remover</button>}
              {!profiles.secondary?.ssid && <button type="button" class="btn sm" onClick={() => { setFormMode('backup'); if (!scanRows.length) scanWifi(); }}>Adicionar</button>}
            </div>
          </div>
        </div>

        {formMode !== 'none' && (
          <div style="margin-top:12px;padding-top:12px;border-top:1px solid var(--border)">
            <div class="grid-3">
              <div class="field">
                <label>Rede encontrada ({scanRows.length})</label>
                <select value={ssidSel} onChange={(e: any) => setSsidSel(e.currentTarget.value)}>
                  <option value="">Selecione...</option>
                  {scanRows.map((n, i) => <option key={i} value={n.ssid}>{n.ssid} ({n.signal}% · ch {n.channel || '?'})</option>)}
                </select>
              </div>
              <div class="field">
                <label>Ou SSID manual</label>
                <input value={ssidManual} onInput={(e: any) => setSsidManual(e.currentTarget.value)} placeholder="Nome da rede" />
              </div>
              <div class="field">
                <label>Senha Wi-Fi</label>
                <div class="inline-input">
                  <input type={showPass ? 'text' : 'password'} value={pass} onInput={(e: any) => setPass(e.currentTarget.value)} placeholder="Senha" />
                  <button type="button" class="btn sm" onClick={() => setShowPass(!showPass)}>{showPass ? 'Ocultar' : 'Mostrar'}</button>
                </div>
              </div>
            </div>
            <div class="btn-row" style="margin-top:10px">
              <button type="button" class="btn primary" onClick={submitWifi}>
                {formMode === 'primary' ? 'Conectar rede principal' : 'Salvar rede backup'}
              </button>
              <button type="button" class="btn" onClick={() => setFormMode('none')}>Cancelar</button>
            </div>
          </div>
        )}
      </section>
    </>
  );
}
