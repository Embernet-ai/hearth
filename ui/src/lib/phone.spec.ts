import { describe, expect, test } from 'vitest';
import { callHref, dialable } from './phone';

describe('click to call', () => {
  test('a number becomes a Rung address', () => {
    expect(callHref('https://phone.example/', '(216) 329-8322')).toBe('https://phone.example/?call=2163298322');
    expect(callHref('https://phone.example', '+1 216-329-8322 ext 12')).toBe('https://phone.example/?call=%2B12163298322');
  });
  test('no Rung or no number leaves plain text', () => {
    expect(callHref('', '2163298322')).toBe('');
    expect(callHref('https://phone.example', 'ask Dana')).toBe('');
    expect(callHref(undefined, undefined)).toBe('');
  });
  test('dialable keeps a leading plus and drops the rest', () => {
    expect(dialable('+44 20 7946 0958')).toBe('+442079460958');
  });
});
