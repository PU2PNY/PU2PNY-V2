import { useEffect, useState } from 'preact/hooks';
import { api, hzToMHz, postJSON, startOp } from '../api';

const ORDER = ['DMR', 'DSTAR', 'YSF', 'P25', 'NXDN', 'POCSAG', 'M17', 'FM'];
const DEFS: Record<string, { label: string; help: string; families: [string, string][] }> = {
  DMR: {
    label: 'DMR',
    help: 'BrandMeister, XLX, TGIF, FreeDMR, DMR+, HBLink · Color Code, Slot, ESSID e Talker Alias.',
    families: [['XLX', 'XLX'], ['BrandMeister', 'BrandMeister'], ['TGIF', 'TGIF'], ['FreeDMR', 'FreeDMR'], ['DMR+', 'DMR+ / IPSC2'], ['HBLink', 'HBLink'], ['DMR', 'Outros DMR']],
  },
  DSTAR: {
    label: 'D-Star',
    help: 'XLX, REF/DPlus, XRF/DExtra e DCS · Módulo local RPT1 (padrão B) e módulo remoto A–Z.',
    families: [['XLX', 'XLX'], ['DPlus', 'REF / DPlus'], ['DExtra', 'XRF / DExtra'], ['DCS', 'DCS']],
  },
  YSF: {
    label: 'YSF / C4FM',
    help: 'Refletores YSF, salas FCS ou modo DG-ID direto para Yaesu System Fusion.',
    families: [['YSF', 'YSF Reflector'], ['FCS', 'FCS'], ['DG-ID', 'DG-ID Direto']],
  },
  P25: { label: 'P25', help: 'Refletores / Talkgroups P25 com NAC configurável.', families: [['P25', 'P25']] },
  NXDN: { label: 'NXDN', help: 'Refletores / Talkgroups NXDN com RAN configurável.', families: [['NXDN', 'NXDN']] },
  POCSAG: { label: 'POCSAG / DAPNET', help: 'Servidor DAPNET + AuthKey + frequência TX.', families: [['DAPNET', 'DAPNET']] },
  M17: { label: 'M17', help: 'Refletores M17 + módulo remoto A–Z.', families: [['M17', 'M17']] },
  FM: { label: 'FM', help: 'Ponte FMGateway / USRP (quando suportado pelo modem).', families: [['FM', 'FM / USRP']] },
};

const AZ = Array.from({ length: 26 }, (_, i) => String.fromCharCode(65 + i));

export function ProtocolsView({ dash, onRefreshDash }: { dash: any; onRefreshDash: () => void }) {
  const [cfg, setCfg] = useState<any>({});
  const [profiles, setProfiles] = useState<Record<string, any>>({});
  const [protoStatus, setProtoStatus] = useState<any>({});
  const [selected, setSelected] = useState<string>('DMR');
  const [catalog, setCatalog] = useState<any[]>([]);
  const [family, setFamily] = useState('');
  const [search, setSearch] = useState('');

  // Form fields
  const [callsign, setCallsign] = useState('');
  const [dmrId, setDmrId] = useState('');
  const [serverName, setServerName] = useState('');
  const [address, setAddress] = useState('');
  const [port, setPort] = useState('');
  const [password, setPassword] = useState('');
  const [showPass, setShowPass] = useState(false);
  const [useMode, setUseMode] = useState<'hotspot' | 'repeater'>('hotspot');
  const [rxMHz, setRxMHz] = useState('438.800000');
  const [txMHz, setTxMHz] = useState('438.800000');
  const [slot, setSlot] = useState('2');
  const [cc, setCc] = useState(1);
  const [essid, setEssid] = useState('');
  const [talkerAlias, setTalkerAlias] = useState(true);
  const [dstarLocal, setDstarLocal] = useState('B');
  const [remoteMod, setRemoteMod] = useState('D');
  const [dgid, setDgid] = useState(0);
  const [nac, setNac] = useState(293);
  const [ran, setRan] = useState(1);
  const [rxOffset, setRxOffset] = useState(0);
  const [txOffset, setTxOffset] = useState(0);
  const [rfLevel, setRfLevel] = useState(100);
  const [berOffset, setBerOffset] = useState(0);

  async function loadAll(initial = false) {
    try {
      const [c, p, st] = await Promise.all([
        api('/api/config'),
        api('/api/protocol/profiles'),
        api('/api/protocol/status').catch(() => ({})),
      ]);
      setCfg(c);
      setProfiles(p.profiles || {});
      setProtoStatus(st);
      if (initial) {
        setCallsign(c.callsign || '');
        setDmrId(c.dmr_id || '');
        setRxOffset(c.rx_offset || 0);
        setTxOffset(c.tx_offset || 0);
        setRfLevel(c.rf_level || 100);
        setBerOffset(c.rx_offset || 0);
        const req = new URLSearchParams(location.search).get('protocol')?.toUpperCase();
        const first = req && DEFS[req] ? req : (DEFS[String(c.protocol || '').toUpperCase()] ? String(c.protocol).toUpperCase() : 'DMR');
        setSelected(first);
        hydrateForm(first, p.profiles || {}, c);
      }
    } catch {}
  }

  function hydrateForm(proto: string, profMap: Record<string, any>, baseCfg: any) {
    const x = profMap[proto] || (String(baseCfg.protocol || '').toUpperCase() === proto ? baseCfg : {});
    const rx = x.rx_hz || baseCfg.rx_hz || 438800000;
    const tx = x.tx_hz || rx;
    setUseMode(x.use_mode === 'repeater' ? 'repeater' : 'hotspot');
    setRxMHz(hzToMHz(rx));
    setTxMHz(hzToMHz(tx));
    setFamily(x.network_kind || '');
    setServerName(x.server_name || '');
    setAddress(x.server_address || '');
    setPort(x.server_port ? String(x.server_port) : '');
    setSlot(x.dmr_slot || baseCfg.dmr_slot || '2');
    setCc(x.color_code ?? baseCfg.color_code ?? 1);
    setEssid(x.essid || '');
    setTalkerAlias(x.talker_alias ?? true);
    setDstarLocal(x.dstar_local_module || baseCfg.dstar_local_module || 'B');
    setRemoteMod(x.module || (proto === 'DSTAR' ? 'D' : 'C'));
    setDgid(x.dgid || 0);
    setNac(x.nac || 293);
    setRan(x.ran || 1);
    setPassword('');
    setSearch('');
  }

  async function fetchCatalog(proto: string, refresh = false) {
    const op = refresh ? startOp('Atualizando listas públicas', `Baixando servidores oficiais (${DEFS[proto].label})...`) : null;
    try {
      const d = await api(`/api/servers?protocol=${encodeURIComponent(proto)}`, {
        method: refresh ? 'POST' : 'GET',
        timeoutMs: 45000,
      });
      const list = Array.isArray(d.servers) ? d.servers : [];
      setCatalog(list);
      // If form has no server filled yet, select top server cleanly
      if (list.length > 0) {
        const prof = profiles[proto];
        if (!prof?.server_address) {
          applyServerItem(list[0], proto);
        }
      }
      if (op) op.done(d.message || `${list.length} servidores carregados.`);
    } catch (e: any) {
      if (op) op.error(e.message);
    }
  }

  function applyServerItem(x: any, proto = selected) {
    if (!x) return;
    setServerName(x.name || '');
    setAddress(x.address || '');
    setPort(x.port ? String(x.port) : '');
    if (x.kind) setFamily(x.kind);
    if (x.default_module) setRemoteMod(x.default_module);
    if (proto === 'DMR' && x.kind === 'XLX') setEssid('');
  }

  useEffect(() => { loadAll(true); }, []);
  useEffect(() => { fetchCatalog(selected, false); }, [selected]);

  const filtered = catalog.filter((x) => {
    if (family && x.kind !== family) return false;
    if (search.trim()) {
      const q = search.trim().toLowerCase();
      const hay = `${x.name || ''} ${x.id || ''} ${x.address || ''} ${x.description || ''} ${x.kind || ''}`.toLowerCase();
      if (!hay.includes(q)) return false;
    }
    return true;
  });

  async function saveIdentity() {
    const cs = callsign.trim().toUpperCase();
    const id = dmrId.trim();
    const op = startOp('Salvando identidade', 'Aplicando indicativo e DMR ID nos gateways...');
    try {
      const r = await postJSON('/api/identity/apply', { callsign: cs, dmr_id: id }, 25000);
      op.done(r.message || 'Identidade salva.');
      loadAll(false);
      onRefreshDash();
    } catch (e: any) {
      op.error(e.message);
    }
  }

  async function toggleVisibility(pub: boolean) {
    const op = startOp('Alterando visibilidade', pub ? 'Aplicando modo Público (SelfOnly=0)...' : 'Aplicando modo Privado (SelfOnly=1)...');
    try {
      await postJSON('/api/config', { action: 'visibility', public: pub });
      setCfg({ ...cfg, public: pub });
      op.done(pub ? 'Modo Público aplicado.' : 'Modo Privado aplicado.');
      onRefreshDash();
    } catch (e: any) {
      op.error(e.message);
    }
  }

  async function saveProtocol(activate: boolean) {
    const cs = callsign.trim().toUpperCase();
    const id = dmrId.trim();
    const chosen = filtered.find((x) => x.name === serverName && x.address === address) || filtered[0];
    let pw = password;
    if (!pw && chosen?.default_password && !profiles[selected]?.password_set) pw = chosen.default_password;

    const targetSrv = serverName || chosen?.name || address;
    const modLabel = (selected === 'DSTAR' || selected === 'M17' || (selected === 'DMR' && family === 'XLX')) && remoteMod ? ` · Mod ${remoteMod}` : '';
    const op = startOp(
      activate ? `Conectando ao ${DEFS[selected].label}` : `Salvando perfil ${DEFS[selected].label}`,
      activate
        ? `Conectando ao protocolo ${DEFS[selected].label} (${targetSrv}${modLabel})... Aguardando conexão e áudio no rádio.`
        : 'Salvando perfil sem reiniciar o rádio ativo...'
    );
    try {
      const r = await postJSON('/api/protocol/profiles', {
        action: activate ? 'apply' : 'save',
        activate,
        protocol: selected,
        callsign: cs,
        dmr_id: id,
        rx: rxMHz,
        tx: useMode === 'repeater' ? txMHz : rxMHz,
        use_mode: useMode,
        network_kind: family || chosen?.kind || selected,
        server_name: targetSrv,
        server_address: address || chosen?.address || '',
        server_port: Number(port || chosen?.port || 0),
        server_password: pw,
        module: remoteMod,
        dstar_local_module: dstarLocal,
        color_code: Number(cc),
        dmr_slot: slot,
        essid: selected === 'DMR' && family !== 'XLX' ? essid : '',
        dgid: Number(dgid),
        nac: Number(nac),
        ran: Number(ran),
        talker_alias: talkerAlias,
        rx_offset: Number(rxOffset),
        tx_offset: Number(txOffset),
        rf_level: Number(rfLevel),
      }, 40000);
      setPassword('');
      if (activate) {
        op.step(`Aguardando confirmação de conexão em ${targetSrv}${modLabel}...`, 65);
        for (let i = 0; i < 15; i++) {
          await new Promise((res) => setTimeout(res, 1000));
          const st = await api('/api/protocol/status').catch(() => null);
          if (st?.connected) {
            op.done(`Conectado em ${DEFS[selected].label} · ${targetSrv}${modLabel}!`, 900);
            await loadAll(false);
            onRefreshDash();
            return;
          }
        }
      }
      op.done(r.message || 'Configuração salva.', 1200);
      await loadAll(false);
      onRefreshDash();
    } catch (e: any) {
      op.error(e.message);
    }
  }

  async function applyBer() {
    const op = startOp('Aplicando RXOffset', `Ajustando RXOffset para ${berOffset} Hz...`);
    try {
      const r = await postJSON('/api/rf/ber-calibration', { action: 'save', rx_offset_hz: Number(berOffset) }, 25000);
      setRxOffset(Number(berOffset));
      op.done(r.message || 'RXOffset aplicado.');
    } catch (e: any) {
      op.error(e.message);
    }
  }

  const activeProto = String(cfg.protocol || '').toUpperCase();
  const showModule = selected === 'DSTAR' || selected === 'M17' || (selected === 'DMR' && family === 'XLX');
  const showPassField = selected === 'DMR' || selected === 'POCSAG';
  const unconfigured = !cfg.callsign || !activeProto || !cfg.rx_hz;

  return (
    <>
      {unconfigured && (
        <div class="banner info">
          <b>Configuração inicial do rádio:</b> informe seu <b>Indicativo</b> e <b>DMR ID</b>, escolha o protocolo e servidor abaixo, defina a frequência RX e clique em <b>Salvar e Ativar</b>.
        </div>
      )}

      {/* Compact Identity & Visibility row */}
      <section class="panel">
        <div class="grid-3" style="align-items:end">
          <div class="field">
            <label>Indicativo</label>
            <input value={callsign} onInput={(e: any) => setCallsign(e.currentTarget.value.toUpperCase())} placeholder="PU2PNY" maxLength={16} />
          </div>
          <div class="field">
            <label>DMR ID</label>
            <input value={dmrId} onInput={(e: any) => setDmrId(e.currentTarget.value)} placeholder="7240000" maxLength={9} inputMode="numeric" />
          </div>
          <div class="btn-row" style="justify-content:space-between">
            <button type="button" class="btn primary" onClick={saveIdentity}>Salvar identidade</button>
            <div class="seg" role="group" aria-label="Visibilidade">
              <button type="button" class={cfg.public !== false ? 'active' : ''} onClick={() => toggleVisibility(true)}>Público</button>
              <button type="button" class={cfg.public === false ? 'active' : ''} onClick={() => toggleVisibility(false)}>Privado</button>
            </div>
          </div>
        </div>
      </section>

      {/* Protocol selector strip */}
      <section class="panel">
        <div class="panel-head">
          <h2>Protocolos MMDVM</h2>
          <span class="mono dim" style="font-size:11.5px">Ativo: {LABELS_SHORT(activeProto)} · {protoStatus.gateway || '—'}</span>
        </div>
        <div class="profile-strip">
          {ORDER.map((p) => {
            const prof = profiles[p];
            const ok = !!(prof && prof.rx_hz);
            return (
              <button
                key={p}
                type="button"
                class={`prof-btn ${activeProto === p ? 'active' : ''}`}
                style={selected === p ? 'outline:2px solid var(--accent);outline-offset:1px' : undefined}
                onClick={() => { setSelected(p); hydrateForm(p, profiles, cfg); }}
              >
                <span class={`led ${activeProto === p ? 'g' : ok ? 'y' : 'm'}`} />
                <span>{DEFS[p].label}</span>
                {ok && <small>{(prof.rx_hz / 1e6).toFixed(3)}</small>}
              </button>
            );
          })}
        </div>
      </section>

      <div class="grid-live">
        {/* Complete per-protocol configuration editor */}
        <section class="panel">
          <div class="panel-head">
            <h2>Configurar {DEFS[selected].label}</h2>
            <button type="button" class="btn sm" onClick={() => fetchCatalog(selected, true)}>↻ Atualizar listas públicas</button>
          </div>
          <p class="dim" style="margin:0 0 10px;font-size:12px">{DEFS[selected].help}</p>

          <div class="grid-2" style="margin-bottom:10px">
            <div class="field">
              <label>Rede / Sistema</label>
              <select value={family} onChange={(e: any) => setFamily(e.currentTarget.value)}>
                <option value="">Todas ({catalog.length})</option>
                {DEFS[selected].families.map(([v, lbl]) => <option key={v} value={v}>{lbl}</option>)}
              </select>
            </div>
            <div class="field">
              <label>Filtrar servidor / host</label>
              <input value={search} onInput={(e: any) => setSearch(e.currentTarget.value)} placeholder="XLX026, 7242, Brasil, TGIF..." />
            </div>
          </div>

          <div class="field" style="margin-bottom:10px">
            <label>Servidor / Refletor ({filtered.length} de {catalog.length})</label>
            <select
              value={filtered.findIndex((x) => x.name === serverName && x.address === address)}
              onChange={(e: any) => applyServerItem(filtered[Number(e.currentTarget.value)])}
            >
              <option value={-1}>Selecione na lista ou edite em Avançado...</option>
              {filtered.map((x, idx) => (
                <option key={`${x.kind}-${x.name}-${idx}`} value={idx}>
                  {x.priority <= 1 ? '★ ' : ''}{x.name}{x.description && x.description !== x.name ? ` · ${x.description}` : ''} [{x.kind}]
                </option>
              ))}
            </select>
          </div>

          {/* Protocol-specific controls */}
          {selected === 'DMR' && (
            <div class="grid-3" style="margin-bottom:10px">
              <div class="field">
                <label>Time Slot</label>
                <select value={slot} onChange={(e: any) => setSlot(e.currentTarget.value)}>
                  <option value="2">TS2</option>
                  <option value="1">TS1</option>
                </select>
              </div>
              <div class="field">
                <label>Color Code</label>
                <input type="number" min={0} max={15} value={cc} onInput={(e: any) => setCc(Number(e.currentTarget.value))} />
              </div>
              {family !== 'XLX' && (
                <div class="field">
                  <label>ESSID / Rádio</label>
                  <select value={essid} onChange={(e: any) => setEssid(e.currentTarget.value)}>
                    <option value="">Sem sufixo</option>
                    {Array.from({ length: 99 }, (_, i) => {
                      const v = String(i + 1).padStart(2, '0');
                      return <option key={v} value={v}>Rádio {i + 1} ({v})</option>;
                    })}
                  </select>
                </div>
              )}
            </div>
          )}

          {selected === 'DSTAR' && (
            <div class="grid-2" style="margin-bottom:10px">
              <div class="field">
                <label>Módulo local (RPT1)</label>
                <select value={dstarLocal} onChange={(e: any) => setDstarLocal(e.currentTarget.value)}>
                  {['A', 'B', 'C', 'D'].map((m) => <option key={m} value={m}>{m}{m === 'B' ? ' (padrão)' : ''}</option>)}
                </select>
              </div>
              <div class="field">
                <label>Módulo remoto refletor</label>
                <select value={remoteMod} onChange={(e: any) => setRemoteMod(e.currentTarget.value)}>
                  {AZ.map((m) => <option key={m} value={m}>{m}</option>)}
                </select>
              </div>
            </div>
          )}

          {showModule && selected !== 'DSTAR' && (
            <div class="field" style="margin-bottom:10px">
              <label>Módulo remoto (A–Z)</label>
              <select value={remoteMod} onChange={(e: any) => setRemoteMod(e.currentTarget.value)}>
                {AZ.map((m) => <option key={m} value={m}>{m}</option>)}
              </select>
            </div>
          )}

          {selected === 'YSF' && family === 'DG-ID' && (
            <div class="field" style="margin-bottom:10px">
              <label>DG-ID (0–99)</label>
              <input type="number" min={0} max={99} value={dgid} onInput={(e: any) => setDgid(Number(e.currentTarget.value))} />
            </div>
          )}

          {selected === 'P25' && (
            <div class="field" style="margin-bottom:10px">
              <label>P25 NAC</label>
              <input type="number" min={0} max={4095} value={nac} onInput={(e: any) => setNac(Number(e.currentTarget.value))} />
            </div>
          )}

          {selected === 'NXDN' && (
            <div class="field" style="margin-bottom:10px">
              <label>NXDN RAN</label>
              <input type="number" min={0} max={63} value={ran} onInput={(e: any) => setRan(Number(e.currentTarget.value))} />
            </div>
          )}

          {showPassField && (
            <div class="field" style="margin-bottom:10px">
              <label>{selected === 'POCSAG' ? 'DAPNET AuthKey' : family === 'BrandMeister' ? 'BrandMeister Hotspot Security' : 'Senha do servidor'}</label>
              <div class="inline-input">
                <input
                  type={showPass ? 'text' : 'password'}
                  value={password}
                  onInput={(e: any) => setPassword(e.currentTarget.value)}
                  placeholder={profiles[selected]?.password_set ? 'Senha já salva (deixe vazio para manter)' : 'Digite a senha do servidor'}
                />
                <button type="button" class="btn sm" onClick={() => setShowPass(!showPass)}>{showPass ? 'Ocultar' : 'Mostrar'}</button>
              </div>
            </div>
          )}

          {/* RF Frequency & Mode */}
          <div class="grid-3" style="margin-bottom:10px">
            <div class="field">
              <label>Modo RF</label>
              <select value={useMode} onChange={(e: any) => setUseMode(e.currentTarget.value)}>
                <option value="hotspot">Hotspot (Simplex)</option>
                <option value="repeater">Repetidora (Duplex)</option>
              </select>
            </div>
            <div class="field">
              <label>RX (MHz)</label>
              <input value={rxMHz} onInput={(e: any) => { setRxMHz(e.currentTarget.value); if (useMode === 'hotspot') setTxMHz(e.currentTarget.value); }} inputMode="decimal" />
            </div>
            {useMode === 'repeater' && (
              <div class="field">
                <label>TX (MHz)</label>
                <input value={txMHz} onInput={(e: any) => setTxMHz(e.currentTarget.value)} inputMode="decimal" />
              </div>
            )}
          </div>

          {selected === 'DMR' && (
            <label style="display:inline-flex;align-items:center;gap:6px;margin-bottom:10px;font-size:12px;cursor:pointer">
              <input type="checkbox" checked={talkerAlias} onChange={(e: any) => setTalkerAlias(e.currentTarget.checked)} />
              Talker Alias DMR (DumpTAData)
            </label>
          )}

          <details class="fold" style="margin-bottom:12px">
            <summary>Avançado — host manual, porta e offsets RF</summary>
            <div class="grid-3" style="margin-top:8px">
              <div class="field"><label>Nome</label><input value={serverName} onInput={(e: any) => setServerName(e.currentTarget.value)} /></div>
              <div class="field"><label>Host / IP</label><input value={address} onInput={(e: any) => setAddress(e.currentTarget.value)} /></div>
              <div class="field"><label>Porta</label><input type="number" value={port} onInput={(e: any) => setPort(e.currentTarget.value)} placeholder={selected === 'DSTAR' ? 'Auto' : '62031'} /></div>
              <div class="field"><label>RXOffset (Hz)</label><input type="number" value={rxOffset} onInput={(e: any) => setRxOffset(Number(e.currentTarget.value))} /></div>
              <div class="field"><label>TXOffset (Hz)</label><input type="number" value={txOffset} onInput={(e: any) => setTxOffset(Number(e.currentTarget.value))} /></div>
              <div class="field"><label>RF Level (%)</label><input type="number" min={1} max={100} value={rfLevel} onInput={(e: any) => setRfLevel(Number(e.currentTarget.value))} /></div>
            </div>
          </details>

          <div class="btn-row">
            <button type="button" class="btn" onClick={() => saveProtocol(false)}>Salvar perfil</button>
            <button type="button" class="btn primary" onClick={() => saveProtocol(true)}>Salvar e Ativar {DEFS[selected].label}</button>
          </div>
        </section>

        {/* Right column: Active radio status + BER RXOffset calibration */}
        <div style="display:flex;flex-direction:column;gap:12px">
          <section class="panel">
            <div class="panel-head">
              <h2>Estado atual</h2>
              <span class={`chip ${protoStatus.connected ? 'live-rx' : 'live-stby'}`}>
                <span class={`led ${protoStatus.connected ? 'g' : protoStatus.active ? 'y' : 'm'}`} />
                {protoStatus.connected ? 'Conectado' : protoStatus.active ? 'Ativo' : 'Aguardando'}
              </span>
            </div>
            <div class="kv-list">
              <div class="kv"><span>Protocolo</span><b class="mono">{LABELS_SHORT(activeProto)}</b></div>
              <div class="kv"><span>Servidor</span><b class="mono">{cfg.server_name || '—'}</b></div>
              <div class="kv"><span>Endereço</span><b class="mono">{cfg.server_address ? `${cfg.server_address}${cfg.server_port ? ':' + cfg.server_port : ''}` : '—'}</b></div>
              <div class="kv"><span>Frequência</span><b class="mono">{cfg.rx_hz ? `${hzToMHz(cfg.rx_hz)} MHz` : '—'}</b></div>
              <div class="kv"><span>Gateway</span><b class="mono">{protoStatus.gateway || '—'} ({protoStatus.gateway_active ? 'ON' : 'OFF'})</b></div>
              <div class="kv"><span>Visibilidade</span><b>{cfg.public === false ? 'Privado (SelfOnly)' : 'Público'}</b></div>
            </div>
          </section>

          <section class="panel">
            <div class="panel-head"><h2>Calibração RF / BER (RXOffset)</h2></div>
            <div class="field" style="margin-bottom:8px">
              <label>RXOffset (Hz)</label>
              <div class="inline-input">
                <button type="button" class="btn sm" onClick={() => setBerOffset((v) => Math.max(-10000, v - 100))}>−100</button>
                <input type="number" step={100} value={berOffset} onInput={(e: any) => setBerOffset(Number(e.currentTarget.value))} />
                <button type="button" class="btn sm" onClick={() => setBerOffset((v) => Math.min(10000, v + 100))}>+100</button>
              </div>
            </div>
            <button type="button" class="btn primary sm" onClick={applyBer}>Aplicar RXOffset</button>
          </section>
        </div>
      </div>
    </>
  );
}

function LABELS_SHORT(p: string) {
  return DEFS[p]?.label || '—';
}
