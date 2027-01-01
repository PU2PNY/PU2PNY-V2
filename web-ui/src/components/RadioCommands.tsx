import { useEffect, useState } from 'preact/hooks';
import { api, hzToMHz, postJSON } from '../api';
import { radioBusyNow } from '../watch';
import { HowTo } from './HowTo';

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
export const memCmd = (p: string, n: number) =>
  p === 'DSTAR' ? `UR: MEM${n}` : p === 'YSF' ? `DG-ID 8${n}` : p === 'DMR' ? `Chamada privada 901${n}` : `TG 901${n}`;

// Como enviar um comando em cada tipo de rádio.
const STEPS: Record<string, [string, string]> = {
  DMR: ['Digite o número no rádio e escolha chamada privada (Private Call). Em muitos rádios, a tecla # alterna entre grupo e privada.', 'Volte para o seu TG de costume.'],
  DSTAR: ['No campo UR (YOUR) do rádio, escreva o comando em letras maiúsculas.', 'Volte o campo UR para CQCQCQ.'],
  YSF: ['No rádio, mude o DG-ID de transmissão (TX) para o número do comando.', 'Volte o DG-ID para 00 ou para o que você usa.'],
  P25: ['Selecione no rádio um canal programado com o TG do comando.', 'Volte para o TG de costume.'],
  NXDN: ['Selecione no rádio um canal programado com o TG do comando.', 'Volte para o TG de costume.'],
};
/** Só o que se digita no rádio, e como fazer, para ativar o perfil n com o hotspot no modo p. */
export const memCode = (p: string, n: number) => (p === 'DSTAR' ? `MEM${n}` : p === 'YSF' ? `8${n}` : `901${n}`);
const memHow = (p: string, c: string) =>
  p === 'DSTAR' ? `No campo UR (YOUR) do rádio, escreva ${c}, aperte o PTT por 1 segundo e solte.`
  : p === 'YSF' ? `No rádio, mude o DG-ID de transmissão (TX) para ${c}, aperte o PTT por 1 segundo e solte.`
  : p === 'DMR' ? `No rádio, digite ${c}, escolha chamada privada (Private Call), aperte o PTT por 1 segundo e solte.`
  : `No rádio, selecione um canal com o TG ${c}, aperte o PTT por 1 segundo e solte.`;

/** Explica o comando que ativa um perfil. O hotspot só ouve o modo em uso, então é ele que vale. */
export function ProfileCommand({ n, mode, off }: { n: number; mode: string; off: boolean }) {
  return (
    <div class="slot-cmd">
      <span>{`Comando para ativar o perfil ${n} pelo rádio`}</span>
      <b class="mono">{memCmd(mode, n)}</b>
      <p>{memHow(mode, memCode(mode, n))}</p>
      <p>{STEPS[mode][1]}</p>
      {off && <p class="err">A troca pelo rádio está desligada: ligue em Comandos pelo rádio.</p>}
      <details>
        <summary>Com o hotspot em outro protocolo</summary>
        {MODES.filter((m) => m[0] !== mode).map((m) => <div key={m[0]}><span>{m[1]}</span><b class="mono">{memCmd(m[0], n)}</b></div>)}
      </details>
    </div>
  );
}
export const hasCommands = (p: string) => Boolean(STEPS[p]);

/** Dica do "i": passo a passo e os comandos do protocolo. */
export function CommandTip({ proto }: { proto: string }) {
  const other = MODES.filter((m) => m[0] !== proto);
  return (
    <>
      <b class="howto-title">Comandos com o rádio em {label(proto)}</b>
      <ol>
        <li>{STEPS[proto][0]}</li>
        <li>Aperte o PTT por 1 segundo e solte.</li>
        <li>Espere alguns segundos: o hotspot troca sozinho.</li>
        <li>{STEPS[proto][1]}</li>
      </ol>
      <table>
        <tbody>
          <tr><th colSpan={2}>Trocar de modo</th></tr>
          {other.map((m) => <tr key={m[0]}><td>{m[1]}</td><td>{modeCmd(proto, m)}</td></tr>)}
          <tr><th colSpan={2}>Trocar de servidor</th></tr>
          {SERVER[proto].map(([a, b]) => <tr key={a}><td>{a}</td><td>{b}</td></tr>)}
          <tr><td>Perfil 1 a 9</td><td>{memCmd(proto, 1)} a {proto === 'DSTAR' ? 'MEM9' : proto === 'YSF' ? '89' : '9019'}</td></tr>
        </tbody>
      </table>
      <p>Exemplo: para ir a {other[0][1]}, use <b>{modeCmd(proto, other[0])}</b>. Se trocar de modo, mude também o modo do seu rádio.</p>
    </>
  );
}

/** Troca de modo e de servidor pelo rádio do dono, com nove perfis. */
export function RadioCommands({ dash }: { dash: any }) {
  const active = String(dash?.config?.protocol || '').toUpperCase();
  const [d, setD] = useState<any>(null);
  const [view, setView] = useState('');
  const [name, setName] = useState('');
  const [busy, setBusy] = useState(false);
  const [msg, setMsg] = useState<[string, string]>(['', '']);
  const proto = view || (SERVER[active] ? active : 'DMR');

  useEffect(() => {
    const load = () => api('/api/rf/commands').then(setD).catch(() => {});
    load();
    window.addEventListener('pny-profiles', load);
    return () => window.removeEventListener('pny-profiles', load);
  }, []);

  async function send(body: any) {
    setBusy(true); setMsg(['', '']);
    try {
      const r = await postJSON('/api/rf/commands', body, 30000);
      setD(r); setMsg(['ok', r.message]);
      window.dispatchEvent(new Event('pny-profiles'));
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
      <p class="dim" style="margin:0 0 10px">Só obedece ao seu rádio ({dash?.config?.callsign || 'dono'}). Aperte o PTT por 1 segundo e solte: a troca acontece depois de soltar. Passe o mouse no protocolo, ou toque no <b>i</b>, para ver o passo a passo.</p>

      <div class="profile-strip" style="margin-bottom:12px">
        {MODES.map(([id, nm]) => (
          <HowTo key={id} label={`comandos em ${nm}`} tip={<CommandTip proto={id} />}>
            <button type="button" class={`prof-btn ${proto === id ? 'active' : ''}`} aria-pressed={proto === id} onClick={() => setView(id)}>Rádio em {nm}</button>
          </HowTo>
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

      <h3 class="cmd-title" style="margin-top:16px">Perfis de todos os protocolos</h3>
      {slots.length === 0 && <p class="dim" style="margin:0 0 8px">Nenhum perfil ainda. Crie em Perfis, no alto da página, ou guarde aqui o servidor em uso.</p>}
      <div class="kv-list">
        {slots.map((s) => (
          <div class="kv mem" key={s.n}>
            <span><b><span>{`Perfil ${s.n} · ${label(s.protocol)}`}</span> · <span data-raw>{s.name}</span></b><small> {s.server} · {hzToMHz(s.rx_hz)} MHz</small></span>
            <b class="mono">{memCmd(proto, s.n)}</b>
            <span class="btn-row">
              <button type="button" class="btn sm" disabled={busy} onClick={() => { radioBusyNow(); send({ action: 'use', n: s.n }); }}>Usar</button>
              <button type="button" class="btn sm danger" disabled={busy} onClick={() => { if (confirm(`Apagar o perfil ${s.n} (${s.name})?`)) send({ action: 'delete', n: s.n }); }}>Apagar</button>
            </span>
          </div>
        ))}
      </div>
      {free ? (
        <div class="inline-input" style="margin-top:10px;flex-wrap:wrap">
          <input style="min-inline-size:180px" value={name} maxLength={24} aria-label="Nome do perfil" placeholder={current ? `Nome (ex.: ${current})` : 'Nome'} onInput={(e: any) => setName(e.currentTarget.value)} />
          <button type="button" class="btn" disabled={busy || !SERVER[active]} onClick={() => send({ action: 'store', n: free, name }).then(() => setName(''))}>Guardar o servidor em uso no perfil {free}</button>
        </div>
      ) : <p class="dim">Os 9 perfis estão ocupados. Apague um para guardar outro.</p>}
      {msg[1] && <p class={msg[0]} role="status">{msg[1]}</p>}
    </section>
  );
}
