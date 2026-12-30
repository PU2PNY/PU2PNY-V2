import { panelHost } from '../moved';
import { useEffect, useState } from 'preact/hooks';
import { api, ensurePassword, postJSON, startOp } from '../api';

function NetName({ slot, value, onSaved }: { slot: number; value: string; onSaved: () => void }) {
  const [name, setName] = useState(value);
  const [msg, setMsg] = useState('');
  async function save(e: Event) {
    e.preventDefault();
    try {
      await postJSON('/api/network/wifi/profiles', { action: 'set-label', slot, label: name });
      setMsg('Salvo');
      window.setTimeout(onSaved, 900);
    } catch (err: any) { setMsg(err.message); }
  }
  return (
    <form class="field" onSubmit={save}>
      <label for={`net-name-${slot}`}>Identificação {msg && <span class="ok">· {msg}</span>}</label>
      <div class="inline-input">
        <input id={`net-name-${slot}`} value={name} maxLength={24} onInput={(e: any) => { setName(e.currentTarget.value); setMsg(''); }} placeholder="Ex.: Casa, Móvel" />
        <button type="submit" class="btn sm" disabled={name.trim() === value}>Salvar</button>
      </div>
    </form>
  );
}

export function InternetView({ dash, onRefreshDash }: { dash: any; onRefreshDash: () => void }) {
  const [diag, setDiag] = useState<any>({});
  const [profiles, setProfiles] = useState<any>({});
  const [scanRows, setScanRows] = useState<any[]>([]);
  const [scanning, setScanning] = useState(false);
  const [scanMsg, setScanMsg] = useState('');
  const [formMode, setFormMode] = useState(0) /* rede sendo configurada, 0 = nenhuma */;
  const [ssidSel, setSsidSel] = useState('');
  const [ssidManual, setSsidManual] = useState('');
  const [label, setLabel] = useState('');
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
    setScanMsg('');
    try {
      const r = await api('/api/wifi/scan?refresh=1', { timeoutMs: 45000 });
      const nets = Array.isArray(r.networks) ? r.networks : [];
      setScanRows(nets);
      setScanMsg(r.error || (!nets.length ? 'Nenhuma rede encontrada. Aproxime o hotspot do roteador ou digite o nome da rede.' : r.saved ? 'Lista feita antes de a rede própria do hotspot ligar. Se a sua não aparecer, digite o nome dela.' : ''));
    } catch (e: any) { setScanMsg(e.message); }
    setScanning(false);
  }

  async function submitWifi() {
    const ssid = ssidManual.trim() || ssidSel;
    if (!ssid || !(await ensurePassword(false).catch(() => false))) return;
    if (formMode === 1) {
      if (!confirm(`O hotspot vai desconectar da rede atual (ou AP PU2PNY-V2) e conectar em "${ssid}". Conecte seu aparelho na mesma rede e aguarde o retorno em http://${panelHost()}. Continuar?`)) return;
      const op = startOp(`Conectando em ${ssid}`, 'Trocando rede Wi-Fi. Se falhar, a rede anterior ou o AP PU2PNY-V2 retorna automaticamente...');
      try {
        await postJSON('/api/network/connect', { ssid, password: pass, label }, 10000).catch(() => ({}));
        for (let i = 0; i < 45; i++) {
          await new Promise((r) => setTimeout(r, 1000));
          try {
            const st = await api('/api/network/connect/status', { timeoutMs: 3000 });
            if (st.state === 'connected') {
              op.done(st.message || `Conectado em ${ssid}.`);
              setFormMode(0); setPass(''); setSsidManual('');
              loadNet(); onRefreshDash();
              return;
            }
            if (st.state === 'error' || st.state === 'recovery_ap') throw new Error(st.message || 'Falha ao conectar; rede anterior restaurada.');
          } catch (e: any) {
            if (/Falha|restaurada/i.test(e?.message || '')) throw e;
            op.step(`Aguardando o hotspot reaparecer em http://${panelHost()} (${ssid})...`);
            try {
              await fetch(`http://${panelHost()}/healthz?ts=${Date.now()}`, { mode: 'no-cors', cache: 'no-store' });
              op.done(`Conexão restabelecida em http://${panelHost()}!`);
              window.setTimeout(() => location.replace(`http://${panelHost()}/internet`), 900);
              return;
            } catch {}
          }
        }
        op.error(`Verifique se o seu dispositivo voltou à rede Wi-Fi e acesse http://${panelHost()}.`);
      } catch (e: any) {
        op.error(e.message);
      }
    } else if (formMode > 1) {
      const op = startOp(`Salvando rede Wi-Fi ${formMode}`, `Gravando ${ssid}...`);
      try {
        await postJSON('/api/network/wifi/profiles', { action: 'save-backup', slot: formMode, ssid, password: pass, label });
        op.done(`Rede Wi-Fi ${formMode} salva: ${ssid}.`);
        setFormMode(0); setPass(''); setSsidManual('');
        loadNet();
      } catch (e: any) {
        op.error(e.message);
      }
    }
  }

  async function promoteBackup(slot: number) {
    if (!confirm(`Usar a rede Wi-Fi ${slot} agora? Ela passa a ser a rede 1.`)) return;
    const op = startOp('Trocando de rede', 'Conectando...');
    try {
      const r = await postJSON('/api/network/wifi/profiles', { action: 'switch', slot });
      op.done(r.message || 'Troca iniciada.');
      window.setTimeout(() => { loadNet(); onRefreshDash(); }, 2500);
    } catch (e: any) { op.error(e.message); }
  }

  async function removeBackup(slot: number) {
    if (!confirm(`Remover a rede Wi-Fi ${slot}?`)) return;
    const op = startOp(`Removendo rede Wi-Fi ${slot}`, 'Apagando...');
    try {
      await postJSON('/api/network/wifi/profiles', { action: 'remove-backup', slot });
      op.done(`Rede Wi-Fi ${slot} removida.`);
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
            <div class="kv"><span>Endereço do painel</span><b class="mono">http://{panelHost()}</b></div>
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
          <h2>Redes Wi-Fi</h2>
          <div class="btn-row">
            <button type="button" class="btn sm" disabled={scanning} onClick={scanWifi}>{scanning ? 'Buscando...' : '↻ Buscar redes'}</button>
          </div>
        </div>

        <div class="grid-3">
          {[1, 2, 3, 4, 5].map((slot) => {
            const net = (profiles.networks || []).find((n: any) => n.slot === slot);
            const open = () => { setLabel(net?.label || ''); setPass(''); setSsidManual(''); setFormMode(slot); if (!scanRows.length) scanWifi(); };
            const inUse = Boolean(net?.ssid) && net.ssid === profiles.active_ssid;
            return (
              <div key={slot} class="stat-box wifi-card">
                <div style="display:flex;justify-content:space-between;align-items:flex-start;gap:8px">
                  <div style="min-inline-size:0">
                    <small>Rede Wi-Fi {slot}{net?.label ? ` · ${net.label}` : ''}</small>
                    <strong style="font-size:14px">{net?.ssid || 'Não configurada'}</strong>
                  </div>
                  {inUse && <span class="chip live-rx">Em uso</span>}
                </div>
                {net?.ssid && <NetName key={`${slot}-${net.ssid}-${net.label || ''}`} slot={slot} value={net.label || ''} onSaved={loadNet} />}
                <div class="btn-row">
                  <button type="button" class="btn sm" onClick={open}>{net?.ssid ? 'Trocar rede' : 'Adicionar'}</button>
                  {slot > 1 && net?.ssid && <button type="button" class="btn sm" onClick={() => promoteBackup(slot)}>Usar agora</button>}
                  {slot > 1 && net?.ssid && <button type="button" class="btn sm danger" onClick={() => removeBackup(slot)}>Remover</button>}
                </div>
              </div>
            );
          })}
        </div>
        <p class="dim" style="margin:8px 0 0;font-size:12px">Se a rede em uso cair, o hotspot procura as outras e entra sozinho na que estiver ao alcance.</p>

        {scanMsg && <p class="dim" role="status" style="margin:8px 0 0;font-size:12.5px">{scanMsg}</p>}

        {formMode > 0 && (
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
            <div class="field" style="margin-top:10px;max-inline-size:320px">
              <label>Identificação (opcional)</label>
              <input value={label} maxLength={24} onInput={(e: any) => setLabel(e.currentTarget.value)} placeholder="Ex.: Casa, Móvel" />
            </div>
            <div class="btn-row" style="margin-top:10px">
              <button type="button" class="btn primary" onClick={submitWifi}>
                {formMode === 1 ? 'Conectar na rede Wi-Fi 1' : `Salvar rede Wi-Fi ${formMode}`}
              </button>
              <button type="button" class="btn" onClick={() => setFormMode(0)}>Cancelar</button>
            </div>
          </div>
        )}
      </section>
    </>
  );
}
