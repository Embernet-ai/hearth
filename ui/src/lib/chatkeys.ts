// What a key does in a chat box. Enter sends, Shift+Enter is a new line, Escape closes the suggestions. While a keyboard is still
// composing a word (an IME, a phone keyboard) Enter belongs to it, and while the @name list is open Enter takes the top name.
export interface KeyLike { key: string; shiftKey?: boolean; isComposing?: boolean; keyCode?: number; ctrlKey?: boolean; metaKey?: boolean; altKey?: boolean }
export type EnterAction = 'pick' | 'send' | 'newline' | 'none';

export function enterAction(e: KeyLike, suggestions: boolean): EnterAction {
  if (e.key !== 'Enter') return 'none';
  if (e.isComposing || e.keyCode === 229) return 'none';
  if (suggestions) return 'pick';
  if (e.shiftKey) return 'newline';
  return 'send';
}

// The @name being typed right at the caret, or null: the suggestion list is only open while this is true, so a list left over from
// text that has since gone never swallows the Enter that should send.
export function mentionAt(text: string, caret: number): string | null {
  const m = /(?:^|\s)@([A-Za-z0-9._-]*)$/.exec(text.slice(0, caret));
  return m ? m[1] : null;
}
