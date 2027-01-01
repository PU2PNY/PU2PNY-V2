// Localização em 6 formatos. O hotspot guarda sempre latitude e longitude em graus decimais;
// aqui só se converte o que a pessoa digita e o que aparece na tela.

export type GeoFormat = 'plus' | 'utm' | 'grid' | 'dms' | 'dmm' | 'dd';
export interface GeoPoint { lat: number; lon: number; note?: string }
export type GeoResult = GeoPoint | { error: string };

export const GEO_FORMATS: [GeoFormat, string][] = [
  ['plus', 'Plus Code (Google)'],
  ['utm', 'UTM (WGS 84)'],
  ['grid', 'Grid Square (Maidenhead)'],
  ['dms', 'Graus, minutos e segundos (DMS)'],
  ['dmm', 'Graus e minutos decimais (DMM)'],
  ['dd', 'Graus decimais com letra (DD)'],
];

const inRange = (lat: number, lon: number) => Number.isFinite(lat) && Number.isFinite(lon) && Math.abs(lat) <= 90 && Math.abs(lon) <= 180;

// ---------- Plus Code ----------
const OLC = '23456789CFGHJMPQRVWX';

function plusEncode(lat: number, lon: number): string {
  // inteiros, para o arredondamento não cair no quadrado vizinho
  let a = Math.min(Math.floor((Math.round((lat + 90) * 1e6) * 8000) / 1e6), 180 * 8000 - 1);
  let o = Math.floor((Math.round((lon + 180) * 1e6) * 8000) / 1e6) % (360 * 8000);
  let out = '';
  for (let i = 0; i < 5; i++) {
    out = OLC[a % 20] + OLC[o % 20] + out;
    a = Math.floor(a / 20); o = Math.floor(o / 20);
  }
  return `${out.slice(0, 8)}+${out.slice(8)}`;
}

function plusDecode(code: string): GeoPoint | null {
  const d = [...code.replace('+', '')].map((c) => OLC.indexOf(c));
  if (d[0] > 8 || d[1] > 17) return null;
  let lat = -90; let lon = -180; let h = 400; let w = 400;
  for (let i = 0; i < d.length && i < 10; i += 2) {
    h /= 20; w /= 20;
    lat += d[i] * h; lon += d[i + 1] * w;
  }
  for (let i = 10; i < d.length; i++) {
    h /= 5; w /= 4;
    lat += Math.floor(d[i] / 4) * h; lon += (d[i] % 4) * w;
  }
  return { lat: lat + h / 2, lon: lon + w / 2 };
}

function parsePlus(text: string, near: GeoPoint | null): GeoResult | null {
  // O Google Maps copia o código curto seguido da cidade: "F924+XM Santa Isabel, SP"
  const m = /^([2-9CFGHJMPQRVWX]{2,8})\+([2-9CFGHJMPQRVWX]{0,7})(?:[\s,].*)?$/.exec(text);
  if (!m || m[1].length % 2 || m[2].length === 1) return null;
  const miss = 8 - m[1].length;
  if (!miss) return plusDecode(`${m[1]}+${m[2]}`);
  if (m[2].length < 2) return null;
  if (!near) return { error: 'Este Plus Code é curto. Use o código completo, com 8 símbolos antes do +. Ele aparece no site plus.codes.' };
  const p = plusDecode(plusEncode(near.lat, near.lon).slice(0, miss) + `${m[1]}+${m[2]}`);
  if (!p) return null;
  const step = 20 ** (2 - miss / 2);
  if (p.lat - near.lat > step / 2 && p.lat - step > -90) p.lat -= step;
  else if (near.lat - p.lat > step / 2 && p.lat + step < 90) p.lat += step;
  if (p.lon - near.lon > step / 2) p.lon -= step;
  else if (near.lon - p.lon > step / 2) p.lon += step;
  return { ...p, note: 'Código curto: foi usado o ponto mais próximo da localização anterior. Confira no mapa.' };
}

// ---------- UTM (WGS 84), séries de Krüger ----------
const BANDS = 'CDEFGHJKLMNPQRSTUVWX';
const F = 1 / 298.257223563;
const N1 = F / (2 - F);
const R = (6378137 / (1 + N1)) * (1 + N1 ** 2 / 4 + N1 ** 4 / 64);
const K0 = 0.9996;
const ALPHA = [N1 / 2 - (2 * N1 ** 2) / 3 + (5 * N1 ** 3) / 16, (13 * N1 ** 2) / 48 - (3 * N1 ** 3) / 5, (61 * N1 ** 3) / 240];
const BETA = [N1 / 2 - (2 * N1 ** 2) / 3 + (37 * N1 ** 3) / 96, N1 ** 2 / 48 + N1 ** 3 / 15, (17 * N1 ** 3) / 480];
const DELTA = [2 * N1 - (2 * N1 ** 2) / 3 - 2 * N1 ** 3, (7 * N1 ** 2) / 3 - (8 * N1 ** 3) / 5, (56 * N1 ** 3) / 15];
const RAD = Math.PI / 180;
const bandOf = (lat: number) => BANDS[Math.min(Math.floor((lat + 80) / 8), 19)];

function utmFormat(lat: number, lon: number): string {
  if (lat < -80 || lat > 84) return '';
  let zone = Math.min(Math.floor((lon + 180) / 6) + 1, 60);
  if (lat >= 56 && lat < 64 && lon >= 3 && lon < 12) zone = 32;
  if (lat >= 72 && lon >= 0 && lon < 42) zone = lon < 9 ? 31 : lon < 21 ? 33 : lon < 33 ? 35 : 37;
  const phi = lat * RAD;
  const lam = (lon - (zone * 6 - 183)) * RAD;
  const c = (2 * Math.sqrt(N1)) / (1 + N1);
  const t = Math.sinh(Math.atanh(Math.sin(phi)) - c * Math.atanh(c * Math.sin(phi)));
  const xi = Math.atan2(t, Math.cos(lam));
  const eta = Math.atanh(Math.sin(lam) / Math.sqrt(1 + t * t));
  let x = eta; let y = xi;
  ALPHA.forEach((a, i) => { const j = 2 * (i + 1); x += a * Math.cos(j * xi) * Math.sinh(j * eta); y += a * Math.sin(j * xi) * Math.cosh(j * eta); });
  return `${zone}${bandOf(lat)} ${Math.round(500000 + K0 * R * x)} ${Math.round((lat < 0 ? 1e7 : 0) + K0 * R * y)}`;
}

function parseUtm(text: string): GeoResult | null {
  const m = /^(\d{1,2})\s*([C-HJ-NP-X])[\s,;]+(?:E\s*[:=]?\s*)?([\d.,]+)\s*(?:M?\s*E|M)?[\s,;]+(?:N\s*[:=]?\s*)?([\d.,]+)\s*(?:M?\s*[NS]|M)?$/.exec(text);
  if (!m) return null;
  // "7.394.587" e "333.287,5" usam ponto de milhar
  const num = (s: string) => Number((/^\d{1,3}(\.\d{3})+(,\d+)?$/.test(s) ? s.replace(/\./g, '') : s).replace(/,+$/, '').replace(',', '.'));
  const zone = Number(m[1]); const east = num(m[3]); const north = num(m[4]);
  if (zone < 1 || zone > 60 || !(east >= 100000 && east <= 900000) || !(north >= 0 && north <= 1e7)) return null;
  const solve = (south: boolean): GeoPoint => {
    const xi = (north - (south ? 1e7 : 0)) / (K0 * R);
    const eta = (east - 500000) / (K0 * R);
    let x = eta; let y = xi;
    BETA.forEach((b, i) => { const j = 2 * (i + 1); x -= b * Math.cos(j * xi) * Math.sinh(j * eta); y -= b * Math.sin(j * xi) * Math.cosh(j * eta); });
    const chi = Math.asin(Math.sin(y) / Math.cosh(x));
    let phi = chi;
    DELTA.forEach((d, i) => { phi += d * Math.sin(2 * (i + 1) * chi); });
    return { lat: phi / RAD, lon: zone * 6 - 183 + Math.atan2(Math.sinh(x), Math.cos(y)) / RAD };
  };
  // A letra é a faixa de latitude. Muita gente escreve S de Sul: só vale quando a faixa não confere.
  const p = solve(m[2] < 'N');
  const low = BANDS.indexOf(m[2]) * 8 - 80;
  if (p.lat >= low - 0.1 && p.lat <= low + (m[2] === 'X' ? 12 : 8) + 0.1) return p;
  if (m[2] !== 'S') return null;
  const s = solve(true);
  return s.lat >= -80 && s.lat <= 0 ? s : null;
}

// ---------- Grid Square ----------
function gridFormat(lat: number, lon: number): string {
  const A = Math.min(lat + 90, 179.999999); const O = Math.min(lon + 180, 359.999999);
  const up = (n: number) => String.fromCharCode(65 + n);
  // meio milésimo de segundo de folga contra erro de arredondamento na divisa dos quadrados
  const a = Math.floor(A * 240 + 1e-7); const o = Math.floor(O * 120 + 1e-7);
  const part = (v: number) => [Math.floor(v / 2400), Math.floor(v / 240) % 10, Math.floor(v / 10) % 24, v % 10];
  const [a1, a2, a3, a4] = part(a); const [o1, o2, o3, o4] = part(o);
  return `${up(o1)}${up(a1)}${o2}${a2}${up(o3).toLowerCase()}${up(a3).toLowerCase()}${o4}${a4}`;
}

function parseGrid(text: string): GeoResult | null {
  const g = text.replace(/\s+/g, '');
  if (!/^[A-R]{2}\d{2}([A-X]{2}(\d{2})?)?$/.test(g)) return null;
  const size = [10, 1, 1 / 24, 1 / 240];
  let lat = -90; let lon = -180; let s = 0;
  for (let i = 0; i < g.length; i += 2) {
    const v = (c: string) => (/\d/.test(c) ? Number(c) : c.charCodeAt(0) - 65);
    s = size[i / 2];
    lon += v(g[i]) * s * 2; lat += v(g[i + 1]) * s;
  }
  const km = g.length === 4 ? 200 : 9;
  return { lat: lat + s / 2, lon: lon + s, ...(g.length < 8 ? { note: `O ponto fica no centro do quadrado, que tem cerca de ${km} km de largura.` } : {}) };
}

// ---------- Graus ----------
function angle(v: number, letters: string, kind: 'dms' | 'dmm' | 'dd'): string {
  const l = letters[v < 0 ? 1 : 0];
  const a = Math.abs(v);
  const two = (n: number, d = 0) => n.toFixed(d).padStart(d ? d + 3 : 2, '0');
  if (kind === 'dd') return `${a.toFixed(5)}° ${l}`;
  if (kind === 'dmm') { const x = Math.round(a * 60000); return `${Math.floor(x / 60000)}° ${two((x % 60000) / 1000, 3)}' ${l}`; }
  const x = Math.round(a * 36000);
  return `${Math.floor(x / 36000)}° ${two(Math.floor(x / 600) % 60)}' ${two((x % 600) / 10, 1)}" ${l}`;
}

function parseAngles(text: string, parts: number): GeoResult | null {
  // vírgula decimal (23,5505) ou vírgula entre os dois valores (23.5505, 46.6333)
  const s = text.replace(/[−–]/g, '-').replace(/,/g, (_, i: number) => (!text.includes('.') && /\d/.test(text[i - 1] || '') && /\d/.test(text[i + 1] || '') ? '.' : ' '));
  if (/[^\d.\-NSEWLO\s°º˚'’′"”“″;:]/.test(s)) return null;
  const tok = s.match(/-?\d+(?:\.\d+)?|[NSEWLO]/g) || [];
  const isNum = (x: string) => /\d/.test(x);
  const nums = tok.filter(isNum);
  const letters = tok.filter((x) => !isNum(x)).map((x) => (x === 'O' ? 'W' : x === 'L' ? 'E' : x));
  if (nums.length !== parts * 2) return null;
  const halves = [nums.slice(0, parts), nums.slice(parts)];
  const value = (h: string[]) => {
    if (h.slice(0, -1).some((x) => x.includes('.')) || h.slice(1).some((x) => x[0] === '-' || Number(x) >= 60)) return NaN;
    return h.reduce((sum, x, i) => sum + Math.abs(Number(x)) / 60 ** i, 0);
  };
  const neg = halves.map((h) => h[0][0] === '-');
  const v = halves.map(value);
  let lat: number; let lon: number;
  if (!letters.length) {
    if (!neg[0] && !neg[1]) return { error: 'Faltam as letras: S ou N na latitude, W ou E na longitude.' };
    lat = neg[0] ? -v[0] : v[0]; lon = neg[1] ? -v[1] : v[1];
  } else {
    // cada letra vem antes ou depois do seu número
    const shape = tok.map((x) => (isNum(x) ? 'n' : 'L')).join('');
    const n = 'n'.repeat(parts);
    if (shape !== `${n}L${n}L` && shape !== `L${n}L${n}`) return null;
    const signed = v.map((x, i) => (/[SW]/.test(letters[i]) ? -x : neg[i] ? NaN : x));
    const swap = /[EW]/.test(letters[0]);
    if (swap === /[EW]/.test(letters[1])) return null;
    [lat, lon] = swap ? [signed[1], signed[0]] : signed;
  }
  return { lat, lon };
}

// ---------- uso ----------
export function formatGeo(kind: GeoFormat, lat: number, lon: number): string {
  if (!inRange(lat, lon)) return '';
  if (kind === 'plus') return plusEncode(lat, lon);
  if (kind === 'utm') return utmFormat(lat, lon);
  if (kind === 'grid') return gridFormat(lat, lon);
  return `${angle(lat, 'NS', kind)}, ${angle(lon, 'EW', kind)}`;
}

/** near: localização anterior, usada só para completar um Plus Code curto. */
export function parseGeo(kind: GeoFormat, text: string, near: GeoPoint | null): GeoResult {
  const s = text.trim().toUpperCase();
  const r = kind === 'plus' ? parsePlus(s, near) : kind === 'utm' ? parseUtm(s) : kind === 'grid' ? parseGrid(s) : parseAngles(s, kind === 'dms' ? 3 : kind === 'dmm' ? 2 : 1);
  if (r && 'error' in r) return r;
  if (!r || !inRange(r.lat, r.lon)) return { error: `Localização não reconhecida. Exemplo: ${formatGeo(kind, -23.5505, -46.6333)}` };
  return { ...r, lat: Number(r.lat.toFixed(6)), lon: Number(r.lon.toFixed(6)) };
}
