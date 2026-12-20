import { describe, expect, it } from 'vitest';
import { draw, page } from './testing/draw';

const Files = {
  Filter: '', Error: '', Spaces: [{ ID: 's1', Path: 'Sales' }],
  List: [
    { ID: 'd1', Title: 'Quote', Kind: 'doc', KindLabel: 'Document', Href: '/documents/d1', UpdatedAt: '2026-12-19T10:00:00Z' },
    { ID: 'x1', Title: 'Budget', Kind: 'sheet', KindLabel: 'Sheet', Href: '/sheets/x1', UpdatedAt: '2026-12-19T09:00:00Z' },
    { ID: 'p1', Title: 'Kickoff', Kind: 'deck', KindLabel: 'Slides', Href: '/slides/p1', UpdatedAt: '2026-12-18T09:00:00Z' },
  ],
};

describe('the Files page', () => {
  it('makes a Document, a Sheet or Slides from one New form, and imports any of them from one Import form', () => {
    const d = draw('files', page({ Files }));
    const form = d.querySelector('form[data-file-new][action="/files/new"]')!;
    expect([...form.querySelectorAll('input[name=kind]')].map((i) => i.getAttribute('value'))).toEqual(['doc', 'sheet', 'deck']);
    const imp = d.querySelector('form[data-file-import][action="/files/import"]')!;
    expect(imp.getAttribute('enctype')).toBe('multipart/form-data');
    const accept = imp.querySelector('input[type=file]')!.getAttribute('accept')!;
    for (const ext of ['.docx', '.xlsx', '.pptx', '.csv', '.odp']) expect(accept).toContain(ext);
  });

  it('lists all three kinds in one list, each linking to its own editor', () => {
    const d = draw('files', page({ Files }));
    const rows = [...d.querySelectorAll('table[data-file-list] tbody tr')];
    expect(rows).toHaveLength(3);
    expect(d.querySelector('tr[data-file="x1"] a')!.getAttribute('href')).toBe('/sheets/x1');
    expect(d.querySelector('tr[data-file="p1"] a')!.getAttribute('href')).toBe('/slides/p1');
    expect(d.querySelector('tr[data-file="d1"] a')!.getAttribute('href')).toBe('/documents/d1');
  });
});

describe('the Admin page', () => {
  it('lists the management pages the reader is allowed, each linking to its address', () => {
    const d = draw('admin', page({ SalesNav: true, Can: { finance: true, time_all: true }, ApprovalsWaiting: 1 }));
    for (const href of ['/reports/daily', '/reports/time', '/crm/reports', '/time/approvals', '/workload', '/templates', '/tags', '/crm/properties', '/github', '/import']) {
      expect(d.querySelector(`a[data-admin-item="${href}"]`), href).not.toBeNull();
    }
    const plain = draw('admin', page({ SalesNav: false, Can: {} }));
    expect(plain.querySelector('a[data-admin-item="/reports/time"]')).toBeNull();
    expect(plain.querySelector('a[data-admin-item="/workload"]')).toBeNull();
    expect(plain.querySelector('a[data-admin-item="/templates"]')).not.toBeNull();
  });
});
