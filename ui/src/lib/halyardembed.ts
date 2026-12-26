// Halyard, the desktop and phone mail client, shows the chat with ?embed=1 on the address it opens. Read once, when the page first loads,
// because the chat moves between conversations without that query.
export const halyardAsked: boolean = typeof window !== 'undefined' && new URLSearchParams(window.location.search).get('embed') === '1';
