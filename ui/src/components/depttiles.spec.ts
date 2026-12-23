import { describe, expect, test } from 'vitest';
import { render } from 'svelte/server';
import { Window } from 'happy-dom';
import DeptTiles from './DeptTiles.svelte';

function draw(tiles: unknown) {
  const { body } = render(DeptTiles as any, { props: { tiles } });
  const win = new Window();
  win.document.body.innerHTML = body;
  return win.document as unknown as Document;
}

describe('department tiles', () => {
  const tiles = [
    { Label: 'Work orders still open', Value: '40', Of: '436', Period: 'right now', Href: '/documents?kind=work_order&space=s1&inside=1' },
    { Label: 'Past due', Value: '26', Of: '76', Period: 'open, due before today', Href: '/documents?kind=task', Tone: 'bad' },
    { Label: 'Open pipeline', Value: '$25.80M', Detail: '198 open deals', Period: 'right now', Href: '/deals?view=table&open=1', Exact: '$25,800,000' },
  ];

  test('each tile is a link to the list it counts, with its label, value and period', () => {
    const d = draw(tiles);
    const links = [...d.querySelectorAll('a.stat')];
    expect(links.map((a) => a.getAttribute('href'))).toEqual(tiles.map((t) => t.Href));
    expect(links[0].textContent).toContain('Work orders still open');
    expect(links[0].textContent).toContain('40');
    expect(links[0].textContent).toContain('of 436');
    expect(links[2].textContent).toContain('198 open deals');
    expect(links[2].getAttribute('title')).toBe('$25,800,000');
  });

  test('a tile to act on is marked, and the rest are not', () => {
    const d = draw(tiles);
    const bad = [...d.querySelectorAll('a.stat.bad')].map((a) => a.textContent);
    expect(bad).toHaveLength(1);
    expect(bad[0]).toContain('Past due');
  });

  test('a department with no tiles draws nothing, not an empty box', () => {
    expect(draw([]).querySelector('section')).toBeNull();
    expect(draw(null).querySelector('section')).toBeNull();
  });
});
