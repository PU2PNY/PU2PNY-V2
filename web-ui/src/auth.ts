// Senha do painel: ver o Ao Vivo é livre, mudar qualquer coisa pede a senha.
export interface AuthState { loaded: boolean; configured: boolean; loggedIn: boolean; setupComplete: boolean; allowRemote: boolean; dialog: boolean; }

let state: AuthState = { loaded: false, configured: true, loggedIn: false, setupComplete: true, allowRemote: false, dialog: false };
const subs = new Set<(s: AuthState) => void>();
let waiting: ((ok: boolean) => void)[] = [];

function set(p: Partial<AuthState>) { state = { ...state, ...p }; subs.forEach((f) => f(state)); }

export function subscribeAuth(f: (s: AuthState) => void) { subs.add(f); f(state); return () => { subs.delete(f); }; }

export async function refreshAuth(): Promise<AuthState> {
  try {
    const r = await fetch('/api/auth/status', { cache: 'no-store' });
    if (r.ok) {
      const d = await r.json();
      set({ loaded: true, configured: !!d.configured, loggedIn: !!d.logged_in, setupComplete: !!d.setup_complete, allowRemote: !!d.allow_remote });
    }
  } catch {}
  return state;
}

export async function authPost(action: string, body: unknown): Promise<void> {
  const r = await fetch(`/api/auth/${action}`, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
  const d = await r.json().catch(() => ({}));
  if (!r.ok) throw new Error(d.error || 'Não foi possível concluir.');
  await refreshAuth();
  if (state.loggedIn) settle(true);
}

function settle(ok: boolean) {
  set({ dialog: false });
  waiting.splice(0).forEach((f) => f(ok));
}
export const authLoaded = () => state.loaded;
export const cancelAuth = () => settle(false);
export function askAuth() { if (!state.dialog) { refreshAuth(); set({ dialog: true, loggedIn: false }); } }

/** Garante que a pessoa entrou com a senha antes de uma ação. */
export async function ensureAuth(): Promise<boolean> {
  if ((await refreshAuth()).loggedIn) return true;
  return new Promise((done) => { waiting.push(done); set({ dialog: true }); });
}
