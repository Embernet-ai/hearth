<script lang="ts">
  import { halyardAsked } from '../lib/halyardembed';
  import { clock as companyClock, dayKey, dateOnly, stamp as companyStamp } from '../lib/companytime';
  import Avatar from './Avatar.svelte';
  // The channel: a rail of channels with unread counts, the conversation with threads, reactions, media, GIFs and link previews, and
  // a composer. It talks to /chat/api/*, which sits on the same channels service the page always used.
  import { onMount, onDestroy, tick, untrack } from 'svelte';
  import { layer, pasteTarget, shortcut } from '../lib/kbd';
  import EmojiPicker from './EmojiPicker.svelte';
  import Icon from '../vendor/ember-ui/svelte/Icon.svelte';
  import Dialog from '../vendor/ember-ui/svelte/Dialog.svelte';
  import ContextMenu from './ContextMenu.svelte';
  import ChatEvent from './ChatEvent.svelte';
  import { anchored } from '../lib/anchored';
  import { enterAction, mentionAt } from '../lib/chatkeys';
  import ChatMeetings from './ChatMeetings.svelte';
  import ChatBooking from './ChatBooking.svelte';
  import { renderChat, wrapSelection, sizeSelection, SIZES, type Mark } from '../lib/chatfmt';
  import { withEmoji, emojiImg, emojiOnly, textWithEmoji } from '../lib/emojiimg';

  let { dot }: { dot: any } = $props();
  const ch = $derived(dot?.Channel ?? {});
  const chId: string = $derived(String(ch?.ID ?? ''));
  const archived = $derived(!!ch?.ArchivedAt);
  const isDM = $derived(ch?.Kind === 'dm');
  // One person on the other end is a call; more than one is a conversation with a meeting and a huddle.
  const oneToOne = $derived(isDM && (ch?.Peers?.length ?? 0) === 1);
  // Framed by EmberOps or Thoth, a call opens in its own tab: a frame has no camera, microphone or screen share unless its parent grants them.
  const framed = typeof window !== 'undefined' && window.self !== window.top;
  const title = $derived(isDM ? (ch?.Peers ?? []).join(', ') || 'Direct message' : ch?.Name);
  // A room is a custom channel any person made; the company channels, a department's and a direct message are not.
  const isRoom = $derived(!!ch?.Room);
  // The Machine is locked: people read it and react to it, and only the system posts.
  const locked = $derived(!!ch?.System);
  // A restricted channel (Announcements) is read and reacted to by every member, and posted in only by the people on its list.
  const restricted = $derived(!!ch?.Restricted);
  const canPost = $derived(!!chId && !!ch?.Member && !archived && !locked && ch?.CanPost !== false);
  const archivedView = $derived(!!dot?.ArchivedView);

  let msgs: any[] = $state([]);
  let more = $state(false);
  let loading = $state(true);
  let err = $state('');
  const fromPage = (l: any[]) => (l ?? []).map((c: any) => ({ id: c.ID, name: c.Name, topic: c.Topic, private: c.Visibility === 'private', member: c.Member, unread: c.Unread, kind: c.Kind, system: !!c.System, room: !!c.Room, restricted: !!c.Restricted, peers: c.Peers ?? [], peersReal: c.PeersReal ?? [], slug: c.Slug, lastLine: c.LastLine, lastAt: c.LastAt }));
  let railList: any[] = $state(untrack(() => (dot?.ArchivedView ? [] : fromPage(dot?.Channels))));
  let thread: any = $state(null);
  let replies: any[] = $state([]);
  let editing: string | null = $state(null);
  let editText = $state('');
  let draft = $state('');
  let pending: any[] = $state([]);
  let uploading = $state(0);
  let gif: any = $state(null);
  let showGifs = $state(false);
  let gifQ = $state('');
  let gifs: any[] = $state([]);
  let gifsOn = $state(true);
  let people: any[] = $state([]);
  let mention: any[] = $state([]);
  let query = $state('');
  let hits: any[] | null = $state(null);
  let lightbox: any = $state(null);
  let recording = $state(false);
  let recMs = $state(0);
  let recWave: number[] = $state([]);
  let undo: string | null = $state(null);
  let settings: any = $state({ maxImageMb: 25, maxVideoMb: 500, maxVoiceSecs: 600, gifRating: 'r', gifEnabled: true, admin: false, canManageRooms: false, meetings: false });
  let showSettings = $state(false);
  // A nickname shows wherever chat shows a name, and the person's own name shows on hover.
  const real = (shown: string | undefined, own: string | undefined) => (own && own !== shown ? own : undefined);
  const realList = (shown: string[] | undefined, own: string[] | undefined) => (own && own.join(', ') !== (shown ?? []).join(', ') ? own.join(', ') : undefined);
  let nickPanel = $state(false);
  let nickMe: any = $state(null);
  let nickWho = $state('');
  let nickText = $state('');
  let nickMsg = $state('');
  const nickTarget = $derived(nickWho === nickMe?.id || !nickWho ? nickMe : people.find((p) => p.id === nickWho));
  async function openNick(e?: Event) {
    (e?.currentTarget as HTMLElement | null)?.closest('details')?.removeAttribute('open');
    nickMsg = '';
    try { nickMe = await j('/chat/api/nicknames'); nickWho = nickMe.me.id; nickText = nickMe.me.nickname; nickMe = { ...nickMe.me, admin: nickMe.admin, max: nickMe.max }; nickPanel = true; } catch (er: any) { err = er.message; }
  }
  function pickNick() { const t = nickWho === nickMe.id ? nickMe : people.find((p) => p.id === nickWho); nickText = t?.nickname ?? ''; nickMsg = ''; }
  async function saveNick(clear = false) {
    nickMsg = '';
    try {
      const r = await j(`/chat/api/people/${nickWho}/nickname`, { method: 'PUT', body: JSON.stringify({ nickname: clear ? '' : nickText }) });
      if (r.id === nickMe.id) nickMe = { ...nickMe, nickname: r.nickname, name: r.name };
      else people = people.map((p) => (p.id === r.id ? { ...p, nickname: r.nickname, name: r.name } : p));
      nickText = r.nickname; nickMsg = r.nickname ? 'Saved.' : 'Cleared.';
      await loadRail(); if (chId) { await loadLatest(true); try { setMembers((await j(`/chat/api/channels/${chId}/members`)).members); } catch { /* members keep what they had */ } }
    } catch (er: any) { nickMsg = er.message; }
  }
  // Only a Hearth admin, or somebody given Manage rooms, makes and runs rooms; everybody in one reads it, posts in it and leaves it. The server refuses anybody else.
  const runsRooms = $derived(!!settings.canManageRooms);
  let areas: any[] = $state([]);
  async function openSettings() { showSettings = !showSettings; if (showSettings && settings.admin && !areas.length) { try { areas = (await j('/chat/api/areas')).areas; } catch { /* the form stays empty */ } } }
  async function markDept(a: any) { try { await j(`/spaces/${a.id}/department`, { method: 'POST', body: new URLSearchParams({ department: a.department ? '' : 'on' }) }); a.department = !a.department; areas = [...areas]; await loadRail(); } catch (e: any) { err = e.message; } }
  // The Machine's panel: when the daily report check runs, which days, the time zone, and the company holidays.
  let pPanel = $state(false);
  let posters: { id: string; name: string }[] = $state([]);
  let pAdd = $state('');
  let pMsg = $state('');
  async function openPosters(e?: Event) {
    (e?.currentTarget as HTMLElement | null)?.closest('details')?.removeAttribute('open'); pPanel = !pPanel; pMsg = '';
    if (pPanel) { try { posters = (await j('/chat/api/channels/' + chId + '/posters')).posters; } catch (er: any) { pMsg = er.message; } }
  }
  async function savePosters() {
    pMsg = '';
    try { posters = (await j('/chat/api/channels/' + chId + '/posters', { method: 'PUT', body: JSON.stringify({ people: posters.map((p) => p.id) }) })).posters; pMsg = 'Saved.'; } catch (er: any) { pMsg = er.message; }
  }
  function addPoster() { const p = people.find((x) => x.id === pAdd); if (p && !posters.some((x) => x.id === p.id)) posters = [...posters, { id: p.id, name: p.name }]; pAdd = ''; }
  let mPanel = $state(false);
  let mach: any = $state(null);
  let mDays: boolean[] = $state([false, true, true, true, true, true, false]);
  let mHol = $state({ day: '', name: '' });
  let mMsg = $state('');
  const DAYS = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'];
  const mJob = $derived((mach?.jobs ?? []).find((x: any) => x.key === 'daily-reports'));
  async function loadMachine() {
    mach = await j('/chat/api/machine');
    const job = (mach.jobs ?? []).find((x: any) => x.key === 'daily-reports');
    if (job) { mDays = DAYS.map((_, i) => (job.days ?? []).includes(i)); mRun = job.run_at; mOn = job.enabled; }
    mTz = mach.settings.timezone;
  }
  let mRun = $state('08:00');
  let mOn = $state(true);
  let mTz = $state('America/New_York');
  async function openMachine(e?: Event) { (e?.currentTarget as HTMLElement | null)?.closest('details')?.removeAttribute('open'); mPanel = !mPanel; mMsg = ''; if (mPanel) { try { await loadMachine(); } catch (e: any) { err = e.message; mPanel = false; } } }
  async function saveMachine() {
    mMsg = '';
    try {
      if (mJob) await j('/chat/api/machine/job', { method: 'POST', body: JSON.stringify({ id: mJob.id, runAt: mRun, days: mDays.map((on, i) => (on ? i : -1)).filter((i) => i >= 0), enabled: mOn }) });
      await j('/chat/api/machine/settings', { method: 'POST', body: JSON.stringify({ enabled: true, timezone: mTz }) });
      await loadMachine(); mMsg = 'Saved.';
    } catch (e: any) { mMsg = e.message; }
  }
  async function holiday(remove: boolean, day: string, name = '') {
    mMsg = '';
    try { await j('/chat/api/machine/holiday', { method: 'POST', body: JSON.stringify({ day, name, remove }) }); if (!remove) mHol = { day: '', name: '' }; await loadMachine(); } catch (e: any) { mMsg = e.message; }
  }
  let membersOpen = $state(false);
  let lastRead: string | null = $state(null);
  let emojiOpen = $state(false);
  let replyEmojiOpen = $state(false);
  let replyTa: HTMLTextAreaElement | undefined = $state();
  let chip = $state('all');
  const listOnly = $derived(!chId && !dot?.ChatPane);
  let scroller: HTMLElement | undefined = $state();
  let fileInput: HTMLInputElement | undefined = $state();
  let ta: HTMLTextAreaElement | undefined = $state();
  let nearBottom = true;
  let fresh = $state(0);
  let dragging = $state(false);
  let newDM = $state(false);
  let dmQ = $state('');
  let dmPick: any[] = $state([]);
  const dmMatches = $derived(people.filter((p) => !dmPick.some((x) => x.id === p.id) && (p.name + ' ' + p.handle + ' ' + (p.real ?? '')).toLowerCase().includes(dmQ.toLowerCase())).slice(0, 8));
  async function startDM() { if (!dmPick.length) return; try { const d = await j('/dm', { method: 'POST', body: JSON.stringify({ people: dmPick.map((p) => p.id) }) }); location.assign('/channels/' + d.id); } catch (e: any) { err = e.message; } }
  let sel: string | null = $state(null);

  // ---- rooms: custom channels any person makes. Made from the plus beside Rooms; people are added and removed, and the room renamed and left,
  // from the room's own header.
  let newRoom = $state(false);
  let roomName = $state('');
  let roomQ = $state('');
  let roomPick: any[] = $state([]);
  let roomBusy = $state(false);
  const roomMatches = $derived(people.filter((p) => !roomPick.some((x) => x.id === p.id) && (p.name + ' ' + p.handle + ' ' + (p.real ?? '')).toLowerCase().includes(roomQ.toLowerCase())).slice(0, 8));
  async function makeRoom() {
    if (!roomName.trim() || roomBusy) return;
    roomBusy = true;
    try { const d = await j('/chat/api/rooms', { method: 'POST', body: JSON.stringify({ name: roomName, people: roomPick.map((p) => p.id) }) }); location.assign('/chat/' + d.id); } catch (e: any) { err = e.message; roomBusy = false; }
  }
  let archivedRooms: any[] | null = $state(null);
  async function toggleArchivedRooms() {
    if (archivedRooms) { archivedRooms = null; return; }
    try { archivedRooms = fromPage((await j('/chat/api/channels?archived=1')).channels.map((c: any) => ({ ID: c.id, Name: c.name, Topic: c.topic, Visibility: c.private ? 'private' : 'public', Member: c.member, Unread: 0, Kind: c.kind, System: c.system, Room: c.room, Restricted: c.restricted, Peers: c.peers, PeersReal: c.peersReal, Slug: c.slug, LastLine: c.lastLine, LastAt: c.lastAt }))).filter((c: any) => c.room && c.member); } catch (e: any) { err = e.message; }
  }
  // Who is in the room, kept fresh after an add or a remove without reloading the page.
  let memberNow: any[] | null = $state(null);
  $effect(() => { chId; memberNow = null; renaming = false; });
  // In Halyard on a computer, a conversation opens ready to type in, as a chat window does. A phone keeps its keyboard down until a tap.
  $effect(() => { chId; if (halyardAsked && ta && typeof matchMedia === 'function' && !matchMedia('(pointer: coarse)').matches) tick().then(() => ta?.focus()); });
  // a huddle going on in this conversation, looked for when it opens and every twenty seconds while it stays open
  let huddle: any = $state(null);
  $effect(() => {
    const id = chId;
    huddle = null;
    if (!id || !settings.meetings) return;
    const look = async () => { try { const r = await fetch('/meetings/channel/' + id, { credentials: 'same-origin', headers: { Accept: 'application/json' } }); if (r.ok && id === chId) huddle = await r.json(); } catch { /* the next look tries again */ } };
    look();
    const t = setInterval(look, 20000);
    return () => clearInterval(t);
  });
  const memberList = $derived(memberNow ?? dot?.ChannelMembers ?? []);
  let addPick = $state('');
  let renaming = $state(false);
  let renameTo = $state('');
  const setMembers = (l: any[]) => { memberNow = l.map((m: any) => ({ PrincipalID: m.id, Name: m.name, Real: m.real, Role: m.role })); };
  async function addToRoom() {
    if (!addPick) return;
    try { setMembers((await j(`/chat/api/channels/${chId}/members`, { method: 'POST', body: JSON.stringify({ people: [addPick] }) })).members); addPick = ''; } catch (e: any) { err = e.message; }
  }
  async function removeFromRoom(p: any) {
    try { await j(`/chat/api/channels/${chId}/members/remove`, { method: 'POST', body: JSON.stringify({ person: p.PrincipalID }) }); setMembers((await j(`/chat/api/channels/${chId}/members`)).members); } catch (e: any) { err = e.message; }
  }
  function openRename(e?: Event) { (e?.currentTarget as HTMLElement | null)?.closest('details')?.removeAttribute('open'); renameTo = ch.Name ?? ''; renaming = true; }
  async function renameRoom() {
    if (!renameTo.trim()) return;
    try { await j(`/chat/api/channels/${chId}/rename`, { method: 'POST', body: JSON.stringify({ name: renameTo }) }); location.reload(); } catch (e: any) { err = e.message; }
  }
  async function archiveRoom(on: boolean, e?: Event) {
    (e?.currentTarget as HTMLElement | null)?.closest('details')?.removeAttribute('open');
    try { await j(`/chat/api/channels/${chId}/archived`, { method: 'POST', body: JSON.stringify({ archived: on }) }); location.assign(on ? '/chat' : '/chat/' + chId); } catch (er: any) { err = er.message; }
  }

  const QUICK = ['👍', '❤️', '😂', '🎉', '👀', '🙏', '🔥', '✅'];

  async function j(url: string, init?: RequestInit) {
    const res = await fetch(url, { credentials: 'same-origin', ...init, headers: { Accept: 'application/json', ...(init?.body && typeof init.body === 'string' ? { 'Content-Type': 'application/json' } : {}) } });
    let body: any = {};
    try { body = await res.json(); } catch { /* no body */ }
    if (!res.ok) throw new Error(body.error || `That did not work (${res.status}).`);
    return body;
  }

  async function loadLatest(keepScroll = false) {
    try {
      const d = await j(`/chat/api/channels/${chId}/messages?limit=50${holdUnread ? '&peek=1' : ''}`);
      if (lastRead === null && d.lastRead) lastRead = d.lastRead;
      const mine = new Set(msgs.map((m) => m.id));
      const added = d.messages.filter((m: any) => !mine.has(m.id)).length;
      msgs = msgs.length > 50 ? [...msgs.filter((m) => m.createdAt < d.messages[0]?.createdAt), ...d.messages] : d.messages;
      if (!keepScroll) more = d.more;
      if (nearBottom) { await tick(); toBottom(); } else if (added) { fresh += added; }
    } catch (e: any) { err = e.message; } finally { loading = false; }
  }
  async function older() {
    if (!msgs.length) return;
    const top = scroller?.scrollHeight ?? 0;
    const d = await j(`/chat/api/channels/${chId}/messages?limit=50&before=${encodeURIComponent(msgs[0].createdAt)}`);
    msgs = [...d.messages, ...msgs];
    more = d.more;
    await tick();
    if (scroller) scroller.scrollTop = scroller.scrollHeight - top;
  }
  function toBottom() { if (scroller) scroller.scrollTop = scroller.scrollHeight; fresh = 0; }
  function onScroll() {
    if (!scroller) return;
    nearBottom = scroller.scrollHeight - scroller.scrollTop - scroller.clientHeight < 120;
    if (nearBottom) fresh = 0;
    seeLine();
  }
  // How this person wants to hear about the open conversation: every message, only when named, or never. Saved on pick.
  let notifyMode = $state('all');
  let mutedUntil: string | null = $state(null);
  let bellOpen = $state(false);
  $effect(() => { const c = railList.find((x) => x.id === chId); if (c?.notify) notifyMode = c.notify; mutedUntil = c?.mutedUntil ?? null; });
  const muteLive = $derived(!!mutedUntil && new Date(mutedUntil).getTime() > Date.now());
  // What the bell shows: off (muted for a while, or turned off), mentions only, or everything.
  const bellState = $derived(muteLive || notifyMode === 'off' ? 'off' : notifyMode === 'mentions' ? 'mentions' : 'all');
  const bellLabel = $derived(muteLive ? 'Muted until ' + companyClock(mutedUntil ?? "") : bellState === 'off' ? 'Notifications are off' : bellState === 'mentions' ? 'Only when I am named' : 'All messages');
  async function setNotify(mode: string, until?: Date) {
    const was = { mode: notifyMode, until: mutedUntil };
    bellOpen = false;
    const u = until ? until.toISOString() : null;
    if (mode !== 'mute') notifyMode = mode;
    mutedUntil = u;
    try {
      await j(`/chat/api/channels/${chId}/notify`, { method: 'POST', body: JSON.stringify(until ? { mode: 'mute', until: u } : { mode }) });
      railList = railList.map((c) => (c.id === chId ? { ...c, notify: notifyMode, mutedUntil: u } : c));
    } catch (e: any) { notifyMode = was.mode; mutedUntil = was.until; err = e.message; }
  }
  // One click steps the bell through all messages, only when I am named, and off. A right-click or a long press opens the timed mutes.
  let bellTip = $state(false);
  let bellTipTimer: any;
  let bellLong = false;
  let bellPress: any = null;
  async function stepBell() {
    if (bellLong) { bellLong = false; return; }
    const next = bellState === 'all' ? 'mentions' : bellState === 'mentions' ? 'off' : 'all';
    await setNotify(next);
    bellTip = true; clearTimeout(bellTipTimer); bellTipTimer = setTimeout(() => (bellTip = false), 1800);
  }
  function bellPressStart(e: PointerEvent) { if (e.pointerType === 'mouse') return; bellPressEnd(); bellPress = setTimeout(() => { bellLong = true; bellPress = null; bellOpen = true; }, 480); }
  function bellPressEnd() { if (bellPress) { clearTimeout(bellPress); bellPress = null; } }
  const inHours = (h: number) => new Date(Date.now() + h * 3600000);
  function tomorrowMorning() { const d = new Date(); d.setDate(d.getDate() + 1); d.setHours(8, 0, 0, 0); return d; }
  $effect(() => { if (bellOpen) return layer(() => (bellOpen = false)); });
  function outside(e: MouseEvent) { if (bellOpen && !(e.target as HTMLElement).closest('.bellwrap')) bellOpen = false; if (mctx && Date.now() - ctxAt > 500 && !(e.target as HTMLElement).closest('.ctxpt')) closeCtx(); }

  // ---- the message menu: right-click, or a long press on a phone
  let mctx: { m: any; x: number; y: number; inThread: boolean; picked: string } | null = $state(null);
  let ctxReact = $state(false);
  let forwarding: any = $state(null);
  let forwardOpen = $state(false);
  let eventFor: string | null = $state(null);
  let forwardQ = $state('');
  let note: { text: string; href?: string } | null = $state(null);
  let noteTimer: any;
  function say(text: string, href?: string) { note = { text, href }; clearTimeout(noteTimer); noteTimer = setTimeout(() => (note = null), 6000); }
  let ctxAt = 0;
  function closeCtx() { mctx = null; ctxReact = false; }
  $effect(() => { if (mctx && ctxReact) return layer(() => closeCtx()); });
  function openCtx(e: { clientX: number; clientY: number }, m: any, inThread = false) {
    const picked = typeof window !== 'undefined' ? (window.getSelection()?.toString() ?? '').trim() : '';
    ctxReact = false; ctxAt = Date.now(); mctx = { m, x: e.clientX, y: e.clientY, inThread, picked };
  }
  function onCtxMenu(e: MouseEvent, m: any, inThread = false) {
    if ((e.target as HTMLElement).closest('a, video, audio, textarea, input, select')) return;
    e.preventDefault(); openCtx(e, m, inThread);
  }
  // A long press opens the same menu on a phone. Moving the finger more than a few pixels is a scroll, not a press.
  let press: { t: any; x: number; y: number } | null = null;
  let pressed = false;
  function pressStart(e: PointerEvent, m: any, inThread = false) {
    if (e.pointerType === 'mouse' || (e.target as HTMLElement).closest('a, video, audio, textarea, input, select, button')) return;
    const x = e.clientX, y = e.clientY;
    pressEnd();
    press = { x, y, t: setTimeout(() => { pressed = true; press = null; openCtx({ clientX: x, clientY: y }, m, inThread); }, 480) };
  }
  function pressMove(e: PointerEvent) { if (press && Math.hypot(e.clientX - press.x, e.clientY - press.y) > 10) pressEnd(); }
  function pressEnd() { if (press) { clearTimeout(press.t); press = null; } }
  async function copy(text: string) {
    try { await navigator.clipboard.writeText(text); say('Copied'); }
    catch { const t = document.createElement('textarea'); t.value = text; document.body.appendChild(t); t.select(); try { document.execCommand('copy'); say('Copied'); } catch { err = 'Copying did not work here.'; } t.remove(); }
  }
  const plain = (b: string) => (b ?? '').replace(/\u200b/g, '').trim();
  const msgLink = (m: any) => `${location.origin}/chat/${chId}?m=${m.id}`;
  const msgItems = $derived.by(() => {
    const c = mctx; if (!c) return [];
    const m = c.m;
    const out: { id: string; label: string; danger?: boolean; sep?: boolean }[] = [{ id: 'react', label: 'React' }];
    if (canPost && !c.inThread) out.push({ id: 'reply', label: 'Reply in thread' });
    out.push({ id: 'text', label: c.picked ? 'Copy selection' : 'Copy text' });
    if (!c.inThread) out.push({ id: 'link', label: 'Copy link to message' });
    if (!c.inThread && ch.Member && !archived) out.push({ id: 'pin', label: m.pinned ? 'Unpin' : 'Pin to conversation' });
    if (!c.inThread && ch.Member) out.push({ id: 'unread', label: 'Mark unread from here' });
    let sep = true;
    if (!c.inThread) { out.push({ id: 'forward', label: 'Forward', sep }); sep = false; }
    out.push({ id: 'task', label: 'Make a task', sep }); sep = false;
    out.push({ id: 'event', label: 'Make a calendar event' });
    sep = true;
    if (m.mine && !locked && !c.inThread) { out.push({ id: 'edit', label: 'Edit', sep }); sep = false; }
    if (!locked && !c.inThread && (m.mine || ch.Member)) out.push({ id: 'delete', label: 'Delete', danger: true, sep });
    return out;
  });
  async function ctxDo(what: string) {
    const c = mctx; if (!c) return; const m = c.m;
    if (what === 'react') { ctxReact = true; return; }
    closeCtx();
    try {
      if (what === 'reply') await openThread(m);
      else if (what === 'text') await copy(c.picked || plain(m.body));
      else if (what === 'link') await copy(msgLink(m));
      else if (what === 'pin') { await j(`/chat/api/messages/${m.id}/pin`, { method: 'POST', body: JSON.stringify({ pinned: !m.pinned }) }); await loadLatest(true); say(m.pinned ? 'Unpinned' : 'Pinned to this conversation'); }
      else if (what === 'unread') {
        await j(`/chat/api/messages/${m.id}/unread`, { method: 'POST' });
        holdUnread = true; lastRead = new Date(new Date(m.createdAt).getTime() - 1).toISOString();
        await loadRail(); say('Marked unread from here');
      }
      else if (what === 'edit') startEdit(m);
      else if (what === 'delete') await remove(m);
      else if (what === 'forward') { forwarding = m; forwardQ = ''; forwardOpen = true; }
      else if (what === 'event') eventFor = m.id;
      else if (what === 'task') { const t = await j(`/chat/api/messages/${m.id}/task`, { method: 'POST' }); say('Task made: ' + t.title, t.url); }
    } catch (e: any) { err = e.message; }
  }
  function ctxReactPick(emoji: string) { const m = mctx?.m; closeCtx(); if (m) react(m, emoji); }
  const forwardTargets = $derived(railList.filter((c) => c.member && !c.system && c.canPost !== false && (c.name ?? c.peers?.join(', ') ?? '').toLowerCase().includes(forwardQ.trim().toLowerCase())));
  async function forwardTo(c: any) {
    const m = forwarding; forwardOpen = false; forwarding = null; if (!m) return;
    try { await j(`/chat/api/messages/${m.id}/forward`, { method: 'POST', body: JSON.stringify({ channel: c.id }) }); say('Forwarded to ' + (c.kind === 'dm' ? (c.peers ?? []).join(', ') : '#' + c.name), '/chat/' + c.id); } catch (e: any) { err = e.message; }
  }
  const pinned = $derived(msgs.filter((m) => m.pinned));
  let pinAt = 0;
  async function nextPin() { if (!pinned.length) return; const m = pinned[pinAt++ % pinned.length]; await jumpTo(m.id); }
  let holdUnread = false;
  async function loadRail() { try { railList = (await j('/chat/api/channels')).channels; } catch { /* the rail keeps what it had */ } }
  const onRefresh = () => { if (chId) loadLatest(true); loadRail(); if (thread) openThread(thread, true); };

  // A join link in a message opens in its own tab when this chat is framed, for the same reason the buttons do.
  $effect(() => {
    if (!framed) return;
    const go = (e: MouseEvent) => { const a = (e.target as HTMLElement | null)?.closest?.('a.huddle-join') as HTMLAnchorElement | null; if (a) { e.preventDefault(); window.open(a.href, '_blank', 'noopener'); } };
    document.addEventListener('click', go);
    return () => document.removeEventListener('click', go);
  });

  onMount(async () => {
    window.addEventListener('hearth:refresh', onRefresh);
    try { settings = await j('/chat/api/settings'); gifsOn = settings.gifEnabled; } catch { /* defaults */ }
    try { people = (await j('/chat/api/people')).people; } catch { /* no picker */ }
    // The page hands over the rail without each conversation's bell, so read it once from the server: the bell shows what was saved, not all messages, after a reload.
    loadRail();
    if (chId) await loadLatest(); else loading = false;
    const jm = typeof location !== 'undefined' ? new URLSearchParams(location.search).get('m') : null;
    if (chId && jm) await jumpTo(jm);
  });
  onDestroy(() => { if (typeof window !== 'undefined') window.removeEventListener('hearth:refresh', onRefresh); });

  // ---- text
  // Bold, italic, underline, strikethrough, size, code, links and mentions: lib/chatfmt.ts, the same marks the server renders.
  const html = (b: string) => withEmoji(renderChat(b));
  const clock = (iso: string) => companyClock(iso);
  function dayLabel(iso: string) {
    const d = new Date(iso), n = new Date();
    const y = new Date(n.getTime() - 86400000);
    return dayKey(d) === dayKey(n) ? 'Today' : dayKey(d) === dayKey(y) ? 'Yesterday' : dateOnly(d, { weekday: 'long', month: 'long', day: 'numeric', year: dayKey(d).slice(0, 4) === dayKey(n).slice(0, 4) ? undefined : 'numeric' });
  }
  const rows = $derived.by(() => {
    const out: any[] = []; let last = '', prev: any = null, newShown = false;
    for (const m of msgs) {
      const d = dayKey(m.createdAt);
      if (d !== last) { out.push({ day: dayLabel(m.createdAt), key: 'd' + d }); last = d; prev = null; }
      const joined = !locked && prev && prev.authorId === m.authorId && new Date(m.createdAt).getTime() - new Date(prev.createdAt).getTime() < 5 * 60000;
      if (lastRead && !m.mine && !newShown && new Date(m.createdAt) > new Date(lastRead)) { out.push({ fresh: true, key: 'new' }); newShown = true; prev = null; }
      out.push({ m, joined: joined && !(out[out.length - 1] as any)?.fresh, key: m.id }); prev = m;
    }
    return out;
  });
  const initials = (n: string) => (n || '?').split(/\s+/).map((x) => x[0]).slice(0, 2).join('').toUpperCase();

  // ---- the list
  const hue = (n: string) => { let h = 0; for (const c of n || '?') h = (h * 31 + c.charCodeAt(0)) % 360; return h; };
  const tint = (n: string) => `background: color-mix(in srgb, hsl(${hue(n)} 70% 50%) 28%, var(--panel)); color: var(--fg)`;
  const stamp = (iso: string | null) => { if (!iso) return ''; return dayKey(iso) === dayKey(new Date()) ? clock(iso) : dateOnly(iso, { month: 'short', day: 'numeric' }); };
  // Company: the channel everybody is in, Announcements (everybody reads it, a few post) and The Machine.
  const companyRows = $derived([...railList.filter((c) => c.slug === 'everyone' && !c.system), ...railList.filter((c) => c.slug === 'announcements' && !c.system), ...railList.filter((c) => c.system)]);
  const departments = $derived(railList.filter((c) => c.kind === 'department' && c.slug !== 'everyone' && !c.system).sort((a, b) => a.name.localeCompare(b.name)));
  const plainChannels = $derived(railList.filter((c) => c.kind !== 'dm' && c.kind !== 'department' && !c.system && c.slug !== 'everyone' && c.slug !== 'announcements').sort((a, b) => a.name.localeCompare(b.name)));
  const dmsSorted = $derived([...railList.filter((c) => c.kind === 'dm')].sort((a, b) => (b.lastAt || '').localeCompare(a.lastAt || '')));
  const showDepts = $derived(chip === 'all' || chip === 'unread' || chip === 'departments');
  const showDMs = $derived(chip === 'all' || chip === 'unread' || chip === 'people');
  const unreadOnly = (l: any[]) => (chip === 'unread' ? l.filter((c) => c.unread > 0) : l);
  const memberNames = $derived(memberList.map((m: any) => m.Name as string));
  function fmt(mark: Mark) { applyFmt(ta, () => draft, (v) => (draft = v), (t, a, b) => wrapSelection(t, a, b, mark)); }
  // The thread reply box takes the same full picker as the composer: the emoji lands where the cursor is.
  function addReplyEmoji(e: string) {
    const a = replyTa?.selectionStart ?? replyDraft.length, b = replyTa?.selectionEnd ?? replyDraft.length;
    replyDraft = replyDraft.slice(0, a) + e + replyDraft.slice(b); replyEmojiOpen = false;
    tick().then(() => { replyTa?.focus(); replyTa?.setSelectionRange(a + e.length, a + e.length); });
  }
  function addEmoji(e: string) {
    const a = ta?.selectionStart ?? draft.length, b = ta?.selectionEnd ?? draft.length;
    draft = draft.slice(0, a) + e + draft.slice(b); emojiOpen = false;
    tick().then(() => { if (ta) { ta.style.height = 'auto'; ta.style.height = Math.min(ta.scrollHeight, 200) + 'px'; ta.focus(); ta.setSelectionRange(a + e.length, a + e.length); } });
  }
  // The same formatting for the composer and the thread reply box: toolbar buttons and Ctrl/Cmd+B, I, U and Shift+X.
  function applyFmt(el: HTMLTextAreaElement | undefined, get: () => string, set: (v: string) => void, f: (t: string, a: number, b: number) => { text: string; start: number; end: number }) {
    if (!el) return;
    const r = f(get(), el.selectionStart, el.selectionEnd);
    set(r.text);
    tick().then(() => { el.focus(); el.setSelectionRange(r.start, r.end); });
  }
  const FMT_KEYS: Record<string, Mark> = { b: 'bold', i: 'italic', u: 'underline', x: 'strike' };
  function fmtKey(e: KeyboardEvent, parent = ''): boolean {
    if (!(e.ctrlKey || e.metaKey) || e.altKey || e.isComposing) return false;
    const k = e.key.toLowerCase();
    const mark = k === 'x' ? (e.shiftKey ? 'strike' : null) : e.shiftKey ? null : FMT_KEYS[k];
    if (!mark) return false;
    e.preventDefault();
    const el = e.target as HTMLTextAreaElement;
    if (parent) applyFmt(el, () => replyDraft, (v) => (replyDraft = v), (t, a, b) => wrapSelection(t, a, b, mark));
    else applyFmt(el, () => draft, (v) => (draft = v), (t, a, b) => wrapSelection(t, a, b, mark));
    return true;
  }
  let sizePick = $state('');
  function setSize(size: string) {
    applyFmt(ta, () => draft, (v) => (draft = v), (t, a, b) => sizeSelection(t, a, b, size === 'normal' ? '' : size));
    sizePick = '';
  }
  let reactPicker: string | null = $state(null);
  function reactWith(m: any, emoji: string) { reactPicker = null; react(m, emoji); }

  // ---- posting
  async function send(parent = '') {
    const text = parent ? replyDraft : draft;
    const atts = parent ? [] : pending;
    if (!text.trim() && !atts.length && !(gif && !parent)) return;
    try {
      await j(`/chat/api/channels/${chId}/messages`, { method: 'POST', body: JSON.stringify({ body: text, parent, attachments: atts.map((a) => ({ id: a.id, kind: a.kind, durationMs: a.durationMs, waveform: a.waveform })), gif: parent ? null : gif }) });
      mention = [];
      if (parent) { replyDraft = ''; await openThread(thread, true); } else { draft = ''; pending = []; gif = null; showGifs = false; nearBottom = true; }
      await loadLatest(true); loadRail();
      if (ta) { ta.style.height = ''; ta.focus(); }
    } catch (e: any) { err = e.message; }
  }
  function key(e: KeyboardEvent, parent = '') {
    if (fmtKey(e, parent)) return;
    const el = e.target as HTMLTextAreaElement;
    // a list left from text that is gone must not take the Enter that sends
    if (mention.length && mentionAt(el.value, el.selectionStart ?? el.value.length) === null) mention = [];
    const open = !parent && mention.length > 0;
    if (open && e.key === 'Tab' && !e.isComposing) { e.preventDefault(); pick(mention[0]); return; }
    const act = enterAction(e, open);
    if (act === 'pick') { e.preventDefault(); pick(mention[0]); return; }
    if (act === 'send') { e.preventDefault(); send(parent); return; }
    if (e.key === 'Escape') { mention = []; showGifs = false; }
  }
  function typing(e: Event) {
    const t = e.target as HTMLTextAreaElement;
    t.style.height = 'auto'; t.style.height = Math.min(t.scrollHeight, 200) + 'px';
    const before = t.value.slice(0, t.selectionStart);
    const m = /(?:^|\s)@([A-Za-z0-9._-]*)$/.exec(before);
    mention = m ? people.filter((p) => (p.handle + ' ' + p.name + ' ' + (p.real ?? '') + ' ' + (p.nickname ?? '')).toLowerCase().includes(m[1].toLowerCase())).slice(0, 6) : [];
  }
  function pick(p: any) {
    if (!ta) return;
    const pos = ta.selectionStart, before = ta.value.slice(0, pos).replace(/@([A-Za-z0-9._-]*)$/, '@' + p.handle + ' ');
    draft = before + ta.value.slice(pos); mention = []; ta.focus();
  }

  // ---- media
  async function upload(file: File, extra: any = {}) {
    uploading++;
    try {
      const fd = new FormData(); fd.append('file', file, file.name);
      const d = await j('/chat/api/media', { method: 'POST', body: fd });
      pending = [...pending, { ...d, ...extra, local: file.type.startsWith('image/') || file.type.startsWith('video/') ? URL.createObjectURL(file) : '' }];
    } catch (e: any) { err = e.message; } finally { uploading--; }
  }
  function files(list: FileList | File[] | null) { for (const f of Array.from(list ?? [])) upload(f); }
  function paste(e: ClipboardEvent) {
    const f = Array.from(e.clipboardData?.files ?? []);
    if (f.length) { e.preventDefault(); files(f); }
  }
  // The keyboard for this screen: each thing that opens takes a layer, so Escape closes the top-most one only. A file pasted anywhere
  // on the screen (not only in the composer) is attached, when this channel takes posts. Plain text paste is left to the browser.
  $effect(() => { if (lightbox) return layer(() => (lightbox = null)); });
  $effect(() => { if (membersOpen) return layer(() => (membersOpen = false)); });
  $effect(() => { if (emojiOpen) return layer(() => (emojiOpen = false)); });
  $effect(() => { if (replyEmojiOpen) return layer(() => (replyEmojiOpen = false)); });
  $effect(() => { if (reactPicker) return layer(() => (reactPicker = null)); });
  $effect(() => { if (newDM) return layer(() => (newDM = false)); });
  $effect(() => { if (newRoom) return layer(() => (newRoom = false)); });
  $effect(() => { if (showGifs) return layer(() => (showGifs = false)); });
  $effect(() => { if (showSettings) return layer(() => (showSettings = false)); });
  $effect(() => { if (thread) return layer(() => (thread = null)); });
  $effect(() => {
    const off = [
      shortcut({ keys: 'enter', label: 'Send the message', group: 'In Chat' }),
      shortcut({ keys: 'shift+enter', label: 'New line in the message', group: 'In Chat' }),
      shortcut({ keys: 'escape', label: 'Close the thread, picker or preview', group: 'In Chat' }),
      shortcut({ keys: 'alt+shift+arrowdown', label: 'Go to the next channel with unread messages', group: 'In Chat', whileTyping: true, run: () => nextUnread() }),
      shortcut({ keys: 'mod+shift+f', label: 'Search this conversation', group: 'In Chat', whileTyping: true, when: () => !!chId && !listOnly, run: () => void openConvSearch() }),
      pasteTarget({ onfiles: (f) => { if (!canPost) return false; files(f); } }),
    ];
    return () => off.forEach((f) => f());
  });
  function drop(e: DragEvent) { e.preventDefault(); dragging = false; files(e.dataTransfer?.files ?? null); }

  let rec: MediaRecorder | null = null, chunks: Blob[] = [], timer: any, ctx: AudioContext | null = null, raf = 0, startAt = 0, bars: number[] = [];
  async function record() {
    if (recording) { rec?.stop(); return; }
    try {
      const stream = await navigator.mediaDevices.getUserMedia({ audio: true });
      const mime = ['audio/webm;codecs=opus', 'audio/mp4', 'audio/webm'].find((m) => (window as any).MediaRecorder?.isTypeSupported?.(m)) ?? '';
      rec = new MediaRecorder(stream, mime ? { mimeType: mime } : undefined);
      chunks = []; bars = []; recWave = [];
      ctx = new AudioContext(); const an = ctx.createAnalyser(); an.fftSize = 256; ctx.createMediaStreamSource(stream).connect(an);
      const buf = new Uint8Array(an.fftSize); let tick2 = 0;
      const sample = () => { an.getByteTimeDomainData(buf); let peak = 0; for (const v of buf) peak = Math.max(peak, Math.abs(v - 128)); if (++tick2 % 6 === 0) { bars.push(Math.min(100, Math.round(peak / 1.28))); recWave = bars.slice(-48); } raf = requestAnimationFrame(sample); };
      sample();
      rec.ondataavailable = (e) => chunks.push(e.data);
      rec.onstop = async () => {
        cancelAnimationFrame(raf); clearInterval(timer); stream.getTracks().forEach((t) => t.stop()); ctx?.close();
        recording = false;
        const dur = Date.now() - startAt;
        const type = rec?.mimeType || 'audio/webm';
        const blob = new Blob(chunks, { type });
        const ext = type.includes('mp4') ? 'm4a' : 'webm';
        const small = Array.from({ length: 40 }, (_, i) => bars[Math.floor((i / 40) * bars.length)] ?? 0);
        await upload(new File([blob], `voice-message.${ext}`, { type }), { kind: 'voice', durationMs: dur, waveform: small });
      };
      startAt = Date.now(); recMs = 0; recording = true; rec.start();
      timer = setInterval(() => { recMs = Date.now() - startAt; if (recMs / 1000 >= settings.maxVoiceSecs) rec?.stop(); }, 200);
    } catch { err = 'Hearth could not use the microphone. Allow it for this site and try again.'; }
  }
  const mmss = (ms: number) => `${Math.floor(ms / 60000)}:${String(Math.floor(ms / 1000) % 60).padStart(2, '0')}`;

  // ---- gifs
  let gifTimer: any;
  async function loadGifs() {
    try { const d = await j('/chat/api/gifs' + (gifQ.trim() ? '?q=' + encodeURIComponent(gifQ.trim()) : '')); gifs = d.gifs; gifsOn = d.enabled; } catch (e: any) { err = e.message; }
  }
  function openGifs() { showGifs = !showGifs; if (showGifs) loadGifs(); }
  function gifInput() { clearTimeout(gifTimer); gifTimer = setTimeout(loadGifs, 300); }
  function chooseGif(g: any) { gif = { type: 'gif', url: g.url, preview: g.preview, title: g.title, width: g.width, height: g.height, shown: g.previewUrl }; showGifs = false; if (canPost && !draft.trim()) send(); }

  // ---- messages
  async function react(m: any, emoji: string) { try { await j(`/chat/api/messages/${m.id}/reactions`, { method: 'POST', body: JSON.stringify({ emoji }) }); await loadLatest(true); if (thread) openThread(thread, true); } catch (e: any) { err = e.message; } }
  let replyDraft = $state('');
  async function openThread(m: any, quiet = false) { thread = m; if (!quiet) { replyDraft = ''; } try { replies = (await j(`/chat/api/messages/${m.id}/replies`)).messages; } catch (e: any) { err = e.message; } }
  function startEdit(m: any) { editing = m.id; editText = m.body; }
  async function saveEdit(m: any) { try { await j(`/chat/api/messages/${m.id}/edit?channel=${chId}`, { method: 'POST', body: JSON.stringify({ body: editText }) }); editing = null; await loadLatest(true); } catch (e: any) { err = e.message; } }
  async function remove(m: any) { try { await j(`/chat/api/messages/${m.id}/delete?channel=${chId}`, { method: 'POST' }); undo = m.id; setTimeout(() => { if (undo === m.id) undo = null; }, 8000); await loadLatest(true); } catch (e: any) { err = e.message; } }
  async function restore() { if (!undo) return; try { await j(`/chat/api/messages/${undo}/restore?channel=${chId}`, { method: 'POST' }); undo = null; await loadLatest(true); } catch (e: any) { err = e.message; } }

  let sTimer: any;
  let searchBusy = $state(false);
  function searching() { clearTimeout(sTimer); sTimer = setTimeout(async () => { const q = query.trim(); if (!q) { hits = null; searchBusy = false; return; } searchBusy = true; try { const d = (await j('/chat/api/search?q=' + encodeURIComponent(q))).hits; if (q === query.trim()) hits = d; } catch (e: any) { err = e.message; } finally { searchBusy = false; } }, 200); }
  function clearSearch() { query = ''; hits = null; searchBusy = false; }
  // The words the person typed, marked in the excerpt. Escaped first, then only <mark> is put back.
  function marked(text: string, q: string) {
    const safe = text.replace(/[&<>"]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' }[c] as string));
    const words = [...new Set(q.trim().split(/\s+/).filter((w) => w.length > 0))].map((w) => w.replace(/[.*+?^${}()|[\]\\]/g, '\\$&').replace(/[&<>"]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' }[c] as string)));
    if (!words.length) return safe;
    return safe.replace(new RegExp('(' + words.join('|') + ')', 'gi'), '<mark>$1</mark>');
  }
  // Open a found message: in this conversation it scrolls to it, in another it opens that conversation at it.
  async function openHit(e: Event, h: any) {
    if (h.channel !== chId) return;
    e.preventDefault();
    clearSearch();
    await jumpTo(h.id);
  }
  let flash: string | null = $state(null);
  async function jumpTo(id: string) {
    for (let i = 0; i < 20 && !msgs.some((m) => m.id === id) && more; i++) await older();
    await tick();
    const el = scroller?.querySelector(`[data-message="${id}"]`) as HTMLElement | null;
    if (!el) { err = 'That message is older than what is loaded here.'; return; }
    el.scrollIntoView({ block: 'center' });
    flash = id;
    setTimeout(() => { if (flash === id) flash = null; }, 2500);
  }
  // ---- unread: a bar that jumps to where this person left off, "mark all read" on each section of the list, and the key for the next
  // channel with something new. Opening a conversation marks it read on the server; lastRead is where the person had read to before that.
  const lastReadMs = $derived(lastRead ? new Date(lastRead).getTime() : 0);
  const firstUnread = $derived(lastRead ? msgs.find((m) => !m.mine && new Date(m.createdAt).getTime() > lastReadMs) : undefined);
  const unreadCount = $derived(lastRead ? msgs.filter((m) => !m.mine && new Date(m.createdAt).getTime() > lastReadMs).length : 0);
  const olderUnread = $derived(!!lastRead && more && msgs.length > 0 && new Date(msgs[0].createdAt).getTime() > lastReadMs);
  // The bar shows while the "New" line is above what is on screen. Once the line has been in view, or the bar is dismissed or used, it is done.
  let unreadDone = $state(false);
  let lineAbove = $state(false);
  const showBar = $derived(!unreadDone && !!lastRead && (!!firstUnread || olderUnread) && lineAbove);
  function seeLine() {
    if (!scroller) return;
    const line = scroller.querySelector('.newline');
    if (!line) { lineAbove = olderUnread; return; }
    const a = line.getBoundingClientRect(), b = scroller.getBoundingClientRect();
    lineAbove = a.bottom < b.top;
    if (a.bottom >= b.top && a.top <= b.bottom) unreadDone = true;
  }
  $effect(() => { rows; scroller; untrack(() => { tick().then(seeLine); }); });
  async function jumpToUnread() {
    unreadDone = true;
    for (let i = 0; i < 40 && more && msgs.length && new Date(msgs[0].createdAt).getTime() > lastReadMs; i++) await older();
    await tick();
    const line = scroller?.querySelector('.newline') as HTMLElement | null;
    const first = firstUnread;
    if (line && scroller) scroller.scrollTop = Math.max(0, line.offsetTop - 64);
    if (first) { flash = first.id; setTimeout(() => { if (flash === first.id) flash = null; }, 2500); }
  }
  let railNote = $state('');
  let railTimer: any;
  async function markRead(list: any[], label: string) {
    const ids = list.filter((c) => c.unread > 0).map((c) => c.id);
    if (!ids.length) return;
    const was = railList;
    railList = railList.map((c) => (ids.includes(c.id) ? { ...c, unread: 0 } : c));
    try {
      await j('/chat/api/read', { method: 'POST', body: JSON.stringify({ channels: ids }) });
      railNote = `${label}: ${ids.length} ${ids.length === 1 ? 'conversation' : 'conversations'} marked read.`;
      clearTimeout(railTimer); railTimer = setTimeout(() => (railNote = ''), 4000);
    } catch (e: any) { railList = was; err = e.message; }
  }
  // Opens a conversation the way a click on its row does: the app's own link handler keeps it from reloading the page.
  function goTo(id: string) {
    const a = document.querySelector<HTMLAnchorElement>(`a.crow[href="/chat/${id}"]`);
    if (a) a.click(); else location.assign('/chat/' + id);
  }
  // The next conversation with something unread, in the order the list shows them, after the open one and wrapping round.
  function nextUnread() {
    const order = [...companyRows, ...departments, ...plainChannels, ...dmsSorted];
    if (!order.length) return;
    const at = order.findIndex((c) => c.id === chId);
    for (let i = 1; i <= order.length; i++) {
      const c = order[(at + i + order.length) % order.length];
      if (c.id !== chId && c.unread > 0) { goTo(c.id); return; }
    }
    railNote = 'Nothing unread.';
    clearTimeout(railTimer); railTimer = setTimeout(() => (railNote = ''), 3000);
  }

  // ---- search inside this conversation. The same search as the top one, kept to this channel or direct message; a result scrolls to the
  // message where it was said.
  let cs = $state(false);
  let cq = $state('');
  let chits: any[] | null = $state(null);
  let cbusy = $state(false);
  let csel = $state(-1);
  let csBox: HTMLInputElement | undefined = $state();
  let csTimer: any;
  async function openConvSearch() { if (!chId) return; cs = true; await tick(); csBox?.focus(); csBox?.select(); }
  function closeConvSearch() { cs = false; cq = ''; chits = null; csel = -1; cbusy = false; }
  function convSearching() {
    clearTimeout(csTimer);
    csTimer = setTimeout(async () => {
      const q = cq.trim();
      if (!q) { chits = null; cbusy = false; csel = -1; return; }
      cbusy = true;
      try { const d = (await j('/chat/api/search?q=' + encodeURIComponent(q) + '&channel=' + encodeURIComponent(chId))).hits; if (q === cq.trim()) { chits = d; csel = -1; } } catch (e: any) { err = e.message; } finally { cbusy = false; }
    }, 250);
  }
  async function pickHit(i: number) {
    if (!chits?.[i]) return;
    csel = i;
    await jumpTo(chits[i].id);
  }
  function convKey(e: KeyboardEvent) {
    if (!chits?.length) return;
    if (e.key === 'ArrowDown') { e.preventDefault(); pickHit(Math.min(chits.length - 1, csel + 1)); }
    else if (e.key === 'ArrowUp') { e.preventDefault(); pickHit(Math.max(0, csel - 1)); }
    else if (e.key === 'Enter') { e.preventDefault(); pickHit(csel < 0 ? 0 : csel); }
  }
  $effect(() => { if (cs) return layer(closeConvSearch); });
  async function saveSettings() { try { await j('/chat/api/settings', { method: 'POST', body: JSON.stringify(settings) }); showSettings = false; } catch (e: any) { err = e.message; } }

  // ---- voice playback
  let playing: string | null = $state(null);
  let audioEls: Record<string, HTMLAudioElement> = {};
  function play(a: any) {
    const el = audioEls[a.id]; if (!el) return;
    if (playing && playing !== a.id) audioEls[playing]?.pause();
    if (el.paused) { el.play(); playing = a.id; } else { el.pause(); playing = null; }
  }
</script>

{#snippet face(peers: string[])}
  {#if peers.length >= 3}<span class="av cnt" style={tint(peers.join(' '))} aria-label={peers.length + ' people'}>{peers.length}</span>
  {:else if peers.length === 2}<span class="duo" aria-hidden="true"><span class="av" style={tint(peers[0])}>{initials(peers[0])}</span><span class="av" style={tint(peers[1])}>{initials(peers[1])}</span></span>
  {:else}<span class="av" style={tint(peers[0] || '?')} aria-hidden="true">{initials(peers[0] || '?')}</span>{/if}
{/snippet}

{#snippet markAll(list: any[], label: string)}
  {#if !archivedView && list.some((c) => c.unread > 0)}<button type="button" class="markall" aria-label={'Mark all read in ' + label} onclick={() => markRead(list, label)}>Mark all read</button>{/if}
{/snippet}

{#snippet robot()}<svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect x="4" y="8" width="16" height="12" rx="3"/><path d="M12 8V4"/><circle cx="12" cy="3.5" r="1"/><circle cx="9" cy="14" r="1.2" fill="currentColor"/><circle cx="15" cy="14" r="1.2" fill="currentColor"/><path d="M2 13v3M22 13v3"/></svg>{/snippet}
{#snippet videoIcon()}<svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect x="2" y="6" width="14" height="12" rx="2"/><path d="M22 8l-6 4 6 4z"/></svg>{/snippet}
{#snippet huddleIcon()}<svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M4 14v-2a8 8 0 0 1 16 0v2"/><rect x="3" y="14" width="4" height="6" rx="1.5"/><rect x="17" y="14" width="4" height="6" rx="1.5"/></svg>{/snippet}
{#snippet phoneIcon()}<svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M5 4h4l2 5-2.5 1.5a11 11 0 0 0 5 5L15 13l5 2v4a2 2 0 0 1-2 2A16 16 0 0 1 3 6a2 2 0 0 1 2-2z"/></svg>{/snippet}
{#snippet lock()}<svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect x="5" y="11" width="14" height="9" rx="2"/><path d="M8 11V8a4 4 0 018 0v3"/></svg>{/snippet}


<div class="chatapp" class:hasthread={!!thread} class:listonly={listOnly} class:dragging ondragover={(e) => { e.preventDefault(); dragging = canPost; }} ondragleave={() => (dragging = false)} ondrop={drop} role="presentation">
  <aside class="cl" aria-label="Conversations">
    <header class="clhead">
      <h1>Chat</h1>
      <button type="button" class="ib" aria-label="New message" aria-expanded={newDM} onclick={() => (newDM = !newDM)}><svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M12 20h9"/><path d="M16.5 3.5a2.1 2.1 0 013 3L7 19l-4 1 1-4z"/></svg></button>
    </header>
    <nav class="cpanes" aria-label="Meetings and rooms">
      <a class="crow" class:on={dot?.ChatPane === 'meetings'} href="/chat/meetings" data-chat-pane="meetings"><span class="nm">Meetings</span></a>
      <a class="crow" class:on={dot?.ChatPane === 'booking'} href="/chat/booking" data-chat-pane="booking"><span class="nm">Room booking</span></a>
    </nav>
    {#if newDM}
      <div class="dmnew">
        <div class="pend">{#each dmPick as p}<span class="pchip">{p.name}<button type="button" aria-label={'Remove ' + p.name} onclick={() => (dmPick = dmPick.filter((x) => x.id !== p.id))}>×</button></span>{/each}</div>
        <input type="search" placeholder={dmPick.length ? 'Add someone (up to 7 more)' : 'Who do you want to message?'} bind:value={dmQ} aria-label="Find a person" />
        <ul class="dmlist">{#each dmMatches as p}<li><button type="button" onclick={() => { if (dmPick.length < 7) { dmPick = [...dmPick, p]; dmQ = ''; } }}>{p.name} <span class="muted">@{p.handle}</span></button></li>{/each}</ul>
        <button type="button" class="primary" disabled={!dmPick.length} onclick={startDM}>Start conversation</button>
      </div>
    {/if}
    <label class="clsearch"><svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true"><circle cx="11" cy="11" r="7"/><path d="M20 20l-3.5-3.5"/></svg><input id="chat-search" type="search" placeholder="Search messages and people" bind:value={query} oninput={searching} aria-label="Search messages" /></label>
    <div class="chips" role="group" aria-label="Show">
      {#each [['all', 'All'], ['unread', 'Unread'], ['departments', 'Departments'], ['people', 'People']] as [k, l]}<button type="button" class="chipb" class:on={chip === k} aria-pressed={chip === k} onclick={() => (chip = k)}>{l}</button>{/each}
    </div>
    {#if railNote}<p class="railnote" role="status">{railNote}</p>{/if}
    <div class="cllist">
        {#if unreadOnly(companyRows).length && !archivedView && (chip === 'all' || chip === 'unread' || chip === 'departments')}
          <p class="sec secrow">Company<span class="secact">{@render markAll(companyRows, 'Company')}</span></p>
          {#each unreadOnly(companyRows) as c (c.id)}
            <a href={'/chat/' + c.id} class="crow" class:machine={c.system} class:on={c.id === chId} class:hasnew={c.unread > 0}>
              {#if c.system}<span class="mico" aria-hidden="true">{@render robot()}</span>{:else}<span class="hash">#</span>{/if}<span class="nm">{c.name}</span>
              {#if c.system}<span class="lockic" title="Locked: only the system posts here" aria-label="Locked">{@render lock()}</span>{/if}
              {#if c.unread}<span class="badge">{c.unread > 99 ? '99+' : c.unread}</span>{/if}
            </a>
          {/each}
        {/if}
        {#if showDepts && !archivedView && unreadOnly(departments).length}
          <p class="sec secrow">Departments<span class="secact">{@render markAll(departments, 'Departments')}</span></p>
          {#each unreadOnly(departments) as c (c.id)}
            <a href={'/chat/' + c.id} class="crow" class:on={c.id === chId} class:hasnew={c.unread > 0}>
              <span class="hash">#</span><span class="nm">{c.name}</span>
              {#if c.unread}<span class="badge">{c.unread > 99 ? '99+' : c.unread}</span>{/if}
            </a>
          {/each}
        {/if}
        {#if showDepts && !archivedView && (chip !== 'unread' || unreadOnly(plainChannels).length)}
          <p class="sec secrow">Rooms<span class="secact">{@render markAll(plainChannels, 'Rooms')}{#if runsRooms}<button type="button" class="ib sm" aria-label="New room" title="New room" aria-expanded={newRoom} onclick={() => (newRoom = !newRoom)}><svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true"><path d="M12 5v14M5 12h14"/></svg></button>{/if}</span></p>
          {#if newRoom && runsRooms}
            <form class="dmnew roomnew" onsubmit={(e) => { e.preventDefault(); makeRoom(); }} aria-label="New room">
              <input type="text" placeholder="Name the room" aria-label="Room name" maxlength="80" bind:value={roomName} />
              <div class="pend">{#each roomPick as p}<span class="pchip">{p.name}<button type="button" aria-label={'Remove ' + p.name} onclick={() => (roomPick = roomPick.filter((x) => x.id !== p.id))}>×</button></span>{/each}</div>
              <input type="search" placeholder="Add people" bind:value={roomQ} aria-label="Find a person to add" />
              <ul class="dmlist">{#each roomMatches as p}<li><button type="button" onclick={() => { roomPick = [...roomPick, p]; roomQ = ''; }}>{p.name} <span class="muted">@{p.handle}</span></button></li>{/each}</ul>
              <button type="submit" class="primary" disabled={!roomName.trim() || roomBusy}>Create room</button>
            </form>
          {/if}
          {#each unreadOnly(plainChannels) as c (c.id)}
            <a href={'/chat/' + c.id} class="crow" class:on={c.id === chId} class:hasnew={c.unread > 0}>
              <span class="hash">#</span><span class="nm">{c.name}</span>
              {#if c.unread}<span class="badge">{c.unread > 99 ? '99+' : c.unread}</span>{/if}
            </a>
          {:else}{#if chip !== 'unread' && !newRoom}<p class="muted pad small">{runsRooms ? 'Make a room with the plus.' : 'No rooms yet.'}</p>{/if}{/each}
          <button type="button" class="archrow" aria-expanded={!!archivedRooms} onclick={toggleArchivedRooms}>{archivedRooms ? 'Hide archived rooms' : 'Archived rooms'}</button>
          {#if archivedRooms}
            {#each archivedRooms as c (c.id)}
              <a href={'/chat/' + c.id} class="crow archived" class:on={c.id === chId}><span class="hash">#</span><span class="nm">{c.name}</span><span class="tag">archived</span></a>
            {:else}<p class="muted pad small">No archived rooms.</p>{/each}
          {/if}
        {/if}
        {#if showDMs && !archivedView && (chip !== 'unread' || unreadOnly(dmsSorted).length)}
          <p class="sec secrow">Direct messages<span class="secact">{@render markAll(dmsSorted, 'Direct messages')}</span></p>
          {#each unreadOnly(dmsSorted) as c (c.id)}
            <a href={'/chat/' + c.id} class="crow dm" class:on={c.id === chId} class:hasnew={c.unread > 0}>
              {@render face(c.peers)}
              <span class="two"><span class="nm" title={realList(c.peers, c.peersReal)}>{c.peers.join(', ') || 'Direct message'}</span><span class="last">{#if c.lastLine}{@html textWithEmoji(c.lastLine)}{:else}No messages yet{/if}</span></span>
              <span class="when">{stamp(c.lastAt)}{#if c.unread}<span class="badge">{c.unread > 99 ? '99+' : c.unread}</span>{/if}</span>
            </a>
          {:else}<p class="muted pad small">Start one with the pencil above.</p>{/each}
        {/if}
    </div>
  </aside>

  <section class="cv" aria-label="Conversation">
    {#if query.trim()}
      <div class="sres" role="region" aria-label="Search results">
        <header class="shead">
          <h2>Results for <span class="q">{query.trim()}</span></h2>
          <span class="muted small">{searchBusy ? 'Searching' : hits ? hits.length + (hits.length === 1 ? ' message' : ' messages') : ''}</span>
          <button type="button" class="ghost small" onclick={clearSearch}>Close</button>
        </header>
        <div class="slist">
          {#if hits}
            {#each hits as h (h.id)}
              <a class="shit" href={'/chat/' + h.channel + '?m=' + h.id} onclick={(e) => openHit(e, h)}>
                <Avatar id={h.authorId} name={h.author} />
                <span class="sb">
                  <span class="sm"><strong title={real(h.author, h.authorReal)}>{h.author}</strong><span class="sch">{h.channelName}{#if h.archived} · archived{/if}</span><time datetime={h.at} title={companyStamp(h.at)}>{companyStamp(h.at)}</time></span>
                  <span class="sx">{@html marked(h.excerpt.replace(/<\/?b>/g, ''), query)}</span>
                </span>
              </a>
            {:else}<p class="muted pad">Nothing found for that.</p>{/each}
          {:else if searchBusy}<p class="muted pad">Searching</p>{/if}
        </div>
      </div>
    {:else if !chId && dot?.ChatPane === 'meetings'}
      <div class="panewrap"><a class="paneback" href="/chat?list=1">‹ Chat</a><ChatMeetings {dot} /></div>
    {:else if !chId && dot?.ChatPane === 'booking'}
      <div class="panewrap"><a class="paneback" href="/chat?list=1">‹ Chat</a><ChatBooking {dot} /></div>
    {:else if !chId}
      <div class="nothing"><p>Pick a conversation, or start one with the pencil.</p></div>
    {:else}
      <header class="cvhead">
        <a class="back" href="/chat?list=1" aria-label="Conversations">‹</a>
        {#if isDM}{@render face(ch.Peers ?? [])}{/if}
        <div class="ttl"><h2>{#if locked}<span class="mico lg" aria-hidden="true">{@render robot()}</span>{:else if !isDM}# {/if}<span title={isDM ? realList(ch?.Peers, ch?.PeersReal) : undefined}>{title}</span>{#if locked}<span class="lockic" title="Locked: only the system posts here" aria-label="Locked">{@render lock()}</span>{/if}</h2>{#if ch.Topic && !isDM}<p class="muted">{ch.Topic}</p>{/if}</div>
        {#if archived}<span class="tag">archived</span>{/if}
        <span class="grow"></span>
        {#if pinned.length}<button type="button" class="ghost small pinchip" title="Jump to a pinned message" onclick={nextPin}>Pinned {pinned.length}</button>{/if}
        <button type="button" class="ib" aria-label="Search this conversation" title="Search this conversation (Ctrl+Shift+F)" aria-expanded={cs} onclick={() => (cs ? closeConvSearch() : openConvSearch())}><svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true"><circle cx="11" cy="11" r="7"/><path d="M20 20l-3.5-3.5"/></svg></button>
        {#if settings.meetings && ch.Member && !archived && !locked}
          {#if oneToOne}
            <form method="post" action="/meetings" class="inline" data-room-call target={framed ? '_blank' : undefined}><input type="hidden" name="channel" value={chId}><input type="hidden" name="huddle" value="1"><input type="hidden" name="call" value="1"><button type="submit" class="cbtn" title={'Call ' + title + '. It rings them and opens a call'}>{@render phoneIcon()}<span>Call</span></button></form>
          {:else}
            <form method="post" action="/meetings" class="inline" data-room-meeting target={framed ? '_blank' : undefined}><input type="hidden" name="channel" value={chId}><button type="submit" class="cbtn" title="Start a video meeting with this conversation">{@render videoIcon()}<span>Meeting</span></button></form>
            <form method="post" action="/meetings" class="inline" data-room-huddle target={framed ? '_blank' : undefined}><input type="hidden" name="channel" value={chId}><input type="hidden" name="huddle" value="1"><button type="submit" class="cbtn" title="Start a quick voice call in this conversation">{@render huddleIcon()}<span>Huddle</span></button></form>
          {/if}
          {#if huddle?.id}<a class="chip on" href={'/meetings/' + huddle.id + '?audio=1'} target={framed ? '_blank' : undefined} data-huddle-live title={'Started by ' + huddle.by}>{oneToOne ? 'In a call. Join' : 'In a huddle. Join'}</a>{/if}{/if}
        <div class="memwrap">
          <button type="button" class="mstack" aria-expanded={membersOpen} aria-label={'Members, ' + memberNames.length} onclick={() => (membersOpen = !membersOpen)}>
            {#each memberList.slice(0, 3) as p}<Avatar id={p.PrincipalID} name={p.Name} cls="sm" />{/each}
            <span class="count">{memberNames.length}</span>
          </button>
            <div class="pop members" role="dialog" aria-label="Members" hidden={!membersOpen} use:anchored={{ prefer: 'below', align: 'end', key: membersOpen }}>
              <p class="sec">Members</p>
              <ul>{#each memberList as p}<li><Avatar id={p.PrincipalID} name={p.Name} cls="sm" /><span title={real(p.Name, p.Real)}>{p.Name}</span>{#if p.Role === 'admin' && !isRoom} <span class="tag">admin</span>{/if}{#if isRoom && runsRooms && ch.Member && !archived}<button type="button" class="ghost small rm" aria-label={'Remove ' + p.Name} onclick={() => removeFromRoom(p)}>Remove</button>{/if}</li>{/each}</ul>
              {#if isRoom}
                {#if runsRooms && ch.Member && !archived}<div class="invite"><label for="addroom">Add somebody</label>
                  <select id="addroom" bind:value={addPick}><option value="">Choose a person</option>{#each people.filter((x) => !memberList.some((m: any) => m.PrincipalID === x.id)) as p}<option value={p.id}>{p.name}</option>{/each}</select><button type="button" class="primary small" disabled={!addPick} onclick={addToRoom}>Add</button></div>{/if}
              {:else if ch.Member && !archived && !isDM && !locked}
                <form method="post" action={'/chat/' + chId + '/invite'} class="invite"><label for="principal">Add somebody</label>
                  <select id="principal" name="principal">{#each dot?.People ?? [] as p}<option value={p.ID}>{p.Name}</option>{/each}</select><button type="submit" class="primary small">Add</button></form>
              {/if}
              {#if dot?.AttachedDocs?.length}<p class="sec">What this grants</p><ul>{#each dot.AttachedDocs as d}<li><a href={'/documents/' + d.ID}>{d.Title || 'Untitled'}</a> <span class="tag">{d.Kind}</span></li>{/each}</ul>{/if}
            </div>
        </div>
        <details class="toolmore">
          <summary class="ib" aria-label="More">⋯</summary>
          <div class="pop" use:anchored={{ prefer: 'below', align: 'end' }}>
            {#if locked && settings.admin}<button type="button" class="ghost" onclick={(e) => openMachine(e)}>Schedule and holidays</button>{/if}
            {#if restricted && settings.admin}<button type="button" class="ghost" onclick={(e) => openPosters(e)}>Who can post</button>{/if}
            <button type="button" class="ghost" onclick={(e) => openNick(e)}>Chat nickname</button>
            {#if settings.admin && !locked}<button type="button" class="ghost" onclick={openSettings}>Chat settings</button>{/if}
            {#if isRoom && ch.Member}
              {#if runsRooms && !archived}<button type="button" class="ghost" onclick={(e) => openRename(e)}>Rename room</button>{/if}
              {#if !archived}<form method="post" action={'/chat/' + chId + '/leave'} class="inline" data-confirm={'Leave ' + ch.Name + '? You lose access to everything attached to it.'}><button class="ghost" type="submit">Leave room</button></form>{/if}
              {#if runsRooms}<button type="button" class="ghost" onclick={(e) => archiveRoom(!archived, e)}>{archived ? 'Restore room' : 'Archive room'}</button>{/if}
            {:else if ch.Member && !isDM && ch.Kind !== 'department' && !locked}
              <form method="post" action={'/chat/' + chId + '/leave'} class="inline" data-confirm={'Leave ' + ch.Name + '? You lose access to everything attached to it.'}><button class="ghost" type="submit">Leave</button></form>
              <form method="post" action={'/chat/' + chId + (archived ? '/unarchive' : '/archive')} class="inline"><button class="ghost" type="submit">{archived ? 'Restore channel' : 'Archive channel'}</button></form>
            {:else if !ch.Member && !archived}
              <form method="post" action={'/chat/' + chId + '/join'} class="inline"><button class="primary" type="submit">Join</button></form>
            {/if}
          </div>
        </details>
        {#if ch.Member && !archived}
          <div class="bellwrap">
            <button type="button" class={'ib bell ' + bellState} aria-label={'Notifications for this conversation: ' + bellLabel} title={bellLabel + '. Click to change, right-click for timed mutes.'} aria-haspopup="menu" aria-expanded={bellOpen} data-state={bellState} onclick={stepBell} oncontextmenu={(e) => { e.preventDefault(); bellOpen = !bellOpen; }} onpointerdown={bellPressStart} onpointerup={bellPressEnd} onpointercancel={bellPressEnd} onpointermove={bellPressEnd}>
              <Icon name="bell" size={20} />
              {#if bellState === 'off'}<svg class="slash" viewBox="0 0 20 20" aria-hidden="true"><path d="M3.5 3.5l13 13" /></svg>{/if}
              {#if bellState === 'mentions'}<i class="bdot" aria-hidden="true"></i>{/if}
            </button>
            {#if bellTip && !bellOpen}<span class="belltip" role="status">{bellLabel}</span>{/if}
            {#if bellOpen}
              <div class="pop bellmenu" role="menu" aria-label="Notifications" use:anchored={{ prefer: 'below', align: 'end', width: 240 }}>
                {#if muteLive}<p class="muted small bellnote">Muted until {companyClock(mutedUntil ?? "")}</p>{/if}
                <button type="button" role="menuitemradio" aria-checked={bellState === 'all'} onclick={() => setNotify('all')}><span class="ck">{bellState === 'all' ? '✓' : ''}</span>All messages</button>
                <button type="button" role="menuitemradio" aria-checked={bellState === 'mentions'} onclick={() => setNotify('mentions')}><span class="ck">{bellState === 'mentions' ? '✓' : ''}</span>Only when I am named</button>
                <hr />
                <button type="button" role="menuitem" onclick={() => setNotify('mute', inHours(1))}><span class="ck"></span>Mute for 1 hour</button>
                <button type="button" role="menuitem" onclick={() => setNotify('mute', inHours(8))}><span class="ck"></span>Mute for 8 hours</button>
                <button type="button" role="menuitem" onclick={() => setNotify('mute', tomorrowMorning())}><span class="ck"></span>Mute until tomorrow</button>
                <hr />
                <button type="button" role="menuitemradio" aria-checked={notifyMode === 'off' && !muteLive} onclick={() => setNotify('off')}><span class="ck">{notifyMode === 'off' && !muteLive ? '✓' : ''}</span>Off</button>
              </div>
            {/if}
          </div>
        {/if}
      </header>

      {#if cs}
        <div class="convsearch" role="search">
          <label class="clsearch"><svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true"><circle cx="11" cy="11" r="7"/><path d="M20 20l-3.5-3.5"/></svg><input type="search" bind:this={csBox} bind:value={cq} oninput={convSearching} onkeydown={convKey} placeholder={'Search ' + (isDM ? 'this conversation' : '#' + title)} aria-label="Search this conversation" /></label>
          <span class="muted small cscount" role="status">{cbusy ? 'Searching' : chits ? chits.length + (chits.length === 1 ? ' message' : ' messages') : ''}</span>
          <button type="button" class="ghost small" onclick={closeConvSearch}>Close</button>
          {#if chits}
            <ul class="convhits">
              {#each chits as h, i (h.id)}
                <li><button type="button" class="convhit" class:on={i === csel} onclick={() => pickHit(i)}>
                  <span class="sm"><strong title={real(h.author, h.authorReal)}>{h.author}</strong><time datetime={h.at}>{companyStamp(h.at)}</time></span>
                  <span class="sx">{@html marked(h.excerpt.replace(/<\/?b>/g, ''), cq)}</span>
                </button></li>
              {:else}<li class="muted pad small">Nothing found for that here.</li>{/each}
            </ul>
          {/if}
        </div>
      {/if}

      {#if renaming}
        <form class="machpanel" onsubmit={(e) => { e.preventDefault(); renameRoom(); }} aria-label="Rename room">
          <h3>Rename room</h3>
          <div class="mrow"><label for="rn">Name</label><input id="rn" type="text" maxlength="80" bind:value={renameTo} /></div>
          <div class="mfoot"><button type="button" class="ghost" onclick={() => (renaming = false)}>Cancel</button><button type="submit" class="primary" disabled={!renameTo.trim()}>Save</button></div>
        </form>
      {/if}

      {#if nickPanel && nickMe}
        <form class="machpanel nickpanel" onsubmit={(e) => { e.preventDefault(); saveNick(); }} aria-label="Chat nickname">
          <h3>Chat nickname</h3>
          <p class="muted small">{#if nickMe.admin}You are an admin, so you can set or clear anybody's nickname.{:else}Pick the name chat shows for you. Your own name still shows on hover and in your profile.{/if}</p>
          {#if nickMe.admin}
            <div class="mrow"><label for="nk-who">Person</label><select id="nk-who" bind:value={nickWho} onchange={pickNick}><option value={nickMe.id}>{nickMe.real} (you)</option>{#each people.filter((x) => x.id !== nickMe.id) as p (p.id)}<option value={p.id}>{p.real || p.name}{p.nickname ? ' (' + p.nickname + ')' : ''}</option>{/each}</select></div>
          {/if}
          <div class="mrow"><label for="nk-text">Nickname</label><input id="nk-text" type="text" maxlength={nickMe.max} placeholder={nickTarget?.real || 'No nickname'} bind:value={nickText} /></div>
          <div class="mfoot">{#if nickMsg}<span class="small muted" role="status">{nickMsg}</span>{/if}<button type="button" class="ghost" onclick={() => (nickPanel = false)}>Close</button><button type="button" class="ghost" disabled={!nickText} onclick={() => saveNick(true)}>Clear</button><button type="submit" class="primary">Save</button></div>
        </form>
      {/if}

      {#if pPanel}
        <form class="machpanel" onsubmit={(e) => { e.preventDefault(); savePosters(); }} aria-label="Who can post">
          <h3>Who can post in {title}</h3>
          <p class="muted small">Everybody in the channel reads it and can react. Only these people write in it.</p>
          <div class="pend">{#each posters as p (p.id)}<span class="pchip">{p.name}<button type="button" aria-label={'Remove ' + p.name} onclick={() => (posters = posters.filter((x) => x.id !== p.id))}>×</button></span>{/each}</div>
          <div class="mrow"><select bind:value={pAdd} aria-label="Add a person" onchange={addPoster}><option value="">Add a person</option>{#each people.filter((x) => !posters.some((p) => p.id === x.id)) as p}<option value={p.id}>{p.name}</option>{/each}</select></div>
          <div class="mfoot">{#if pMsg}<span class="small muted" role="status">{pMsg}</span>{/if}<button type="button" class="ghost" onclick={() => (pPanel = false)}>Close</button><button type="submit" class="primary">Save</button></div>
        </form>
      {/if}

      {#if mPanel && mach}
        <form class="machpanel" onsubmit={(e) => { e.preventDefault(); saveMachine(); }} aria-label="The Machine's schedule">
          <h3>Daily report check</h3>
          <div class="mrow"><label for="m-run">Runs at</label><input id="m-run" type="text" inputmode="numeric" pattern="([01][0-9]|2[0-3]):[0-5][0-9]" placeholder="08:00" maxlength="5" bind:value={mRun} /><span class="muted small">24-hour</span></div>
          <div class="mrow"><span class="lab">On</span><div class="days">{#each DAYS as d, i}<label class="inline"><input type="checkbox" bind:checked={mDays[i]} /> {d}</label>{/each}</div></div>
          <div class="mrow"><label for="m-tz">Time zone</label><input id="m-tz" bind:value={mTz} placeholder="America/New_York" /></div>
          <div class="mrow"><span class="lab"></span><label class="inline"><input type="checkbox" bind:checked={mOn} /> Name who has not filed</label></div>
          <h3>Company holidays</h3>
          <p class="muted small">Nobody is chased for a report on these days.</p>
          <ul class="hols">{#each mach.holidays as h (h.day)}<li><span>{h.day}{#if h.name} · {h.name}{/if}</span><button type="button" class="ghost small" aria-label={'Remove ' + h.day} onclick={() => holiday(true, h.day)}>Remove</button></li>{:else}<li class="muted">None set.</li>{/each}</ul>
          <div class="holadd"><input type="text" inputmode="numeric" placeholder="YYYY-MM-DD" maxlength="10" bind:value={mHol.day} aria-label="Day" /><input bind:value={mHol.name} placeholder="Name" aria-label="Name" /><button type="button" class="ghost" disabled={!mHol.day} onclick={() => holiday(false, mHol.day, mHol.name)}>Add</button></div>
          <div class="mfoot">{#if mMsg}<span class="small muted" role="status">{mMsg}</span>{/if}<button type="button" class="ghost" onclick={() => (mPanel = false)}>Close</button><button type="submit" class="primary">Save</button></div>
        </form>
      {/if}

      {#if showSettings}
        <div class="chat-settings">
          <label><input type="checkbox" bind:checked={settings.gifEnabled} /> GIF picker on</label>
          <label>GIF content filter
            <select bind:value={settings.gifRating}><option value="g">G (strictest)</option><option value="pg">PG</option><option value="pg-13">PG-13</option><option value="r">R (the provider's widest)</option></select></label>
          <label>Photo and file limit (MB) <input type="number" min="1" bind:value={settings.maxImageMb} /></label>
          <label>Video limit (MB) <input type="number" min="1" bind:value={settings.maxVideoMb} /></label>
          <label>Voice message limit (seconds) <input type="number" min="5" bind:value={settings.maxVoiceSecs} /></label>
          <button type="button" class="primary" onclick={saveSettings}>Save</button>
          {#if areas.length}
            <fieldset class="deptform"><legend>Departments get a chat channel</legend>
              {#each areas as a (a.id)}<label class="inline"><input type="checkbox" checked={a.department} onchange={() => markDept(a)} /> {a.name}</label>{/each}
            </fieldset>
          {/if}
        </div>
      {/if}
      {#if err}<p class="err chat-err" role="alert">{err} <button type="button" class="ghost small" onclick={() => (err = '')}>Dismiss</button></p>{/if}

      <div class="scroll" bind:this={scroller} onscroll={onScroll} data-live>
        {#if showBar}
          <div class="unreadbar" role="status">
            <span>{#if olderUnread && !firstUnread}Unread messages above{:else}{unreadCount}{olderUnread ? '+' : ''} {unreadCount === 1 && !olderUnread ? 'new message' : 'new messages'}<span class="since"> since {stamp(lastRead)}</span>{/if}</span>
            <button type="button" class="jumpb" onclick={jumpToUnread}>Jump to first unread</button>
            <button type="button" class="ib sm" aria-label="Dismiss" onclick={() => (unreadDone = true)}>×</button>
          </div>
        {/if}
        {#if more}<button type="button" class="chat-older" onclick={older}>Load earlier messages</button>{/if}
        {#if loading}<p class="muted pad">Loading the conversation…</p>
        {:else if !msgs.length}<p class="muted pad">Nothing said here yet. Say hello.</p>{/if}
        {#each rows as r (r.key)}
          {#if r.day}
            <div class="day"><span>{r.day}</span></div>
          {:else if r.fresh}
            <div class="newline" role="separator"><span>New</span></div>
          {:else}
            {@const m = r.m}
            {@const big = emojiOnly(m.body)}
            <!-- svelte-ignore a11y_no_noninteractive_element_interactions, a11y_click_events_have_key_events -->
            <article class="msg" class:joined={r.joined} class:own={m.mine} class:sel={sel === m.id} class:flash={flash === m.id} data-message={m.id} oncontextmenu={(e) => onCtxMenu(e, m)} onpointerdown={(e) => pressStart(e, m)} onpointermove={pressMove} onpointerup={pressEnd} onpointercancel={pressEnd} onclick={() => { if (pressed) { pressed = false; return; } sel = sel === m.id ? null : m.id; }}>
              {#if !r.joined}{#if locked}<div class="av machine" aria-hidden="true">{@render robot()}</div>{:else}<Avatar id={m.authorId} name={m.author} />{/if}{:else}<div class="av blank"></div>{/if}
              <div class="mb">
                {#if !r.joined}<div class="meta"><strong title={real(m.author, m.authorReal)}>{m.author}</strong><time datetime={m.createdAt} title={companyStamp(m.createdAt)}>{clock(m.createdAt)}</time>{#if m.editedAt}<span class="muted small">edited</span>{/if}{#if m.pinned}<span class="pintag">Pinned</span>{/if}</div>{/if}
                {#if editing === m.id}
                  <textarea class="edit" bind:value={editText} rows="3" aria-label="Edit message" onkeydown={(e) => { if (e.key === 'Escape') { e.stopPropagation(); editing = null; } else if (enterAction(e, false) === 'send') { e.preventDefault(); saveEdit(m); } }}></textarea>
                  <div class="row"><button type="button" class="primary small" onclick={() => saveEdit(m)}>Save</button><button type="button" class="ghost small" onclick={() => (editing = null)}>Cancel</button></div>
                {:else if html(m.body)}<p class="text" class:jumbo={big > 0} class:jumbo1={big === 1}>{@html html(m.body)}</p>{/if}
                {#each m.attachments as a (a.id)}
                  {#if a.kind === 'image'}
                    <button type="button" class="media img" onclick={() => (lightbox = a)}><img src={a.url} alt={a.name} loading="lazy" /></button>
                  {:else if a.kind === 'video'}
                    <video class="media vid" controls preload="metadata" src={a.url}><track kind="captions" /></video>
                  {:else if a.kind === 'voice'}
                    <div class="voice">
                      <button type="button" class="play" onclick={() => play(a)} aria-label={playing === a.id ? 'Pause' : 'Play voice message'}>{playing === a.id ? '❚❚' : '▶'}</button>
                      <div class="wave" aria-hidden="true">{#each a.waveform?.length ? a.waveform : Array(40).fill(20) as v}<i style={`height:${Math.max(8, v)}%`}></i>{/each}</div>
                      <span class="muted small">{mmss(a.durationMs ?? 0)}</span>
                      <audio bind:this={audioEls[a.id]} src={a.url} preload="none" onended={() => (playing = null)}></audio>
                    </div>
                  {:else}
                    <a class="filechip" href={a.url} download={a.name}>{a.name} <span class="muted small">{(a.size / 1048576).toFixed(1)} MB</span></a>
                  {/if}
                {/each}
                {#each m.embeds as e}
                  {#if e.type === 'gif'}
                    <img class="media gif" src={e.url} alt={e.title || 'GIF'} width={e.width || undefined} height={e.height || undefined} loading="lazy" />
                  {:else}
                    <a class="preview" href={e.url} target="_blank" rel="noopener noreferrer">
                      {#if e.image}<img src={e.image} alt="" loading="lazy" />{/if}
                      <span class="pt">{e.title}</span>{#if e.description}<span class="pd">{e.description}</span>{/if}<span class="pu muted">{new URL(e.url).hostname}</span>
                    </a>
                  {/if}
                {/each}
                {#if m.reactions.length}
                  <div class="reacts">{#each m.reactions as rx}<button type="button" class="rx" class:mine={rx.mine} title={rx.people.join(', ')} onclick={() => react(m, rx.emoji)}>{@html emojiImg(rx.emoji)}<span class="n">{rx.count}</span></button>{/each}<div class="more"><button type="button" class="rx addrx" aria-label="Add reaction" aria-expanded={reactPicker === m.id} onclick={(e) => { e.stopPropagation(); reactPicker = reactPicker === m.id ? null : m.id; }}>+</button>{#if reactPicker === m.id}<EmojiPicker below onpick={(e) => reactWith(m, e)} />{/if}</div></div>
                {/if}
                {#if m.replies}<button type="button" class="threadlink" onclick={() => openThread(m)}>{m.replies} {m.replies === 1 ? 'reply' : 'replies'}{#if m.lastReplyAt}&nbsp;·&nbsp;last at {clock(m.lastReplyAt)}{/if}</button>{/if}
              </div>
              <div class="actions" role="toolbar" aria-label="Message actions">
                {#each QUICK.slice(0, 3) as e}<button type="button" onclick={() => react(m, e)} aria-label={'React ' + e}>{@html emojiImg(e)}</button>{/each}
                <div class="more"><button type="button" aria-label="More reactions" aria-expanded={reactPicker === m.id} onclick={() => (reactPicker = reactPicker === m.id ? null : m.id)}><svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true"><circle cx="12" cy="12" r="9"/><path d="M8 14s1.5 2 4 2 4-2 4-2M9 9.5h.01M15 9.5h.01"/></svg></button>{#if reactPicker === m.id}<EmojiPicker below onpick={(e) => reactWith(m, e)} />{/if}</div>
                {#if canPost}<button type="button" onclick={() => openThread(m)}>Reply</button>{/if}
                {#if m.mine && !locked}<button type="button" onclick={() => startEdit(m)}>Edit</button>{/if}
                {#if !locked && (m.mine || ch.Member)}<button type="button" onclick={() => remove(m)}>Delete</button>{/if}
              </div>
            </article>
          {/if}
        {/each}
        {#if fresh}<button type="button" class="newpill" onclick={toBottom}>{fresh} new {fresh === 1 ? 'message' : 'messages'} ↓</button>{/if}
      </div>
      {#if undo}<p class="chat-undo">Message removed. It is archived, not gone. <button type="button" class="ghost small" onclick={restore}>Undo</button></p>{/if}

      {#if canPost}
        <form class="composer" onsubmit={(e) => { e.preventDefault(); send(); }}>
          {#if pending.length || gif || uploading}
            <div class="pend">
              {#each pending as a}
                <span class="pchip">{#if a.kind === 'image' && a.local}<img src={a.local} alt="" />{:else if a.kind === 'voice'}Voice message {mmss(a.durationMs ?? 0)}{:else}{a.name}{/if}
                  <button type="button" aria-label="Remove" onclick={() => (pending = pending.filter((p) => p.id !== a.id))}>×</button></span>
              {/each}
              {#if gif}<span class="pchip"><img src={gif.shown} alt="GIF" /><button type="button" aria-label="Remove GIF" onclick={() => (gif = null)}>×</button></span>{/if}
              {#if uploading}<span class="pchip muted">Uploading…</span>{/if}
            </div>
          {/if}
          {#if recording}
            <div class="recbar"><span class="dotrec"></span> Recording {mmss(recMs)}<div class="wave live">{#each recWave as v}<i style={`height:${Math.max(8, v)}%`}></i>{/each}</div><button type="button" class="primary small" onclick={record}>Stop</button></div>
          {/if}
          {#if mention.length}
            <ul class="mentions-pop" role="listbox" use:anchored={{ prefer: 'above', align: 'start', anchor: (n) => n.parentElement?.querySelector('.cbox') ?? null, key: mention.length }}>{#each mention as p}<li><button type="button" title={real(p.name, p.real)} onclick={() => pick(p)}>@{p.handle} <span class="muted small">{p.name}{#if real(p.name, p.real)} ({p.real}){/if}</span></button></li>{/each}</ul>
          {/if}
          <div class="cbox">
            <div class="fmt">
              <button type="button" class="ic" onclick={() => fmt('bold')} aria-label="Bold" title="Bold (Ctrl+B)"><strong>B</strong></button>
              <button type="button" class="ic" onclick={() => fmt('italic')} aria-label="Italic" title="Italic (Ctrl+I)"><em>I</em></button>
              <button type="button" class="ic" onclick={() => fmt('underline')} aria-label="Underline" title="Underline (Ctrl+U)"><u>U</u></button>
              <button type="button" class="ic" onclick={() => fmt('strike')} aria-label="Strikethrough" title="Strikethrough (Ctrl+Shift+X)"><s>S</s></button>
              <select class="sizesel" aria-label="Text size" title="Text size" bind:value={sizePick} onchange={() => setSize(sizePick)}>
                <option value="" disabled selected hidden>Size</option>
                {#each SIZES as sz}<option value={sz.name || 'normal'}>{sz.label}</option>{/each}
              </select>
              <span class="sep"></span>
              <input type="file" bind:this={fileInput} multiple accept="image/*,video/*,audio/*,.pdf,.zip,.csv,.xlsx,.docx" hidden onchange={() => { files(fileInput?.files ?? null); if (fileInput) fileInput.value = ''; }} />
              <button type="button" class="ic" onclick={() => fileInput?.click()} aria-label="Attach photos, video or files" title="Attach"><svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M21 11.5l-8.6 8.6a5 5 0 01-7-7l8.6-8.6a3.4 3.4 0 014.8 4.8l-8.6 8.6a1.7 1.7 0 01-2.4-2.4l7.9-7.9"/></svg></button>
              <div class="emowrap"><button type="button" class="ic" onclick={() => (emojiOpen = !emojiOpen)} aria-label="Emoji" aria-expanded={emojiOpen} title="Emoji"><svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true"><circle cx="12" cy="12" r="9"/><path d="M8 14s1.5 2 4 2 4-2 4-2M9 9.5h.01M15 9.5h.01"/></svg></button>
                {#if emojiOpen}<EmojiPicker onpick={addEmoji} />{/if}</div>
              {#if gifsOn}<button type="button" class="ic gifb" onclick={openGifs} aria-label="Pick a GIF" title="GIF">GIF</button>{/if}
              <button type="button" class="ic" onclick={record} aria-label={recording ? 'Stop recording' : 'Record a voice message'} title="Voice message"><svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect x="9" y="3" width="6" height="12" rx="3"/><path d="M5 11a7 7 0 0014 0M12 18v3"/></svg></button>
            </div>
            <textarea bind:this={ta} bind:value={draft} rows="1" placeholder="Write a message" aria-label="Message" oninput={typing} onkeydown={(e) => key(e)} onpaste={paste}></textarea>
            <button type="submit" class="primary send" disabled={uploading > 0 || (!draft.trim() && !pending.length && !gif)}>Send</button>
          </div>
          {#if showGifs}
            <div class="gifpick" use:anchored={{ prefer: 'above', align: 'center', width: 420, height: 360, anchor: (n) => n.parentElement?.querySelector('.gifb') ?? null }}>
              <input type="search" placeholder="Search GIFs" bind:value={gifQ} oninput={gifInput} aria-label="Search GIFs" />
              <div class="gifgrid">{#each gifs as g}<button type="button" onclick={() => chooseGif(g)}><img src={g.previewUrl} alt={g.title} loading="lazy" /></button>{:else}<p class="muted small pad">{gifsOn ? 'No GIFs found.' : 'GIFs are off for this workspace.'}</p>{/each}</div>
            </div>
          {/if}
        </form>
      {:else if restricted && ch?.Member && !archived}
        <p class="ro locked">{@render lock()}<span>Only the people on the posting list write in {title}. You can read it and react to what is said.</span></p>
      {:else if locked}
        <p class="ro locked">{@render lock()}<span>The Machine speaks here and nobody else does. You can react to what it says.</span></p>
      {:else if archived}
        <p class="muted pad ro">This chat is archived. It is read only, and search still finds what was said here.</p>
      {:else}
        <p class="muted pad ro">Join the channel to post in it.</p>
      {/if}
    {/if}
  </section>

  {#if thread}
    <aside class="th" aria-label="Thread">
      <header class="thhead"><h2>Thread</h2><button type="button" class="ib" onclick={() => (thread = null)} aria-label="Close thread">×</button></header>
      <div class="thbody">
        <div class="tmsg"><Avatar id={thread.authorId} name={thread.author} /><div><div class="meta"><strong title={real(thread.author, thread.authorReal)}>{thread.author}</strong><time>{clock(thread.createdAt)}</time></div><p class="text">{@html html(thread.body)}</p></div></div>
        <p class="sec">{replies.length} {replies.length === 1 ? 'reply' : 'replies'}</p>
        {#each replies as r}<!-- svelte-ignore a11y_no_static_element_interactions --><div class="tmsg" oncontextmenu={(e) => onCtxMenu(e, r, true)} onpointerdown={(e) => pressStart(e, r, true)} onpointermove={pressMove} onpointerup={pressEnd} onpointercancel={pressEnd}><Avatar id={r.authorId} name={r.author} /><div><div class="meta"><strong title={real(r.author, r.authorReal)}>{r.author}</strong><time>{clock(r.createdAt)}</time></div><p class="text">{@html html(r.body)}</p></div></div>{/each}
      </div>
      {#if canPost}<div class="threply"><textarea bind:this={replyTa} bind:value={replyDraft} rows="2" placeholder="Reply" aria-label="Reply" onkeydown={(e) => key(e, thread.id)}></textarea>
        <div class="threplyrow"><div class="emowrap"><button type="button" class="ic" onclick={() => (replyEmojiOpen = !replyEmojiOpen)} aria-label="Reply emoji" aria-expanded={replyEmojiOpen} title="Emoji"><svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true"><circle cx="12" cy="12" r="9"/><path d="M8 14s1.5 2 4 2 4-2 4-2M9 9.5h.01M15 9.5h.01"/></svg></button>
          {#if replyEmojiOpen}<EmojiPicker onpick={addReplyEmoji} />{/if}</div><button type="button" class="primary" onclick={() => send(thread.id)}>Reply</button></div></div>{/if}
    </aside>
  {/if}
</div>

<svelte:window onclick={outside} />

{#if mctx && ctxReact}
  <div class="ctxpt" style={`left:${mctx.x}px;top:${mctx.y}px`}>
    <EmojiPicker below onpick={ctxReactPick} />
  </div>
{/if}
<ContextMenu at={mctx && !ctxReact ? { x: mctx.x, y: mctx.y } : null} label="Message" items={msgItems} onpick={ctxDo} onclose={closeCtx} />
<ChatEvent id={eventFor} onclose={() => (eventFor = null)} onmade={(r) => say(r.invited ? `Event made, ${r.invited} invited` : 'Event made', r.url)} />

<Dialog bind:open={forwardOpen} title="Forward to">
  <input class="fwdq" type="search" placeholder="Find a channel or person" aria-label="Find a channel or person" bind:value={forwardQ} />
  <ul class="fwdlist">{#each forwardTargets as c (c.id)}<li><button type="button" onclick={() => forwardTo(c)}>{c.kind === 'dm' ? (c.peers ?? []).join(', ') || 'Direct message' : '# ' + c.name}</button></li>{:else}<li class="muted small">Nothing matches.</li>{/each}</ul>
</Dialog>

{#if note}<p class="chat-note" role="status">{note.text}{#if note.href} <a href={note.href}>Open</a>{/if}</p>{/if}

{#if lightbox}
  <div class="lightbox" role="dialog" aria-label={lightbox.name} tabindex="-1" onclick={() => (lightbox = null)} onkeydown={(e) => e.key === 'Escape' && (lightbox = null)}>
    <img src={lightbox.url} alt={lightbox.name} />
    <a href={lightbox.url} download={lightbox.name} onclick={(e) => e.stopPropagation()}>Download</a>
    <button type="button" aria-label="Close" onclick={() => (lightbox = null)}>×</button>
  </div>
{/if}
