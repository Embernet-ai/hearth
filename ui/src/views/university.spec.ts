import { describe, expect, it } from 'vitest';
import { draw } from './testing/draw';
import { fixture } from './testing/fixture';

const words = (e: Element) => (e.textContent ?? '').replace(/\s+/g, ' ').trim();

describe('the University', () => {
  it('an assigner sees the assign form, everybody\'s training and who may assign', () => {
    const d = draw('university', fixture('university-assigner'));
    expect(d.querySelector('form[data-university-assign] select[name=course]')?.textContent).toContain('Safety 101');
    expect([...d.querySelectorAll('form[data-university-assign] input[name=people]')].map((i) => i.getAttribute('value'))).toEqual(['p1', 'p2']);
    expect([...d.querySelectorAll('table[data-university-all] tbody tr')].map((r) => words(r))).toEqual([
      'Ana Diaz Safety 101 2026-12-01 Overdue Ben Ray',
      'Cy Lee Safety 101 Done, certificate CERT-1 Ben Ray',
    ]);
    expect(d.querySelector('form[action="/university/assigners/remove"] input[name=person]')?.getAttribute('value')).toBe('p2');
    expect(d.querySelector('form[data-university-add-assigner]')).not.toBeNull();
  });

  it('anybody sees their own training, with a link to the course and to the task, and no assign controls', () => {
    const d = draw('university', fixture('university-person'));
    expect([...d.querySelectorAll('table[data-university-mine] tbody tr')].map((r) => words(r))).toEqual([
      'Safety 101 2026-12-01 Overdue Ben Ray Open Task',
    ]);
    expect(d.querySelector('a[href="https://university.example.com/api/method/emberops_vord.sso.start?redirect_to=%2Flms%2Fcourses%2Fsafety-101"]')).not.toBeNull();
    expect(d.querySelector('a[href="/documents/d1"]')).not.toBeNull();
    expect(d.querySelector('form')).toBeNull();
  });
});
