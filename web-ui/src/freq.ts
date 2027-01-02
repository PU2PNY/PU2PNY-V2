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

// Recomendações dos planos de faixa da IARU, que valem para vários países. São só orientação.
// Região 1: https://www.iaru-r1.org/wp-content/uploads/2026/02/VHF_Handbook_V10_03_final.pdf
// Região 2: https://www.iaru.org/wp-content/uploads/2020/10/IARU-Region-2-Band-plan.pdf
// Região 3: https://iaru-r3.org/wp-content/uploads/2025/01/R3-004-Band-Plans-IARU-Region-3.pdf
// A Região 2 deixa 433,100 a 435 e 145,100 a 145,200 para cada país; parte disso é canal de hotspot no Brasil.
export const BAND_PLANS = 'https://www.iaru.org/on-the-air/band-plans/';
type Pair = [string, string];
const same = (...l: string[]) => l.map((f) => [f, f] as Pair);
interface Region { name: string; simplex: { vhf: Pair[]; uhf: Pair[] }; duplex: { vhf: Pair[]; uhf: Pair[] } }
const REGIONS: Region[] = [
  { name: 'Américas', simplex: { vhf: same('145.030', '145.050', '145.070'), uhf: same('433.065', '433.080', '433.125') },
    duplex: { vhf: [['146.130', '146.730'], ['146.250', '146.850']], uhf: [['434.500', '439.500'], ['434.750', '439.750']] } },
  { name: 'Europa, África e Oriente Médio', simplex: { vhf: same('144.825', '144.8375', '144.850'), uhf: same('433.950', '433.975', '434.025') },
    duplex: { vhf: [['145.050', '145.650'], ['145.150', '145.750']], uhf: [['431.100', '438.700'], ['431.500', '439.100']] } },
  { name: 'Ásia e Oceania', simplex: { vhf: same('145.300', '147.500'), uhf: same('434.500', '438.500') }, duplex: { vhf: [], uhf: [] } },
];
// [RX de, RX até, diferença do TX]
const GOOD = {
  simplex: [[145, 145.2, 0], [433.05, 433.15, 0], [144.8125, 144.8625, 0], [433.95, 434.05, 0]],
  duplex: [[144.6, 144.9, 0.6], [146, 146.39, 0.6], [147.59, 148, -0.6], [434.025, 434.975, 5], [144.975, 145.194, 0.6], [431.05, 431.825, 7.6], [433, 433.375, 1.6]],
};
const bandOf = (mhz: string) => (Number(cleanMHz(mhz)) > 0 && Number(cleanMHz(mhz)) < 200 ? 'vhf' : 'uhf');

/** Frequências para oferecer, por região do mundo, na mesma faixa (VHF ou UHF) que a pessoa usa. */
export function suggestions(mhz: string, duplex: boolean): { name: string; list: Pair[] }[] {
  return REGIONS.map((r) => ({ name: r.name, list: r[duplex ? 'duplex' : 'simplex'][bandOf(mhz)] })).filter((r) => r.list.length);
}

/** Está em um trecho indicado para este uso, em alguma região? */
export function recommended(rx: string, tx: string, duplex: boolean): boolean {
  const a = Number(cleanMHz(rx)), b = Number(cleanMHz(tx)), e = 1e-6;
  return GOOD[duplex ? 'duplex' : 'simplex'].some(([from, to, shift]) => a >= from - e && a <= to + e && Math.abs(b - a - shift) < e)
    || suggestions(rx, duplex).some((r) => r.list.some(([x, y]) => cleanMHz(rx) === cleanMHz(x) && cleanMHz(tx) === cleanMHz(y)));
}
