// Sons do painel, feitos na hora pelo navegador: nada para baixar na Pi Zero.
// O navegador só libera som depois do primeiro toque ou tecla na página.
export type SoundKind = 'call' | 'msg' | 'group';
const KEY: Record<SoundKind, string> = { call: 'pu2pny-som-chamada', msg: 'pu2pny-som-mensagem', group: 'pu2pny-som-grupo' };
export const SOUND_EVENT = 'pny-sound';

export const soundOn = (k: SoundKind) => (localStorage.getItem(KEY[k]) ?? (k === 'group' ? localStorage.getItem(KEY.msg) : null)) !== 'off';
export function setSound(k: SoundKind, on: boolean) {
  localStorage.setItem(KEY[k], on ? 'on' : 'off');
  window.dispatchEvent(new Event(SOUND_EVENT));
  if (on) play(k === 'call' ? 'start' : k);
}

let ctx: AudioContext | null = null;
function audio() {
  const C = window.AudioContext || (window as any).webkitAudioContext;
  if (!ctx && C) ctx = new C();
  if (ctx?.state === 'suspended') ctx.resume().catch(() => {});
  return ctx;
}
['pointerdown', 'keydown'].forEach((e) => window.addEventListener(e, () => { try { audio(); } catch {} }, { passive: true }));

// [frequência, início em segundos, duração]
const TUNES: Record<string, [number, number, number][]> = {
  ring: [[660, 0, 0.18], [880, 0.2, 0.18], [660, 0.4, 0.18], [880, 0.6, 0.3]],
  start: [[523, 0, 0.12], [659, 0.12, 0.12], [784, 0.24, 0.12], [1047, 0.36, 0.3]],
  end: [[659, 0, 0.14], [523, 0.15, 0.14], [392, 0.3, 0.32]],
  msg: [[988, 0, 0.09], [1319, 0.1, 0.2]],
  group: [[784, 0, 0.09], [988, 0.1, 0.09], [1319, 0.2, 0.2]],
};

export function play(name: 'ring' | 'start' | 'end' | 'msg' | 'group') {
  if (!soundOn(name === 'msg' || name === 'group' ? name : 'call')) return;
  try {
    const a = audio();
    if (!a || a.state !== 'running') { if (a && name !== 'ring') a.resume().then(() => tune(a, name)).catch(() => {}); return; }
    tune(a, name);
  } catch {}
}

function tune(a: AudioContext, name: string) {
  for (const [hz, at, dur] of TUNES[name]) {
    const o = a.createOscillator();
    const g = a.createGain();
    const t = a.currentTime + at;
    o.type = 'triangle';
    o.frequency.value = hz;
    g.gain.setValueAtTime(0, t);
    g.gain.linearRampToValueAtTime(0.22, t + 0.015);
    g.gain.exponentialRampToValueAtTime(0.001, t + dur);
    o.connect(g).connect(a.destination);
    o.start(t);
    o.stop(t + dur + 0.02);
  }
}
