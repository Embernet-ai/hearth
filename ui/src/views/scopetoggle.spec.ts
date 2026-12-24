import { describe, expect, test } from 'vitest';
import { draw } from './testing/draw';
import { fixture } from './testing/fixture';

const cell = (t: string, o: Record<string, unknown> = {}) => ({ Text: t, ...o });
const row = (id: string, title: string, extra: Record<string, unknown> = {}) => ({
  Doc: { ID: id, Title: title, Task: { Status: 'todo' } },
  Cells: [cell(title, { Link: true })],
  ...extra,
});
const base = {
  Kind: 'task', Heading: 'Tasks', GroupBy: 'status', Statuses: ['todo', 'done'], ViewKind: 'table', Columns: [{ Column: 'title' }], Total: 2, Shown: 2,
  GroupedTable: [{ Value: 'todo', Label: 'To do', Rows: [row('a', 'Replace the guard', { Eye: { On: false, Can: true } }), row('b', 'Order the encoder', { Eye: { On: true, Can: true } })] }],
};
const toggle = (wide: string, on: number) => ({
  Options: [{ Label: 'Mine', Href: '/tasks?scope=mine', On: on === 0 }, { Label: wide, Href: '/tasks?scope=all', On: on === 1 }],
});

describe('the Mine / wider toggle', () => {
  test('is drawn as one small two-way control with the chosen side on', () => {
    const d = draw('documents', fixture('documents-dept', { ...base, ScopeToggle: toggle('Everyone', 1) }));
    const t = d.querySelector('[data-scope-toggle]')!;
    expect([...t.querySelectorAll('a.chip')].map((a) => a.textContent?.trim())).toEqual(['Mine', 'Everyone']);
    expect(t.querySelector('a.chip.on')?.textContent?.trim()).toBe('Everyone');
    expect(t.querySelector('a.chip.on')?.getAttribute('aria-current')).toBe('true');
  });

  test('is not drawn for somebody with nothing wider to switch to', () => {
    const d = draw('documents', fixture('documents-dept', base));
    expect(d.querySelector('[data-scope-toggle]')).toBeNull();
  });

  test('says My departments for a manager and My department for a member', () => {
    for (const label of ['My departments', 'My department']) {
      const d = draw('documents', fixture('documents-dept', { ...base, ScopeToggle: toggle(label, 0) }));
      expect(d.querySelector('[data-scope-toggle] a.chip.on')?.textContent?.trim()).toBe('Mine');
      expect([...d.querySelectorAll('[data-scope-toggle] a.chip')].pop()?.textContent?.trim()).toBe(label);
    }
  });
});

describe('the eyeball', () => {
  const d = draw('documents', fixture('documents-dept', base));

  test('is a small icon button on the row, shown pressed when the task is open to the department', () => {
    const a = d.querySelector('tr[data-doc="a"] button[data-eyeball]')!;
    const b = d.querySelector('tr[data-doc="b"] button[data-eyeball]')!;
    expect(a.getAttribute('aria-pressed')).toBe('false');
    expect(b.getAttribute('aria-pressed')).toBe('true');
    expect(a.classList.contains('iconbtn')).toBe(true);
    expect(a.querySelector('svg')).not.toBeNull();
  });

  test('is not drawn on a row the person may not change', () => {
    const plain = draw('documents', fixture('documents-dept', { ...base, GroupedTable: [{ Value: 'todo', Label: 'To do', Rows: [row('a', 'Replace the guard')] }] }));
    expect(plain.querySelector('button[data-eyeball]')).toBeNull();
  });
});
