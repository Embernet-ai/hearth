import { describe, expect, it } from 'vitest';
import { draw } from './testing/draw';
import { fixture } from './testing/fixture';

const words = (e: Element) => (e.textContent ?? '').replace(/\s+/g, ' ').trim();

describe('the mail pages', () => {
  it('say when mail is not set up and send an admin to the server settings', () => {
    const d = draw('webmail', fixture('mail-notset'));
    expect(words(d.querySelector('[data-mail-notset]')!)).toContain('Mail is not set up yet');
    expect(d.querySelector('[data-mail-notset] a[href="/settings/mailserver"]')).not.toBeNull();
  });

  it('ask a person to connect their mailbox, and never draw a password back', () => {
    const d = draw('webmail', fixture('mail-connect'));
    expect(d.querySelector('form[data-mail-connect] input[name=address]')).not.toBeNull();
    expect((d.querySelector('form[data-mail-connect] input[name=password]') as HTMLInputElement).type).toBe('password');
    expect((d.querySelector('form[data-mail-connect] input[name=password]') as HTMLInputElement).value).toBe('');
  });

  it('list the folders and the messages, newest first, with unread in bold', () => {
    const d = draw('webmail', fixture('mail-list'));
    expect([...d.querySelectorAll('[data-mail-folders] a')].map(words)).toEqual(['Inbox (1)', 'Archive', 'Outbox']);
    expect([...d.querySelectorAll('table[data-mail-list] tbody tr')].map((r) => r.getAttribute('data-uid'))).toEqual(['2', '1']);
    expect(d.querySelector('tr[data-uid="2"] strong')).not.toBeNull();
    expect(d.querySelector('tr[data-uid="1"] strong')).toBeNull();
    expect(d.querySelector('tr[data-uid="2"] a[href="/mail/message?folder=Inbox&uid=2"]')).not.toBeNull();
  });

  it('read a message with a way to reply and archive it, and write one', () => {
    const m = draw('webmail', fixture('mail-message'));
    expect(words(m.querySelector('[data-mail-message]')!)).toContain('The pour is booked for 07:00.');
    expect(words(m.querySelector('[data-mail-message]')!)).toContain('plan.pdf');
    expect(m.querySelector('form[action="/mail/archive"] input[name=uid]')).not.toBeNull();
    const w = draw('webmail', fixture('mail-write'));
    expect((w.querySelector('form[data-mail-write] input[name=to]') as HTMLInputElement).value).toBe('ada@example.com');
    expect(w.querySelector('form[data-mail-write] textarea[name=body]')).not.toBeNull();
  });

  it('let an admin set the server', () => {
    const d = draw('mailserver', fixture('mailserver-form'));
    expect((d.querySelector('form[data-mail-server] input[name=imap_host]') as HTMLInputElement).value).toBe('mail.example.com');
    expect(d.querySelectorAll('form[data-mail-server] select').length).toBe(2);
  });
});
