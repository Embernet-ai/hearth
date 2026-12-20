import { describe, expect, it } from 'vitest';
import { draw } from './testing/draw';
import { page } from './testing/draw';

const words = (e: Element) => (e.textContent ?? '').replace(/\s+/g, ' ').trim();

describe('the meetings page', () => {
  it('says it is not set up when the meetings app is not installed', () => {
    const d = draw('channels', page({ ChatPane: 'meetings', Channels: [], Meet: { On: false, Open: null, Recent: null, DialIn: '', Notice: '' } }));
    expect(words(d.querySelector('[data-meetings-off]')!)).toContain('not set up');
    expect(d.querySelector('form[data-start-meeting]')).toBeNull();
  });

  it('starts a meeting, lists the ones going on with a Join link, and shows the dial-in line', () => {
    const d = draw('channels', page({
      ChatPane: 'meetings', Channels: [],
      Meet: {
        On: true, DialIn: '+1 555 0100', Notice: '',
        Open: [{ ID: 'm1', Title: 'Stand-up', StartedByName: 'Pat', StartedAt: '2026-12-19T10:00:00Z', Recording: true }],
        Recent: [{ ID: 'm0', Title: 'Review', StartedByName: 'Eric', StartedAt: '2026-12-18T10:00:00Z', RecordingFile: 'hearth/o/room.mp4' }],
      },
    }));
    expect(d.querySelector('form[data-start-meeting][action="/meetings"] input[name=title]')).not.toBeNull();
    const row = d.querySelector('tr[data-meeting="m1"]')!;
    expect(words(row)).toContain('Stand-up');
    expect(words(row)).toContain('Recording');
    expect(row.querySelector('a[href="/meetings/m1"]')).not.toBeNull();
    expect(words(d.querySelector('[data-dialin]')!)).toContain('+1 555 0100');
    expect(words(d.querySelector('[data-recent-meetings]')!)).toContain('hearth/o/room.mp4');
    // scheduling is part of the screen: it posts to the calendar
    expect(d.querySelector('[data-schedule-meeting] form[action="/calendar"] input[name=starts]')).not.toBeNull();
  });

  it('is a pane of Chat, with Meetings and Room booking beside the conversations', () => {
    const d = draw('channels', page({ ChatPane: 'meetings', Channels: [], Meet: { On: true, Open: [], Recent: [], DialIn: '', Notice: '' } }));
    expect(d.querySelector('a[data-chat-pane="meetings"][href="/chat/meetings"]')).not.toBeNull();
    expect(d.querySelector('a[data-chat-pane="booking"][href="/chat/booking"]')).not.toBeNull();
  });
});

describe('the meeting room', () => {
  const join = { ID: 'm2', URL: 'wss://meet.invalid', Token: 'x', Room: 'r', Title: 'Quote review', Host: true, DialIn: '+1 216 555 0142', Pin: '482913', Recording: true };
  const seed = [
    { id: 'a', name: 'Pat Ryan', me: true, camOn: false, micOn: true, speaking: true, screen: false },
    { id: 'b', name: 'Dana Ortiz', me: false, camOn: false, micOn: false, speaking: false, screen: false },
  ];
  it('draws a tile with initials for each person whose camera is off, and the controls as icon buttons', () => {
    const d = draw('meeting', page({ Meet: { On: true, Join: join, Seed: seed } }));
    expect(d.querySelectorAll('[data-tile]').length).toBe(2);
    expect(words(d.querySelector('[data-tile="b"]')!)).toContain('DO');
    expect(d.querySelector('button[aria-label="Mute"]')).not.toBeNull();
    expect(d.querySelector('button[aria-label="Share your screen"]')).not.toBeNull();
    expect(d.querySelector('button[aria-label="Leave the meeting"]')).not.toBeNull();
  });
  it('shows host controls and the recording state to the host only, and the phone line in a popover', () => {
    const d = draw('meeting', page({ Meet: { On: true, Join: join, Seed: seed } }));
    expect(d.querySelector('form[action="/meetings/m2/record-stop"]')).not.toBeNull();
    expect(d.querySelector('form[action="/meetings/m2/end"]')).not.toBeNull();
    expect(words(d.querySelector('#mr-info')!)).toContain('482913');
    const g = draw('meeting', page({ Meet: { On: true, Join: { ...join, Host: false, Recording: false, DialIn: '' }, Seed: seed } }));
    expect(g.querySelector('form[action="/meetings/m2/end"]')).toBeNull();
    expect(g.querySelector('#mr-info')).toBeNull();
  });
});

describe('the meetings page with nothing going on', () => {
  it('offers Start meeting', () => {
    const d = draw('channels', page({ ChatPane: 'meetings', Channels: [], Meet: { On: true, Open: null, Recent: null, DialIn: '' } }));
    expect(d.querySelector('[data-no-meetings] button')).not.toBeNull();
  });
});
