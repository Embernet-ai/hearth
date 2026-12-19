import { describe, expect, it } from 'vitest';
import { draw } from './testing/draw';
import { fixture } from './testing/fixture';

const words = (e: Element) => (e.textContent ?? '').replace(/\s+/g, ' ').trim();

describe('the Notebook page', () => {
  it('says plainly when no model is set, and still offers the question box', () => {
    const d = draw('notebook', fixture('notebook-off'));
    expect(words(d.querySelector('[data-notebook-off]')!)).toContain('not set up yet');
    expect(d.querySelector('form[data-notebook-form] textarea[name=question]')).not.toBeNull();
  });

  it('shows an answer with its numbered citations linked to the sources below', () => {
    const d = draw('notebook', fixture('notebook-answer'));
    const answer = d.querySelector('[data-notebook-answer]')!;
    const cites = [...answer.querySelectorAll('a.notebook-cite')].map((a) => a.textContent + '>' + a.getAttribute('href'));
    expect(cites).toEqual(['1>#now-src-1', '2>#now-src-2']);
    expect(answer.querySelector('li#now-src-1 a')!.getAttribute('href')).toBe('/documents/d1');
    expect(words(answer.querySelector('li#now-src-2')!)).toContain('file');
    expect(words(answer)).toContain('picked by meaning');
  });

  it('keeps the person\'s earlier questions below, each with its own sources', () => {
    const d = draw('notebook', fixture('notebook-answer'));
    const old = d.querySelectorAll('details.notebook-old');
    expect(old.length).toBe(1);
    expect(words(old[0].querySelector('summary')!)).toContain('Who signs the shift sheet?');
    expect(old[0].querySelector('li a')!.getAttribute('href')).toBe('/documents/d2');
  });
});
