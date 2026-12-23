import { describe, it, expect } from 'vitest';
import { enterAction, mentionAt } from './chatkeys';
import { placePicker } from './pickerplace';

describe('Enter in a chat box', () => {
  it('sends on Enter and makes a new line on Shift+Enter', () => {
    expect(enterAction({ key: 'Enter' }, false)).toBe('send');
    expect(enterAction({ key: 'Enter', shiftKey: true }, false)).toBe('newline');
  });
  it('leaves Enter to a keyboard that is still composing', () => {
    expect(enterAction({ key: 'Enter', isComposing: true }, false)).toBe('none');
    expect(enterAction({ key: 'Enter', keyCode: 229 }, false)).toBe('none');
  });
  it('takes the suggestion when the name list is open', () => {
    expect(enterAction({ key: 'Enter' }, true)).toBe('pick');
  });
  it('knows when the caret is no longer on an @name', () => {
    expect(mentionAt('hi @pa', 6)).toBe('pa');
    expect(mentionAt('', 0)).toBeNull();
    expect(mentionAt('hi @pa there', 12)).toBeNull();
  });
});

describe('where a picker opens', () => {
  const inside = (p: ReturnType<typeof placePicker>, vw: number, vh: number) => p.top >= 0 && p.left >= 0 && p.top + p.height <= vh && p.left + p.width <= vw;
  it('opens above a composer at the bottom of 1440x900 and 390x844', () => {
    for (const [vw, vh] of [[1440, 900], [390, 844]]) {
      const p = placePicker({ top: vh - 50, bottom: vh - 14, left: 300, right: 336 }, vw, vh, 'above');
      expect(p.side).toBe('above');
      expect(inside(p, vw, vh)).toBe(true);
    }
  });
  it('flips a reaction picker that wants below to above when the message is at the bottom', () => {
    const p = placePicker({ top: 840, bottom: 870, left: 1300, right: 1330 }, 1440, 900, 'below');
    expect(p.side).toBe('above');
    expect(inside(p, 1440, 900)).toBe(true);
  });
  it('shrinks to the room when neither side holds it', () => {
    const p = placePicker({ top: 200, bottom: 230, left: 10, right: 40 }, 1440, 420, 'above');
    expect(inside(p, 1440, 420)).toBe(true);
  });
});
