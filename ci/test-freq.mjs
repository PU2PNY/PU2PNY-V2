// Frequência digitada de qualquer jeito na página Protocolos.
import assert from 'node:assert/strict';
import { createRequire } from 'node:module';
import { readFileSync } from 'node:fs';
import { join, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';
const root = join(dirname(fileURLToPath(import.meta.url)), '..');
const ts = createRequire(join(root, 'web-ui/package.json'))('typescript');
const js = ts.transpileModule(readFileSync(join(root, 'web-ui/src/freq.ts'), 'utf8'), { compilerOptions: { module: 'ESNext', target: 'ES2022' } }).outputText;
const { cleanMHz } = await import(`data:text/javascript;base64,${Buffer.from(js).toString('base64')}`);
const cases = {
  '146.000': ['146', '146.', '146,', ' 146 ', '146.0', '146000', '146000000', '146.000.000', '146 MHz', '146,000,000'],
  '146.250': ['146,25', '146.25', '146.250', '14625', '146250', '146250000', '146.250.000', '146,250.000', '146 250', '146.25MHz', '146250 kHz', '146250.000', '146250000 Hz'],
  '146.200': ['146,2', '1462'], '146.0125': ['146.0125', '146,012500', '1460125', '146012500'], '146.050': ['146.05'],
  '438.800': ['438.8', '4388', '438800', '438.800000'], '439.125': ['439,125', '439125'], '433.5625': ['433,5625'],
  '1297.000': ['1297', '1297.', '1297000'], '50.125': ['50,125', '50125'], '145.123456': ['145.1234567'],
  '': ['', '—', 'abc', '.5', '0', '146a25', '-146', '1500.5'],
};
for (const [want, list] of Object.entries(cases)) for (const s of list) { assert.equal(cleanMHz(s), want, `digitado: "${s}"`); assert.equal(cleanMHz(want), want); }
console.log(`PASS: ${Object.values(cases).flat().length} formas de digitar a frequência`);
