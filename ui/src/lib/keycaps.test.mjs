import { test } from 'node:test';
import assert from 'node:assert/strict';
import { keyCaps } from './keycaps.ts';
test('mod is Ctrl or Cmd', () => {
  assert.deepEqual(keyCaps('mod+shift+z', false), ['Ctrl', 'Shift', 'Z']);
  assert.deepEqual(keyCaps('mod+k', true), ['Cmd', 'K']);
  assert.deepEqual(keyCaps('escape', false), ['Esc']);
  assert.deepEqual(keyCaps('?', false), ['?']);
});
