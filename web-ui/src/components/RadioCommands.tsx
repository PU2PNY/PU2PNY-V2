import { useEffect, useState } from 'preact/hooks';
import { api, hzToMHz, postJSON } from '../api';
import { radioBusyNow } from '../watch';

const MODES: [string, string, number][] = [['DMR', 'DMR', 1], ['DSTAR', 'D-Star', 2], ['YSF', 'C4FM', 3], ['P25', 'P25', 4], ['NXDN', 'NXDN', 5]];
const label = (p: string) => MODES.find((m) => m[0] === p)?.[1] || p;

// Comandos que os próprios programas oficiais já aceitam, dentro do modo ativo.
const SERVER: Record<string, [string, string][]> = {
  DSTAR: [
    ['Ligar em um refletor', 'UR: XLX026DL (refletor, módulo e L no fim)'],
    ['Desconectar', 'UR: U na 8ª posição (sete espaços antes)'],
    ['Teste de eco', 'UR: E na 8ª posição'],
  ],
  DMR: [
    ['Mudar de TG', 'Chame o TG desejado (BrandMeister, TGIF e outros)'],
    ['XLX: módulo A a Z', 'Chamada privada 64001 (A) a 64026 (Z)'],
    ['XLX: outro refletor', 'Chamada privada 68 + número. XLX026 = 68026'],
    ['XLX: desconectar', 'Chamada privada 64000'],
  ],
  YSF: [
    ['XLX: módulo A a Z', 'DG-ID 10 (A) a 35 (Z)'],
    ['Outras salas', 'Busca Wires-X do rádio. Se estiver em um XLX, desconecte antes'],
  ],
  P25: [['Outro refletor', 'Transmita no TG com o número do refletor']],
  NXDN: [['Outro refletor', 'Transmita no TG com o número do refletor']],
};

const modeCmd = (p: string, m: [string, string, number]) =>
  p === 'DSTAR' ? `UR: ${m[1] === 'D-Star' ? 'DSTAR' : m[1]}` : p === 'YSF' ? `DG-ID 9${m[2]}` : p === 'DMR' ? `Chamada privada 900${m[2]}` : `TG 900${m[2]}`;
const memCmd = (p: string, n: number) =>
  p === 'DSTAR' ? `UR: MEM${n}` : p === 'YSF' ? `DG-ID 8${n}` : p === 'DMR' ? `Chamada privada 901${n}` : `TG 901${n}`;

/** Troca de modo e de servidor pelo rádio do dono, com nove memórias. */
export function RadioCommands({ dash }: { dash: any }) {
  const active = String(dash?.config?.protocol || '').toUpperCase();
  const [d, setD] = useState<any>(null);
  const [view, setView] = useState('');
  const [name, setName] = useState('');
  const [busy, setBusy] = useState(false);
  const [msg, setMsg] = useState<[string, string]>(['', '']);
  const proto = view || (SERVER[active] ? active : 'DMR');

  useEffect(() => { api('/api/rf/commands').then(setD).catch(() => {}); }, []);

  async function send(body: any) {
    setBusy(true); setMsg(['', '']);
    try {
      const r = await postJSON('/api/rf/commands', body, 30000);
      setD(r); setMsg(['ok', r.message]);
    } catch (e: any) { setMsg(['err', e.message]); }
    setBusy(false);
  }

  const slots: any[] = d?.slots || [];
  const free = Array.from({ length: d?.max || 9 }, (_, i) => i + 1).find((n) => !slots.some((s) => s.n === n));
  const current = [dash?.config?.server_name, dash?.config?.module].filter(Boolean).join(' ');

  return (
    <section class="panel">
      <div class="panel-head">
        <h2>Comandos pelo rádio</h2>
        <label class="voice-opt" style="align-items:center">
          <input type="checkbox" checked={!!d?.enabled} disabled={!d || busy} onChange={(e: any) => send({ action: 'toggle', enabled: e.currentTarget.checked })} />
          <span>Aceitar troca pelo rádio</span>
        </label>
      </div>
      <p class="dim" style="margin:0 0 10px">Só obedece ao seu rádio ({dash?.config?.callsign || 'dono'}). Aperte o PTT por 1 segundo e solte: a troca acontece depois de soltar.</p>

      <div class="profile-strip" style="margin-bottom:12px">
        {MODES.map(([id, nm]) => (
          <button key={id} type="button" class={`prof-btn ${proto === id ? 'active' : ''}`} aria-pressed={proto === id} onClick={() => setView(id)}>Rádio em {nm}</button>
        ))}
      </div>

      <div class="grid-2">
        <div>
          <h3 class="cmd-title">Trocar de modo</h3>
          <div class="kv-list">
            {MODES.filter((m) => m[0] !== proto).map((m) => (
              <div class="kv" key={m[0]}><span>Ir para {m[1]}</span><b class="mono">{modeCmd(proto, m)}</b></div>
            ))}
          </div>
          <p class="dim" style="margin:8px 0 0">O modo precisa estar configurado no painel. Depois da troca, mude o seu rádio para o mesmo modo e frequência.</p>
        </div>
        <div>
          <h3 class="cmd-title">Trocar de servidor em {label(proto)}</h3>
          <div class="kv-list">
            {SERVER[proto].map(([a, b]) => <div class="kv cmd-kv" key={a}><span>{a}</span><b>{b}</b></div>)}
          </div>
        </div>
      </div>

      <h3 class="cmd-title" style="margin-top:16px">Memórias: servidores guardados para chamar pelo rádio</h3>
      {slots.length === 0 && <p class="dim" style="margin:0 0 8px">Nenhuma ainda. Ative um servidor e guarde aqui.</p>}
      <div class="kv-list">
        {slots.map((s) => (
          <div class="kv mem" key={s.n}>
            <span><b>{s.n}. {s.name}</b><small>{label(s.protocol)} · {s.server} · {hzToMHz(s.rx_hz)} MHz</small></span>
            <b class="mono">{memCmd(proto, s.n)}</b>
            <span class="btn-row">
              <button type="button" class="btn sm" disabled={busy} onClick={() => { radioBusyNow(); send({ action: 'use', n: s.n }); }}>Usar</button>
              <button type="button" class="btn sm danger" disabled={busy} onClick={() => { if (confirm(`Apagar a memória ${s.n} (${s.name})?`)) send({ action: 'delete', n: s.n }); }}>Apagar</button>
            </span>
          </div>
        ))}
      </div>
      {free ? (
        <div class="inline-input" style="margin-top:10px;flex-wrap:wrap">
          <input style="min-inline-size:180px" value={name} maxLength={24} aria-label="Nome da memória" placeholder={current ? `Nome (ex.: ${current})` : 'Nome'} onInput={(e: any) => setName(e.currentTarget.value)} />
          <button type="button" class="btn" disabled={busy || !SERVER[active]} onClick={() => send({ action: 'store', n: free, name }).then(() => setName(''))}>Guardar o servidor atual na memória {free}</button>
        </div>
      ) : <p class="dim">As 9 memórias estão ocupadas. Apague uma para guardar outra.</p>}
      {msg[1] && <p class={msg[0]} role="status">{msg[1]}</p>}
    </section>
  );
}
