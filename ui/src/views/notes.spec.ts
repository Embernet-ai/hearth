import { describe, expect, it } from 'vitest';
import { draw } from './testing/draw';
import { fills } from '../lib/fill';
import { page } from './testing/draw';

const note = (o: any) => ({ id: 'n1', kind: 'text', title: 'Pump 3', body: 'check the seal', color: 'yellow', pinned: false, labels: ['plant'], files: [], archived_at: null, deleted_at: null, reminder_at: null, repeat: '', position: null, updated_at: '2026-12-21T10:00:00Z', role: 'owner', owner_name: 'Me', sharing: 0, ...o });

describe('Notes', () => {
  it('uses the full width', () => expect(fills('notes')).toBe(true));

  it('keeps every control Notes had: search, archive, the composer, cards with pin, archive, labels, photos, recordings and a checklist', () => {
    const d = draw('notes', page({ Title: 'Notes', Path: '/notes', LabelsSeed: ['plant'], NotesSeed: [
      note({ pinned: true, files: [{ id: 'f1', name: 'valve.jpg', type: 'image/jpeg' }, { id: 'f2', name: 'rec.webm', type: 'audio/webm' }] }),
      note({ id: 'n2', kind: 'list', title: 'Shutdown', body: '[ ] lock out\n[x] tag out', labels: [] })] }));
    for (const sel of ['[data-notes]', '[data-notes-search]', '[data-notes-archive]', '[data-note-new]', '[data-note="n1"]', '[data-note="n2"]', 'img[alt="valve.jpg"]', 'audio', '.nt-items input[type=checkbox]']) expect(d.querySelector(sel), sel).toBeTruthy();
    const t = d.body.textContent ?? '';
    for (const w of ['Take a note', 'Pinned', 'Unpin', 'Archive', 'plant', 'lock out', 'tag out', 'Pump 3']) expect(t).toContain(w);
    expect(d.querySelectorAll('.nt-items li.done').length).toBe(1);
  });

  it('adds what Keep has: grid and list, a side panel with reminders, labels, archive and trash, reminders, sharing and copy', () => {
    const d = draw('notes', page({ Title: 'Notes', Path: '/notes', LabelsSeed: ['plant'], NotesSeed: [note({ reminder_at: '2026-12-22T14:00:00Z', repeat: 'weekly', sharing: 2 })] }));
    for (const sel of ['[data-notes-grid]', '[data-notes-list]', '[data-notes-fold]', '[data-notes-reminders]', '[data-notes-trash]', '.nt-side']) expect(d.querySelector(sel), sel).toBeTruthy();
    const t = d.body.textContent ?? '';
    for (const w of ['Reminders', 'Trash', 'Labels', 'Share', 'Copy', 'Trash', 'weekly', 'Shared with 2']) expect(t).toContain(w);
  });

  it('a note shared to read offers no changes, one that is the reader\'s own offers them all', () => {
    const d = draw('notes', page({ Title: 'Notes', Path: '/notes', NotesSeed: [note({ role: 'view', owner_name: 'Ann' })] }));
    expect(d.body.textContent).toContain('Ann, you read');
    expect(d.body.textContent).not.toContain('Archive Trash');
    expect(d.querySelector('[data-note="n1"] .nt-act button')).toBeFalsy();
  });
});
