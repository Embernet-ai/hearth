import { describe, expect, it } from 'vitest';
import { draw } from './testing/draw';
import { fixture } from './testing/fixture';

const words = (e: Element) => (e.textContent ?? '').replace(/\s+/g, ' ').trim();

describe('the University', () => {
  it('a person sees their own training with who assigned it, the due date, progress, status, completion and certificate, and no people or assign controls', () => {
    const d = draw('university', fixture('university-person'));
    expect([...d.querySelectorAll('table[data-university-mine] tbody tr')].map((r) => words(r))).toEqual([
      'Safety 101 Ben Ray on 2026-11-20 2026-12-01 40% Overdue Continue Task',
      'EmberNet 101 Ben Ray on 2026-11-20 2027-01-15 65% In progress Continue',
      'HotLoop 101 Ben Ray on 2026-11-20 2026-11-30 100% Done 2026-11-28 View Download Open course',
    ]);
    expect(words(d.querySelector('[data-university-mine-count]')!)).toBe('2 open, 1 overdue, 1 done');
    expect(d.querySelector('a[href="https://university.example.com/api/method/emberops_vord.sso.start?redirect_to=%2Flms%2Fcourses%2Fsafety-101"]')).not.toBeNull();
    expect(d.querySelector('a[href="/documents/d1"]')).not.toBeNull();
    expect(d.querySelector('[data-certificate-view]')?.getAttribute('href')).toContain('LMS%2BCertificate%26name%3DCERT-1');
    expect(d.querySelector('[data-certificate-download]')?.hasAttribute('download')).toBe(true);
    expect(d.querySelector('[data-university-all], [data-university-courses], form')).toBeNull();
    expect(d.querySelector('[role=progressbar]')?.getAttribute('aria-valuenow')).toBe('40');
    expect([...d.querySelectorAll('[data-university-tiles] .uni-tile')].map((t) => words(t))).toEqual(['2open', '1overdue', '1done', '2026-12-01next due']);
    expect(words(d.querySelector('[data-university-certificates]')!)).toBe('My certificates HotLoop 101 2026-11-28 View Download');
  });

  it('a manager sees their people, per person and per course, and who is overdue, and cannot assign', () => {
    const d = draw('university', fixture('university-manager'));
    expect(d.querySelector('section[data-university]')?.getAttribute('data-level')).toBe('manager');
    expect([...d.querySelectorAll('[data-university-all] details')].map((x) => words(x.querySelector('summary')!))).toEqual([
      'Ana Diaz 1 assigned 0 done 1 open 1 overdue',
      'Cy Lee 1 assigned 1 done 0 open',
      'Di Park 0 assigned 0 done 0 open',
    ]);
    expect([...d.querySelectorAll('table[data-university-behind] tbody tr')].map((r) => words(r))).toEqual(['Ana Diaz Safety 101 2026-12-01 40% Ben Ray']);
    expect([...d.querySelectorAll('table[data-university-courses] tbody tr')].map((r) => words(r))).toEqual(['Safety 101 2 1 1 1 Ana Diaz']);
    expect(d.querySelector('form')).toBeNull();
    expect(d.querySelector('a[href^="/university?assign="]')).toBeNull();
  });

  it('somebody who assigns sees everybody, the assign form with the chosen person ticked, and who may assign', () => {
    const d = draw('university', fixture('university-assigner'));
    expect(d.querySelector('form[data-university-assign] select[name=course]')?.textContent).toContain('Safety 101');
    expect([...d.querySelectorAll('form[data-university-assign] input[name=people]')].map((i) => i.getAttribute('value'))).toEqual(['p1', 'p2', 'p3']);
    expect(d.querySelector('form[data-university-assign] input[value=p1]')?.hasAttribute('checked')).toBe(true);
    expect(d.querySelector('a[href="/university?assign=p3#assign"]')).not.toBeNull();
    expect(d.querySelector('form[action="/university/assigners/remove"] input[name=person]')?.getAttribute('value')).toBe('p2');
    expect([...d.querySelectorAll('form[data-university-add-assigner] select[name=scope] option')].map((o) => o.getAttribute('value'))).toEqual(['department', 'all']);
    expect(d.querySelector('.uni-side details[open]')).not.toBeNull();
  });
});
