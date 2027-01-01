// Formatos de localização do APRS. Os valores de geo-vectors.json vieram das bibliotecas de
// referência openlocationcode (Google) e pyproj (UTM); o Grid Square, de conta exata com frações.
import assert from 'node:assert/strict';
import { createRequire } from 'node:module';
import { readFileSync } from 'node:fs';
import { join, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';
const root = join(dirname(fileURLToPath(import.meta.url)), '..');
const ts = createRequire(join(root, 'web-ui/package.json'))('typescript');
const js = ts.transpileModule(readFileSync(join(root, 'web-ui/src/geo.ts'), 'utf8'), { compilerOptions: { module: 'ESNext', target: 'ES2022' } }).outputText;
const { formatGeo, parseGeo } = await import(`data:text/javascript;base64,${Buffer.from(js).toString('base64')}`);
const { points, short } = JSON.parse(readFileSync(join(root, 'ci/geo-vectors.json'), 'utf8'));
const near = (r, lat, lon, tol, what) => { assert.ok(!r.error, `${what}: ${r.error}`); assert.ok(Math.abs(r.lat - lat) <= tol && Math.abs(r.lon - lon) * Math.cos(lat * Math.PI / 180) <= tol, `${what}: ${JSON.stringify(r)} x ${lat}, ${lon}`); };

for (const [lat, lon, plus, utm, grid] of points) {
  assert.equal(formatGeo('plus', lat, lon), plus);
  assert.equal(formatGeo('grid', lat, lon).toUpperCase(), grid.toUpperCase());
  const [z, e, n] = formatGeo('utm', lat, lon).split(' '); const [z2, e2, n2] = utm.split(' ');
  assert.ok(z === z2 && Math.abs(e - e2) <= 1 && Math.abs(n - n2) <= 1, `${formatGeo('utm', lat, lon)} x ${utm}`);
  for (const [k, tol] of [['plus', 0.0001], ['utm', 0.00002], ['grid', 0.005], ['dms', 0.00003], ['dmm', 0.00002], ['dd', 0.00001]]) near(parseGeo(k, formatGeo(k, lat, lon), null), lat, lon, tol, `${k} ${lat} ${lon}`);
}
for (const [code, rlat, rlon, lat, lon] of short) near(parseGeo('plus', `${code} Santa Isabel, SP`, { lat: rlat, lon: rlon }), lat, lon, 0.00001, code);

const SP = [-23.5505, -46.6333];
for (const [k, s] of [
  ['dd', '23.5505° S, 46.6333° W'], ['dd', '23,5505 S 46,6333 O'], ['dd', 'S23.5505 W46.6333'], ['dd', '46.6333W 23.5505S'], ['dd', '-23.5505, -46.6333'], ['dd', '-23.5505,-46.6333'], ['dd', '-23,5505, -46,6333'],
  ['dms', `23°33'01.8"S 46°37'59.9"W`], ['dms', '23 33 1,8 S 46 37 59,9 O'], ['dms', 's 23° 33′ 1.8″ w 46° 37′ 59.9″'],
  ['dmm', `23° 33.030' S, 46° 37.998' W`], ['dmm', '23 33,030 S; 46 37,998 W'],
]) near(parseGeo(k, s, null), ...SP, 0.00003, s);
const [zone, e, n] = formatGeo('utm', ...SP).split(' ');
for (const s of [`${zone} ${e} ${n}`, `23S ${e} ${n}`, `23 k ${e}mE ${n}mN`, `${zone} ${e} E ${n} N`, `${zone} E ${e} N ${n}`, `${zone} ${e}, ${n}`, `${zone} ${e}.0 ${n}.0`, `${zone} ${e.replace(/(\d{3})$/, '.$1')} ${n.replace(/(\d)(\d{3})(\d{3})$/, '$1.$2.$3')}`]) near(parseGeo('utm', s, null), ...SP, 0.00002, s);
near(parseGeo('grid', 'gg66', null), -23.5, -47, 0.000001, 'gg66');

for (const [k, s] of [
  ['dd', '23.5505 46.6333'], ['dd', '23.5505 S'], ['dd', '23.5505 S 46.6333 S'], ['dd', '95 S 46 W'], ['dd', '-23.5 N 46 W'], ['dd', 'Santa Isabel'],
  ['dms', `23°61'01"S 46°37'59"W`], ['dms', '23.5505 S 46.6333 W'], ['dmm', '23.5 33 S 46 37 W'],
  ['utm', '23K 333287 7'], ['utm', '61K 333287 7394587'], ['utm', '23T 333287 7394587'], ['grid', 'GG6'], ['grid', 'ZZ66'], ['plus', 'M9X8+RC Santa Isabel'], ['plus', '588MC9X8'], ['plus', 'X2222222+22'],
]) assert.ok(parseGeo(k, s, null).error, `devia recusar: ${k} ${s} ${JSON.stringify(parseGeo(k, s, null))}`);
console.log(`PASS: ${points.length} pontos nos 6 formatos e ${short.length} Plus Codes curtos`);
