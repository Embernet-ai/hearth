import { describe, expect, test } from 'vitest';
import { cleanPath } from './api';

describe('cleanPath', () => {
  test.each([['//', '/'], ['///x', '/x'], ['//tasks', '/tasks'], ['/a//b', '/a//b'], ['/', '/'], ['', '']])('%s becomes %s', (given, want) => {
    expect(cleanPath(given)).toBe(want);
  });
});
