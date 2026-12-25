import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';

// On a phone the bar's moon, name and exit door live in the shared floating user button (ember-ui user-fab.js).
test('the page loads the phone user button, and it is vendored', () => {
  assert.match(readFileSync(new URL('../pages/index.astro', import.meta.url), 'utf8'), /import '\.\.\/vendor\/ember-ui\/user-fab\.js';/);
  assert.ok(readFileSync(new URL('../vendor/ember-ui/user-fab.js', import.meta.url), 'utf8').includes('export function start'));
});
test('the house button rules leave the phone user button its own look', () => {
  const css = readFileSync(new URL('../styles/controls.css', import.meta.url), 'utf8');
  for (const c of ['en-fab__btn', 'en-fab__row', 'en-fab__tab']) assert.ok(css.includes(`button.${c}`), c);
});
