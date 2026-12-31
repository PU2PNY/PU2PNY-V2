import { useEffect, useRef, useState } from 'preact/hooks';
import { api, fmtTime } from '../api';
import { act, MODE, useDirect } from '../direct';
import { Orbit } from '../components/Orbit';
import { PhoneIcon } from '../components/DirectRing';
import { SoundSwitches } from '../components/SoundSwitches';

const STATE: Record<string, string> = {
  searching: 'Procurando', ringing: 'Chamando', joining: 'Conectando', connected: 'Na conversa', offline: 'Indisponível', refused: 'Recusou',
  busy: 'Ocupado', mode: 'Sem este modo', no_answer: 'Não atendeu', left: 'Saiu', error: 'Não conectou',
};
const EMOJI = '😀 😂 🤣 😊 😍 😎 🤔 😮 😢 😡 👍 👎 👏 🙏 🤝 💪 👋 ✌️ 👌 ❤️ 🔥 🎉 ✅ ❌ ⚠️ ⭐ 📻 📡 🎙️ 🔊 🔇 🔋 ⚡ 🛰️ 🌎 🏠 🚗 ☕ 🍻 🕐'.split(' ');
const size = (n: number) => (n >= 1048576 ? `${(n / 1048576).toFixed(1)} MB` : `${Math.max(1, Math.round(n / 1024))} KB`);
/** Conversa em andamento: é outra informação, separada de on-line, ocupado e off-line. */
const TALK: Record<string, string> = { private: 'Em conversa', group: 'Em grupo' };
const Talk = ({ kind }: { kind?: string }) => (kind && TALK[kind] ? <span class="dx-talk" title={kind === 'group' ? 'Em uma chamada em grupo agora' : 'Em uma chamada privada agora'}><PhoneIcon />{TALK[kind]}</span> : null);
const plain = (s: string) => s.normalize('NFD').replace(/[\u0300-\u036f]/g, '').toLowerCase();
const RELAY_MAX = 1048576;

/** Foto grande demais para o caminho pelo servidor: diminui aqui, para chegar a todos. */
async function shrink(f: File): Promise<File> {
  const img = await createImageBitmap(f);
  for (const [side, q] of [[2048, 0.82], [1600, 0.75], [1280, 0.65]]) {
    const k = Math.min(1, side / Math.max(img.width, img.height));
    const c = document.createElement('canvas');
    c.width = Math.round(img.width * k); c.height = Math.round(img.height * k);
    c.getContext('2d')!.drawImage(img, 0, 0, c.width, c.height);
    const b = await new Promise<Blob | null>((ok) => c.toBlob(ok, 'image/jpeg', q));
    if (b && b.size <= RELAY_MAX) return new File([b], f.name.replace(/\.\w+$/, '') + '.jpg', { type: 'image/jpeg' });
  }
  return f;
}
const PRESENCE: Record<string, string> = { on: 'On-line', busy: 'Ocupado', off: 'Off-line' };
const Presence = ({ s }: { s: string }) => <span class={`dx-pres ${s}`}><i aria-hidden="true" />{PRESENCE[s]}</span>;
const day = (iso?: string) => {
  if (!iso) return '';
  const t = new Date(iso);
  return t.toDateString() === new Date().toDateString() ? fmtTime(iso).slice(0, 5) : t.toLocaleDateString([], { day: '2-digit', month: '2-digit' });
};

export function DirectView({ live, dash }: { live: any; dash: any }) {
  const { d, load, apply } = useDirect(6000);
  const [box, setBox] = useState<any>({ conversations: [], messages: [] });
  const [open, setOpen] = useState('');
  const [sheet, setSheet] = useState<'' | 'add' | 'group' | 'settings' | 'invite'>('');
  const [tab, setTab] = useState<'people' | 'groups'>('people');
  const [find, setFind] = useState('');
  const [warn, setWarn] = useState<{ who: string[]; go: () => void } | null>(null);
  const [note, setNote] = useState<[string, string]>(['', '']);
  const [busy, setBusy] = useState(false);
  const openRef = useRef('');
  openRef.current = open;

  const loadChat = () => {
    const c = openRef.current;
    return api(`/api/direct/chat?c=${encodeURIComponent(c)}`).then((r: any) => {
      if (c !== openRef.current) return;
      setBox(r);
      const row = (r?.conversations || []).find((x: any) => x.id === c);
      if (row?.unread && !document.hidden) act('read', { id: c }).then(load).catch(() => {});
    }).catch(() => {});
  };
  useEffect(() => {
    loadChat();
    window.addEventListener('pny-direct', loadChat);
    // Voltou para esta aba: só agora a pessoa viu o que chegou.
    const back = () => { if (!document.hidden) loadChat(); };
    document.addEventListener('visibilitychange', back);
    const iv = window.setInterval(() => { if (!document.hidden) loadChat(); }, 6000);
    return () => { window.removeEventListener('pny-direct', loadChat); document.removeEventListener('visibilitychange', back); clearInterval(iv); };
  }, [open]);

  // Logo depois de ligar, acompanha de segundo em segundo até ficar disponível.
  const starting = Boolean(d?.enabled) && !d?.available;
  useEffect(() => {
    if (!starting) return;
    const iv = window.setInterval(load, 1500);
    return () => clearInterval(iv);
  }, [starting]);

  // Ao entrar em uma chamada, abre a conversa dela.
  const callWith = d && ['calling', 'active'].includes(d.state) ? (d.group ? `#${d.group_id || (d.groups || []).find((g: any) => g.name === d.group)?.id || ''}` : d.members?.[0]?.callsign || '') : '';
  useEffect(() => { if (callWith.length > 1) { setOpen(callWith); setTab(callWith[0] === '#' ? 'groups' : 'people'); } }, [callWith]);

  async function attach(list: File[]) {
    setNote(['', '']);
    const relayed = (d?.members || []).some((m: any) => m.path === 'server');
    for (const one of list) {
      let f = one;
      if (f.size > RELAY_MAX && /^image\/(jpeg|png|webp)$/.test(f.type) && (relayed || f.size > (d?.max_file || 8388608))) f = await shrink(f).catch(() => one);
      if (f.size > (d?.max_file || 8388608)) { setNote(['err', `${f.name}: o arquivo pode ter até ${size(d?.max_file || 8388608)}`]); continue; }
      try {
        await api(`/api/direct/file?c=${encodeURIComponent(openRef.current)}&name=${encodeURIComponent(f.name)}`, { method: 'POST', headers: { 'Content-Type': f.type || 'application/octet-stream' }, body: f, timeoutMs: 90000 });
      } catch (e: any) { setNote(['err', e.message]); }
    }
    loadChat();
  }

  async function run(action: string, body: any = {}) {
    setNote(['', '']);
    if (action === 'enable') setBusy(true);
    try {
      const r = await act(action, body);
      if (r?.direct) apply(r.direct);
      if (action === 'enable') setSheet('');
      if (r?.message && !['send', 'read'].includes(action)) setNote(['ok', r.message]);
      window.dispatchEvent(new Event('pny-direct'));
      await load();
      loadChat();
      return true;
    } catch (e: any) {
      setNote(['err', e.message]);
      return false;
    } finally {
      if (action === 'enable') setBusy(false);
    }
  }

  if (!d) return <section class="panel dim">Carregando...</section>;

  const contacts: any[] = d.contacts || [];
  const groups: any[] = d.groups || [];
  const info = (id: string) => {
    if (id.startsWith('#')) { const g = groups.find((x) => `#${x.id}` === id); return { id, group: g, title: g?.name || 'Grupo apagado', sub: g ? (g.members || []).join(', ') : '', photo: '', online: false, pres: '', call: '' }; }
    const c = contacts.find((x) => x.callsign === id);
    return { id, group: null, contact: c, title: id, sub: c?.name || '', photo: c?.photo_url || '', online: Boolean(c?.online), pres: c && d.presence !== 'off' ? (c.busy ? 'busy' : c.online ? 'on' : 'off') : '', call: c?.call || '' };
  };
  const all = [...new Set<string>([...(box.conversations || []).map((c: any) => c.id), ...groups.map((g) => `#${g.id}`), ...contacts.map((c) => c.callsign)])];
  const inTab = (id: string) => id.startsWith('#') === (tab === 'groups');
  const wanted = plain(find.trim());
  const ids = all.filter((id) => inTab(id) && (!wanted || plain(`${id.startsWith('#') ? '' : id} ${info(id).title} ${info(id).sub}`).includes(wanted)));
  const news = (groupsTab: boolean) => (box.conversations || []).filter((c: any) => c.id.startsWith('#') === groupsTab).reduce((n: number, c: any) => n + (c.unread || 0), 0);
  const talking = (g: any) => d.group && (d.group_id ? g.id === d.group_id : g.name === d.group);
  const calling = d.state === 'calling' || d.state === 'active';
  const cur = open ? info(open) : null;
  // Mensagens e anexos desta conversa fazem parte da chamada privada em andamento?
  const inCall = (d.members || []).map((m: any) => m.callsign);
  const priv = d.state === 'active' && Boolean(cur) && (cur!.group ? talking(cur!.group) : !d.group && inCall.includes(open));
  const canCall = d.enabled && d.available && d.can_call && !calling;

  // A voz só passa entre rádios no mesmo protocolo: avisa antes de chamar.
  const modeName = (m?: string) => MODE[m || ''] || m || '';
  function startCall() {
    const go = () => (cur!.group ? run('group-call', { id: cur!.group.id }) : run('call', { callsign: open }));
    const people: string[] = cur!.group ? (cur!.group.members || []).filter((x: string) => x !== d.name) : [open];
    const who = people.map((x) => contacts.find((c) => c.callsign === x)).filter((c) => c?.online && c.protocol && c.protocol !== d.current_protocol).map((c) => `${c.callsign} (${modeName(c.protocol)})`);
    if (who.length) setWarn({ who, go }); else go();
  }
  const setPresence = (p: string) => (p === 'busy' ? run('busy') : run('enable', { on: p === 'on' }));

  if (!d.enabled && contacts.length === 0 && groups.length === 0) {
    return (
      <section class="dx dx-hero">
        <Orbit call={dash?.config?.callsign || 'PU2'} size={148} tone="on" />
        <h1>Fale direto, de hotspot para hotspot</h1>
        <p>Chame outra estação PU2PNY-V2 pelo indicativo, em particular ou em grupo de até {d.max_people} pessoas. Você conversa pelo seu rádio e troca mensagens por aqui.</p>
        <ServerChoice d={d} run={run} />
        <button type="button" class="dx-cta" disabled={busy} onClick={() => run('enable', { on: true })}>{busy ? 'Ativando...' : 'Ficar disponível'}</button>
        {note[1] && <p class={note[0]} role="status">{note[1]}</p>}
        <p class="dim">Voz e mensagens seguem criptografadas pela internet. No ar, entre o rádio e o hotspot, a voz é aberta, como em todo rádio amador.</p>
      </section>
    );
  }

  return (
    <div class={`dx ${open ? 'has-open' : ''}`}>
      {calling && <Stage d={d} live={live} me={d.name} photoOf={(c) => info(c).photo} onHang={() => run('hangup')} onAdd={d.group && d.state === 'active' && d.people < d.max_people ? () => { setNote(['', '']); setSheet('invite'); } : undefined} />}
      {starting && d.error && <div class="banner warn" role="status">Ainda não conectou: {d.error}. Tentando de novo.</div>}
      {!calling && d.last && <Notice kind="info" onClose={() => run('clear-last')}>Última chamada: <span>{d.last}</span>.</Notice>}
      {note[1] && <Notice kind={note[0] === 'err' ? 'warn' : 'info'} onClose={() => setNote(['', ''])}>{note[1]}</Notice>}

      <div class="dx-body">
        <aside class="dx-list" aria-label="Conversas">
          <header>
            <div>
              <b>{d.name}</b>
              <label class={`dx-state ${starting ? 'wait' : d.presence}`}>
                <i aria-hidden="true" />
                <select aria-label="Meu estado" value={d.presence} onChange={(e: any) => setPresence(e.currentTarget.value)}>
                  <option value="on">Disponível</option>
                  <option value="busy">Ocupado</option>
                  <option value="off">Desconectado</option>
                </select>
              </label>
              {starting && <small>Conectando...</small>}
              {d.available && d.no_server && <small>Sem servidor</small>}
            </div>
            <button type="button" class="dx-icon" aria-label="Ajustes" title="Ajustes" onClick={() => setSheet('settings')}><Icon d="M12 8.5a3.5 3.5 0 1 0 0 7 3.5 3.5 0 0 0 0-7zm8.4 3.5c0-.5 0-.9-.1-1.3l2-1.6-2-3.4-2.4 1a8 8 0 0 0-2.3-1.3L15.200 2.800h-4l-.4 2.600a8 8 0 0 0-2.300 1.300l-2.400-1-2 3.400 2 1.600a8 8 0 0 0 0 2.600l-2 1.600 2 3.400 2.400-1a8 8 0 0 0 2.300 1.300l.4 2.600h4l.4-2.600a8 8 0 0 0 2.300-1.300l2.400 1 2-3.400-2-1.600c.1-.4.1-.8.1-1.300z" /></button>
          </header>
          <div class="dx-tabs" role="tablist" aria-label="Conversas">
            {([['people', 'Contatos', contacts.length], ['groups', 'Grupos', groups.length]] as const).map(([id, name, n]) => (
              <button type="button" role="tab" key={id} aria-selected={tab === id} onClick={() => { setTab(id); setFind(''); }}><span>{name}</span> <small>{n}</small>{news(id === 'groups') > 0 && <mark>{news(id === 'groups')}</mark>}</button>
            ))}
          </div>
          <div class="dx-find">
            <label><Icon d="M10.500 4a6.500 6.500 0 1 0 4 11.600l4.200 4.200 1.400-1.400-4.200-4.200A6.500 6.500 0 0 0 10.500 4zm0 2a4.500 4.500 0 1 1 0 9 4.500 4.500 0 0 1 0-9z" />
              <input type="search" value={find} placeholder={tab === 'people' ? 'Buscar indicativo ou nome' : 'Buscar grupo ou participante'} aria-label={tab === 'people' ? 'Buscar indicativo ou nome' : 'Buscar grupo ou participante'} onInput={(e: any) => setFind(e.currentTarget.value)} /></label>
            <button type="button" class="dx-plus" aria-label={tab === 'people' ? 'Novo contato' : 'Novo grupo'} title={tab === 'people' ? 'Novo contato' : 'Novo grupo'} onClick={() => { setNote(['', '']); setSheet(tab === 'people' ? 'add' : 'group'); }}><Icon d={PLUS} /></button>
          </div>
          <ul>
            {ids.length === 0 && <li class="dx-empty">{wanted ? 'Nada encontrado.' : tab === 'people' ? 'Adicione o indicativo de um amigo que usa PU2PNY-V2 para conversar.' : 'Crie um grupo com os seus contatos para falar com todos ao mesmo tempo.'}</li>}
            {ids.map((id) => {
              const i = info(id);
              const c = (box.conversations || []).find((x: any) => x.id === id);
              const missed = (d.missed || []).some((m: any) => m.callsign === id);
              return (
                <li key={id}>
                  <button type="button" class={`dx-row ${open === id ? 'sel' : ''}`} onClick={() => { setOpen(id); if (missed) act('clear-missed').then(load).catch(() => {}); }}>
                    <Orbit call={i.title} photo={i.photo} tone={i.pres === 'busy' ? 'busy' : i.online ? 'on' : ''} group={id.startsWith('#')} />
                    <span class="dx-row-text">
                      <b data-raw>{i.title}{i.sub && !i.group && <em data-raw> {i.sub}</em>}</b>
                      <small class={missed ? 'err' : ''}>{missed ? 'Chamada perdida' : c?.text ? <>{c.mine ? <span>Você: </span> : i.group ? `${c.from}: ` : ''}<span data-raw>{c.text}</span></> : i.group ? `${(i.group.members || []).length} pessoas` : 'Sem mensagens'}</small>
                    </span>
                    <span class="dx-row-end">{i.pres ? <Presence s={i.pres} /> : <small>{day(c?.at)}</small>}{i.group ? talking(i.group) && calling && <Talk kind="group" /> : <Talk kind={i.call} />}{c?.unread > 0 && <mark>{c.unread}</mark>}</span>
                  </button>
                </li>
              );
            })}
          </ul>
        </aside>

        <section class="dx-chat" aria-label="Conversa">
          {!cur ? (
            <div class="dx-blank">
              <Orbit call={d.name} size={120} />
              <b>{ids.length ? 'Escolha uma conversa' : 'Comece adicionando um contato'}</b>
              <ul>
                <li><b>Texto:</b> abra a conversa e escreva aqui no painel.</li>
                <li><b>Voz:</b> abra a conversa e toque em Chamar. Quando a outra pessoa atender, fale pelo PTT do seu rádio.</li>
              </ul>
            </div>
          ) : (
            <>
              <header>
                <button type="button" class="dx-icon dx-back" aria-label="Voltar às conversas" onClick={() => setOpen('')}><Icon d="M15.500 4.500 8 12l7.500 7.500 1.500-1.500-6-6 6-6z" /></button>
                <Orbit call={cur.title} photo={cur.photo} size={40} tone={cur.pres === 'busy' ? 'busy' : cur.online ? 'on' : ''} group={Boolean(cur.group)} />
                <div class="dx-title"><b data-raw>{cur.title}</b><small data-raw>{cur.sub}</small></div><Talk kind={cur.call} />{cur.pres && <Presence s={cur.pres} />}
                <button type="button" class="dx-call" disabled={!canCall || (open.startsWith('#') && !cur.group)} title={!d.can_call ? 'Ative DMR, D-Star ou C4FM em Protocolos' : ''}
                  onClick={startCall}><PhoneIcon /><span>Chamar{MODE[d.current_protocol] ? ` em ${MODE[d.current_protocol]}` : ''}</span></button>
                <details class="dx-menu" onClick={(e: any) => { if (e.target.closest('button')) e.currentTarget.open = false; }} onFocusOut={(e: any) => { if (!e.currentTarget.contains(e.relatedTarget)) e.currentTarget.open = false; }}>
                  <summary class="dx-icon" aria-label="Mais opções" title="Mais opções"><Icon d="M12 4a2 2 0 1 0 0 4 2 2 0 0 0 0-4zm0 6a2 2 0 1 0 0 4 2 2 0 0 0 0-4zm0 6a2 2 0 1 0 0 4 2 2 0 0 0 0-4z" /></summary>
                  <div>
                <button type="button" onClick={() => { if (confirm('Apagar as mensagens desta conversa neste hotspot?')) run('delete-chat', { id: open }); }}>Apagar mensagens</button>
                {cur.contact && <button type="button" onClick={() => { if (confirm(`Tirar ${open} dos contatos?`)) run('remove', { callsign: open }); }}>Tirar dos contatos</button>}
                {cur.group && !(d.guest && cur.group.id === d.group_id) && <button type="button" onClick={() => { if (confirm(`Apagar o grupo ${cur.title} deste hotspot?`)) run('group-delete', { id: cur.group.id }).then(() => setOpen('')); }}>Apagar grupo</button>}
                  </div>
                </details>
              </header>
              {!cur.group && !cur.contact && (
                <div class="dx-stranger">
                  <span>{open} não está nos seus contatos.</span>
                  <button type="button" class="btn sm" onClick={() => run('add', { callsign: open })}>Adicionar</button>
                  <button type="button" class="btn sm danger" onClick={() => { if (confirm(`Bloquear ${open}?`)) run('block', { callsign: open }).then(() => setOpen('')); }}>Bloquear</button>
                </div>
              )}
              {priv && <p class="dx-priv">🔒 Conversa privada. Ao encerrar a chamada, as mensagens e os anexos são apagados. Salve antes o que quiser guardar.</p>}
              <Messages list={box.messages || []} files={box.files || {}} group={Boolean(cur.group)} key={open} />
              <Composer max={d.max_text || 400} disabled={!d.enabled || (open.startsWith('#') && !cur.group)} canAttach={priv} onFiles={attach} onHint={(t) => setNote(['err', t])} onSend={(text) => run('send', { id: open, text })} />
            </>
          )}
        </section>
      </div>

      {warn && (
        <Sheet title="Protocolos diferentes" onClose={() => setWarn(null)}>
          <p>Você está em <b>{modeName(d.current_protocol)}</b>. Em outro protocolo: <b data-raw>{warn.who.join(', ')}</b></p>
          <p>A chamada privada só funciona com todos no mesmo protocolo, inclusive em grupo. Combinem o modo antes, ou quem atender terá de mudar o rádio para o seu.</p>
          <p class="dim">Em breve: chamadas entre protocolos diferentes (cross mode).</p>
          <div class="btn-row end">
            <button type="button" class="btn" onClick={() => setWarn(null)}>Cancelar</button>
            <button type="button" class="btn primary" onClick={() => { warn.go(); setWarn(null); }}>Chamar mesmo assim</button>
          </div>
        </Sheet>
      )}
      {sheet && (
        <Sheet title={{ add: 'Novo contato', group: 'Novo grupo', settings: 'Configurações', invite: 'Adicionar à chamada' }[sheet]} onClose={() => setSheet('')}>
          {sheet === 'add' && <AddContact d={d} run={run} done={(c: string) => { setSheet(''); if (c) setOpen(c); }} err={note[0] === 'err' ? note[1] : ''} />}
          {sheet === 'group' && <NewGroup d={d} contacts={contacts} run={run} done={() => setSheet('')} err={note[0] === 'err' ? note[1] : ''} />}
          {sheet === 'invite' && <Invite d={d} contacts={contacts} run={run} done={() => setSheet('')} err={note[0] === 'err' ? note[1] : ''} />}
          {sheet === 'settings' && <Settings d={d} run={run} />}
        </Sheet>
      )}
    </div>
  );
}

/** Aviso da página, com X para fechar. */
function Notice({ kind, onClose, children }: { kind: string; onClose: () => void; children: any }) {
  return (
    <div class={`banner dx-notice ${kind}`} role="status">
      <p>{children}</p>
      <button type="button" class="dx-icon" aria-label="Fechar aviso" title="Fechar aviso" onClick={onClose}><Icon d="M6.400 5 12 10.600 17.600 5 19 6.400 13.400 12l5.600 5.600-1.400 1.400L12 13.400 6.400 19 5 17.600 10.600 12 5 6.400z" /></button>
    </div>
  );
}

const PLUS = 'M11 5h2v6h6v2h-6v6h-2v-6H5v-2h6z';
function Icon({ d }: { d: string }) {
  return <svg viewBox="0 0 24 24" width="20" height="20" fill="currentColor" fill-rule="evenodd" aria-hidden="true"><path d={d} /></svg>;
}

/** A roda: você no centro, os outros em volta. Quem fala acende os anéis. */
function Stage({ d, live, me, photoOf, onHang, onAdd }: { d: any; live: any; me: string; photoOf: (c: string) => string; onHang: () => void; onAdd?: () => void }) {
  const [now, setNow] = useState(Date.now());
  useEffect(() => { const iv = window.setInterval(() => setNow(Date.now()), 1000); return () => clearInterval(iv); }, []);
  const s = Math.max(0, Math.floor((now - new Date(d.since).getTime()) / 1000));
  const mine = live?.active?.direction === 'RF';
  const talker = (d.members || []).find((m: any) => m.talking);
  const relay = (d.members || []).some((m: any) => m.path === 'server');
  const said = mine ? 'Você está falando' : talker ? `${talker.callsign} está falando` : d.state === 'active' ? ((d.members || []).filter((m: any) => m.state === 'connected').every((m: any) => m.weak) ? 'O outro hotspot parou de responder. Aguardando voltar...' : 'Pode falar: aperte o PTT do seu rádio') : (d.members || []).some((m: any) => m.state === 'joining') ? 'Atendeu. Conectando os hotspots...' : 'Chamando...';
  return (
    <section class="dx-stage" aria-label="Chamada em andamento">
      <div class="dx-wheel">
        <div class="dx-seat"><Orbit call={me} size={76} tone={mine ? 'talk' : 'on'} /><b>{me}</b><small>Você</small></div>
        {(d.members || []).map((m: any) => (
          <div class={`dx-seat st-${m.state}`} key={m.callsign}>
            <Orbit call={m.callsign} photo={photoOf(m.callsign)} size={76} tone={m.talking ? 'talk' : m.state === 'connected' ? 'on' : ['searching', 'ringing', 'joining'].includes(m.state) ? 'ring' : ''} />
            <b>{m.callsign}</b><small>{m.weak && m.state === 'connected' ? 'Sem resposta' : STATE[m.state] || m.state}</small>
          </div>
        ))}
        {onAdd && <button type="button" class="dx-seat dx-add" onClick={onAdd} title="Adicionar outra pessoa a esta chamada"><span><Icon d={PLUS} /></span><b>Adicionar</b><small>{d.people} de {d.max_people}</small></button>}
      </div>
      <div class="dx-stage-foot">
        <div>
          <strong role="status">{said}</strong>
          <small>{[d.group, MODE[d.protocol], `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`, d.state === 'active' && (relay ? 'pelo servidor, criptografada' : 'direto entre os hotspots')].filter(Boolean).join(' · ')}</small>
        </div>
        {onAdd && <button type="button" class="dx-round dx-add-sm" onClick={onAdd}><Icon d={PLUS} /><span>Adicionar</span></button>}
        <button type="button" class="dx-round no" onClick={onHang}><PhoneIcon down /><span>{d.state === 'active' ? 'Encerrar' : 'Cancelar'}</span></button>
      </div>
    </section>
  );
}

function FileCard({ m, st }: { m: any; st: any }) {
  const url = `/api/direct/file?from=${encodeURIComponent(m.from)}&id=${m.id}`;
  const f = m.file;
  if (!st) return <p class="dx-file"><span>📎 <b>{f.name}</b></span><small>já foi apagado</small></p>;
  const moving = m.mine ? Object.values(m.state || {}).includes('wait') : !st.ready;
  return (
    <div class="dx-file">
      {st.ready && /^image\//.test(f.type) && <img src={`${url}&view=1`} alt={f.name} />}
      <span>📎 <b>{f.name}</b> <small>{size(f.size)}</small></span>
      {moving && <><div class="prog-track"><div class="prog-bar" style={{ inlineSize: `${Math.max(4, st.pct)}%` }} /></div><small>{m.mine ? 'Enviando' : 'Recebendo'}: {st.pct}%</small></>}
      {st.ready && !m.mine && <a class="btn sm primary" href={url} download={f.name}>Salvar neste aparelho</a>}
    </div>
  );
}

function Messages({ list, files, group }: { list: any[]; files: any; group: boolean }) {
  const ref = useRef<HTMLDivElement>(null);
  const last = list[list.length - 1]?.id;
  const atEnd = useRef(true);
  const toEnd = () => { const el = ref.current; if (el) el.scrollTop = el.scrollHeight; };
  useEffect(() => { atEnd.current = true; toEnd(); }, [last]);
  // O teclado do celular, um aviso ou uma foto mudam a altura: quem lia o fim continua no fim.
  const keep = () => { if (atEnd.current) toEnd(); };
  useEffect(() => {
    if (!ref.current || !window.ResizeObserver) return;
    const ro = new ResizeObserver(keep);
    ro.observe(ref.current);
    return () => ro.disconnect();
  }, []);
  return (
    <div class="dx-msgs" ref={ref} onLoadCapture={keep} onScroll={(e: any) => { const el = e.currentTarget; atEnd.current = el.scrollHeight - el.scrollTop - el.clientHeight < 40; }} role="log" aria-live="polite">
      {list.length === 0 && <p class="dx-empty">Nenhuma mensagem ainda. Só quem está nesta conversa consegue ler. A conversa não fica guardada: some ao encerrar a chamada ou reiniciar o hotspot.</p>}
      {list.map((m, i) => {
        const st = Object.values(m.state || {}) as string[];
        const got = st.filter((x) => x === 'ok' || x === 'read').length;
        const seen = st.filter((x) => x === 'read').length;
        const names = (x: string) => Object.keys(m.state || {}).filter((k) => m.state[k] === x).join(', ');
        const label = st.includes('big') ? `não chegou a ${names('big')}: pelo servidor, o arquivo pode ter até 1 MB` : st.includes('fail') && st.length > 1 ? `não chegou a ${names('fail')}` : st.includes('fail') ? 'não chegou: veja se o outro hotspot está atualizado' : st.includes('late') ? 'não entregue' : seen && seen === st.length ? 'visualizada' : seen ? `visualizada por ${seen} de ${st.length}` : got === st.length ? 'entregue' : got ? `entregue a ${got} de ${st.length}` : 'esperando a outra estação';
        return (
          <div key={m.id + m.from} class={`dx-msg ${m.mine ? 'mine' : ''}`}>
            {group && !m.mine && list[i - 1]?.from !== m.from && <b>{m.from}</b>}
            {m.file ? <FileCard m={m} st={files[`${m.from}/${m.id}`]} /> : <p data-raw>{m.text}</p>}
            <small>{day(m.at)}{m.mine && <> · <span class={seen === st.length && seen ? 'dx-seen' : ''}>{got > 0 && <i aria-hidden="true">{got === st.length ? '✓✓ ' : '✓ '}</i>}<span>{label}</span></span></>}</small>
          </div>
        );
      })}
    </div>
  );
}

function Composer({ max, disabled, canAttach, onFiles, onHint, onSend }: { max: number; disabled: boolean; canAttach: boolean; onFiles: (f: File[]) => Promise<void>; onHint: (t: string) => void; onSend: (t: string) => Promise<boolean> }) {
  const box = useRef<HTMLTextAreaElement>(null);
  const pick = useRef<HTMLInputElement>(null);
  const [smile, setSmile] = useState(false);
  function add(e: string) {
    const el = box.current;
    const at = el?.selectionStart ?? t.length;
    if ((t + e).length > max) return;
    setT(t.slice(0, at) + e + t.slice(el?.selectionEnd ?? at));
    requestAnimationFrame(() => { el?.focus(); el?.setSelectionRange(at + e.length, at + e.length); });
  }
  const [t, setT] = useState('');
  const [busy, setBusy] = useState(false);
  async function go() {
    if (!t.trim() || busy) return;
    setBusy(true);
    if (await onSend(t)) { setT(''); setSmile(false); }
    setBusy(false);
  }
  return (
    <form class="dx-compose" onSubmit={(e) => { e.preventDefault(); go(); }}>
      {smile && <div class="dx-emoji" role="group" aria-label="Emojis">{EMOJI.map((e) => <button type="button" key={e} aria-label={`Emoji ${e}`} onClick={() => add(e)}>{e}</button>)}</div>}
      <button type="button" class="dx-tool" disabled={disabled} aria-label="Emojis" aria-expanded={smile} title="Emojis" onClick={() => setSmile(!smile)}>😊</button>
      <button type="button" class={`dx-tool ${canAttach ? '' : 'off'}`} disabled={disabled} aria-label="Anexar arquivo" title="Anexar foto, vídeo ou arquivo"
        onClick={() => (canAttach ? pick.current?.click() : onHint('Para anexar arquivos, faça antes a chamada privada com esta pessoa.'))}>📎</button>
      <input ref={pick} type="file" multiple hidden onChange={(e: any) => { const l = Array.from(e.currentTarget.files || []) as File[]; e.currentTarget.value = ''; if (l.length) { setBusy(true); onFiles(l).finally(() => setBusy(false)); } }} />
      <textarea ref={box} rows={1} value={t} maxLength={max} disabled={disabled} placeholder="Mensagem" aria-label="Mensagem"
        onInput={(e: any) => setT(e.currentTarget.value)}
        onKeyDown={(e: any) => { if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) { e.preventDefault(); go(); } }} />
      <button type="submit" class="dx-send" disabled={disabled || busy || !t.trim()} aria-label="Enviar"><Icon d="M3 20.500 21.500 12 3 3.500v6.600L15 12 3 13.900z" /></button>
    </form>
  );
}

function Sheet({ title, onClose, children }: { title: string; onClose: () => void; children: any }) {
  const ref = useRef<HTMLDialogElement>(null);
  useEffect(() => { ref.current?.showModal(); }, []);
  return (
    <dialog ref={ref} class="pny-dialog dx-sheet" aria-label={title} onCancel={(e) => { e.preventDefault(); onClose(); }} onClick={(e) => { if (e.target === ref.current) onClose(); }}>
      <div class="dx-sheet-in">
        <header><h1>{title}</h1><button type="button" class="btn sm" onClick={onClose}>Fechar</button></header>
        {children}
      </div>
    </dialog>
  );
}

function ServerChoice({ d, run }: { d: any; run: (a: string, b?: any) => Promise<boolean> }) {
  const opts: [boolean, string, string][] = [
    [false, 'Com servidor', 'Adicione só pelo indicativo. O XLX026 ajuda a achar a outra estação e repassa a voz se a operadora bloquear, sem conseguir ouvir.'],
    [true, 'Sem servidor', 'Nada passa pelo XLX026. Vocês trocam um código uma vez e os hotspots se acham sozinhos. Pode não conectar em internet de celular ou com CGNAT.'],
  ];
  return (
    <div class="dx-choice" role="radiogroup" aria-label="Como conectar">
      {opts.map(([v, t, x]) => (
        <button type="button" key={t} role="radio" aria-checked={Boolean(d.no_server) === v} class={Boolean(d.no_server) === v ? 'sel' : ''} onClick={() => run('server', { on: !v })}><b>{t}</b><span>{x}</span></button>
      ))}
    </div>
  );
}

function MyCode({ code }: { code: string }) {
  const [ok, setOk] = useState(false);
  const ref = useRef<HTMLTextAreaElement>(null);
  function copy() { // o painel abre por http, onde navigator.clipboard não existe
    ref.current?.select();
    try { setOk(document.execCommand('copy')); } catch {}
    window.setTimeout(() => setOk(false), 2000);
  }
  return (
    <div class="field">
      <label>Seu código</label>
      <textarea ref={ref} readOnly rows={2} class="mono" value={code} />
      <button type="button" class="btn sm" onClick={copy}>{ok ? 'Copiado' : 'Copiar'}</button>
    </div>
  );
}

function AddContact({ d, run, done, err }: any) {
  const [call, setCall] = useState('');
  const [name, setName] = useState('');
  const [code, setCode] = useState('');
  return (
    <>
      {!d.no_server && (
        <form class="dx-form" onSubmit={async (e) => { e.preventDefault(); const c = call.trim().toUpperCase(); if (await run('add', { callsign: c, name })) done(c); }}>
          <div class="field"><label for="dx-call">Indicativo</label><input id="dx-call" value={call} maxLength={11} placeholder="PU2XYZ" autocapitalize="characters" onInput={(e: any) => setCall(e.currentTarget.value.toUpperCase())} /></div>
          <div class="field"><label for="dx-name">Nome (opcional)</label><input id="dx-name" value={name} maxLength={24} onInput={(e: any) => setName(e.currentTarget.value)} /></div>
          <button type="submit" class="dx-cta" disabled={!call.trim()}>Adicionar</button>
        </form>
      )}
      <details open={d.no_server}>
        <summary>Adicionar por código{d.no_server ? '' : ' (funciona também sem servidor)'}</summary>
        <p class="dim">Mande o seu código para a outra pessoa e cole aqui o dela. Os dois precisam fazer isso. Use uma conversa em que você confia.</p>
        {d.code && <MyCode code={d.code} />}
        <form class="dx-form" onSubmit={async (e) => { e.preventDefault(); if (await run('add-code', { text: code, name })) done(''); }}>
          <div class="field"><label for="dx-code">Código da outra pessoa</label><textarea id="dx-code" rows={2} class="mono" value={code} onInput={(e: any) => setCode(e.currentTarget.value)} /></div>
          <button type="submit" class="dx-cta" disabled={!code.trim()}>Adicionar pelo código</button>
        </form>
      </details>
      {err && <p class="err" role="alert">{err}</p>}
    </>
  );
}

function NewGroup({ d, contacts, run, done, err }: any) {
  const [name, setName] = useState('');
  const [who, setWho] = useState<string[]>([]);
  const full = who.length >= d.max_people - 1;
  return (
    <form class="dx-form" onSubmit={async (e) => { e.preventDefault(); if (await run('group-save', { name, members: who })) done(); }}>
      <div class="field"><label for="dx-gname">Nome do grupo</label><input id="dx-gname" value={name} maxLength={24} placeholder="Clube SP" onInput={(e: any) => setName(e.currentTarget.value)} /></div>
      <div class="dx-count">Pessoas: {who.length + 1} de {d.max_people}, contando você</div>
      {/Zero/i.test(d.board || '') && <p class="dim">Seu hotspot é um Pi Zero: se a voz picotar com o grupo cheio, aproxime do roteador Wi-Fi ou use grupos menores.</p>}
      {contacts.length === 0 && <p class="dim">Adicione contatos antes de criar o grupo.</p>}
      <div class="dx-pick">
        {contacts.map((c: any) => {
          const on = who.includes(c.callsign);
          return <button type="button" key={c.callsign} aria-pressed={on} class={on ? 'sel' : ''} disabled={!on && (full || (d.no_server && !c.known))} onClick={() => setWho(on ? who.filter((x) => x !== c.callsign) : [...who, c.callsign])}><Orbit call={c.callsign} photo={c.photo_url} size={36} tone={on ? 'on' : ''} /><span>{c.callsign}</span></button>;
        })}
      </div>
      <p class="dim">O grupo aparece para os outros quando você manda a primeira mensagem, desde que eles tenham você nos contatos.</p>
      {err && <p class="err" role="alert">{err}</p>}
      <button type="submit" class="dx-cta" disabled={!name.trim() || who.length === 0}>Criar grupo</button>
    </form>
  );
}

/** Chama mais uma pessoa para o grupo que já está conversando. */
function Invite({ d, contacts, run, done, err }: any) {
  const [call, setCall] = useState('');
  const [find, setFind] = useState('');
  const here = (d.members || []).filter((m: any) => ['connected', 'joining', 'ringing', 'searching'].includes(m.state)).map((m: any) => m.callsign);
  const q = plain(find.trim());
  const list = contacts.filter((c: any) => !here.includes(c.callsign) && (!q || plain(`${c.callsign} ${c.name || ''}`).includes(q)))
    .sort((a: any, b: any) => Number(Boolean(b.online)) - Number(Boolean(a.online)));
  const go = async (c: string) => { if (await run('invite', { callsign: c })) done(); };
  return (
    <div class="dx-form">
      <p class="dim">A conversa continua enquanto a pessoa é chamada. Ao atender, ela fala com todos e recebe as mensagens e os arquivos enviados a partir daí.</p>
      <div class="dx-count">Pessoas: {d.people} de {d.max_people}, contando você</div>
      {contacts.length > 6 && <div class="field"><input type="search" value={find} placeholder="Buscar indicativo ou nome" aria-label="Buscar indicativo ou nome" onInput={(e: any) => setFind(e.currentTarget.value)} /></div>}
      <div class="dx-people">
        {list.map((c: any) => (
          <button type="button" key={c.callsign} disabled={!c.online} onClick={() => go(c.callsign)}>
            <Orbit call={c.callsign} photo={c.photo_url} size={36} tone={c.online ? 'on' : ''} />
            <span><b data-raw>{c.callsign}</b><small data-raw>{c.name}</small></span>
            <Talk kind={c.call} /><Presence s={c.busy ? 'busy' : c.online ? 'on' : 'off'} />
          </button>
        ))}
      </div>
      {!d.no_server && (
        <form class="dx-inline" onSubmit={(e) => { e.preventDefault(); if (call.trim()) go(call.trim().toUpperCase()); }}>
          <div class="field"><input value={call} maxLength={11} placeholder="Outro indicativo" aria-label="Outro indicativo" autocapitalize="characters" onInput={(e: any) => setCall(e.currentTarget.value.toUpperCase())} /></div>
          <button type="submit" class="btn primary" disabled={!call.trim()}>Chamar</button>
        </form>
      )}
      {err && <p class="err" role="alert">{err}</p>}
    </div>
  );
}

function Settings({ d, run }: any) {
  const zero = /Zero/i.test(d.board || '');
  const suffix = /-(\d)$/.exec(d.name || '')?.[1] || '';
  const check = (label: string, on: boolean, action: string, help: string) => (
    <label class="dx-check"><input type="checkbox" checked={on} onChange={(e: any) => run(action, { on: e.currentTarget.checked })} /><span><b>{label}</b><small>{help}</small></span></label>
  );
  return (
    <div class="dx-form dx-set">
      <h2>Sons neste aparelho</h2>
      <SoundSwitches />
      <h2>Quem pode chamar</h2>
      {check('Só contatos podem me chamar e escrever', d.only, 'only', 'Quem não está na sua lista não toca nem manda mensagem.')}
      {check('Atender contatos sem perguntar', d.auto, 'auto', 'Seu hotspot sai do servidor atual assim que um contato chamar.')}
      <h2>Como conectar</h2>
      <ServerChoice d={d} run={run} />
      {d.no_server && (
        <div class="field"><label for="dx-suf">Mais de um hotspot com o seu indicativo?</label>
          <select id="dx-suf" value={suffix} onChange={(e: any) => run('suffix', { text: e.currentTarget.value })}>
            <option value="">Este é o principal</option>
            {[1, 2, 3, 4, 5, 6, 7, 8, 9].map((x) => <option key={x} value={String(x)}>Este é o {x}</option>)}
          </select></div>
      )}
      <h2>Ajuda</h2>
      <details><summary>Usar pelo rádio</summary>
        <table class="dx-cmd"><thead><tr><th /><th>D-Star (UR)</th><th>DMR (privada)</th><th>C4FM (DG-ID)</th></tr></thead><tbody>
          <tr><th>Chamar contato 1 a 9</th><td>DIR1 a DIR9</td><td>9021 a 9029</td><td>71 a 79</td></tr>
          <tr><th>Atender</th><td>SIM</td><td>9010</td><td>80</td></tr>
          <tr><th>Encerrar ou recusar</th><td>FIM</td><td>9000</td><td>90</td></tr>
        </tbody></table>
        <p class="dim">Aperte o PTT por 1 segundo e solte. Depois volte ao normal: CQCQCQ, TG de costume ou DG-ID 00. Os números seguem a ordem abaixo.</p>
        <ol class="dx-order">{(d.contacts || []).slice(0, 9).map((c: any) => <li key={c.callsign}>{c.callsign}</li>)}</ol>
      </details>
      <details><summary>Para a voz funcionar bem</summary>
        <ul class="dx-tips">
          <li>Todos precisam usar o mesmo modo. Quem atende em outro modo tem o hotspot trocado sozinho, mas precisa mudar o rádio.</li>
          <li>Em DMR, combinem o mesmo TG no rádio, por exemplo o TG 9, no slot 2.</li>
          <li>Fala uma pessoa por vez. Espere os anéis apagarem antes de apertar o PTT.</li>
          <li class={zero ? 'hot' : ''}>{zero ? 'Seu hotspot é um Pi Zero. A voz digital é leve e deve funcionar bem, mas o Wi-Fi dele é mais fraco' : 'No Pi Zero a voz digital também é leve, mas o Wi-Fi é mais fraco'}: se a voz picotar, aproxime do roteador e prefira grupos menores.</li>
        </ul>
      </details>
      {(d.blocked || []).length > 0 && <div class="field"><label>Bloqueados</label>{d.blocked.map((b: string) => <div class="dx-blocked" key={b}><span class="mono">{b}</span><button type="button" class="btn sm" onClick={() => run('unblock', { callsign: b })}>Desbloquear</button></div>)}</div>}
      {d.enabled && <button type="button" class="btn danger" onClick={() => run('enable', { on: false })}>Desligar a chamada direta</button>}
    </div>
  );
}
