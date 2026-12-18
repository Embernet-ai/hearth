// Click to call: a phone number on a contact or company opens Rung, the company phone, with that number ready to call.
// base is where Rung is (the page's PhoneURL). It is empty when this installation has no Rung, and the number stays plain text.

/** The dialable part of what a person typed: digits, with a leading plus kept and any extension dropped. */
export function dialable(raw: unknown): string {
  const t = String(raw ?? '').split(/\s*(?:ext\.?|x|#)\s*\d+\s*$/i)[0];
  const plus = t.trim().startsWith('+') ? '+' : '';
  const digits = t.replace(/\D/g, '');
  return digits.length >= 3 ? plus + digits : '';
}

/** The address that calls number in Rung, or '' when there is no Rung or the number is not one. */
export function callHref(base: unknown, number: unknown): string {
  const b = String(base ?? '').replace(/\/+$/, '');
  const n = dialable(number);
  return b && n ? `${b}/?call=${encodeURIComponent(n)}` : '';
}
