import { useEffect, useRef, useState } from 'preact/hooks';
import { api, answerAuth, AuthState, onAskAuth, postJSON } from '../api';
import { panelHost } from '../moved';

function PassInput({ id, label, value, show, onInput, auto, focus }: { id: string; label: string; value: string; show: boolean; onInput: (v: string) => void; auto: string; focus?: boolean }) {
  return (
    <div class="field" style="margin-bottom:10px">
      <label for={id}>{label}</label>
      <input id={id} name={id} type={show ? 'text' : 'password'} value={value} maxLength={128} autoComplete={auto} autoCapitalize="none" spellcheck={false} autoFocus={focus} onInput={(e: any) => onInput(e.currentTarget.value)} />
    </div>
  );
}

const Forgot = () => (
  <details class="fold pw-forgot">
    <summary>Esqueci a senha</summary>
    <ol>
      <li>Ligue o hotspot, espere 1 minuto e tire da tomada.</li>
      <li>Faça isso 4 vezes seguidas.</li>
      <li>Ligue pela quinta vez e deixe ligado.</li>
    </ol>
    <p>A senha volta para a padrão, e o painel mostra qual é. Suas configurações continuam salvas.</p>
  </details>
);

/** Formulário único: entrar, criar a primeira senha ou trocar. */
function PassForm({ st, change, onDone, onCancel }: { st: AuthState; change?: boolean; onDone: () => void; onCancel: () => void }) {
  const [pass, setPass] = useState('');
  const [next, setNext] = useState('');
  const [again, setAgain] = useState('');
  const [show, setShow] = useState(false);
  const [keep, setKeep] = useState(true);
  const [pick, setPick] = useState<'own' | 'factory' | 'off'>('own');
  const [accept, setAccept] = useState(false);
  const [err, setErr] = useState('');
  const [busy, setBusy] = useState(false);
  const choosing = st.first || change;
  const choose = choosing && pick === 'own';
  const noNow = st.mode === 'off'; // painel sem senha: não há senha atual para digitar
  const options = ([['own', 'Criar a minha senha'], ['factory', 'Usar a senha padrão'], ['off', 'Deixar sem senha']] as const).filter(([m]) => m !== st.mode || m === 'own');

  async function send(e: Event) {
    e.preventDefault();
    if (busy) return;
    if (choose && [...next].length < st.min) { setErr(`A nova senha precisa de pelo menos ${st.min} caracteres.`); return; }
    if (choose && next !== again) { setErr('As duas senhas novas não são iguais.'); return; }
    if (choosing && !choose && !accept) { setErr('Marque que você assume a responsabilidade.'); return; }
    setBusy(true); setErr('');
    try {
      if (choosing && !choose) await postJSON('/api/auth', { action: 'mode', mode: pick, accept, password: pass, keep });
      else await postJSON('/api/auth', { action: change && !st.first ? 'change' : 'login', password: pass, new: choose ? next : undefined, keep });
      onDone();
    } catch (x: any) { setErr(x.message); setBusy(false); }
  }

  return (
    <form onSubmit={send}>
      <input class="pw-user" type="text" name="username" autoComplete="username" value="PU2PNY-V2" readOnly tabIndex={-1} aria-hidden="true" />
      {st.first && <div class="pw-factory">Senha padrão: <b class="mono">{st.factory}</b></div>}
      {choosing && (
        <div class="pw-pick" role="radiogroup" aria-label="Como proteger o painel">
          {options.map(([m, label]) => (
            <label key={m} class={pick === m ? 'on' : ''}><input type="radio" name="pw-mode" checked={pick === m} onChange={() => { setPick(m); setAccept(false); setErr(''); }} /> {label}</label>
          ))}
        </div>
      )}
      {!noNow && <PassInput id="pw-now" label={st.first ? 'Digite a senha padrão' : change ? 'Senha atual' : 'Senha do painel'} value={pass} show={show || !!st.first} onInput={setPass} auto={st.first ? 'off' : 'current-password'} focus />}
      {choose && <PassInput id="pw-new" label={`Sua nova senha (mínimo ${st.min} caracteres)`} value={next} show={show} onInput={setNext} auto="new-password" />}
      {choose && <PassInput id="pw-again" label="Repita a nova senha" value={again} show={show} onInput={setAgain} auto="new-password" />}
      {choosing && !choose && (
        <div class="pw-risk">
          <p>{pick === 'factory'
            ? 'A senha padrão é pública: qualquer pessoa na sua rede que a conheça pode mudar tudo no hotspot.'
            : 'Sem senha, qualquer pessoa na sua rede pode mudar tudo no hotspot, usar o terminal e copiar suas senhas de Wi-Fi e de servidores.'}</p>
          <label><input type="checkbox" checked={accept} onChange={(e: any) => setAccept(e.currentTarget.checked)} /> Entendi e assumo a responsabilidade</label>
        </div>
      )}
      <label class="pw-show"><input type="checkbox" checked={show} onChange={(e: any) => setShow(e.currentTarget.checked)} /> Mostrar a senha</label>
      <label class="pw-show"><input type="checkbox" checked={keep} onChange={(e: any) => setKeep(e.currentTarget.checked)} /> Salvar a senha neste aparelho</label>
      <p class="dim pw-note">{keep ? 'Ele não pede mais a senha por 6 meses, mesmo se o hotspot reiniciar. Não use em aparelho de outra pessoa.' : 'Sem marcar, a senha vale por 12 horas neste navegador.'}</p>
      <div class="pw-err err" role="alert">{err}</div>
      {!st.first && !noNow && <Forgot />}
      <div class="btn-row" style="justify-content:flex-end">
        <button type="button" class="btn" onClick={onCancel}>Cancelar</button>
        <button type="submit" class="btn primary" disabled={busy || (!pass && !noNow)}>{busy ? 'Conferindo...' : choose ? 'Salvar senha' : choosing ? 'Confirmar' : 'Entrar'}</button>
      </div>
    </form>
  );
}

function PassDialog({ st, change, onDone, onCancel }: { st: AuthState; change?: boolean; onDone: () => void; onCancel: () => void }) {
  const ref = useRef<HTMLDialogElement>(null);
  useEffect(() => { ref.current?.showModal(); }, []);
  return (
    <dialog ref={ref} class="pny-dialog" aria-labelledby="pw-title" onCancel={(e) => { e.preventDefault(); onCancel(); }}>
      <h1 id="pw-title">{st.first ? 'Proteja o painel' : 'Senha do painel'}</h1>
      <p>{st.first
        ? 'Digite a senha padrão uma vez e escolha como quer proteger o hotspot.'
        : change ? 'Ao mudar, os outros aparelhos saem do painel.' : 'Terminal, cópia de segurança, configurações e atualização pedem a senha.'}</p>
      <PassForm st={st} change={change} onDone={onDone} onCancel={onCancel} />
    </dialog>
  );
}

/** Janela que aparece sozinha quando uma ação precisa da senha. */
export function PasswordGate() {
  const [st, setSt] = useState<AuthState | null>(null);
  useEffect(() => onAskAuth(setSt), []);
  if (!st) return null;
  const end = (ok: boolean) => { setSt(null); answerAuth(ok); };
  return <PassDialog st={st} onDone={() => end(true)} onCancel={() => end(false)} />;
}

/** Ajuda de acesso e segurança, na página Sistema. */
export function SecurityPanel({ dash }: { dash: any }) {
  const [st, setSt] = useState<AuthState | null>(null);
  const [open, setOpen] = useState(false);
  const [msg, setMsg] = useState('');
  const load = () => api<AuthState>('/api/auth').then(setSt).catch(() => {});
  useEffect(() => {
    load();
    window.addEventListener('pny-auth', load);
    return () => window.removeEventListener('pny-auth', load);
  }, []);
  const ip = (dash?.connectivity?.ipv4 || [])[0];

  return (
    <section class="panel">
      <div class="panel-head">
        <h2>Acesso e segurança</h2>
        {st && <span class={`chip ${st.mode === 'own' ? 'live-rx' : 'live-tx'}`}>{st.first ? 'Crie sua senha' : st.mode === 'factory' ? 'Senha padrão' : st.mode === 'off' ? 'Sem senha' : 'Senha criada'}</span>}
      </div>
      <div class="grid-2">
        <div>
          <div class="kv-list">
            <div class="kv"><span>Endereço do painel</span><b class="mono">http://{panelHost()}</b></div>
            <div class="kv"><span>Se o nome não abrir, use</span><b class="mono">{ip ? `http://${ip}` : '—'}</b></div>
            {st?.first && <div class="kv"><span>Senha padrão (só no primeiro uso)</span><b class="mono">{st.factory}</b></div>}
          </div>
          <div class="btn-row" style="margin-top:12px">
            <button type="button" class="btn primary" disabled={!st} onClick={() => { setMsg(''); setOpen(true); }}>{st?.first ? 'Escolher a senha' : 'Mudar a senha'}</button>
            {st?.logged && st.mode !== 'off' && <button type="button" class="btn" onClick={async () => { await postJSON('/api/auth', { action: 'logout' }).catch(() => {}); setMsg('Você saiu neste navegador.'); load(); }}>Sair</button>}
          </div>
          {msg && <p class="ok" role="status" style="margin:8px 0 0">{msg}</p>}
        </div>
        <div class="pw-help">
          <p><b>Sem senha:</b> ouvir, falar, trocar de servidor, Direct e APRS.</p>
          <p><b>Com senha:</b> terminal, SSH, cópia de segurança, Wi-Fi, indicativo, quem pode usar, potência, atualização e reset de fábrica.</p>
          <p>O painel só abre dentro da sua rede. A cópia de segurança leva suas senhas de Wi-Fi e de servidores: guarde bem e não envie a ninguém.</p>
          <Forgot />
        </div>
      </div>
      {open && st && <PassDialog st={st} change={!st.first} onCancel={() => setOpen(false)} onDone={() => { setOpen(false); setMsg('Escolha salva.'); load(); }} />}
    </section>
  );
}
