import { useEffect, useRef, useState } from 'preact/hooks';
import { act, MODE, useDirect } from '../direct';
import { play } from '../sound';
import { tabBase, tabNotice } from '../tab';
import { useFloating } from '../floating';
import { Orbit } from './Orbit';
import { PhoneIcon, RingDialog } from './DirectRing';

const clock = (s: number) => `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`;

/** Chamada privada em qualquer página: toque, balão, destaque ao conectar, sons e aba do navegador. */
const TAB_MODE: Record<string, string> = { ...MODE, YSF: 'YSF/C4FM' };

export function DirectHub({ live, page, protocol, onOpen }: { live: any; page: string; protocol: string; onOpen: () => void }) {
  const { d, load } = useDirect(20000);
  const [flash, setFlash] = useState<any>(null);
  const [over, setOver] = useState<any>(null);
  const [now, setNow] = useState(Date.now());
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState('');
  const prev = useRef<any>(null);

  const state: string = d?.state || '';
  const inCall = state === 'calling' || state === 'active';
  const members: any[] = d?.members || [];
  const names = members.map((m) => m.callsign);
  const title = d?.group || names.join(', ');

  useEffect(() => {
    if (!d) return;
    const p = prev.current;
    prev.current = { state, title, group: d.group, gid: d.group_id, names, unread: Number(d.unread || 0), groups: Number(d.unread_groups || 0) };
    if (!p) return;
    if (state === 'active' && p.state !== 'active') {
      play('start');
      setFlash({ me: d.name, who: members.filter((m) => m.state === 'connected').map((m) => m.callsign) });
    }
    if (inCall) { setOver(null); setErr(''); }
    if (['calling', 'active'].includes(p.state) && !inCall) {
      play('end');
      setFlash(null);
      if (state !== 'incoming') setOver({ title: p.title, group: p.group, gid: p.gid, names: p.names, why: d.last });
    }
    const groups = Number(d.unread_groups || 0);
    if (Number(d.unread || 0) - groups > p.unread - p.groups) play('msg');
    else if (groups > p.groups) play('group');
  }, [d]);

  useEffect(() => { if (!flash) return; const t = window.setTimeout(() => setFlash(null), 3200); return () => clearTimeout(t); }, [flash]);
  useEffect(() => { if (!over) return; const t = window.setTimeout(() => setOver(null), 25000); return () => clearTimeout(t); }, [over]);
  useEffect(() => {
    if (!inCall) return;
    setNow(Date.now());
    const iv = window.setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(iv);
  }, [inCall]);
  const ringing = state === 'incoming';
  useEffect(() => {
    if (!ringing) return;
    play('ring');
    const iv = window.setInterval(() => play('ring'), 2200);
    return () => clearInterval(iv);
  }, [ringing]);

  // Quem fala agora, na chamada privada ou no servidor
  const mine = live?.active?.direction === 'RF';
  const talker = members.find((m) => m.talking)?.callsign || '';
  const voice = mine ? `${live.active.callsign || 'Você'}` : talker || live?.active?.callsign || '';
  const unread = Number(d?.unread || 0);
  const mode = TAB_MODE[protocol] || protocol;
  useEffect(() => {
    tabBase(mode, unread);
    if (ringing) tabNotice(`📞 ${d.incoming?.from} está chamando`, '#c23b33', true);
    else if (voice) tabNotice(`🗣️ ${voice}${mode ? ` · ${mode}` : ''}`, mine ? '#1f8a4c' : '#c23b33');
    else if (inCall) tabNotice(state === 'active' ? `📞 Em chamada: ${title}` : `📞 Chamando ${title}`, state === 'active' ? '#1f8a4c' : '#d0a03f');
    else if (unread > 0) tabNotice(unread === 1 ? '💬 mensagem nova' : '💬 mensagens novas', '#2f6690', true);
    else tabNotice('');
  }, [ringing, d?.incoming?.from, voice, mine, inCall, state, title, unread, mode]);

  async function run(action: string, body: any = {}) {
    setBusy(true); setErr('');
    try { await act(action, body); window.dispatchEvent(new Event('pny-direct')); } catch (e: any) { setErr(e.message); }
    setBusy(false); load();
  }
  function redial() {
    const g = over.group && (d.groups || []).find((x: any) => (over.gid ? x.id === over.gid : x.name === over.group));
    run(g ? 'group-call' : 'call', g ? { id: g.id } : { callsign: over.names[0] });
  }

  const photo = (c: string) => (d?.contacts || []).find((x: any) => x.callsign === c)?.photo_url || '';
  const weak = state === 'active' && members.filter((m) => m.state === 'connected').every((m) => m.weak);
  const secs = Math.max(0, Math.floor((now - new Date(d?.since || now).getTime()) / 1000));
  const joining = members.some((m) => m.state === 'joining');
  const said = mine ? 'Você está falando' : talker ? `${talker} está falando` : weak ? 'Sem resposta do outro hotspot' : state === 'active' ? 'Conectado' : joining ? 'Conectando os hotspots...' : 'Chamando...';
  const face = talker || names[0] || '';
  const away = page !== 'direct';
  const float = useFloating();

  return (
    <>
      <RingDialog d={d} load={load} onOpen={onOpen} />
      {flash && (
        <div class="dx-flash" role="status" onClick={() => setFlash(null)}>
          <div class="dx-flash-in">
            <div class="dx-flash-pair">
              <Orbit call={flash.me} size={104} tone="on" />
              <span class="dx-wire"><i /></span>
              <Orbit call={flash.who[0]} photo={photo(flash.who[0])} size={104} tone="on" />
            </div>
            <strong>Hotspots conectados</strong>
            <span>{[flash.me, ...flash.who].join(' + ')}</span>
            <small>Pode falar pelo PTT do seu rádio</small>
          </div>
        </div>
      )}
      {away && inCall && (
        <div ref={float.ref} style={float.style} {...float.on} class={`dx-bubble ${state === 'active' ? 'live' : ''} ${weak ? 'weak' : ''}`} role="region" aria-label="Chamada privada">
          <button type="button" class="dx-bubble-main" onClick={onOpen} title="Toque para abrir a chamada ou arraste para outro lugar">
            <Orbit call={mine ? d.name : face} photo={mine ? '' : photo(face)} size={46} tone={mine || talker ? 'talk' : state === 'active' ? 'on' : 'ring'} />
            <span><b>{title}</b><small role="status">{said}</small><small>{[MODE[d.protocol], clock(secs)].filter(Boolean).join(' · ')}</small></span>
            {unread > 0 && <mark>{unread}</mark>}
          </button>
          <button type="button" class="dx-bubble-btn no" disabled={busy} aria-label="Desligar" title="Desligar" onClick={() => run('hangup')}><PhoneIcon down /></button>
        </div>
      )}
      {away && !inCall && !ringing && over && (
        <div ref={float.ref} style={float.style} {...float.on} class="dx-bubble over" role="region" aria-label="Chamada encerrada">
          <button type="button" class="dx-bubble-main" onClick={onOpen}>
            <Orbit call={over.names[0] || ''} photo={photo(over.names[0])} size={46} />
            <span><b>{over.title}</b><small role="status">{err || over.why || 'Chamada encerrada'}</small></span>
          </button>
          <button type="button" class="dx-bubble-btn yes" disabled={busy} aria-label="Ligar de novo" title="Ligar de novo" onClick={redial}><PhoneIcon /></button>
          <button type="button" class="dx-bubble-x" aria-label="Fechar" onClick={() => setOver(null)}>×</button>
        </div>
      )}
    </>
  );
}
