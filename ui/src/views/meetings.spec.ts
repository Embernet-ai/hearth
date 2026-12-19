import { describe, expect, it } from 'vitest';
import { draw } from './testing/draw';
import { page } from './testing/draw';

const words = (e: Element) => (e.textContent ?? '').replace(/\s+/g, ' ').trim();

describe('the meetings page', () => {
  it('says it is not set up when the meetings app is not installed', () => {
    const d = draw('meetings', page({ Meet: { On: false, Open: null, Recent: null, DialIn: '', Notice: '' } }));
    expect(words(d.querySelector('[data-meetings-off]')!)).toContain('not set up');
    expect(d.querySelector('form[data-start-meeting]')).toBeNull();
  });

  it('starts a meeting, lists the ones going on with a Join link, and shows the dial-in line', () => {
    const d = draw('meetings', page({
      Meet: {
        On: true, DialIn: '+1 555 0100', Notice: '',
        Open: [{ ID: 'm1', Title: 'Stand-up', StartedByName: 'Pat', StartedAt: '2026-12-19T10:00:00Z', Recording: true }],
        Recent: [{ ID: 'm0', Title: 'Review', StartedByName: 'Eric', StartedAt: '2026-12-18T10:00:00Z', RecordingFile: 'hearth/o/room.mp4' }],
      },
    }));
    expect(d.querySelector('form[data-start-meeting][action="/meetings"] input[name=title]')).not.toBeNull();
    const row = d.querySelector('tr[data-meeting="m1"]')!;
    expect(words(row)).toContain('Stand-up');
    expect(words(row)).toContain('recording');
    expect(row.querySelector('a[href="/meetings/m1"]')).not.toBeNull();
    expect(words(d.querySelector('[data-dialin]')!)).toContain('+1 555 0100');
    expect(words(d.querySelector('[data-recent-meetings]')!)).toContain('hearth/o/room.mp4');
  });
});
