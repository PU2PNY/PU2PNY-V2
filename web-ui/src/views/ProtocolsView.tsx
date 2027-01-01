import { HowTo } from '../components/HowTo';
import { CommandTip, hasCommands, RadioCommands } from '../components/RadioCommands';
import { useEffect, useRef, useState } from 'preact/hooks';
import { api, hzToMHz, postJSON, startOp } from '../api';
import { cleanMHz } from '../freq';
import { confirmLink } from '../linkwait';
import { accessName, AccessPanel } from '../components/AccessPanel';
import { HOSTS_EVENT } from '../components/HostsDialog';
import { FreqNotice } from '../components/FreqNotice';
import { Info } from '../components/Info';
import { BrandMeister } from '../components/BrandMeister';
import { ProfileBar, PROFILES_EVENT, SLOT_MODES } from '../components/ProfileBar';

// Como escrever o servidor à mão em cada tipo: exemplo do nome e porta de costume.
const HAND: Record<string, [string, string, string]> = {
  XLX: ['Refletor', 'XLX026', '62030'], DMR: ['Nome do servidor', 'Clube SP', '62031'], DSTAR: ['Refletor', 'DCS018', ''], YSF: ['Refletor', 'BR-XLX026', '42000'], FCS: ['Sala FCS', 'FCS00112', ''],
  P25: ['Número (TG) do refletor', '10200', '41000'], NXDN: ['Número (TG) do refletor', '65000', '41400'], POCSAG: ['Nome do servidor', 'DAPNET', '43434'], M17: ['Refletor', 'M17-BRA', '17000'], FM: ['Nome do servidor', 'USRP', '34001'],
};

const ORDER = ['DMR', 'DSTAR', 'YSF', 'P25', 'NXDN', 'POCSAG', 'M17', 'FM'];
const DEFS: Record<string, { label: string; help: string; families: [string, string][] }> = {
  DMR: {
    label: 'DMR',
    help: 'BrandMeister, XLX, TGIF, HotspotDPX, FreeDMR, DMR+, HBLink · Color Code, Slot, ESSID e Talker Alias.',
    families: [['XLX', 'XLX'], ['BrandMeister', 'BrandMeister'], ['TGIF', 'TGIF'], ['DPX', 'HotspotDPX'], ['FreeDMR', 'FreeDMR'], ['DMR+', 'DMR+ / IPSC2'], ['HBLink', 'HBLink'], ['DMR', 'Outros DMR']],
  },
  DSTAR: {
    label: 'D-Star',
    help: 'XLX, REF/DPlus, XRF/DExtra e DCS · Escolha o refletor e o módulo, de A a Z.',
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

// redes que só aceitam a chave pessoal do dono do hotspot
const ownKey = (kind?: string) => kind === 'TGIF' || kind === 'BrandMeister';

export function ProtocolsView({ dash, onRefreshDash }: { dash: any; onRefreshDash: () => void }) {
  const [cfg, setCfg] = useState<any>({});
  const [profiles, setProfiles] = useState<Record<string, any>>({});
  const [selected, setSelected] = useState<string>('DMR');
  const [catalog, setCatalog] = useState<any[]>([]);
  const [family, setFamily] = useState('');
  const [search, setSearch] = useState('');
  const [manual, setManual] = useState(false);
  const [slotN, setSlotN] = useState(0); // 0: o modo em si; 1 a 9: um perfil
  const [slotName, setSlotName] = useState('');

  // Form fields
  const [callsign, setCallsign] = useState('');
  const [dmrId, setDmrId] = useState('');
  const [serverName, setServerName] = useState('');
  const [address, setAddress] = useState('');
  const [port, setPort] = useState('');
  const [password, setPassword] = useState('');
  const [showPass, setShowPass] = useState(false);
  const [useMode, setUseMode] = useState<'hotspot' | 'repeater'>('hotspot');
  const [rxMHz, setRxMHz] = useState('433.125');
  const [txMHz, setTxMHz] = useState('433.125');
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

  // O que a tela mostra agora, para as respostas que chegam depois de ela mudar.
  const now = useRef<any>({});
  now.current = { selected, profiles, serverName, manual, slotN };
  const [ready, setReady] = useState(false); // só pede a lista depois de saber o protocolo em uso

  async function loadAll(initial = false) {
    try {
      const [c, p] = await Promise.all([
        api('/api/config'),
        api('/api/protocol/profiles'),
      ]);
      setCfg(c);
      setProfiles(p.profiles || {});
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
    fill(profMap[proto] || (String(baseCfg.protocol || '').toUpperCase() === proto ? baseCfg : {}), proto, baseCfg);
    setSlotN(0); setSlotName('');
  }

  function fill(x: any, proto: string, baseCfg: any) {
    const rx = x.rx_hz || baseCfg.rx_hz || 433125000;
    const tx = x.tx_hz || rx;
    setUseMode(x.use_mode === 'repeater' ? 'repeater' : 'hotspot');
    setRxMHz(cleanMHz(hzToMHz(rx)));
    setTxMHz(cleanMHz(hzToMHz(tx)));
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
    setManual(Boolean(x.manual));
  }

  async function fetchCatalog(proto: string) {
    try {
      const d = await api(`/api/servers?protocol=${encodeURIComponent(proto)}`, { timeoutMs: 45000 });
      if (now.current.selected !== proto) return; // a pessoa já está em outro protocolo
      const list = Array.isArray(d.servers) ? d.servers : [];
      setCatalog(list);
      // If form has no server filled yet, select top server cleanly
      const s = now.current;
      if (list.length > 0 && !s.profiles[proto]?.server_address && !s.serverName && !s.manual && !s.slotN) applyServerItem(list[0], proto);
    } catch {}
  }

  async function updateLists() {
    try {
      const d = await api('/api/servers?async=1', { method: 'POST', timeoutMs: 15000 });
      window.dispatchEvent(new CustomEvent('pny-hosts-start', { detail: d.hosts_sync }));
    } catch (e: any) { startOp('Atualizar listas', '').error(e.message); }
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

  // trocar a rede já troca o servidor: antes, o anterior continuava valendo sem ninguém ver
  function pickFamily(kind: string) {
    setFamily(kind);
    if (!kind || catalog.some((x) => x.kind === kind && x.name === serverName && x.address === address)) return;
    setSearch('');
    setPassword('');
    applyServerItem(catalog.find((x) => x.kind === kind));
  }

  useEffect(() => { loadAll(true).then(() => setReady(true)); }, []);
  useEffect(() => { if (ready) { setCatalog([]); fetchCatalog(selected); } }, [selected, ready]);
  // lista nova chegou, ou o hotspot voltou: recarrega sem apagar o que foi digitado
  useEffect(() => {
    const again = () => { fetchCatalog(selected); if (!cfg.version && !cfg.use_mode) loadAll(true); };
    window.addEventListener(HOSTS_EVENT, again);
    return () => window.removeEventListener(HOSTS_EVENT, again);
  }, [selected, cfg, serverName, profiles]);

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

  function editSlot(n: number, s: any) {
    if (s) fill(s.profile, selected, cfg);
    setSlotN(n); setSlotName(s?.name || '');
    document.getElementById('proto-form')?.scrollIntoView({ behavior: matchMedia('(prefers-reduced-motion: reduce)').matches ? 'auto' : 'smooth', block: 'start' });
  }

  async function saveProtocol(activate: boolean) {
    const cs = callsign.trim().toUpperCase();
    const id = dmrId.trim();
    const chosen = manual ? undefined : filtered.find((x) => x.name === serverName && x.address === address) || (slotN ? undefined : filtered[0]);
    let pw = password;
    if (!pw && chosen?.default_password && !ownKey(chosen.kind) && (slotN || !keptPass)) pw = chosen.default_password;

    const targetSrv = serverName || chosen?.name || address;
    const modLabel = (selected === 'DSTAR' || selected === 'M17' || (selected === 'DMR' && family === 'XLX')) && remoteMod ? ` · Mod ${remoteMod}` : '';
    const label = slotN ? `perfil ${slotN}` : `perfil ${DEFS[selected].label}`;
    const op = startOp(
      activate ? `Conectando ao ${DEFS[selected].label}` : `Salvando ${label}`,
      activate
        ? `Conectando ao protocolo ${DEFS[selected].label} (${targetSrv}${modLabel})... Aguardando conexão e áudio no rádio.`
        : 'Salvando...'
    );
    const rx = cleanMHz(rxMHz);
    const tx = useMode === 'repeater' ? cleanMHz(txMHz) : rx;
    if (!rx || !tx) { op.error('Confira a frequência. Exemplo: 146.250'); return; }
    try {
      const r = await postJSON('/api/protocol/profiles', {
        action: slotN ? 'slot' : activate ? 'apply' : 'save',
        slot: slotN,
        slot_name: slotName,
        manual,
        activate,
        protocol: selected,
        callsign: cs,
        dmr_id: id,
        rx,
        tx,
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
      if (slotN) {
        window.dispatchEvent(new Event(PROFILES_EVENT));
        // sem nome digitado, o hotspot cria um: mostra qual foi
        if (!slotName) api('/api/rf/commands').then((x) => { if (now.current.slotN === slotN) setSlotName(x.slots?.find((s: any) => s.n === slotN)?.name || ''); }).catch(() => {});
      }
      if (activate || (!slotN && r.active)) { // salvar o protocolo em uso também liga o rádio nele
        op.step(`Aguardando confirmação de conexão em ${targetSrv}${modLabel}...`, 65);
        await confirmLink(op, `${DEFS[selected].label} · ${targetSrv}${modLabel}`);
        await loadAll(false);
        onRefreshDash();
        return;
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
  const hand = HAND[selected === 'DMR' && family === 'XLX' ? 'XLX' : selected === 'YSF' && family === 'FCS' ? 'FCS' : selected];
  const autoPort = selected === 'DSTAR' || (selected === 'YSF' && family === 'FCS');
  const showModule = selected === 'DSTAR' || selected === 'M17' || (selected === 'DMR' && family === 'XLX');
  const saved = profiles[selected];
  // a senha salva só vale para o servidor em que foi digitada
  const keptPass = Boolean(saved?.password_set) && (selected !== 'DMR' || saved.server_address === address || (ownKey(family) && saved.network_kind === family));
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
          </div>
        </div>
        <AccessPanel cfg={cfg} onSaved={() => { loadAll(false); onRefreshDash(); }} />
      </section>

      {/* Protocol selector strip */}
      <section class="panel">
        <div class="panel-head">
          <h2>Modos</h2>
          <div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap">
            {dash?.hardware?.mmdvm?.board_label && (
              <span class="chip mono live-rx" title={dash?.hardware?.mmdvm?.clean_model || dash?.hardware?.mmdvm?.model || ''}>
                Placa: {dash.hardware.mmdvm.board_label}
              </span>
            )}
            <span class="mono dim" style="font-size:11.5px">Ativo: {LABELS_SHORT(activeProto)}</span>
          </div>
        </div>
        <div class="profile-strip">
          {ORDER.map((p) => {
            const prof = profiles[p];
            const ok = !!(prof && prof.rx_hz);
            const btn = (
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
            return hasCommands(p) ? <HowTo key={p} label={`comandos em ${DEFS[p].label}`} tip={<CommandTip proto={p} />}>{btn}</HowTo> : btn;
          })}
        </div>
      </section>

      {SLOT_MODES.includes(selected) && <ProfileBar key={selected} proto={selected} label={DEFS[selected].label} active={activeProto} activeLabel={DEFS[activeProto]?.label || ''} editing={slotN} onEdit={editSlot} onLeave={() => hydrateForm(selected, profiles, cfg)} onUsed={() => { loadAll(false); onRefreshDash(); }} />}
      {!SLOT_MODES.includes(selected) && (
        <section class="panel">
          <div class="panel-head"><h2>Perfis {DEFS[selected].label}</h2></div>
          <p class="dim" style="margin:0">Este protocolo não tem perfis nem comandos pelo rádio. Para entrar e sair dele, use o painel.</p>
        </section>
      )}

      <div class="grid-live">
        {/* Complete per-protocol configuration editor */}
        <section class="panel" id="proto-form">
          <div class="panel-head">
            <h2><span>{slotN ? `Perfil ${slotN} · ${DEFS[selected].label}` : `Configurar ${DEFS[selected].label}`}</span>{slotN > 0 && (slotName || serverName) && <span data-raw> · {slotName || serverName}</span>}</h2>
            <button type="button" class="btn sm" onClick={updateLists}>↻ Atualizar listas</button>
          </div>
          <p class="dim" style="margin:0 0 10px;font-size:12px">{DEFS[selected].help}</p>

          {slotN > 0 && (
            <div class="field" style="margin-bottom:10px">
              <label for="slot-name">Nome do perfil</label>
              <input id="slot-name" value={slotName} maxLength={24} placeholder={serverName || 'BrandMeister Brasil'} onInput={(e: any) => setSlotName(e.currentTarget.value)} />
            </div>
          )}

          <div class="seg" style="margin-bottom:12px" role="radiogroup" aria-label="Como escolher o servidor">
            <button type="button" role="radio" aria-checked={!manual} class={manual ? '' : 'active'} onClick={() => setManual(false)}>Escolher na lista</button>
            <button type="button" role="radio" aria-checked={manual} class={manual ? 'active' : ''} onClick={() => { setManual(true); if (!DEFS[selected].families.some(([v]) => v === family)) setFamily(DEFS[selected].families[0][0]); }}>Configurar manualmente</button>
          </div>

          {manual && (
            <div class="grid-2" style="margin-bottom:10px">
              {DEFS[selected].families.length > 1 && selected !== 'DSTAR' && (
                <div class="field">
                  <label>Rede / Sistema</label>
                  <select value={family} onChange={(e: any) => setFamily(e.currentTarget.value)}>{DEFS[selected].families.map(([v, lbl]) => <option key={v} value={v}>{lbl}</option>)}</select>
                </div>
              )}
              <div class="field"><label for="hand-name">{hand[0]}</label><input id="hand-name" value={serverName} maxLength={40} placeholder={hand[1]} onInput={(e: any) => setServerName(e.currentTarget.value)} /></div>
              {!(selected === 'YSF' && family === 'FCS') && <div class="field"><label for="hand-host">Endereço (nome ou IP)</label><input id="hand-host" value={address} maxLength={60} autocapitalize="none" spellcheck={false} placeholder="servidor.exemplo.com" onInput={(e: any) => setAddress(e.currentTarget.value.trim())} /></div>}
              {!autoPort && <div class="field"><label for="hand-port">Porta</label><input id="hand-port" type="number" min={1} max={65535} value={port} placeholder={hand[2]} onInput={(e: any) => setPort(e.currentTarget.value)} /></div>}
              {autoPort && <p class="dim" style="margin:0;align-self:end">{selected === 'DSTAR' ? 'No D-Star a porta é definida pelo tipo do refletor: REF 20001, XRF 30001, DCS e XLX 30051.' : 'Nas salas FCS o endereço e a porta são encontrados pelo nome.'}</p>}
            </div>
          )}

          {!manual && <><div class="grid-2" style="margin-bottom:10px">
            <div class="field">
              <label>Rede / Sistema</label>
              <select value={family} onChange={(e: any) => pickFamily(e.currentTarget.value)}>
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
              <option value={-1}>Selecione na lista...</option>
              {filtered.map((x, idx) => (
                <option key={`${x.kind}-${x.name}-${idx}`} value={idx}>
                  {x.priority <= 1 ? '★ ' : ''}{x.name}{x.description && x.description !== x.name ? ` · ${x.description}` : ''} [{x.kind}]
                </option>
              ))}
            </select>
          </div></>}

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
                              <input type="password" value={net2Pass} onInput={(e: any) => setNet2Pass(e.currentTarget.value)} placeholder={profiles.DMR?.dmr_net2_pass_set && profiles.DMR.dmr_net2_address === net2Addr ? 'Mantida' : ownKey(net2Kind) ? 'Digite a senha do servidor' : net2Kind === 'DPX' ? 'DPXBRA' : 'passw0rd'} />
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
            <div class="field" style="margin-bottom:10px">
              <label>Módulo do refletor (A a Z)</label>
              <select value={remoteMod} onChange={(e: any) => setRemoteMod(e.currentTarget.value)}>
                {AZ.map((m) => <option key={m} value={m}>{m}</option>)}
              </select>
            </div>
          )}

          {showModule && selected !== 'DSTAR' && (
            <div class="field" style="margin-bottom:10px">
              <label>Módulo do refletor (A a Z)</label>
              <select value={remoteMod} onChange={(e: any) => setRemoteMod(e.currentTarget.value)}>
                {AZ.map((m) => <option key={m} value={m}>{m}</option>)}
              </select>
            </div>
          )}

          {selected === 'YSF' && (
            <div class="banner info" style="margin-bottom:10px">
              <b>Dica C4FM / XLX:</b> em refletores XLX (como <b>BR-XLX026</b>), escolha o módulo diretamente no <b>DG-ID</b> do seu rádio Yaesu: <code class="mono">10=A · 11=B · 12=C · 13=D · 14=E (Eco)</code>.
            </div>
          )}

          {selected === 'YSF' && family === 'DG-ID' && (
            <div class="field" style="margin-bottom:10px">
              <label>DG-ID (0 a 99)</label>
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
              <label>{selected === 'POCSAG' ? 'DAPNET AuthKey' : family === 'BrandMeister' ? 'Senha Hotspot Security (BrandMeister)' : family === 'TGIF' ? 'Chave de segurança do TGIF' : 'Senha do servidor'}</label>
              <div class="inline-input">
                <input
                  type={showPass ? 'text' : 'password'}
                  value={password}
                  onInput={(e: any) => setPassword(e.currentTarget.value)}
                  placeholder={family === 'DPX' && !(keptPass && !slotN) ? 'Vazio usa a senha padrão DPXBRA' : !slotN && keptPass ? 'Senha já salva (deixe vazio para manter)' : slotN ? 'Vazio mantém a senha já salva deste servidor' : 'Digite a senha do servidor'}
                />
                <button type="button" class="btn sm" onClick={() => setShowPass(!showPass)}>{showPass ? 'Ocultar' : 'Mostrar'}</button>
              </div>
              {selected === 'DMR' && family === 'BrandMeister' && (
                <div class="muted" style="margin-top:6px">É esta senha que conecta o hotspot. Entre em brandmeister.network, abra SelfCare, ligue Hotspot Security e crie a senha. Não é a senha do site nem a chave de API.</div>
              )}
              {selected === 'DMR' && family === 'TGIF' && (
                <div class="muted" style="margin-top:6px">Entre em tgif.network, abra Security e copie a chave. Não é a senha do site nem a do BrandMeister.</div>
              )}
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
              <input value={rxMHz} onInput={(e: any) => { setRxMHz(e.currentTarget.value); if (useMode === 'hotspot') setTxMHz(e.currentTarget.value); }} onBlur={() => { const v = cleanMHz(rxMHz); if (v) { setRxMHz(v); if (useMode === 'hotspot') setTxMHz(v); } }} inputMode="decimal" />
            </div>
            {useMode === 'repeater' && dash?.hardware?.mmdvm?.variant !== 'simplex' ? (
              <div class="field">
                <label>Frequência TX (MHz)</label>
                <div class="inline-input">
                  <input value={txMHz} onInput={(e: any) => setTxMHz(e.currentTarget.value)} onBlur={() => setTxMHz(cleanMHz(txMHz) || txMHz)} inputMode="decimal" />
                  {txMHz === rxMHz && (
                    <button
                      type="button"
                      class="btn sm"
                      title="Aplicar desvio +5.000 MHz (UHF repetidora)"
                      onClick={() => {
                        const v = parseFloat(cleanMHz(rxMHz));
                        if (!isNaN(v) && v > 0) setTxMHz(cleanMHz((v + 5).toFixed(6)));
                      }}
                    >
                      +5 MHz
                    </button>
                  )}
                </div>
              </div>
            ) : selected === 'DMR' && (
              <div class="field">
                <label>Proteção contra falhas da internet
                  <Info label="Proteção contra falhas da internet">
                    O hotspot guarda um pedacinho da voz antes de tocar no rádio. Se a internet falhar por um instante, a voz não corta.<br />
                    Quanto maior a proteção, menos cortes, mas a voz chega um pouco mais tarde (menos de 1 segundo).<br />
                    Use <b>Normal</b>. Se a voz picotar, aumente. Vale só para o DMR.
                  </Info>
                </label>
                <select value={dmrJitter} onChange={(e: any) => setDmrJitter(Number(e.currentTarget.value))}>
                  <option value={180}>Mínima (fibra)</option>
                  <option value={360}>Normal (recomendado)</option>
                  <option value={480}>Reforçada (Wi-Fi)</option>
                  <option value={600}>Máxima (4G)</option>
                </select>
              </div>
            )}
          </div>
          {selected !== 'POCSAG' && <FreqNotice refuses={Boolean(cfg.satellite_refused)} brazil={/^(P[P-Y]|Z[V-Z]|$)/.test(callsign.trim())} rx={rxMHz} tx={useMode === 'repeater' ? txMHz : rxMHz} duplex={useMode === 'repeater'} rxOffset={Number(rxOffset)} txOffset={Number(txOffset)} onPick={(r, t) => { setRxMHz(r); setTxMHz(t); }} />}

          {selected === 'DMR' && (
            <label style="display:inline-flex;align-items:center;gap:6px;margin-bottom:10px;font-size:12px;cursor:pointer">
              <input type="checkbox" checked={talkerAlias} onChange={(e: any) => setTalkerAlias(e.currentTarget.checked)} />
              Mostrar nome do operador no rádio (Talker Alias DMR)
            </label>
          )}

          <details class="fold" style="margin-bottom:12px">
            <summary>Ajustes avançados</summary>
            <div class="grid-3" style="margin-top:8px">
              {selected === 'DSTAR' && (
                <div class="field">
                  <label>Módulo do seu rádio (RPT1)</label>
                  <select value={dstarLocal} onChange={(e: any) => setDstarLocal(e.currentTarget.value)}>
                    {['A', 'B', 'C', 'D'].map((m) => <option key={m} value={m}>{m}{m === 'B' ? ' (padrão)' : ''}</option>)}
                  </select>
                </div>
              )}
              {!manual && <><div class="field"><label>Nome</label><input value={serverName} onInput={(e: any) => setServerName(e.currentTarget.value)} /></div>
              <div class="field"><label>Host / IP</label><input value={address} onInput={(e: any) => setAddress(e.currentTarget.value)} /></div>
              <div class="field"><label>Porta</label><input type="number" value={port} onInput={(e: any) => setPort(e.currentTarget.value)} placeholder={selected === 'DSTAR' ? 'Auto' : '62031'} /></div></>}
              <div class="field"><label>Ajuste RX (Hz)</label><input type="number" value={rxOffset} onInput={(e: any) => setRxOffset(Number(e.currentTarget.value))} /></div>
              <div class="field"><label>Ajuste TX (Hz)</label><input type="number" value={txOffset} onInput={(e: any) => setTxOffset(Number(e.currentTarget.value))} /></div>
              <div class="field"><label>Potência RF (%)</label><input type="number" min={1} max={100} value={rfLevel} onInput={(e: any) => setRfLevel(Number(e.currentTarget.value))} /></div>
            </div>
          </details>

          <div class="btn-row">
            <button type="button" class="btn" onClick={() => saveProtocol(false)}>{slotN ? `Salvar no perfil ${slotN}` : 'Salvar sem ativar'}</button>
            <button type="button" class="btn primary" onClick={() => saveProtocol(true)}>{slotN ? `Salvar e ativar o perfil ${slotN}` : `Salvar e Ativar ${DEFS[selected].label}`}</button>
          </div>
        </section>

        {/* Right column: Active radio status + Automatic BER alignment & Buffer */}
        <div style="display:flex;flex-direction:column;gap:12px">
          <section class="panel">
            <div class="panel-head">
              <h2>Situação do Rádio</h2>
              <span class={`chip ${dash?.link?.state === 'connected' ? 'live-rx' : 'live-stby'}`}>
                <span class={`led ${dash?.link?.state === 'connected' ? 'g' : dash?.link?.state === 'disconnected' ? 'r' : 'y'}`} />
                {({ connected: 'Conectado', connecting: 'Conectando', running: 'Em operação' } as any)[dash?.link?.state] || 'Desconectado'}
              </span>
            </div>
            <div class="kv-list">
              <div class="kv"><span>Modo ativo</span><b class="mono">{LABELS_SHORT(activeProto)}</b></div>
              <div class="kv"><span>Servidor</span><b class="mono">{cfg.server_name || '—'}</b></div>
              <div class="kv"><span>Frequência</span><b class="mono">{cfg.rx_hz ? `${hzToMHz(cfg.rx_hz)} MHz` : '—'}</b></div>
              <div class="kv"><span>Acesso</span><b>{accessName(cfg)}</b></div>
            </div>
          </section>

          <section class="panel">
            <div class="panel-head">
              <h2>Sintonia automática</h2>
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
                  const op = startOp('Ajuste Automático de Sintonia', 'Ajustando a sintonia...');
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
                {dash?.ber_auto?.enabled === false ? 'Ativar' : 'Pausar'}
              </button>
            </div>

            <div class="field" style="margin-bottom:8px;padding-top:8px;border-top:1px solid var(--border)">
              <label>Ajuste manual (Hz)</label>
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
      {selected === 'DMR' && (family === 'BrandMeister' || (slot === 'both' && net2Enabled && net2Kind === 'BrandMeister')) && <BrandMeister server={`${activeProto} ${cfg.server_address || ''}`} />}
      {!unconfigured && <RadioCommands dash={dash} />}
    </>
  );
}

function LABELS_SHORT(p: string) {
  return DEFS[p]?.label || '—';
}
