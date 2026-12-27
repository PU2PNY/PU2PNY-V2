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
  const [slot1TGs, setSlot1TGs] = useState('');
  const [slot2TGs, setSlot2TGs] = useState('');
  const [net2Enabled, setNet2Enabled] = useState(false);
  const [net2Kind, setNet2Kind] = useState('FreeDMR');
  const [net2Name, setNet2Name] = useState('');
  const [net2Addr, setNet2Addr] = useState('');
  const [net2Port, setNet2Port] = useState('62031');
  const [net2Pass, setNet2Pass] = useState('');
  const [net2Mod, setNet2Mod] = useState('C');
  const [net2Essid, setNet2Essid] = useState('');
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
  const [dmrJitter, setDmrJitter] = useState(360);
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
        setDmrJitter(c.dmr_jitter || 360);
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
    setSlot1TGs(x.dmr_slot1_tgs || baseCfg.dmr_slot1_tgs || '');
    setSlot2TGs(x.dmr_slot2_tgs || baseCfg.dmr_slot2_tgs || '');
    setNet2Enabled(Boolean(x.dmr_net2_enabled ?? baseCfg.dmr_net2_enabled));
    setNet2Kind(x.dmr_net2_kind || baseCfg.dmr_net2_kind || 'FreeDMR');
    setNet2Name(x.dmr_net2_name || baseCfg.dmr_net2_name || '');
    setNet2Addr(x.dmr_net2_address || baseCfg.dmr_net2_address || '');
    setNet2Port(String(x.dmr_net2_port || baseCfg.dmr_net2_port || 62031));
    setNet2Pass('');
    setNet2Mod(x.dmr_net2_module || baseCfg.dmr_net2_module || 'C');
    setNet2Essid(x.dmr_net2_essid || baseCfg.dmr_net2_essid || '');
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
        dmr_slot1_tgs: selected === 'DMR' ? slot1TGs : '',
        dmr_slot2_tgs: selected === 'DMR' ? slot2TGs : '',
        dmr_net2_enabled: selected === 'DMR' && slot === 'both' ? net2Enabled : false,
        dmr_net2_kind: net2Kind,
        dmr_net2_name: net2Name,
        dmr_net2_address: net2Addr,
        dmr_net2_port: Number(net2Port || 62031),
        dmr_net2_password: net2Pass,
        dmr_net2_module: net2Mod,
        dmr_net2_essid: net2Essid,
        essid: selected === 'DMR' && family !== 'XLX' ? essid : '',
        dgid: Number(dgid),
        nac: Number(nac),
        ran: Number(ran),
        talker_alias: talkerAlias,
        rx_offset: Number(rxOffset),
        tx_offset: Number(txOffset),
        rf_level: Number(rfLevel),
        dmr_jitter: Number(dmrJitter),
      }, 40000);
      setPassword('');
      setNet2Pass('');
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
          <div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap">
            {dash?.hardware?.mmdvm?.board_label && (
              <span class="chip mono live-rx" title={dash?.hardware?.mmdvm?.clean_model || dash?.hardware?.mmdvm?.model || ''}>
                Placa: {dash.hardware.mmdvm.board_label}
              </span>
            )}
            <span class="mono dim" style="font-size:11.5px">Ativo: {LABELS_SHORT(activeProto)} · {protoStatus.gateway || '—'}</span>
          </div>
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
            <>
              <div class="grid-3" style="margin-bottom:10px">
                <div class="field">
                  <label>Time Slot</label>
                  <select value={slot} onChange={(e: any) => setSlot(e.currentTarget.value)}>
                    <option value="2">TS2 — Slot 2</option>
                    <option value="1">TS1 — Slot 1</option>
                    <option value="both">TS1 + TS2 — Configurar por Slot</option>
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

              {slot !== 'both' ? (
                <div class="field" style="margin-bottom:10px">
                  <label>Talkgroups fixos no Slot {slot} (opcional — vazio = todos)</label>
                  <input
                    value={slot === '1' ? slot1TGs : slot2TGs}
                    onInput={(e: any) => slot === '1' ? setSlot1TGs(e.currentTarget.value) : setSlot2TGs(e.currentTarget.value)}
                    placeholder="Ex.: 724, 7242, 724942"
                  />
                </div>
              ) : (
                <div class="grid-2" style="margin-bottom:10px">
                  <div class="stat-box" style="display:flex;flex-direction:column;gap:8px">
                    <small>Slot 2 (TS2) — Servidor Principal</small>
                    <div class="dim" style="font-size:11.5px">
                      Rede: <b class="mono" style="color:var(--text)">{serverName || family || 'Selecione acima'}</b>
                    </div>
                    <div class="field">
                      <label>Talkgroups fixos no Slot 2 (opcional)</label>
                      <input value={slot2TGs} onInput={(e: any) => setSlot2TGs(e.currentTarget.value)} placeholder="Ex.: 724942 (vazio = todos)" />
                    </div>
                  </div>
                  <div class="stat-box" style="display:flex;flex-direction:column;gap:8px">
                    <small>Slot 1 (TS1) — Mesmo ou Outro Sistema DMR</small>
                    <div class="field">
                      <label>Sistema do Slot 1</label>
                      <select value={net2Enabled ? 'custom' : 'same'} onChange={(e: any) => setNet2Enabled(e.currentTarget.value === 'custom')}>
                        <option value="same">Mesmo servidor do Slot 2</option>
                        <option value="custom">Outro sistema DMR independente</option>
                      </select>
                    </div>
                    <div class="field">
                      <label>Talkgroups fixos no Slot 1 (opcional)</label>
                      <input value={slot1TGs} onInput={(e: any) => setSlot1TGs(e.currentTarget.value)} placeholder="Ex.: 724, 7242 (vazio = todos)" />
                    </div>
                    {net2Enabled && (
                      <div style="display:flex;flex-direction:column;gap:6px;padding-top:6px;border-top:1px solid var(--border)">
                        <div class="field">
                          <label>Rede do Slot 1</label>
                          <select
                            value={net2Kind}
                            onChange={(e: any) => {
                              const k = e.currentTarget.value;
                              setNet2Kind(k);
                              const firstMatch = catalog.find((item) => item.kind === k);
                              if (firstMatch) {
                                setNet2Name(firstMatch.name || '');
                                setNet2Addr(firstMatch.address || '');
                                setNet2Port(String(firstMatch.port || 62031));
                                if (firstMatch.default_module) setNet2Mod(firstMatch.default_module);
                              }
                            }}
                          >
                            {DEFS.DMR.families.map(([v, lbl]) => <option key={v} value={v}>{lbl}</option>)}
                          </select>
                        </div>
                        <div class="field">
                          <label>Servidor do Slot 1</label>
                          <select
                            value={catalog.findIndex((x) => x.name === net2Name && x.address === net2Addr)}
                            onChange={(e: any) => {
                              const x = catalog[Number(e.currentTarget.value)];
                              if (x) {
                                setNet2Name(x.name || '');
                                setNet2Addr(x.address || '');
                                setNet2Port(String(x.port || 62031));
                                if (x.kind) setNet2Kind(x.kind);
                                if (x.default_module) setNet2Mod(x.default_module);
                              }
                            }}
                          >
                            <option value={-1}>Selecione na lista...</option>
                            {catalog.filter((x) => !net2Kind || x.kind === net2Kind).map((x, idx) => (
                              <option key={`n2-${idx}`} value={catalog.indexOf(x)}>
                                {x.name} [{x.kind}]
                              </option>
                            ))}
                          </select>
                        </div>
                        <div class="grid-2">
                          <div class="field">
                            <label>Host Slot 1</label>
                            <input value={net2Addr} onInput={(e: any) => setNet2Addr(e.currentTarget.value)} placeholder="br.freedmr.uk" />
                          </div>
                          <div class="field">
                            <label>Porta</label>
                            <input type="number" value={net2Port} onInput={(e: any) => setNet2Port(e.currentTarget.value)} />
                          </div>
                        </div>
                        {net2Kind === 'XLX' ? (
                          <div class="field">
                            <label>Módulo XLX (Slot 1)</label>
                            <select value={net2Mod} onChange={(e: any) => setNet2Mod(e.currentTarget.value)}>
                              {AZ.map((m) => <option key={m} value={m}>{m}</option>)}
                            </select>
                          </div>
                        ) : (
                          <div class="grid-2">
                            <div class="field">
                              <label>Senha Slot 1</label>
                              <input type="password" value={net2Pass} onInput={(e: any) => setNet2Pass(e.currentTarget.value)} placeholder={profiles.DMR?.dmr_net2_pass_set ? 'Mantida' : 'passw0rd'} />
                            </div>
                            <div class="field">
                              <label>ESSID Slot 1</label>
                              <input value={net2Essid} onInput={(e: any) => setNet2Essid(e.currentTarget.value)} maxLength={2} placeholder="01" />
                            </div>
                          </div>
                        )}
                      </div>
                    )}
                  </div>
                </div>
              )}
              {slot === 'both' && dash?.hardware?.mmdvm?.variant === 'simplex' && (
                <div class="banner info" style="margin-bottom:10px">
                  <b>Placa MMDVM Simplex:</b> no modo 1 frequência, o sistema separa automaticamente os Talkgroups do Slot 1 e Slot 2 usando o rádio local. Para 2 slots reais simultâneos no ar, use uma placa <b>MMDVM Dual (Duplex)</b>.
                </div>
              )}
            </>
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

          {selected === 'YSF' && (
            <div class="banner info" style="margin-bottom:10px">
              <b>Dica C4FM / XLX:</b> em refletores XLX (como <b>BR-XLX026</b>), escolha o módulo diretamente no <b>DG-ID</b> do seu rádio Yaesu: <code class="mono">10=A · 11=B · 12=C · 13=D · 14=E (Eco)</code>. O encaminhamento Wires-X é ativado automaticamente.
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
              <label>{selected === 'POCSAG' ? 'DAPNET AuthKey' : family === 'BrandMeister' ? 'Senha Hotspot Security (BrandMeister)' : 'Senha do servidor'}</label>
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
              <label>Tipo de Operação</label>
              <select
                value={dash?.hardware?.mmdvm?.variant === 'simplex' ? 'hotspot' : useMode}
                onChange={(e: any) => setUseMode(e.currentTarget.value)}
              >
                <option value="hotspot">Hotspot (Simplex)</option>
                <option value="repeater" disabled={dash?.hardware?.mmdvm?.variant === 'simplex'}>
                  {dash?.hardware?.mmdvm?.variant === 'simplex' ? 'Duplex (requer placa Dual)' : 'Repetidora / Dual (Duplex)'}
                </option>
              </select>
            </div>
            <div class="field">
              <label>Frequência RX (MHz)</label>
              <input value={rxMHz} onInput={(e: any) => { setRxMHz(e.currentTarget.value); if (useMode === 'hotspot') setTxMHz(e.currentTarget.value); }} inputMode="decimal" />
            </div>
            {useMode === 'repeater' && dash?.hardware?.mmdvm?.variant !== 'simplex' ? (
              <div class="field">
                <label>Frequência TX (MHz)</label>
                <div class="inline-input">
                  <input value={txMHz} onInput={(e: any) => setTxMHz(e.currentTarget.value)} inputMode="decimal" />
                  {txMHz === rxMHz && (
                    <button
                      type="button"
                      class="btn sm"
                      title="Aplicar desvio +5.000 MHz (UHF repetidora)"
                      onClick={() => {
                        const v = parseFloat(String(rxMHz).replace(',', '.'));
                        if (!isNaN(v) && v > 0) setTxMHz((v + 5).toFixed(6));
                      }}
                    >
                      +5 MHz
                    </button>
                  )}
                </div>
              </div>
            ) : (
              <div class="field">
                <label>Buffer de Rede (Anti-falhas)</label>
                <select value={dmrJitter} onChange={(e: any) => setDmrJitter(Number(e.currentTarget.value))}>
                  <option value={180}>180 ms — Ultra rápido (fibra estável)</option>
                  <option value={360}>360 ms — Recomendado (equilibrado)</option>
                  <option value={480}>480 ms — Proteção reforçada (Wi-Fi)</option>
                  <option value={600}>600 ms — Máxima correção (4G/móvel)</option>
                </select>
              </div>
            )}
          </div>

          {selected === 'DMR' && (
            <label style="display:inline-flex;align-items:center;gap:6px;margin-bottom:10px;font-size:12px;cursor:pointer">
              <input type="checkbox" checked={talkerAlias} onChange={(e: any) => setTalkerAlias(e.currentTarget.checked)} />
              Mostrar nome do operador no rádio (Talker Alias DMR)
            </label>
          )}

          <details class="fold" style="margin-bottom:12px">
            <summary>Ajustes avançados — host manual, porta, buffer e offsets RF</summary>
            <div class="grid-3" style="margin-top:8px">
              <div class="field"><label>Nome</label><input value={serverName} onInput={(e: any) => setServerName(e.currentTarget.value)} /></div>
              <div class="field"><label>Host / IP</label><input value={address} onInput={(e: any) => setAddress(e.currentTarget.value)} /></div>
              <div class="field"><label>Porta</label><input type="number" value={port} onInput={(e: any) => setPort(e.currentTarget.value)} placeholder={selected === 'DSTAR' ? 'Auto' : '62031'} /></div>
              <div class="field"><label>Ajuste RX (Hz)</label><input type="number" value={rxOffset} onInput={(e: any) => setRxOffset(Number(e.currentTarget.value))} /></div>
              <div class="field"><label>Ajuste TX (Hz)</label><input type="number" value={txOffset} onInput={(e: any) => setTxOffset(Number(e.currentTarget.value))} /></div>
              <div class="field"><label>Potência RF (%)</label><input type="number" min={1} max={100} value={rfLevel} onInput={(e: any) => setRfLevel(Number(e.currentTarget.value))} /></div>
            </div>
          </details>

          <div class="btn-row">
            <button type="button" class="btn" onClick={() => saveProtocol(false)}>Salvar perfil</button>
            <button type="button" class="btn primary" onClick={() => saveProtocol(true)}>Salvar e Ativar {DEFS[selected].label}</button>
          </div>
        </section>

        {/* Right column: Active radio status + Automatic BER alignment & Buffer */}
        <div style="display:flex;flex-direction:column;gap:12px">
          <section class="panel">
            <div class="panel-head">
              <h2>Situação do Rádio</h2>
              <span class={`chip ${protoStatus.connected ? 'live-rx' : 'live-stby'}`}>
                <span class={`led ${protoStatus.connected ? 'g' : protoStatus.active ? 'y' : 'm'}`} />
                {protoStatus.connected ? 'Conectado' : protoStatus.active ? 'Ativo' : 'Aguardando'}
              </span>
            </div>
            <div class="kv-list">
              <div class="kv"><span>Modo ativo</span><b class="mono">{LABELS_SHORT(activeProto)}</b></div>
              <div class="kv"><span>Servidor</span><b class="mono">{cfg.server_name || '—'}</b></div>
              <div class="kv"><span>Endereço</span><b class="mono">{cfg.server_address ? `${cfg.server_address}${cfg.server_port ? ':' + cfg.server_port : ''}` : '—'}</b></div>
              <div class="kv"><span>Frequência</span><b class="mono">{cfg.rx_hz ? `${hzToMHz(cfg.rx_hz)} MHz` : '—'}</b></div>
              <div class="kv"><span>Buffer Anti-Falhas</span><b class="mono">{cfg.dmr_jitter || 360} ms</b></div>
              <div class="kv"><span>Acesso</span><b>{cfg.public === false ? 'Privado (só seu rádio)' : 'Público (todos)'}</b></div>
            </div>
          </section>

          <section class="panel">
            <div class="panel-head">
              <h2>Sintonia Automática (Auto-BER)</h2>
              <span class={`chip mono ${dash?.ber_auto?.status === 'tuning' ? 'warn-chip' : dash?.ber_auto?.status === 'optimal' ? 'live-rx' : ''}`}>
                {dash?.ber_auto?.status === 'tuning'
                  ? `Fora de ajuste (${dash?.ber_auto?.avg_ber || '—'}%)`
                  : dash?.ber_auto?.status === 'optimal'
                    ? `Alinhado (${dash?.ber_auto?.avg_ber || '0.0'}%)`
                    : dash?.ber_auto?.enabled === false
                      ? 'Pausado'
                      : 'Monitorando'}
              </span>
            </div>
            <p class="dim" style="margin:0 0 10px;font-size:12px">
              {dash?.ber_auto?.message || 'O hotspot analisa a qualidade da sua voz (BER) e ajusta automaticamente a sintonia (RX/TX Offset) se ficar fora do ideal (> 1.2%).'}
            </p>
            <div class="btn-row" style="margin-bottom:12px">
              <button
                type="button"
                class="btn sm primary"
                onClick={async () => {
                  const op = startOp('Ajuste Automático de Sintonia', 'Testando próximo passo de sintonia RX/TX para reduzir BER...');
                  try {
                    const r = await postJSON('/api/rf/ber-auto', { action: 'step_now' });
                    op.done(r.message || 'Sintonia ajustada.');
                    loadAll(false);
                    onRefreshDash();
                  } catch (e: any) { op.error(e.message); }
                }}
              >
                Auto-ajustar agora
              </button>
              <button
                type="button"
                class="btn sm"
                onClick={async () => {
                  await postJSON('/api/rf/ber-auto', { action: 'toggle', enabled: !(dash?.ber_auto?.enabled !== false) }).catch(() => {});
                  onRefreshDash();
                }}
              >
                {dash?.ber_auto?.enabled === false ? 'Ativar Auto-BER' : 'Pausar Auto-BER'}
              </button>
            </div>

            <div class="field" style="margin-bottom:8px;padding-top:8px;border-top:1px solid var(--border)">
              <label>Ajuste Manual de Sintonia — RXOffset (Hz)</label>
              <div class="inline-input">
                <button type="button" class="btn sm" onClick={() => setBerOffset((v) => Math.max(-10000, v - 100))}>−100</button>
                <input type="number" step={100} value={berOffset} onInput={(e: any) => setBerOffset(Number(e.currentTarget.value))} />
                <button type="button" class="btn sm" onClick={() => setBerOffset((v) => Math.min(10000, v + 100))}>+100</button>
              </div>
            </div>
            <button type="button" class="btn sm" onClick={applyBer}>Aplicar ajuste manual</button>
          </section>
        </div>
      </div>
    </>
  );
}

function LABELS_SHORT(p: string) {
  return DEFS[p]?.label || '—';
}
