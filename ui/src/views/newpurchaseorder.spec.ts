import { describe, expect, it } from 'vitest';
import { draw } from './testing/draw';
import { fixture } from './testing/fixture';

const words = (e: Element) => (e.textContent ?? '').replace(/\s+/g, ' ').trim();

describe('New purchase order', () => {
  it('asks for a supplier, from the suppliers the person can see, and will not submit without one where EmberOps needs it', () => {
    const d = draw('new', fixture('new-purchase-order'));
    const sel = d.querySelector('select[name=supplier]')!;
    expect(sel).not.toBeNull();
    expect(sel.hasAttribute('required')).toBe(true);
    expect([...sel.querySelectorAll('option')].map((o) => [o.getAttribute('value'), words(o)])).toEqual([
      ['', 'Choose a supplier'], ['s1', 'Grainger'], ['s2', 'Motion Industries (add its tax ID first)'],
    ]);
    expect(words(d.querySelector('label[for=supplier]')!)).toBe('Supplier (required)');
    expect(d.querySelector('input[name=kind]')?.getAttribute('value')).toBe('purchase_order');
  });

  it('offers the supplier but does not require it where the order can be saved without one', () => {
    const sel = draw('new', fixture('new-purchase-order-optional')).querySelector('select[name=supplier]')!;
    expect(sel.hasAttribute('required')).toBe(false);
    expect(words(sel.querySelector('option')!)).toBe('No supplier yet');
  });

  it('says what to do when there are no suppliers yet', () => {
    const d = draw('new', fixture('new-purchase-order-no-suppliers'));
    expect(d.querySelector('[data-no-suppliers]')).not.toBeNull();
    expect(d.querySelectorAll('select[name=supplier] option').length).toBe(1);
  });

  it('other kinds have no supplier field', () => {
    expect(draw('new', fixture('new-task')).querySelector('select[name=supplier]')).toBeNull();
  });
});
