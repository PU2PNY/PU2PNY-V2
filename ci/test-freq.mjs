// Frequência digitada de qualquer jeito na página Protocolos.
import assert from 'node:assert/strict';
import { createRequire } from 'node:module';
import { readFileSync } from 'node:fs';
import { join, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';
const root = join(dirname(fileURLToPath(import.meta.url)), '..');
const ts = createRequire(join(root, 'web-ui/package.json'))('typescript');
const js = ts.transpileModule(readFileSync(join(root, 'web-ui/src/freq.ts'), 'utf8'), { compilerOptions: { module: 'ESNext', target: 'ES2022' } }).outputText;
const { cleanMHz, satellite, suggestions, officialChannel } = await import(`data:text/javascript;base64,${Buffer.from(js).toString('base64')}`);
const cases = {
  '146.000': ['146', '146.', '146,', ' 146 ', '146.0', '146000', '146000000', '146.000.000', '146 MHz', '146,000,000'],
  '146.250': ['146,25', '146.25', '146.250', '14625', '146250', '146250000', '146.250.000', '146,250.000', '146 250', '146.25MHz', '146250 kHz', '146250.000', '146250000 Hz'],
  '146.200': ['146,2', '1462'], '146.0125': ['146.0125', '146,012500', '1460125', '146012500'], '146.050': ['146.05'],
  '438.800': ['438.8', '4388', '438800', '438.800000'], '439.125': ['439,125', '439125'], '433.5625': ['433,5625'],
  '1297.000': ['1297', '1297.', '1297000'], '50.125': ['50,125', '50125'], '145.123456': ['145.1234567'],
  '': ['', '—', 'abc', '.5', '0', '146a25', '-146', '1500.5'],
};
for (const [want, list] of Object.entries(cases)) for (const s of list) { assert.equal(cleanMHz(s), want, `digitado: "${s}"`); assert.equal(cleanMHz(want), want); }
for (const f of ['435.200', '435', '438', '145,9', '145.800', '146']) assert(satellite(f), f);
for (const f of ['434.999', '438.001', '145.799', '146.001', '439.125', '', 'abc']) assert(!satellite(f), f);
assert(!satellite('435.000', -100) && satellite('438.000', -100));
for (const f of ['435.2', '145.9']) for (const d of [true, false]) for (const [rx, tx] of suggestions(f, d)) {
  assert(!satellite(rx) && !satellite(tx) && cleanMHz(rx) === rx && cleanMHz(tx) === tx, `${rx} ${tx}`);
  assert.equal(rx !== tx, d);
}
// Anatel, Ato 926/2024, tabelas LII e LIII
assert.deepEqual(suggestions('435.2', false).map((x) => x[0]), ['433.065', '433.080', '433.095', '433.110', '433.125', '433.140']);
const v = suggestions('145.9', false).map((x) => x[0]);
assert(v.length === 13 && v[0] === '145.015' && v[12] === '145.195', String(v));
for (const f of ['433.125', '145.150', '145,015']) assert(officialChannel(f, f, false), f);
for (const f of ['438.800', '439.125', '433.130', '435.200', '145.200']) assert(!officialChannel(f, f, false), f);
for (const [r, t] of [['434.025', '439.025'], ['434.975', '439.975'], ['144.890', '145.490'], ['146.370', '146.970'], ['147.600', '147.000'], ['147.990', '147.390']]) assert(officialChannel(r, t, true), r);
assert(!officialChannel('434.000', '439.000', true) && !officialChannel('434.125', '434.125', true));
for (const f of ['435.2', '145.9']) for (const d of [true, false]) for (const [rx, tx] of suggestions(f, d)) assert(officialChannel(rx, tx, d), rx);
console.log(`PASS: ${Object.values(cases).flat().length} formas de digitar a frequência`);
