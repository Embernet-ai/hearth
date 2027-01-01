// Holds the TypeScript ports of Go's template functions to the answers Go gave (gofuncs.golden.json, written while the Go
// templates still ran and kept as the record of what each function prints). Run with: node --test src/lib/*.test.mjs
import { test } from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import { transform } from 'esbuild';

const src = fs.readFileSync(new URL('./gofuncs.ts', import.meta.url), 'utf8');
const { code } = await transform(src, { loader: 'ts', format: 'esm' });
const mod = await import('data:text/javascript;base64,' + Buffer.from(code).toString('base64'));
const F = mod.F;
const golden = JSON.parse(fs.readFileSync(new URL('./gofuncs.golden.json', import.meta.url), 'utf8'));

test('every golden case matches Go', () => {
  const bad = [];
  for (const c of golden) {
    let got;
    try {
      got = c.fn === 'Format' ? F.m(c.args[0], 'Format', c.args[1])
        : c.fn === 'Has' ? F.m(c.args[0], 'Has', c.args[1], c.args[2])
        : F[c.fn](...c.args);
    } catch (e) { got = 'THROWS ' + e.message; }
    // Go sends nil as null and an absent time as the zero time; the port treats both as "nothing".
    if (JSON.stringify(got) !== JSON.stringify(c.want)) bad.push(`${c.fn}(${JSON.stringify(c.args).slice(0, 90)}) want ${JSON.stringify(c.want)} got ${JSON.stringify(got)}`);
  }
  assert.equal(bad.length, 0, `${bad.length} of ${golden.length} differ:\n` + bad.slice(0, 25).join('\n'));
});

// A cell that shows a date beside a time reads both from the person's clock, so an event at 00:00 in Cleveland is 23:00 the evening before in
// Mexico City with the date to match, and a date layout alone is never moved.
test('a date and a time in one cell come from the same clock', () => {
  const was = globalThis.__hearthZone;
  try {
    globalThis.__hearthZone = 'America/Mexico_City';
    const at = '2027-01-05T00:00:00-05:00';
    assert.equal(F.dateat(at), '4 Jan 2027');
    assert.equal(F.timeofday(at), '23:00');
    assert.equal(F.dateatiso(at), '2027-01-04');
    assert.equal(F.date(at), '5 Jan 2027'); // a date layout alone keeps the date that was written
    assert.equal(F.dateat('2027-03-14T10:00:00-04:00'), '14 Mar 2027');
    assert.equal(F.timeofday('2027-03-14T10:00:00-04:00'), '08:00');
    globalThis.__hearthZone = undefined;
    assert.equal(F.dateat(at), '5 Jan 2027'); // no zone named: as written
  } finally { globalThis.__hearthZone = was; }
});
