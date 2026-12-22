import { describe, expect, it } from 'vitest';
import { draw } from './testing/draw';
import { fixture } from './testing/fixture';

const words = (e: Element) => (e.textContent ?? '').replace(/\s+/g, ' ').trim();

describe('Connect your AI', () => {
  it('shows a person the address, the client id, a line per assistant, the prompt and today\'s status', () => {
    const d = draw('aiconnect', fixture('aiconnect-person'));
    expect(words(d.querySelector('[data-ai-url]')!)).toBe('https://hearth.fireballz.ai/mcp');
    expect(words(d.querySelector('[data-ai-client]')!)).toBe('hearth-mcp');
    expect(words(d.querySelector('[data-ai-status]')!)).toContain('is not filed yet');
    expect((d.querySelector('[data-ai-prompt] textarea') as HTMLTextAreaElement).value).toContain('daily_report');
    expect(d.querySelector('[data-ai-admin]')).toBeNull();
  });

  it('gives an admin the switch, the connected assistants and a revoke for each live one', () => {
    const d = draw('aiconnect', fixture('aiconnect-admin'));
    expect(words(d.querySelector('[data-ai-status]')!)).toContain('is filed');
    expect(d.querySelector('[data-ai-line^="Claude"]')).not.toBeNull();
    expect(d.querySelector('form[action="/settings/ai/policy"] input[name=allowed]')).not.toBeNull();
    expect(d.querySelectorAll('form[action="/settings/ai/revoke"]').length).toBe(1);
    expect(words(d.querySelector('[data-ai-connections]')!)).toContain('Revoked');
  });
});
