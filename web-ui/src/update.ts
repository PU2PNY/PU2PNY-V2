import { api, postJSON } from './api';
import { findMoved, openMoved } from './moved';

export interface Change { kind: string; text: string; en?: string; es?: string }
export interface Release { revision: string; changes: Change[] }
export interface UpdateInfo { currentRev: string; latestRev: string; available: boolean; current: string; latest: string; changes: Change[]; missed: Release[]; title: string; staged: boolean; backups: string[]; checkError: string }
export type Phase = 'closed' | 'checking' | 'none' | 'found' | 'offline' | 'downloading' | 'ready' | 'backup' | 'installing' | 'restarting' | 'done' | 'error' | 'setup';
export type Kind = 'update' | 'rollback' | 'reboot';
export interface UpdateState { info: UpdateInfo; phase: Phase; pct: number; error: string; kind: Kind; moved: boolean }

const none: UpdateInfo = { currentRev: '', latestRev: '', available: false, current: '', latest: '', changes: [], missed: [], title: '', staged: false, backups: [], checkError: '' };
let st: UpdateState = { info: none, phase: 'closed', pct: 0, error: '', kind: 'update', moved: false };
const subs = new Set<(s: UpdateState) => void>();
const set = (p: Partial<UpdateState>) => { st = { ...st, ...p }; subs.forEach((f) => f(st)); };
const wait = (ms: number) => new Promise((r) => setTimeout(r, ms));

export function subscribeUpdate(f: (s: UpdateState) => void) { subs.add(f); f(st); return () => { subs.delete(f); }; }
export const updateBusy = () => ['downloading', 'backup', 'installing', 'restarting', 'done'].includes(st.phase);
export const shortVer = (v?: string) => String(v || '').replace(/^v2-universal-/, '');
/** R21 (5a0fb25) quando a versão tem número; senão, só o código. */
export const fullVer = (rev: string, v?: string) => (rev ? `${rev} (${shortVer(v)})` : shortVer(v));
export const closeUpdate = () => set({ phase: 'closed', error: '' });

window.addEventListener('beforeunload', (e) => {
  if (['downloading', 'backup', 'installing', 'restarting'].includes(st.phase)) { e.preventDefault(); e.returnValue = ''; }
});

function readInfo(d: any): UpdateInfo {
  const up = d.updater || {};
  const changes: Change[] = Array.isArray(d.changes) && d.changes.length ? d.changes : d.notes ? [{ kind: 'Melhorado', text: d.notes }] : [];
  return {
    currentRev: d.current_revision || '', latestRev: d.latest_revision || '',
    available: Boolean(d.available && d.latest && d.latest !== d.current), current: d.current || '', latest: d.latest || '',
    changes, missed: Array.isArray(d.missed) ? d.missed : [], title: d.notes || '', staged: Boolean(up.staged?.verified && up.staged.version === d.latest),
    backups: Array.isArray(up.backups) ? up.backups : [], checkError: d.check_error || '',
  };
}

export async function checkUpdate(force = false) {
  try {
    set({ info: readInfo(await api(`/api/update${force ? '?refresh=1' : ''}`, { timeoutMs: 18000 })) });
  } catch (e: any) { if (force) set({ info: { ...st.info, checkError: e.message } }); }
}

/** Botão "Verificar agora": mostra a janela enquanto procura e depois o resultado. */
export async function searchUpdate() {
  if (st.phase !== 'closed') return;
  set({ phase: 'checking', error: '', kind: 'update' });
  await Promise.all([checkUpdate(true), wait(1200)]);
  if ((st.phase as Phase) !== 'checking') return;
  set({ phase: st.info.checkError ? 'offline' : st.info.available ? 'found' : 'none' });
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
  set({ phase: 'downloading', pct: 0, error: '', kind: 'update' });
  try {
    const r = await postJSON('/api/update', { action: 'download' }, 25000);
    if (r.ok === false) throw new Error(r.error);
    await follow('downloaded', (up) => up.progress_percent != null && set({ pct: Math.max(st.pct, Math.min(100, Number(up.progress_percent))) }), 20 * 60);
    set({ phase: 'ready', pct: 100 });
  } catch (e: any) { fail(e.message); }
}

let runId = '';
export const rememberRun = (v?: string) => { if (v && st.phase === 'closed') runId = v; };

/** Espera o hotspot reiniciar de verdade (o run_id muda) e fecha a janela sozinha. */
async function waitBack(target = '') {
  const before = runId;
  set({ phase: 'restarting' });
  let wentDown = false;
  for (const t0 = Date.now(); Date.now() - t0 < 7 * 60 * 1000;) {
    await wait(1000);
    const d = await api('/api/dashboard', { timeoutMs: 2500 }).catch(() => null);
    if (!d?.version) {
      wentDown = true;
      const m = await findMoved();
      if (m && m.run !== before) return finish(true);
      continue;
    }
    if (before ? d.run_id === before : !wentDown) continue;
    if (target && d.version !== target) throw new Error('O hotspot voltou com a versão anterior. Ele continua funcionando, mas a atualização não foi aplicada.');
    return finish(false);
  }
  throw new Error('O hotspot ainda não respondeu. Não tire da tomada agora. Espere mais alguns minutos e recarregue esta página.');
}

async function finish(moved: boolean) {
  const reload = st.kind !== 'reboot';
  set({ phase: 'done', moved });
  await wait(2000);
  if (moved) openMoved();
  else if (reload) location.replace(`${location.pathname}?v=${Date.now()}`);
  else closeUpdate();
}

/** Aviso do hotspot para todas as telas abertas: vai reiniciar agora. */
export function onRestart(reason: string, run?: string) {
  if (!reason || ['backup', 'installing', 'restarting', 'done', 'setup'].includes(st.phase)) return;
  if (reason === 'setup') { set({ phase: 'setup' }); return; }
  if (run) runId = run;
  set({ kind: reason as Kind, error: '', moved: false });
  waitBack().catch((e) => fail(e.message));
}

export async function reboot() {
  try {
    const r = await postJSON('/api/system', { action: 'reboot' }, 15000);
    if (r.ok === false) throw new Error(r.error);
  } catch (e: any) { set({ kind: 'reboot' }); fail(e.message); }
}

export async function install() {
  const target = st.info.latest;
  set({ phase: 'backup', error: '', kind: 'update' });
  try {
    const r = await postJSON('/api/update', { action: 'install-staged', version: target }, 20000);
    if (r.ok === false) throw new Error(r.error);
    await follow('done', (up) => up.state === 'installing' && Number(up.progress_percent) >= 40 && set({ phase: 'installing' }), 5 * 60);
    await waitBack(target);
  } catch (e: any) { fail(e.message); }
}

export async function rollbackTo(backup: string) {
  set({ phase: 'installing', error: '', kind: 'rollback' });
  try {
    const r = await postJSON('/api/update', { action: 'rollback', backup }, 30000);
    if (r.ok === false) throw new Error(r.error);
    await waitBack();
  } catch (e: any) { fail(e.message); }
}
