import { describe, expect, it } from 'vitest';
import { draw, page } from './testing/draw';

const words = (e: Element) => (e.textContent ?? '').replace(/\s+/g, ' ').trim();

const mine = [
  { ID: 't1', Name: 'Halyard', Scopes: ['read', 'write'], LastUsedAt: null, ExpiresAt: null },
];

describe('personal API tokens on the account page', () => {
  it('a person who is not an admin sees their own tokens, the Halyard button, and a revoke for each', () => {
    const d = draw('account', page({ TokensOn: true, APITokens: mine, APIScopes: ['read', 'write'], APIBase: 'https://h/api/v1' }));
    expect(words(d.querySelector('[data-api-tokens] h2')!)).toBe('API tokens');
    expect(d.querySelector('form[data-connect-halyard][action="/account/tokens/halyard"]')).not.toBeNull();
    expect(d.querySelector('tr[data-api-token=t1] form[action="/account/tokens/t1/revoke"]')).not.toBeNull();
    expect(d.querySelector('form[action="/account/tokens"] input[name=name]')).not.toBeNull();
    expect(d.querySelector('a[href="/integrations"]')).toBeNull();
  });

  it('a new token is shown once with a copy button', () => {
    const d = draw('account', page({ TokensOn: true, NewToken: 'hearth_api_abc', APITokens: [], APIScopes: ['read', 'write'], APIBase: 'https://h/api/v1' }));
    expect(words(d.querySelector('[data-token-value]')!)).toBe('hearth_api_abc');
    expect(d.querySelector('[data-copy-token]')).not.toBeNull();
    expect(d.querySelector('[data-no-tokens]')).not.toBeNull();
  });

  it('an admin is pointed at Integrations for everyone', () => {
    const d = draw('account', page({ TokensOn: true, IsAdmin: true, APITokens: [], APIScopes: ['read', 'write'] }));
    expect(d.querySelector('a[href="/integrations"]')).not.toBeNull();
  });

  it('a guest or contractor sees no section', () => {
    expect(draw('account', page({ TokensOn: false })).querySelector('[data-api-tokens]')).toBeNull();
  });
});
