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
    expect([...form.querySelectorAll('input[name=kind]')].map((i) => i.getAttribute('value'))).toEqual(['doc', 'sheet', 'deck', 'sealed']);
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

describe('Files in folders, with an Author', () => {
  const org = {
    ...Files, Space: 'eng', Sort: 'updated', Desc: true, CanMove: true, Here: '/files?space=eng', Author: '',
    Crumbs: [{ ID: 'eng', Name: 'Engineering' }],
    Folders: [{ ID: 'wt', Name: 'White Team', Files: 4, Sub: 2 }],
    Authors: [{ ID: 'u1', Name: 'Ada Lovelace', Files: 2 }, { ID: 'u2', Name: 'Alan Turing', Files: 1 }],
    List: [
      { ID: 'm1', Title: 'Safety manual', Kind: 'pdf', KindLabel: 'PDF', Href: '/pdf/m1', UpdatedAt: '2026-12-19T10:00:00Z', Author: 'Ada Lovelace', AuthorID: 'u1', FolderID: 'eng', Folder: 'Engineering', SizeLabel: '42 KB' },
    ],
  };
  it('shows folders as rows to open, a breadcrumb back up, and the departments as the top', () => {
    const d = draw('files', page({ Files: org }));
    expect(d.querySelector('[data-folder-list] a[href="/files?space=wt"]')?.textContent).toContain('White Team');
    const path = d.querySelector('[data-files-path]')!;
    expect(path.querySelector('a[href="/files"]')?.textContent).toBe('Files');
    expect(path.querySelector('strong')?.textContent).toBe('Engineering');
    expect(d.querySelector('[data-folder-list] [data-folder="wt"]')?.textContent).toContain('2 folders');
  });
  it('gives every file its Author, type, folder, updated and size, and a PDF its own row', () => {
    const d = draw('files', page({ Files: org }));
    const tds = [...d.querySelectorAll('tr[data-file="m1"] td')].map((t) => t.textContent?.replace(/\s+/g, ' ').trim());
    expect(tds.slice(0, 3)).toEqual(['Safety manual', 'Ada Lovelace', 'PDF']);
    expect(tds[3]).toBe('Engineering');
    expect(tds[5]).toBe('42 KB');
    expect(d.querySelector('tr[data-file="m1"] a')!.getAttribute('href')).toBe('/pdf/m1');
  });
  it('sorts by any column and filters by Author, and an admin can move a file', () => {
    const d = draw('files', page({ Files: org }));
    expect([...d.querySelectorAll('th a[data-sort]')].map((a) => a.getAttribute('data-sort'))).toEqual(['name', 'author', 'kind', 'folder', 'updated', 'size']);
    expect(d.querySelector('th a[data-sort="author"]')!.getAttribute('href')).toBe('/files?space=eng&sort=author&dir=asc');
    expect([...d.querySelectorAll('#file-author option')].map((o) => o.textContent)).toEqual(['Everyone', 'Ada Lovelace (2)', 'Alan Turing (1)']);
    expect(d.querySelector('tr[data-file="m1"] form[action="/documents/m1/space"] input[name=back]')!.getAttribute('value')).toBe('/files?space=eng');
    const plain = draw('files', page({ Files: { ...org, CanMove: false } }));
    expect(plain.querySelector('form[action="/documents/m1/space"]')).toBeNull();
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
