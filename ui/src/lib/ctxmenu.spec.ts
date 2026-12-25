import { describe, expect, it, vi, afterEach } from 'vitest';
import { Window } from 'happy-dom';
import { ctxTrigger } from './ctxmenu';

// What opens a context menu: a right-click with the mouse, a long press with a finger, and nothing for a press that turns into a scroll.
function row() {
  const win = new Window();
  const doc = win.document;
  doc.body.innerHTML = '<table><tr id="r"><td><a href="/x">Title</a></td><td><input id="f"></td></tr></table>';
  const node = doc.getElementById('r') as unknown as HTMLElement;
  const open = vi.fn();
  const act = ctxTrigger(node, { open });
  const fire = (target: Element, type: string, init: Record<string, unknown> = {}) => {
    const e = new (win as any).MouseEvent(type, { bubbles: true, cancelable: true, clientX: 40, clientY: 50, ...init });
    Object.assign(e, { pointerType: init.pointerType });
    target.dispatchEvent(e);
    return e;
  };
  return { node, open, act, fire, doc };
}

afterEach(() => vi.useRealTimers());

describe('ctxTrigger', () => {
  it('opens at the pointer on a right-click and keeps the browser menu away', () => {
    const { node, open, fire } = row();
    const e = fire(node.querySelector('a')!, 'contextmenu');
    expect(open).toHaveBeenCalledOnce();
    expect(open.mock.calls[0][0]).toEqual({ x: 40, y: 50 });
    expect(e.defaultPrevented).toBe(true);
  });
  it('leaves the browser menu for Shift + right-click and for a field you type in', () => {
    const { node, open, fire } = row();
    expect(fire(node, 'contextmenu', { shiftKey: true }).defaultPrevented).toBe(false);
    expect(fire(node.querySelector('input')!, 'contextmenu').defaultPrevented).toBe(false);
    expect(open).not.toHaveBeenCalled();
  });
  it('opens on a long press with a finger, not before, and not when the finger moves', () => {
    vi.useFakeTimers();
    const { node, open, fire } = row();
    fire(node, 'pointerdown', { pointerType: 'touch' });
    vi.advanceTimersByTime(300);
    expect(open).not.toHaveBeenCalled();
    vi.advanceTimersByTime(250);
    expect(open).toHaveBeenCalledOnce();
    fire(node, 'pointerdown', { pointerType: 'touch' });
    fire(node, 'pointermove', { pointerType: 'touch', clientX: 90, clientY: 50 });
    vi.advanceTimersByTime(800);
    expect(open).toHaveBeenCalledOnce();
  });
  it('does not treat a mouse press as a long press, and swallows the click that ends a long press', () => {
    vi.useFakeTimers();
    const { node, open, fire } = row();
    fire(node, 'pointerdown', { pointerType: 'mouse' });
    vi.advanceTimersByTime(900);
    expect(open).not.toHaveBeenCalled();
    fire(node, 'pointerdown', { pointerType: 'touch' });
    vi.advanceTimersByTime(600);
    expect(fire(node.querySelector('a')!, 'click').defaultPrevented).toBe(true);
    expect(fire(node.querySelector('a')!, 'click').defaultPrevented).toBe(false);
  });
});
