import { router } from './router.svelte';
import { halyardAsked } from './halyardembed';

// A message for you, the moment it is posted. The server writes it to your own live stream (live.js turns it into hearth:chat); this shows the
// desktop notification for it. Nothing is shown while you are looking at that conversation, and the same conversation shows one notification,
// which the phone-style push for it (same tag) replaces rather than stacks.
// Permission is asked once, on the first click or key press in Hearth, because a browser ignores a request that no gesture asked for.
const ASKED = 'hearth.notifAsked';

type Chat = { channel: string; name: string; kind: string; author: string; excerpt: string; mention: boolean };

export function viewing(channel: string): boolean {
  return document.visibilityState === 'visible' && document.hasFocus() && location.pathname === '/chat/' + channel;
}

export function titleOf(d: Chat): string {
  return d.kind === 'dm' ? d.author : d.author + ' in ' + (d.name ? '#' + d.name : 'chat');
}

export function installChatAlerts(): () => void {
  // Halyard shows its own notification for every message that should ring, from the person's live stream, so the chat inside its window stays
  // quiet: one message is one notification, never a second from the web view (and no permission question inside the window).
  if (halyardAsked) return () => {};
  if (typeof window === 'undefined' || !('Notification' in window)) return () => {};
  const onChat = (ev: Event) => {
    const d = (ev as CustomEvent).detail as Chat;
    if (!d?.channel || Notification.permission !== 'granted' || viewing(d.channel)) return;
    try {
      const n = new Notification(titleOf(d), { body: d.excerpt || 'sent a message', icon: '/icon-192.png', tag: 'hearth-channel-' + d.channel });
      n.onclick = () => {
        window.focus();
        router.go('/chat/' + d.channel);
        n.close();
      };
    } catch {
      /* a browser that refuses a page notification still has the badge and the bell */
    }
  };
  window.addEventListener('hearth:chat', onChat);
  let ask: (() => void) | null = null;
  try {
    if (Notification.permission === 'default' && !localStorage.getItem(ASKED)) {
      ask = () => {
        localStorage.setItem(ASKED, '1');
        void Notification.requestPermission();
        off();
      };
      window.addEventListener('pointerdown', ask, { once: true });
      window.addEventListener('keydown', ask, { once: true });
    }
  } catch {
    /* storage blocked: no prompt, the settings page still turns it on */
  }
  function off() {
    if (ask) {
      window.removeEventListener('pointerdown', ask);
      window.removeEventListener('keydown', ask);
    }
  }
  return () => {
    window.removeEventListener('hearth:chat', onChat);
    off();
  };
}
