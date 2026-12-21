import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { Window } from 'happy-dom';
import { watchEditor } from './editorexit';

// watchEditor reports a person leaving an editor so the server can archive an empty file. These drive it with a stand-in page.
describe('leaving an editor', () => {
  const calls: string[] = [];
  let win: Window;
  let pagehide: (() => void) | undefined;
  beforeEach(() => {
    vi.useFakeTimers();
    calls.length = 0;
    win = new Window({ url: 'http://hearth.test/sheets/abc' });
    win.document.body.innerHTML = '<div class="sheet"><input id="cell"></div><a id="back">back</a>';
    vi.stubGlobal('document', win.document);
    vi.stubGlobal('location', win.location);
    vi.stubGlobal('navigator', { sendBeacon: (u: string) => { calls.push('beacon ' + u); return true; } });
    vi.stubGlobal('fetch', (u: string, o: any) => { calls.push(`${o.method} ${u}`); return Promise.resolve(new Response('{}')); });
    vi.stubGlobal('addEventListener', (k: string, f: () => void) => { if (k === 'pagehide') pagehide = f; });
    vi.stubGlobal('removeEventListener', () => { pagehide = undefined; });
  });
  afterEach(() => { vi.useRealTimers(); vi.unstubAllGlobals(); });

  const typeIn = (sel: string) => win.document.querySelector(sel)!.dispatchEvent(new win.Event('keydown', { bubbles: true }) as any);
  const leaveTo = (path: string) => { (win as any).happyDOM.setURL('http://hearth.test' + path); };

  it('an untouched file is reported at once when the person goes to another page', () => {
    const stop = watchEditor('abc', '.sheet');
    leaveTo('/files?kind=sheet');
    stop();
    expect(calls).toEqual(['POST /documents/abc/discard-empty']);
  });

  it('a file edited a moment ago waits for the edit to land before it is reported', () => {
    const stop = watchEditor('abc', '.sheet');
    typeIn('#cell');
    leaveTo('/files?kind=sheet');
    stop();
    expect(calls).toEqual([]);
    vi.advanceTimersByTime(3000);
    expect(calls).toEqual(['POST /documents/abc/discard-empty']);
  });

  it('a click outside the editor is not an edit', () => {
    const stop = watchEditor('abc', '.sheet');
    typeIn('#back');
    leaveTo('/files?kind=sheet');
    stop();
    expect(calls).toHaveLength(1);
  });

  it('still on the same file (drawn again, renamed): nobody left', () => {
    const stop = watchEditor('abc', '.sheet');
    stop();
    expect(calls).toEqual([]);
  });

  it('closing the tab reports an untouched file by beacon, and an edited one not at all', () => {
    watchEditor('abc', '.sheet');
    pagehide!();
    expect(calls).toEqual(['beacon /documents/abc/discard-empty']);
    calls.length = 0;
    watchEditor('abc', '.sheet');
    typeIn('#cell');
    pagehide!();
    expect(calls).toEqual([]);
  });
});
