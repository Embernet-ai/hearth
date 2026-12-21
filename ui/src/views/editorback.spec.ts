import { describe, expect, it } from 'vitest';
import { draw, page } from './testing/draw';

const doc = { ID: 'abc', Title: 'Plan', Kind: 'doc' };

// A back arrow starts the top bar of every full-screen editor, labelled for a screen reader, reachable by keyboard (it is a link),
// and pointing at the editor's own list, which is where it goes when there is no history to go back to.
describe('the back arrow in the editors', () => {
  const cases: [string, Record<string, unknown>, string, string][] = [
    ['write', { Write: { Doc: doc, CanEdit: true, CanComment: false } }, '/files?kind=doc', 'write-head'],
    ['sheet', { Sheets: { Doc: { ...doc, Kind: 'sheet' }, CanEdit: true } }, '/files?kind=sheet', 'sheet-head'],
    ['slide', { Decks: { Doc: { ...doc, Kind: 'deck' }, CanEdit: true } }, '/files?kind=deck', 'deck-head'],
  ];
  for (const [tpl, data, list, head] of cases) {
    it(`${tpl}: first in the bar, labelled, linking to its list`, () => {
      const d = draw(tpl, page(data));
      const back = d.querySelector(`.${head} a[data-editor-back]`)!;
      expect(back).not.toBeNull();
      expect(back.getAttribute('aria-label')).toBe('Back');
      expect(back.getAttribute('href')).toBe(list);
      expect(back.querySelector('svg')!.getAttribute('aria-hidden')).toBe('true');
      // the first thing in the bar, ahead of the name
      expect(d.querySelector(`.${head}`)!.querySelector('a, input, h1')).toBe(back);
    });
    it(`${tpl}: is there for a person who may only read it`, () => {
      const key = Object.keys(data)[0];
      const ro = { [key]: { ...(data as any)[key], CanEdit: false } };
      expect(draw(tpl, page(ro)).querySelector('a[data-editor-back]')).not.toBeNull();
    });
  }
});
