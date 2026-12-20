import { describe, expect, test } from 'vitest';
import { draw, text } from './testing/draw';
import { fixture } from './testing/fixture';

describe('the PDF viewer page', () => {
  const d = draw('pdf', fixture('pdf'));

  test('offers pages, zoom, fit, rotate, find, print and download, and says it is loading', () => {
    const t = text(d);
    for (const w of ['Pages', 'Fit width', 'Fit page', 'Rotate', 'Print', 'Download']) expect(t, w).toContain(w);
    expect(d.querySelector('[data-pdf-viewer]')?.getAttribute('data-state')).toBe('loading');
    expect(d.querySelector('[data-pdf-loading]')).not.toBeNull();
    expect(d.querySelector('input[aria-label="Find in PDF"]')).not.toBeNull();
    expect(d.querySelector('input[aria-label="Page number"]')).not.toBeNull();
  });

  test('reads the file through the permission-checked attachment route, never from outside', () => {
    expect(d.querySelector('a[data-pdf-download]')?.getAttribute('href')).toBe('/documents/d1/files/f1');
    expect(d.documentElement.innerHTML).not.toMatch(/https?:\/\//);
  });
});
