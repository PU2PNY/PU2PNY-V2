import { api, postJSON } from './api';
import { ensureAuth } from './auth';
import { findMoved } from './moved';

export interface Change { kind: string; text: string }
export interface UpdateInfo { available: boolean; current: string; latest: string; changes: Change[]; title: string; staged: boolean; backups: string[]; checkError: string }
export type Phase = 'closed' | 'downloading' | 'ready' | 'backup' | 'installing' | 'restarting' | 'done' | 'error';
export interface UpdateState { info: UpdateInfo; phase: Phase; pct: number; error: string; rollback: boolean; moved: boolean }

const none: UpdateInfo = { available: false, current: '', latest: '', changes: [], title: '', staged: false, backups: [], checkError: '' };
let st: UpdateState = { info: none, phase: 'closed', pct: 0, error: '', rollback: false, moved: false };
const subs = new Set<(s: UpdateState) => void>();
const set = (p: Partial<UpdateState>) => { st = { ...st, ...p }; subs.forEach((f) => f(st)); };
const wait = (ms: number) => new Promise((r) => setTimeout(r, ms));

export function subscribeUpdate(f: (s: UpdateState) => void) { subs.add(f); f(st); return () => { subs.delete(f); }; }
export const updateBusy = () => ['downloading', 'backup', 'installing', 'restarting', 'done'].includes(st.phase);
export const shortVer = (v?: string) => String(v || '').replace(/^v2-universal-/, '');
export const closeUpdate = () => set({ phase: 'closed', error: '' });

window.addEventListener('beforeunload', (e) => {
  if (['downloading', 'backup', 'installing', 'restarting'].includes(st.phase)) { e.preventDefault(); e.returnValue = ''; }
});

function readInfo(d: any): UpdateInfo {
  const up = d.updater || {};
  const changes: Change[] = Array.isArray(d.changes) && d.changes.length ? d.changes : d.notes ? [{ kind: 'Melhorado', text: d.notes }] : [];
  return {
    available: Boolean(d.available && d.latest && d.latest !== d.current), current: d.current || '', latest: d.latest || '',
    changes, title: d.notes || '', staged: Boolean(up.staged?.verified && up.staged.version === d.latest),
    backups: Array.isArray(up.backups) ? up.backups : [], checkError: d.check_error || '',
  };
}

export async function checkUpdate(force = false) {
  try {
    set({ info: readInfo(await api(`/api/update${force ? '?refresh=1' : ''}`, { timeoutMs: 18000 })) });
  } catch (e: any) { if (force) set({ info: { ...st.info, checkError: e.message } }); }
}

const fail = (error: string) => set({ phase: 'error', error });

async function follow(okState: string, onStep: (up: any) => void, limitSec: number) {
  let misses = 0;
  for (let i = 0; i < limitSec; i++) {
    await wait(1000);
    const d = await api('/api/update', { timeoutMs: 6000 }).catch(() => null);
    if (!d) {
      if (okState === 'done' && ++misses > 3) return; // já está reiniciando
      continue;
    }
    misses = 0;
    const up = d.updater || {};
    onStep(up);
    if (up.state === okState) { set({ info: readInfo(d) }); return; }
    if (up.state === 'error' || up.state === 'rolled_back') throw new Error(up.message);
  }
  throw new Error('Demorou mais que o normal. Confira a internet e tente de novo.');
}

export async function startDownload() {
  if (!(await ensureAuth())) return;
  set({ phase: 'downloading', pct: 0, error: '', rollback: false });
  try {
    const r = await postJSON('/api/update', { action: 'download' }, 25000);
    if (r.ok === false) throw new Error(r.error);
    await follow('downloaded', (up) => up.progress_percent != null && set({ pct: Math.max(st.pct, Math.min(100, Number(up.progress_percent))) }), 20 * 60);
    set({ phase: 'ready', pct: 100 });
  } catch (e: any) { fail(e.message); }
}

/** Espera o hotspot desligar, voltar e responder de novo. */
async function waitBack(target: string) {
  set({ phase: 'restarting' });
  let wentDown = false;
  let upSince = 0;
  for (const t0 = Date.now(); Date.now() - t0 < 7 * 60 * 1000;) {
    await wait(2000);
    const d = await api('/api/dashboard', { timeoutMs: 5000 }).catch(() => null);
    if (!d?.version) {
      wentDown = true; upSince = 0;
      const m = await findMoved();
      if (m && (!target || m.version === target)) { set({ phase: 'done', moved: true }); return; }
      continue;
    }
    const fresh = Number(d.uptime_sec ?? 9999) < 600;
    if (target && d.version === target && (wentDown || fresh)) { set({ phase: 'done' }); return; }
    if (!wentDown) continue;
    if (!target) { set({ phase: 'done' }); return; }
    upSince ||= Date.now();
    if (Date.now() - upSince > 30000) throw new Error('O hotspot voltou com a versão anterior. Ele continua funcionando, mas a atualização não foi aplicada.');
  }
  throw new Error('O hotspot ainda não respondeu. Não tire da tomada agora. Espere mais alguns minutos e recarregue esta página.');
}

export async function install() {
  if (!(await ensureAuth())) return;
  const target = st.info.latest;
  set({ phase: 'backup', error: '', rollback: false });
  try {
    const r = await postJSON('/api/update', { action: 'install-staged', version: target }, 20000);
    if (r.ok === false) throw new Error(r.error);
    await follow('done', (up) => up.state === 'installing' && Number(up.progress_percent) >= 40 && set({ phase: 'installing' }), 5 * 60);
    await waitBack(target);
  } catch (e: any) { fail(e.message); }
}

export async function rollbackTo(backup: string) {
  if (!(await ensureAuth())) return;
  set({ phase: 'installing', error: '', rollback: true });
  try {
    const r = await postJSON('/api/update', { action: 'rollback', backup }, 30000);
    if (r.ok === false) throw new Error(r.error);
    await waitBack('');
  } catch (e: any) { fail(e.message); }
}
