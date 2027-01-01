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
