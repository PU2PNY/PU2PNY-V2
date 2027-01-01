export interface OpState {
  open: boolean;
  title: string;
  message: string;
  status: 'running' | 'done' | 'error';
  progress: number | null;
}

const LOST = 'Sem contato com o hotspot.';
type OpListener = (s: OpState) => void;
const listeners = new Set<OpListener>();
let currentOp: OpState = { open: false, title: '', message: '', status: 'running', progress: null };
let autoCloseTimer: number | null = null;

function emitOp(next: OpState) {
  currentOp = next;
  listeners.forEach((fn) => fn(currentOp));
}

export function subscribeOp(fn: OpListener): () => void {
  listeners.add(fn);
  fn(currentOp);
  return () => listeners.delete(fn);
}

export function closeOp() {
  if (autoCloseTimer) { clearTimeout(autoCloseTimer); autoCloseTimer = null; }
  emitOp({ ...currentOp, open: false });
}

/** O hotspot voltou: o erro de falta de contato já não vale. */
export function clearLostContact() {
  if (currentOp.open && currentOp.status === 'error' && currentOp.message.startsWith(LOST)) closeOp();
}

export function startOp(title: string, message: string) {
  if (autoCloseTimer) { clearTimeout(autoCloseTimer); autoCloseTimer = null; }
  emitOp({ open: true, title, message, status: 'running', progress: null });
  return {
    step(msg: string, pct?: number) {
      emitOp({ open: true, title, message: msg, status: 'running', progress: pct ?? null });
    },
    done(msg: string, ms = 1200) {
      emitOp({ open: true, title, message: msg, status: 'done', progress: 100 });
      autoCloseTimer = window.setTimeout(() => closeOp(), ms);
    },
    error(msg: string) {
      emitOp({ open: true, title, message: msg, status: 'error', progress: 100 });
    },
    close: closeOp,
  };
}

/** Senha do painel. Várias ações ao mesmo tempo esperam a mesma janela. */
export interface AuthState { logged: boolean; first: boolean; min: number; setup: boolean; factory?: string; mode?: 'first' | 'own' | 'factory' | 'off' }
let askAuth: ((s: AuthState) => void) | null = null;
let authWait: Promise<boolean> | null = null;
let authEnd: ((ok: boolean) => void) | null = null;
export const NO_PASS = 'Senha não informada. Nada foi alterado.';

export function onAskAuth(fn: (s: AuthState) => void) { askAuth = fn; return () => { if (askAuth === fn) askAuth = null; }; }
export function answerAuth(ok: boolean) {
  authEnd?.(ok); authEnd = null; authWait = null;
  if (ok) window.dispatchEvent(new Event('pny-auth'));
}
function askPassword(s: AuthState): Promise<boolean> {
  if (!askAuth) return Promise.resolve(false);
  if (!authWait) {
    authWait = new Promise((r) => { authEnd = r; });
    askAuth(s);
  }
  return authWait;
}

/** Pede a senha antes de uma ação que não passa por api(), como baixar um arquivo. */
export async function ensurePassword(inSetup = true): Promise<boolean> {
  const s = await api<AuthState>('/api/auth');
  if (s.logged || (s.setup && !inSetup)) return true;
  return askPassword(s);
}

export async function api<T = any>(path: string, opts?: RequestInit & { timeoutMs?: number }, again = false): Promise<T> {
  const ctrl = new AbortController();
  const ms = opts?.timeoutMs ?? 12000;
  const timer = window.setTimeout(() => ctrl.abort(), ms);
  try {
    const res = await fetch(path, { cache: 'no-store', ...opts, signal: ctrl.signal });
    const data = await res.json().catch(() => ({}));
    if (res.status === 401 && data.auth) {
      clearTimeout(timer);
      if (!again && await askPassword(data.auth)) return await api<T>(path, opts, true);
      throw new Error(NO_PASS);
    }
    if (!res.ok) {
      throw new Error(data.error || data.message || `HTTP ${res.status}`);
    }
    return data as T;
  } catch (e: any) {
    if (e?.name === 'AbortError') {
      throw new Error('O hotspot demorou para responder. Espere um pouco e confira se a mudança foi aplicada.');
    }
    if (e instanceof TypeError) {
      window.dispatchEvent(new Event('pny-unreachable'));
      throw new Error(LOST + ' Ele pode estar reiniciando ou fora do Wi-Fi. Espere ele voltar e tente de novo.');
    }
    throw e;
  } finally {
    clearTimeout(timer);
  }
}

export async function postJSON<T = any>(path: string, body: unknown, timeoutMs = 20000): Promise<T> {
  return api<T>(path, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
    timeoutMs,
  });
}

export function hzToMHz(hz?: number): string {
  if (!hz || hz <= 0) return '—';
  return (hz / 1_000_000).toFixed(6);
}

export function fmtTime(iso?: string): string {
  if (!iso) return '—';
  try {
    return new Date(iso).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit' });
  } catch {
    return iso;
  }
}

export function fmtDateTime(iso?: string): string {
  if (!iso) return '—';
  try {
    return new Date(iso).toLocaleString();
  } catch {
    return iso;
  }
}

export function flagEmoji(cc?: string): string {
  if (!cc || cc.length !== 2) return '';
  const code = cc.toUpperCase();
  return String.fromCodePoint(...[...code].map((c) => 0x1f1e6 + (c.charCodeAt(0) - 65)));
}
