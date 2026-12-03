import { describe, expect, it } from 'vitest';
import { draw } from './testing/draw';
import { fixture } from './testing/fixture';

const words = (e: Element) => (e.textContent ?? '').replace(/\s+/g, ' ').trim();

describe('Archive', () => {
  it('lists what was removed by kind, with who removed it and when', () => {
    const d = draw('archive', fixture('archive'));
    const groups = [...d.querySelectorAll('h2[data-archive-group]')].map((h) => h.getAttribute('data-archive-group'));
    expect(groups).toEqual(['Documents and work', 'Sites', 'Marketing people', 'Custom fields', 'Canvas cards']);
    const rows = [...d.querySelectorAll('table[data-archive] tbody tr')].map((r) => [...r.querySelectorAll('td')].slice(0, 4).map(words));
    expect(rows).toEqual([
      ['Replace the infeed belt', 'Work order', 'Dana Reyes', '2026-12-02 10:15'],
      ['Order grease', 'Task', 'not recorded', ''],
      ['North plant', 'Site', 'Pat Ryan', '2026-12-01 16:40'],
      ['Ada Lovelace', 'Person', 'Pat Ryan', '2026-12-02 09:00'],
      ['Region', 'Custom field', 'Pat Ryan', '2026-12-02 11:30'],
      ['Line 4 layout', 'Canvas card', 'Dana Reyes', '2026-12-02 12:00'],
    ]);
  });

  it('every row has a Restore button that sends the kind and the id, and nothing that deletes', () => {
    const d = draw('archive', fixture('archive'));
    const forms = [...d.querySelectorAll('table[data-archive] tbody tr form')];
    expect(forms.length).toBe(6);
    const sent = forms.map((f) => [
      f.getAttribute('method'), f.getAttribute('action'),
      f.querySelector('input[name=kind]')?.getAttribute('value'), f.querySelector('input[name=id]')?.getAttribute('value'),
      words(f.querySelector('button')!),
    ]);
    expect(sent).toEqual([
      ['post', '/archive/restore', 'document', 'w1', 'Restore'],
      ['post', '/archive/restore', 'document', 't1', 'Restore'],
      ['post', '/archive/restore', 'site', 's1', 'Restore'],
      ['post', '/archive/restore', 'marketing_contact', '12', 'Restore'],
      ['post', '/archive/restore', 'property', 'p1', 'Restore'],
      ['post', '/archive/restore', 'canvas_node', 'n1', 'Restore'],
    ]);
    // what the kind needs besides its id to restore rides in the form: a custom field's record kind, a canvas card's canvas
    expect(forms[4].querySelector('input[name=scope]')?.getAttribute('value')).toBe('company');
    expect(forms[5].querySelector('input[name=parent]')?.getAttribute('value')).toBe('cv1');
    expect(d.body.innerHTML).not.toMatch(/\/delete|Delete/);
  });

  it('says so when there is nothing to restore', () => {
    const d = draw('archive', fixture('archive-empty'));
    expect(d.querySelector('[data-archive-empty]')).not.toBeNull();
    expect(d.querySelectorAll('table[data-archive]').length).toBe(0);
  });

  it('shows the confirmation after a restore', () => {
    const d = draw('archive', fixture('archive-restored'));
    expect(words(d.querySelector('[role=status]')!)).toBe('Restored.');
  });
});
