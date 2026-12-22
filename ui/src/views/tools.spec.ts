import { describe, expect, test } from 'vitest';
import { draw } from './testing/draw';
import { fixture } from './testing/fixture';

// A tool is one tile of one size: an icon and its name on a line, the description, and the one open button, the same in every tile.
describe('tools', () => {
  test('every tool is a tile with the same parts and one open link that opens it in a new tab', () => {
    const d = draw('tools', fixture('tools-list'));
    const tiles = [...d.querySelectorAll('li.toolcard[data-tool]')];
    expect(tiles).toHaveLength(2);
    for (const t of tiles) {
      const name = t.getAttribute('data-tool')!;
      expect(t.querySelector('.toolicon')?.textContent).toBe(name.charAt(0).toUpperCase());
      expect(t.querySelector('h3.toolname')?.textContent).toBe(name);
      expect(t.querySelectorAll('.tooldesc')).toHaveLength(1);
      const open = t.querySelectorAll('a.toolopen');
      expect(open).toHaveLength(1);
      expect(open[0].getAttribute('target')).toBe('_blank');
      expect(open[0].textContent).toContain(`Open ${name}`);
    }
  });
  test('no tools set up says how to set them up', () => {
    const d = draw('tools', fixture('tools-none'));
    expect(d.querySelector('[data-not-set-up]')).not.toBeNull();
  });
  test('cards with a category sit under one heading each, in the order the headings first appear', () => {
    const f: any = fixture('tools-list');
    f.ToolsList.Tools = [{ ...f.ToolsList.Tools[0], Name: 'A', Category: 'Run the plant floor' }, { ...f.ToolsList.Tools[1], Name: 'B', Category: 'Talk to your team' }, { ...f.ToolsList.Tools[0], Name: 'C', Category: 'Run the plant floor' }];
    const d = draw('tools', f);
    expect([...d.querySelectorAll('h2.toolgroup')].map((h) => h.textContent)).toEqual(['Run the plant floor', 'Talk to your team']);
    expect([...d.querySelectorAll('ul[data-tools]')].map((u) => [...u.querySelectorAll('li[data-tool]')].map((l) => l.getAttribute('data-tool')).join(''))).toEqual(['AC', 'B']);
  });
  test('a list with no categories has no headings', () => {
    expect(draw('tools', fixture('tools-list')).querySelectorAll('h2.toolgroup')).toHaveLength(0);
  });
});
