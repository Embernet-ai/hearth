import { describe, expect, it } from 'vitest';
import { draw } from './testing/draw';
import { fixture } from './testing/fixture';

const words = (e: Element) => (e.textContent ?? '').replace(/\s+/g, ' ').trim();

describe('the block list', () => {
  it('an admin sees every entry with who added it and why, and the controls to add and remove', () => {
    const d = draw('blocklist', fixture('blocklist'));
    const rows = [...d.querySelectorAll('table[data-blocklist] tbody tr')].map((r) => words(r));
    expect(rows).toEqual([
      'TS Controls Company ts-controls.com per Eric 2026-12-03 Eric 2026-12-03 Remove',
      'Pat Direct Person pat@gmail.example Eric 2026-12-03 Remove',
    ]);
    expect(d.querySelector('form[data-new-block-person] input[name=kind]')?.getAttribute('value')).toBe('person');
    expect(d.querySelector('form[data-new-block-company] input[name=domain]')).not.toBeNull();
    expect(d.querySelector('form[action="/settings/blocklist/b1/remove"]')).not.toBeNull();
    expect([...d.querySelectorAll('table[data-blocklist-removed] tbody tr')].map((r) => words(r))).toEqual(['Lee Old lee@old.example asked to come off Eric Eric 2026-11-20']);
  });

  it('anybody else can read it and is told only an admin changes it', () => {
    const d = draw('blocklist', fixture('blocklist-reader'));
    expect(d.querySelectorAll('table[data-blocklist] tbody tr')).toHaveLength(1);
    expect(d.querySelector('form')).toBeNull();
    expect(words(d.querySelector('section')!)).toContain('An admin adds and removes.');
  });

  it('an empty list says so', () => {
    expect(words(draw('blocklist', fixture('blocklist-empty')).querySelector('table[data-blocklist] tbody')!)).toBe('Nobody is blocked.');
  });

  it('a blocked contact, company and deal each show the Blocked banner with the whole sentence, and others show none', () => {
    for (const [view, name] of [['contact', 'contact-blocked'], ['company', 'company-blocked'], ['deal', 'deal-blocked']] as const) {
      const b = draw(view, fixture(name)).querySelector('[data-blocked]')!;
      expect(b, view).not.toBeNull();
      expect(words(b), view).toContain('Blocked');
      expect(words(b), view).toContain('TS Controls (ts-controls.com) is on the block list, added by Eric on 2026-12-03');
      expect(words(b), view).toContain('Nobody contacts them.');
      expect(b.getAttribute('role')).toBe('alert');
    }
    expect(draw('company', fixture('company-plain')).querySelector('[data-blocked]')).toBeNull();
  });
});
