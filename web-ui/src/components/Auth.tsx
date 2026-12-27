import { useEffect, useRef, useState } from 'preact/hooks';
import { AuthState, authPost, cancelAuth, subscribeAuth } from '../auth';

export function useAuth(): AuthState | null {
  const [s, set] = useState<AuthState | null>(null);
  useEffect(() => subscribeAuth(set), []);
  return s;
}

export function AuthForm({ configured, onCancel }: { configured: boolean; onCancel?: () => void }) {
  const [pw, setPw] = useState('');
  const [pw2, setPw2] = useState('');
  const [show, setShow] = useState(false);
  const [err, setErr] = useState('');
  const [busy, setBusy] = useState(false);

  async function submit(e: Event) {
    e.preventDefault();
    if (!configured && pw !== pw2) { setErr('As duas senhas estão diferentes.'); return; }
    setBusy(true); setErr('');
    try { await authPost(configured ? 'login' : 'setup', { password: pw }); } catch (x: any) { setErr(x.message); }
    setBusy(false);
  }
  const type = show ? 'text' : 'password';
  return (
    <form onSubmit={submit} class="auth-form">
      <p>{configured
        ? 'Digite a senha do painel. Este aparelho fica liberado por 30 dias.'
        : 'Crie uma senha com pelo menos 8 caracteres e anote. Com ela, só você muda as configurações, usa o terminal e baixa seus dados. O Ao Vivo continua aberto para ver.'}</p>
      <input type="text" name="username" value="pu2pny" autoComplete="username" hidden readOnly />
      <div class="field">
        <label for="auth-pw">{configured ? 'Senha' : 'Nova senha'}</label>
        <input id="auth-pw" type={type} value={pw} autoComplete={configured ? 'current-password' : 'new-password'} onInput={(e: any) => setPw(e.currentTarget.value)} />
      </div>
      {!configured && (
        <div class="field">
          <label for="auth-pw2">Repita a senha</label>
          <input id="auth-pw2" type={type} value={pw2} autoComplete="new-password" onInput={(e: any) => setPw2(e.currentTarget.value)} />
        </div>
      )}
      <label class="check"><input type="checkbox" checked={show} onChange={() => setShow(!show)} /> Mostrar senha</label>
      {err && <p class="err" role="alert">{err}</p>}
      <div class="btn-row end">
        {onCancel && <button type="button" class="btn" onClick={onCancel}>Cancelar</button>}
        <button type="submit" class="btn primary" disabled={busy || !pw}>{busy ? 'Aguarde...' : configured ? 'Entrar' : 'Criar senha'}</button>
      </div>
      {configured && (
        <details class="fold">
          <summary>Esqueci a senha</summary>
          <p>Desligue o hotspot, coloque o cartão no computador e crie um arquivo vazio chamado <b>resetar-senha.txt</b> na unidade que aparecer. Coloque o cartão de volta e ligue: o painel vai pedir uma senha nova. Suas configurações não são apagadas.</p>
        </details>
      )}
    </form>
  );
}

export function AuthDialog() {
  const a = useAuth();
  const ref = useRef<HTMLDialogElement>(null);
  const open = Boolean(a?.dialog);
  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    if (open && !el.open) el.showModal();
    if (!open && el.open) el.close();
  }, [open]);
  return (
    <dialog ref={ref} class="pny-dialog" aria-labelledby="auth-title" onCancel={(e) => { e.preventDefault(); cancelAuth(); }}>
      <h1 id="auth-title">{a?.configured ? 'Entrar no painel' : 'Proteja seu hotspot'}</h1>
      {open && <AuthForm configured={Boolean(a?.configured)} onCancel={cancelAuth} />}
    </dialog>
  );
}

export function SecurityPanel() {
  const a = useAuth();
  const [cur, setCur] = useState('');
  const [pw, setPw] = useState('');
  const [msg, setMsg] = useState<[string, string]>(['', '']);
  async function act(action: string, body: any, ok: string) {
    try { await authPost(action, body); setMsg(['ok', ok]); setCur(''); setPw(''); } catch (e: any) { setMsg(['err', e.message]); }
  }
  function toggleRemote() {
    const allow = !a?.allowRemote;
    if (allow && !confirm('Permitir abrir o painel de fora da sua rede? Use só se precisar, por exemplo numa repetidora distante, e com uma senha forte.')) return;
    act('remote', { allow }, allow ? 'Acesso de fora liberado.' : 'Acesso de fora bloqueado.');
  }
  return (
    <section class="panel">
      <div class="panel-head"><h2>Segurança</h2></div>
      <form class="grid-2" style="align-items:end" onSubmit={(e) => { e.preventDefault(); act('change', { current: cur, password: pw }, 'Senha trocada. Os outros aparelhos precisam entrar de novo.'); }}>
        <div class="field"><label for="sec-cur">Senha atual</label><input id="sec-cur" type="password" autoComplete="current-password" value={cur} onInput={(e: any) => setCur(e.currentTarget.value)} /></div>
        <div class="field"><label for="sec-new">Nova senha</label><input id="sec-new" type="password" autoComplete="new-password" value={pw} onInput={(e: any) => setPw(e.currentTarget.value)} /></div>
        <div class="btn-row">
          <button type="submit" class="btn" disabled={!cur || !pw}>Trocar senha</button>
          <button type="button" class="btn" onClick={() => act('logout', {}, 'Você saiu do painel.')}>Sair deste aparelho</button>
        </div>
        <label class="check"><input type="checkbox" checked={Boolean(a?.allowRemote)} onChange={toggleRemote} /> Permitir abrir o painel de fora da minha rede</label>
      </form>
      {msg[1] && <p class={msg[0]} role="status">{msg[1]}</p>}
    </section>
  );
}
