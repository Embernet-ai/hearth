// @vitest-environment happy-dom
import { describe, expect, test } from 'vitest';
import { sendSite } from './siteform';

const form = () => {
  const f = document.createElement('form');
  f.action = 'http://x/schedule/sites';
  f.innerHTML = '<input name="name" value="Plant"><input name="company_id" value="c1">';
  return f;
};
const reply = (status: number, body: unknown, headers: Record<string, string> = {}) => async () => new Response(JSON.stringify(body), { status, headers });

describe('sending a location form', () => {
  test('a save says what it saved and where to go next', async () => {
    const r = await sendSite(form(), reply(200, { ok: true, id: 'abc', message: 'Added Plant.' }));
    expect(r.ok).toBe(true);
    expect(r.next).toBe('/schedule/locations?site=abc&done=Added%20Plant.');
  });
  test('a refused save brings back each field message', async () => {
    const r = await sendSite(form(), reply(422, { error: 'x', fields: { company_id: 'Pick the company that owns this location.' } }));
    expect(r.ok).toBe(false);
    expect(r.fields?.company_id).toContain('Pick the company');
  });
  test('any other failure gets a sentence', async () => {
    const r = await sendSite(form(), reply(403, {}, { 'X-Hearth-Reason': 'That is not something your account can do.' }));
    expect(r.error).toContain('not something your account');
  });
});
