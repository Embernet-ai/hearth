import { describe, expect, it } from 'vitest';
import { draw } from './testing/draw';
import { fixture } from './testing/fixture';

const words = (e: Element) => (e.textContent ?? '').replace(/\s+/g, ' ').trim();

describe('Report approvals', () => {
  it('lists what waits with an Approve button, and gives an admin the departments', () => {
    const d = draw('reportapprovals', fixture('reportapprovals-admin'));
    expect(words(d.querySelector('[data-ra-waiting]')!)).toContain('David');
    expect(d.querySelector('form[action="/reports/daily/approvals/d1"]')).not.toBeNull();
    expect(d.querySelectorAll('[data-ra-departments] form').length).toBe(2);
  });
  it('says so when nothing waits', () => {
    const d = draw('reportapprovals', fixture('reportapprovals-empty'));
    expect(d.querySelector('[data-ra-empty]')).not.toBeNull();
    expect(d.querySelector('[data-ra-departments]')).toBeNull();
  });
});
