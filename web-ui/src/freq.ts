// Entende a frequência do jeito que a pessoa digitar: 146. / 146,25 / 146250 / 146.250.000 / 146.25 MHz.
const BANDS = [[28, 29.7], [50, 54], [144, 148], [219, 225], [420, 450], [902, 928], [1240, 1300]];

/** Sempre com 3 casas ou mais, sem zeros sobrando: 146.000, 146.250, 146.0125. Vazio se não der para entender. */
export function cleanMHz(text: string): string {
  const s = text.trim().replace(/\s*[mk]?hz$/i, '').trim();
  const parts = s.split(/[.,\s]+/);
  if (!/^\d[\d.,\s]*$/.test(s)) return '';
  let whole = parts[0];
  let rest = parts.slice(1).join('');
  if (whole.length > 4 || (whole.length === 4 && !rest && !(Number(whole) >= 1240 && Number(whole) <= 1300))) {
    // tudo junto, sem ponto: o ponto entra onde a frequência cai em uma faixa de radioamador
    const all = whole + rest;
    const cut = [3, 4, 2].find((n) => { const v = Number(`${all.slice(0, n)}.${all.slice(n)}`); return BANDS.some(([a, b]) => v >= a && v <= b); }) || 3;
    whole = all.slice(0, cut); rest = all.slice(cut);
  }
  const mhz = Number(`${whole}.${rest.slice(0, 6) || '0'}`);
  if (!(mhz >= 1 && mhz <= 1300)) return '';
  return mhz.toFixed(6).replace(/0{1,3}$/, '');
}

/** Faixas de satélite que o programa das placas MMDVM_HS recusa (o rádio não liga). O ajuste fino, em Hz, entra na conta. */
export function satellite(mhz: string, offset = 0): boolean {
  const hz = Math.round(Number(cleanMHz(mhz)) * 1e6) + offset;
  return (hz >= 145800000 && hz <= 146000000) || (hz >= 435000000 && hz <= 438000000);
}

// Canais da Anatel, Ato 926/2024: item 10 (IVG, o hotspot simplex) e item 9 (repetidoras, para o duplex).
// https://informacoes.anatel.gov.br/legislacao/atos-de-requisitos-tecnicos-de-gestao-do-espectro/2024/1919-ato-926
const channels = (first: number, step: number, n: number, shift = 0) => Array.from({ length: n }, (_, i) => {
  const khz = first + step * i;
  return [cleanMHz((khz / 1000).toFixed(6)), cleanMHz(((khz + shift) / 1000).toFixed(6))] as [string, string];
});
const HOTSPOT = { vhf: channels(145015, 15, 13), uhf: channels(433065, 15, 6) };
const REPEATER = { vhf: [...channels(144610, 20, 15, 600), ...channels(146010, 20, 19, 600), ...channels(147600, 30, 14, -600)], uhf: channels(434025, 25, 39, 5000) };
const bandOf = (mhz: string) => (Number(cleanMHz(mhz)) > 0 && Number(cleanMHz(mhz)) < 200 ? 'vhf' : 'uhf');

/** Canais para oferecer: todos os de hotspot, ou alguns de repetidora. RX e TX. */
export function suggestions(mhz: string, duplex: boolean): [string, string][] {
  const band = bandOf(mhz);
  return duplex ? REPEATER[band].filter((_, i) => i % 5 === 4).slice(0, 5) : HOTSPOT[band];
}

/** A frequência é um canal da Anatel para este uso? */
export function officialChannel(rx: string, tx: string, duplex: boolean): boolean {
  const same = (a: string, b: string) => Math.abs(Number(cleanMHz(a)) - Number(b)) < 0.0000015;
  return (duplex ? REPEATER : HOTSPOT)[bandOf(rx)].some(([r, t]) => same(rx, r) && same(tx, t));
}
