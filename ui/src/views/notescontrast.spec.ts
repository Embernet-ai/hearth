import { describe, expect, it } from 'vitest';
import { readFileSync } from 'node:fs';

// Every note color keeps text, button text and finished items at WCAG AA (4.5 to 1) on its background, in the dark and the light theme.
const css = readFileSync(new URL('./pages/notes.svelte', import.meta.url), 'utf8');
const lum = (h: string) => {
  const [r, g, b] = [1, 3, 5].map((i) => parseInt(h.slice(i, i + 2), 16) / 255).map((c) => (c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4));
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
};
const ratio = (a: string, b: string) => { const [x, y] = [lum(a), lum(b)].sort((p, q) => q - p); return (x + 0.05) / (y + 0.05); };
const mix = (bg: string, fg: string, a: number) => '#' + [1, 3, 5].map((i) => Math.round(parseInt(bg.slice(i, i + 2), 16) * (1 - a) + parseInt(fg.slice(i, i + 2), 16) * a).toString(16).padStart(2, '0')).join('');
const COLORS = ['red', 'orange', 'yellow', 'green', 'teal', 'blue', 'purple', 'pink', 'gray'];

describe('note colors', () => {
  for (const theme of ['dark', 'light']) {
    for (const c of COLORS) {
      it(`${c} passes AA in the ${theme} theme`, () => {
        const re = theme === 'dark' ? new RegExp(`^  \\.nt-${c} \\{ --nb: (#[0-9a-f]{6}); --nf: (#[0-9a-f]{6}); --nbtn: rgb\\(255 255 255 / ([0-9.]+)\\)`, 'm')
          : new RegExp(`:root\\[data-theme='day'\\]\\) \\.nt-${c} \\{ --nb: (#[0-9a-f]{6}); --nf: (#[0-9a-f]{6}); --nbtn: rgb\\(0 0 0 / ([0-9.]+)\\)`, 'm');
        const m = css.match(re);
        expect(m, 'the color is defined').toBeTruthy();
        const [, bg, fg, a] = m!;
        const btn = mix(bg, theme === 'dark' ? '#ffffff' : '#000000', parseFloat(a));
        expect(ratio(fg, bg)).toBeGreaterThanOrEqual(4.5);
        expect(ratio(fg, btn)).toBeGreaterThanOrEqual(4.5);
        expect(ratio(mix(bg, fg, 0.82), bg)).toBeGreaterThanOrEqual(4.5);
      });
    }
  }
});
