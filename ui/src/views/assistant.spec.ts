import { describe, expect, it } from 'vitest';
import { draw } from './testing/draw';
import { fixture } from './testing/fixture';

const words = (e: Element) => (e.textContent ?? '').replace(/\s+/g, ' ').trim();

describe('the assistant pages', () => {
  it('say plainly when no model is set, and still offer the question box', () => {
    const d = draw('assistant', fixture('assistant-off'));
    expect(words(d.querySelector('[data-assistant-off]')!)).toContain('not set up yet');
    expect(d.querySelector('form[data-assistant-form] textarea[name=question]')).not.toBeNull();
  });

  it('show the conversation, carry it in the form, and link an admin to the model settings', () => {
    const d = draw('assistant', fixture('assistant-chat'));
    expect([...d.querySelectorAll('[data-assistant-turns] [data-turn]')].map((t) => t.getAttribute('data-turn') + ': ' + words(t))).toEqual([
      'user: YouWhat is open on the slab job?',
      'assistant: AssistantTask 42: pour the slab.',
    ]);
    expect((d.querySelector('input[name=history]') as HTMLInputElement).value).toContain('pour the slab');
    expect(d.querySelector('a[href="/settings/assistant"]')).not.toBeNull();
    expect(d.querySelector('[data-assistant-off]')).toBeNull();
  });

  it('settings show the endpoint, never the key, and the test result stays on the page', () => {
    const ok = draw('assistantsettings', fixture('assistantsettings-ok'));
    expect(words(ok.querySelector('table[data-assistant-endpoint]')!)).toContain('http://model.ns.svc.cluster.local:11434/v1');
    expect(words(ok.querySelector('table[data-assistant-endpoint]')!)).toContain('API keyset');
    expect(words(ok.querySelector('[data-assistant-result]')!)).toContain('replied "ready" in 1.2s');
    expect(words(ok.querySelector('[data-assistant-result]')!)).toContain('llama3.1:8b, gemma3:4b');
    expect(ok.querySelector('form[action="/settings/assistant/test"]')).not.toBeNull();
    const bad = draw('assistantsettings', fixture('assistantsettings-failed'));
    expect(words(bad.querySelector('[data-assistant-result]')!)).toContain('refused the API key');
  });
});
