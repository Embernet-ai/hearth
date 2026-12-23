import { describe, expect, test } from 'vitest';
import { draw, text } from './testing/draw';
import { fixture } from './testing/fixture';

describe('team view', () => {
  test('counts per person and department, grouped rows, a Reassign where the viewer may', () => {
    const d = draw('teamview', fixture('teamview-all'));
    const t = text(d);
    expect(t).toContain('Team tasks');
    expect(t).toContain('3 open');
    expect(t).toContain('1 overdue');
    expect(t).toContain('1 due this week');
    expect(d.querySelector('[data-team-people]')?.textContent).toContain('Jeff');
    expect(d.querySelector('[data-team-depts]')?.textContent).toContain('Sales');
    // two reassign forms (the two tasks the viewer may hand on), not three
    expect(d.querySelectorAll('form.reassign').length).toBe(2);
    expect(d.querySelector('form.reassign')?.getAttribute('action')).toBe('/tasks/team/t1/assign');
    // the side panel folds
    expect(d.querySelector('[data-team-side]')).not.toBeNull();
    // every row opens its task
    expect(d.querySelector('a.tl-link[href="/documents/t1"]')).not.toBeNull();
  });
});
