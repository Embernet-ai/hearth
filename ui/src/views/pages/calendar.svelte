<script lang="ts">
  // @ts-nocheck
  import { F, S, A } from '../../lib/gofuncs';
  import { shortcut, isEditable } from '../../lib/kbd';
  import { anchored } from '../../lib/anchored';
  import { box, describe, hours, isAllDay, linkLabel, monthNames, place, when, HOUR_PX } from '../calendar/lib';
  import { installDrag } from '../calendar/drag';
  let { pg }: { pg: any; onEnv?: any } = $props();
  const dot: any = $derived(pg);
  const cp: any = $derived(dot?.Cal);
  const legend = $derived((dot?.Exec?.Legend ?? []) as any[]);
  const view = $derived(dot?.Exec?.View ?? "");
  const person = $derived(dot?.Exec?.Person ?? cp?.Person ?? "");
  const vw = $derived(cp?.View ?? "month");
  const named = $derived(legend.length > 0 || view === "all");
  // one colour per calendar, the person's own choice or the one it always has: the same on every page and every day
  const colorFor = (e: any) => (cp?.Colors ?? {})[e?.Key] ?? 'var(--accent)';
  const heading = $derived(view === "exec" ? "Executive Calendar" : view === "all" ? "Everyone's calendar" : person ? ((dot?.Exec?.People ?? []).find((p: any) => p.ID === person)?.Name ?? cp?.AgendaOf ?? "Employee") + "'s calendar" : "Calendar");
  const keep = $derived((view ? "&view=" + view : "") + (person ? "&person=" + person : ""));
  const hereQ = $derived(cp?.Here ?? "/calendar");
  // an event the person may move: their own or a colleague's they may edit, not an invitation, not a holiday, not a busy block, not work that falls due
  const dragOk = (e: any) => F.t(e?.ID) && S(e?.Kind) === 'event' && !e?.Masked && !S(e?.Title).startsWith('Out: ') && (!F.t(e?.Shared) || F.t(e?.Editable)) && !F.t(e?.GuestOf) && !F.t(e?.DocumentID);
  const wall = (v: any) => F.dateonly(v) + 'T' + F.timeofday(v);
  // drag to move or stretch an event, and the same with the keyboard; the work is in ../calendar/drag
  $effect(() => installDrag({ here: hereQ }));

  // a phone: a tap on a day in the month shows that day's list under it, it does not leave the month
  let narrow = $state(false);
  $effect(() => {
    const fit = () => { narrow = window.innerWidth <= 700; };
    fit();
    window.addEventListener('resize', fit);
    return () => window.removeEventListener('resize', fit);
  });
  const pickedDay = $derived(S(cp?.Date));
  // two lists, the way Google draws them: the person's own calendars, then every other one (team, shared, company, holidays) in one list
  const calGroups = (lists: any[]) => {
    const mine = (lists ?? []).filter((l) => l.Title === 'My calendars');
    const rest = (lists ?? []).filter((l) => l.Title !== 'My calendars');
    const items = rest.flatMap((l) => (l.Items ?? []));
    return [...mine, ...(items.length ? [{ Title: 'Other calendars', Items: items }] : [])];
  };

  // a link from a push, the inbox or a mail ends in #ev-<id>: open that event's box. An old link names no day, so the server is asked for it
  // once (it answers with the event's own day); a request it cannot place draws the plain page, which has no hash, so this cannot loop.
  $effect(() => {
    const m = /^#ev-(.+)$/.exec(location.hash || '');
    if (!m || !cp) return;
    const key = decodeURIComponent(m[1]);
    const pop = (document.getElementById('ev-g-' + key) || document.querySelector('[popover][id^="ev-"][id*="' + key + '"]')) as HTMLElement | null;
    if (pop) { try { pop.showPopover(); } catch { /* already open */ } return; }
    if (!new URLSearchParams(location.search).has('date')) location.replace('/calendar?event=' + encodeURIComponent(key));
  });

  // the left list, collapsible, remembered; closed to begin with on a phone
  let side = $state(true);
  $effect(() => {
    try {
      const saved = localStorage.getItem('hearth.cal.side');
      side = saved === null ? window.innerWidth >= 1280 : saved === '1';
    } catch { /* storage may be off */ }
  });
  // below 1700 px the day panel floats over the right of the month instead of taking a column from it, and starts folded, so the month
  // keeps the width its titles need (Google Calendar keeps its side panel narrow for the same reason)
  let overlay = $state(false);
  let agendaOpen = $state(true);
  $effect(() => {
    const fit = () => { overlay = window.innerWidth > 1100 && window.innerWidth < 1700; };
    fit();
    window.addEventListener('resize', fit);
    return () => window.removeEventListener('resize', fit);
  });
  $effect(() => {
    let saved: string | null = null;
    try { saved = localStorage.getItem('hearth.cal.agenda'); } catch { /* storage may be off */ }
    agendaOpen = saved !== null ? saved === '1' : !overlay;
  });
  const toggleAgenda = () => {
    agendaOpen = !agendaOpen;
    try { localStorage.setItem('hearth.cal.agenda', agendaOpen ? '1' : '0'); } catch { /* storage may be off */ }
  };
  // "8:30a" for a timed event, as Google Calendar writes it in a month
  const short = (e: any) => {
    if (F.t(e?.AllDay) || S(e?.Kind) !== 'event' || e?.Masked) return '';
    const [h, m] = F.timeofday(e?.StartsAt).split(':').map(Number);
    return (h % 12 || 12) + (m ? ':' + String(m).padStart(2, '0') : '') + (h < 12 ? 'a' : 'p');
  };
  const MORE = 3;
  const toggleSide = () => {
    side = !side;
    try { localStorage.setItem('hearth.cal.side', side ? '1' : '0'); } catch { /* storage may be off */ }
  };

  // keys, as in Google Calendar: m, w, d switch the view, t is today, j and k (or n and p) step, c adds an event
  const click = (sel: string) => (document.querySelector(sel) as HTMLElement | null)?.click();
  const onkey = (ev: KeyboardEvent) => {
    if (ev.defaultPrevented || ev.ctrlKey || ev.metaKey || ev.altKey || isEditable(ev.target)) return;
    if ((ev.target as HTMLElement)?.closest?.('[popover]:popover-open, dialog[open]')) return;
    const k = ev.key.toLowerCase();
    const sel = { m: '[data-view-month]', w: '[data-view-week]', d: '[data-view-day]', t: '[data-cal-today]', j: '[data-cal-next]', n: '[data-cal-next]', k: '[data-cal-prev]', p: '[data-cal-prev]' }[k];
    if (sel) { ev.preventDefault(); click(sel); }
    else if (k === 'c') { ev.preventDefault(); openAdd(); }
  };
  $effect(() => {
    const off = [
      shortcut({ keys: 'm', label: 'Month view', group: 'Calendar' }), shortcut({ keys: 'w', label: 'Week view', group: 'Calendar' }),
      shortcut({ keys: 'd', label: 'Day view', group: 'Calendar' }), shortcut({ keys: 't', label: 'Go to today', group: 'Calendar' }),
      shortcut({ keys: 'j', label: 'Next month, week or day (also n)', group: 'Calendar' }), shortcut({ keys: 'k', label: 'Previous month, week or day (also p)', group: 'Calendar' }),
      shortcut({ keys: 'c', label: 'Add an event', group: 'Calendar' }),
    ];
    return () => off.forEach((f) => f());
  });

  // the + menu and the two things it opens
  let menu: HTMLDetailsElement | undefined = $state();
  let addEl: HTMLElement | undefined = $state();
  let phoneEl: HTMLElement | undefined = $state();
  const openAdd = () => { if (menu) menu.open = false; addEl?.showPopover?.(); };
  const openPhone = () => { if (menu) menu.open = false; phoneEl?.showPopover?.(); };
  // an app password or a feed address that was just made is shown once: open the box it is in
  $effect(() => { if ((dot?.DAV?.New || dot?.FeedToken) && phoneEl && !phoneEl.matches(':popover-open')) phoneEl.showPopover?.(); });

  // week and day open at seven in the morning, where a working day starts
  let tscroll: HTMLElement | undefined = $state();
  $effect(() => {
    if (!tscroll || vw === 'month') return;
    tscroll.scrollTop = 7 * HOUR_PX;
    // a week on a phone is wider than the screen: start at today's column
    const on = tscroll.querySelector('.thead.on') as HTMLElement | null;
    if (narrow && on) tscroll.scrollLeft = Math.max(0, on.offsetLeft - 3.2 * 16);
  });

  // guests: a filter over the people from the office
  let guestQ = $state('');
  let guestN = $state(0);
  let picked: string[] = $state([]);
  const countGuests = (f: HTMLElement) => {
    picked = Array.from(f.querySelectorAll('input[name=guests]:checked')).map((i) => (i as HTMLInputElement).value);
    guestN = picked.length;
  };
  // free or busy for the guests at the chosen time, and the find-a-time view (Google Calendar: support.google.com/calendar/answer/37085)
  let addStart = $state('');
  let addEnd = $state('');
  let fb: any = $state(null);
  let fbTimer: any;
  $effect(() => {
    const s = addStart, e = addEnd, ids = picked.slice();
    clearTimeout(fbTimer);
    if (!ids.length || !s) { fb = null; return; }
    fbTimer = setTimeout(async () => {
      try {
        const r = await fetch('/calendar/freebusy?people=' + ids.join(',') + '&starts=' + encodeURIComponent(s) + '&ends=' + encodeURIComponent(e), { credentials: 'same-origin' });
        if (r.ok) fb = await r.json();
      } catch { /* offline: the guests simply show no status */ }
    }, 250);
  });
  const fbOf = (id: string) => (fb?.people ?? []).find((p: any) => p.id === id);
  const useSlot = (sl: any) => { addStart = sl.starts; addEnd = sl.ends; };
  const shiftDay = (n: number) => {
    const mv = (v: string) => { const d = new Date(v); d.setDate(d.getDate() + n); const z = (x: number) => String(x).padStart(2, '0'); return d.getFullYear() + '-' + z(d.getMonth() + 1) + '-' + z(d.getDate()) + 'T' + z(d.getHours()) + ':' + z(d.getMinutes()); };
    addStart = mv(addStart); if (addEnd) addEnd = mv(addEnd);
  };
  const FB_FROM = 8, FB_H = 28;
  const mins = (v: string) => { const t = (v || '').split('T')[1]; if (!t) return 0; const [h, m] = t.split(':').map(Number); return h * 60 + m; };
  const fbTop = (m: number) => Math.max(0, (m - FB_FROM * 60) / 60 * FB_H);
  const fbHeight = (a: number, b: number) => Math.max(2, (Math.min(b, 20 * 60) - Math.max(a, FB_FROM * 60)) / 60 * FB_H);
  const fbSameDay = $derived(!!fb && (addStart || '').startsWith(fb.date));

  // colours: a swatch changes one calendar's colour and saves it
  let colorForm: HTMLFormElement | undefined = $state();
  let colorTarget: HTMLInputElement | undefined = $state();
  let colorValue: HTMLInputElement | undefined = $state();
  const pick = (key: string, ev: Event) => {
    if (!colorForm || !colorTarget || !colorValue) return;
    colorTarget.value = key;
    colorValue.value = (ev.currentTarget as HTMLInputElement).value;
    colorForm.requestSubmit();
  };
  $effect(() => { addStart = startDefault; addEnd = endDefault; });
  const startDefault = $derived((cp?.Date ?? F.dateonly(dot?.Month)) + "T09:00");
  const endDefault = $derived((cp?.Date ?? F.dateonly(dot?.Month)) + "T10:00");
  const dayHref = (d: string) => "/calendar?v=day&date=" + F.dateonly(d) + keep;
  const monthDayHref = (d: string) => "/calendar?v=month&date=" + F.dateonly(d) + keep;
  const dayName = (d: string) => ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'][new Date(F.dateonly(d) + 'T12:00:00').getDay()];
</script>

{#snippet actions(e)}
                    <div  class="row">
                      {#if F.t(dot?.Meet?.On)}<form  method="post"  action="/meetings"  data-event-meeting={S(e?.ID)}><input  type="hidden"  name="event"  value={S(e?.ID)}><button  class="small"  title="Start or join the video meeting for this event">Join meeting</button></form>{/if}
                      {#if (!F.t(e?.Shared) || F.t(e?.Editable)) && !F.t(e?.GuestOf)}
                          <details  data-event-edit={S(e?.ID)}  data-series-edit={F.t(e?.SeriesID) ? S(e?.ID) : undefined}>
                            <summary  class="ghost small">Change</summary>
                            <form  method="post"  action={"/calendar/" + S(e?.ID) + "/edit"}  class="stack">
                              <input  type="hidden"  name="back"  value={hereQ}>
                              <input  name="title"  required value={S(e?.Title)}  aria-label="Title">
                              <input  name="location"  value={S(e?.Place)}  placeholder="Where"  aria-label="Where">
                              <input  name="starts"  type="datetime-local"  required value={F.dateonly(e?.StartsAt) + "T" + F.timeofday(e?.StartsAt)}  aria-label="From">
                              <input  name="ends"  type="datetime-local"  value={F.dateonly(e?.EndsAt) + "T" + F.timeofday(e?.EndsAt)}  aria-label="To">
                              <input  name="notes"  value={S(e?.Notes)}  placeholder="Notes"  aria-label="Notes">
                              <select  name="reminder"  aria-label="Reminder"><option value="">Reminder as it is</option><option value="-1">No reminder</option><option value="0">When it starts</option><option value="5">5 minutes before</option><option value="10">10 minutes before</option><option value="15">15 minutes before</option><option value="30">30 minutes before</option><option value="60">1 hour before</option><option value="1440">1 day before</option></select>
                              {#if (cp?.Guests ?? []).length}
                              <details  class="guests"  data-event-guests>
                                <summary>Guests</summary>
                                <input  type="hidden"  name="guests_set"  value="1">
                                <ul  class="guestlist">
                                  {#each cp.Guests as g}
                                  <li><label  class="key"><input  type="checkbox"  name="guests"  value={g.ID}  checked={(e?.Attendees ?? []).some((a) => a.ID === g.ID)}> {g.Name}</label></li>
                                  {/each}
                                </ul>
                              </details>
                              {/if}
                              {#if F.t(e?.SeriesID)}
                              <fieldset  class="scope"><legend  class="muted small">Change</legend>
                                <label><input  type="radio"  name="scope"  value="this"  checked> This event</label>
                                <label><input  type="radio"  name="scope"  value="following"> This and following events</label>
                                <label><input  type="radio"  name="scope"  value="all"> All events</label>
                              </fieldset>
                              {/if}
                              <button  class="small">Save</button>
                            </form>
                          </details>
                        {#if F.t(e?.SeriesID)}
                          <details  data-series-delete={S(e?.ID)}>
                            <summary  class="ghost small">Delete</summary>
                            <form  method="post"  action={"/calendar/" + S(e?.ID) + "/delete"}  class="stack"  data-event-delete={S(e?.ID)}>
                              <fieldset  class="scope"><legend  class="muted small">Delete</legend>
                                <label><input  type="radio"  name="scope"  value="this"  checked> This event</label>
                                <label><input  type="radio"  name="scope"  value="following"> This and following events</label>
                                <label><input  type="radio"  name="scope"  value="all"> All events</label>
                              </fieldset>
                              <button  class="ghost small">Delete</button>
                            </form>
                          </details>
                        {:else}
                          <form  method="post"  action={"/calendar/" + S(e?.ID) + "/delete"}  data-confirm={(e?.Attendees ?? []).length ? "Cancel this event? Its guests are told." : "Delete this event?"}  data-event-delete={S(e?.ID)}><button  class="ghost small">Delete</button></form>
                        {/if}
                      {/if}
                    </div>

{/snippet}

{#snippet guestbox(e)}
  {#if F.t(e?.GuestOf)}
    <p  class="small"  data-invited-by>Invited by {e?.Organizer}</p>
    <form  method="post"  action={"/calendar/" + S(e?.ID) + "/respond"}  class="row rsvp"  data-rsvp={S(e?.ID)}>
      <input  type="hidden"  name="back"  value={hereQ}>
      <span  class="muted small">Going?</span>
      {#each [["yes", "Yes"], ["no", "No"], ["maybe", "Maybe"]] as [v, l]}
      <button  type="submit"  name="answer"  value={v}  class={"small" + (S(e?.MyResponse) === v ? " on" : " ghost")}  aria-pressed={S(e?.MyResponse) === v}>{l}</button>
      {/each}
    </form>
  {/if}
  {#if (e?.Attendees ?? []).length}
    <ul  class="attendees small"  data-attendees>
      {#each e.Attendees as a}
      <li  class={"ans " + S(a.Response)}  data-answer={S(a.Response)}><span  class="dotans"  aria-hidden="true"></span>{a.Name} <span  class="muted">{S(a.Response) === "needs" ? "has not answered" : S(a.Response) === "yes" ? "is going" : S(a.Response) === "no" ? "is not going" : "may go"}</span></li>
      {/each}
    </ul>
  {/if}
{/snippet}

{#snippet evpop(e, ctx)}
  <div  popover="auto"  id={"ev-" + ctx + "-" + S(e?.ID)}  class="evpop"  style={"--c:" + colorFor(e)}>
    <h4>{e?.Title}</h4>
    <p  class="muted small">{F.date(e?.StartsAt)}{#if !F.t(e?.AllDay) && S(e?.Kind) !== "holiday"}, {F.timeofday(e?.StartsAt)} to {F.timeofday(e?.EndsAt)}{/if}{#if F.t(e?.OwnerName)}<br>{e?.OwnerName}{/if}{#if F.t(e?.Place)}<br>{e?.Place}{/if}</p>
    {#if F.t(e?.Notes)}
    {@const ds = describe(S(e?.Notes))}
    {#if ds.place && !F.t(e?.Place)}<p  class="muted small"  data-place>{ds.place}</p>{/if}
    {#if ds.join}<p><a  class="button primary small"  href={ds.join}  target="_blank"  rel="noopener noreferrer"  data-join>Join the meeting</a></p>{/if}
    {#if ds.summary}<p  class="small notes">{ds.summary}</p>{/if}
    {#if ds.original}<details  class="small"  data-original><summary>The original invitation</summary><pre  class="notes">{ds.original}</pre></details>{/if}
    {/if}
    {@render guestbox(e)}
    {#if F.t(e?.Link)}<p  class="small"><a  href={S(e?.Link)}  target="_blank"  rel="noopener noreferrer"  data-source>{linkLabel(S(e?.Link))}</a></p>{/if}
    {#if F.t(e?.Repeats)}<p  class="muted small"  data-repeats>{e?.Repeats}{#if F.t(e?.Changed)} &middot; this one was changed{/if}</p>{/if}
    {#if F.t(e?.ID) && S(e?.Kind) === "event" && !S(e?.Title).startsWith("Out: ") && !e?.Masked}
    {@render actions(e)}
    {/if}
  </div>
{/snippet}

{#snippet chip(e, ctx, timed)}
  {#if F.t(e?.DocumentID)}
    <a  class="tag"  href={("/documents/" + S(e?.DocumentID))}>{e?.Title}</a>
  {:else}
    <button  type="button"  class={"evchip hc-ev" + (e?.Masked ? " busy" : "") + (S(e?.Kind) === "holiday" ? " hol" : "")}  popovertarget={"ev-" + ctx + "-" + S(e?.ID)}  style={"--c:" + colorFor(e)}  title={S(e?.Title)}  data-drag={dragOk(e) ? S(e?.ID) : undefined}  data-t={S(e?.Title)}  data-p={S(e?.Place)}  data-n={S(e?.Notes)}  data-from={wall(e?.StartsAt)}  data-to={wall(e?.EndsAt)}  data-all={F.t(e?.AllDay) ? "1" : undefined}  data-rep={F.t(e?.SeriesID) ? "1" : undefined}  aria-keyshortcuts={dragOk(e) ? "Shift+ArrowUp Shift+ArrowDown Shift+ArrowLeft Shift+ArrowRight Alt+Shift+ArrowUp Alt+Shift+ArrowDown" : undefined}>{#if timed && short(e)}<span  class="tm">{short(e)}</span> {/if}{#if named && e?.OwnerName}<b>{S(e?.OwnerName).split(" ")[0]}</b> {/if}{e?.Title}</button>
    {@render evpop(e, ctx)}
  {/if}
{/snippet}

<svelte:window onkeydown={onkey} />

{#snippet content(dot)}
<section  class="cal"  data-cal  data-view={vw}>
  <header  class="calbar">
    <button  type="button"  class="ghost iconbtn"  aria-label="Show or hide the calendar list"  aria-expanded={side}  data-side-toggle  onclick={toggleSide}>&#9776;</button>
    <h1>{heading}</h1>
    {#if cp}
    <a  class="chip"  href={cp.Today}  data-cal-today>Today</a>
    <span  class="row stepper">
      <a  class="iconbtn chip"  href={cp.Prev}  data-cal-prev  aria-label={"Previous " + vw}>&lsaquo;</a>
      <a  class="iconbtn chip"  href={cp.Next}  data-cal-next  aria-label={"Next " + vw}>&rsaquo;</a>
    </span>
    <form  method="get"  action="/calendar"  class="row pickmy"  data-month-year  aria-label="Pick a month and year">
      <input  type="hidden"  name="v"  value={vw}>
      {#if view}<input  type="hidden"  name="view"  value={view}>{/if}
      {#if person}<input  type="hidden"  name="person"  value={person}>{/if}
      <select  name="m"  aria-label="Month"  onchange={(e) => e.currentTarget.form.requestSubmit()}>{#each monthNames as mn, i}<option  value={i + 1}  selected={cp.Month === i + 1}>{mn}</option>{/each}</select>
      <select  name="y"  aria-label="Year"  onchange={(e) => e.currentTarget.form.requestSubmit()}>{#each cp.Years as y}<option  value={y}  selected={cp.Year === y}>{y}</option>{/each}</select>
      <noscript><button  type="submit"  class="ghost small">Go</button></noscript>
    </form>
    <span  class="when muted"  data-cal-heading>{cp.Heading}</span>
    <span  class="row views"  role="group"  aria-label="View">
      <a  class={"tab" + (vw === "month" ? " on" : "")}  href={cp.Views.month}  data-view-month>Month</a>
      <a  class={"tab" + (vw === "week" ? " on" : "")}  href={cp.Views.week}  data-view-week>Week</a>
      <a  class={"tab" + (vw === "day" ? " on" : "")}  href={cp.Views.day}  data-view-day>Day</a>
    </span>
    {/if}
    <button  type="button"  class="ghost iconbtn"  aria-label="Show or hide the day list"  aria-expanded={agendaOpen}  data-agenda-toggle  onclick={toggleAgenda}  title="The day list">&#9636;</button>
    <details  class="plus"  bind:this={menu}  data-plus>
      <summary  class="plusbtn"  aria-label="Add"  title="Add (c)">+</summary>
      <div  class="plusmenu"  role="menu"  use:anchored={{ prefer: 'below', align: 'end' }}>
        <button  type="button"  role="menuitem"  data-add-event  onclick={openAdd}>Add event</button>
        <button  type="button"  role="menuitem"  data-add-phone  onclick={openPhone}>Add to your phone or desktop calendar</button>
      </div>
    </details>
  </header>

  {#if view === "exec"}
  <p  class="muted small">The Executive team's own calendar, for super admins.</p>
  {:else if view === "all"}
  <p  class="muted small">Every employee's events in one place, each person in their own colour. Events they marked private show as busy.</p>
  {:else if person}
  <p  class="muted small">Events on this person's calendar. Events they marked private show as busy.</p>
  {/if}

  <div  class={"calgrid" + (side ? "" : " noside") + (agendaOpen ? "" : " noagenda") + (overlay ? " over" : "")}  data-cal-grid>
    <aside  class="calside"  data-cal-side  aria-label="Calendars"  hidden={!side}>
      {#if cp}
      <div  class="mini"  data-mini>
        <div  class="row spread minihead">
          <b>{cp.MiniHeading}</b>
          <span  class="row"><a  class="iconbtn"  href={cp.MiniPrev}  aria-label="Previous month">&lsaquo;</a><a  class="iconbtn"  href={cp.MiniNext}  aria-label="Next month">&rsaquo;</a></span>
        </div>
        <div  class="minigrid">
          {#each ['S', 'M', 'T', 'W', 'T', 'F', 'S'] as dn}<span  class="mname">{dn}</span>{/each}
          {#each cp.Mini as wk}{#each wk as d}
            <a  class={"mday" + (d.InMonth ? "" : " other") + (d.Today ? " today" : "") + (d.Selected ? " picked" : "") + (d.InFocus ? " infocus" : "")}  href={d.Href}  aria-label={F.dateonly(d.Date)}  aria-current={d.Selected ? "date" : undefined}>{F.day(d.Date)}</a>
          {/each}{/each}
        </div>
      </div>

      {#if dot?.Exec?.On}
      <nav  class="calrows"  data-exec-tabs  aria-label="Which calendar">
        <h2  class="listhead">View</h2>
        <a  class={"calrow" + (!view && !person ? " on" : "")}  href={"/calendar?v=" + vw + "&date=" + cp.Date}>My calendar</a>
        {#if dot?.Exec?.SpaceID}<a  class={"calrow" + (view === "exec" ? " on" : "")}  href={"/calendar?v=" + vw + "&date=" + cp.Date + "&view=exec"}  data-tab-exec>Executive Calendar</a>{/if}
        <a  class={"calrow" + (view === "all" ? " on" : "")}  href={"/calendar?v=" + vw + "&date=" + cp.Date + "&view=all"}  data-tab-all>Everyone</a>
        <form  method="get"  action="/calendar"  class="row picker"  data-person-picker>
          <input  type="hidden"  name="v"  value={vw}>
          <input  type="hidden"  name="date"  value={cp.Date}>
          <select  name="person"  aria-label="An employee's calendar"  onchange={(e) => e.currentTarget.form.requestSubmit()}>
            <option  value="">An employee's calendar</option>
            {#each (dot?.Exec?.People ?? []) as p}<option  value={S(p?.ID)}  selected={person === p?.ID}>{p?.Name}</option>{/each}
          </select>
          <noscript><button  type="submit"  class="ghost small">Open</button></noscript>
        </form>
      </nav>
      {/if}

      {#if (view || person) && named && legend.length}
      <h2  class="listhead">People</h2>
      <ul  class="callist"  data-people-legend>
        {#each legend as o}<li><span  class="key"><i  style={"background:" + ((cp?.Colors ?? {})[o.ID] ?? "var(--accent)")}></i><span  class="nm">{o.Name}</span></span></li>{/each}
      </ul>
      {/if}

      {#if !view && !person}
      <form  method="get"  action="/calendar"  id="calfilter"  data-calendars  aria-label="Calendars shown">
        <input  type="hidden"  name="v"  value={vw}>
        <input  type="hidden"  name="date"  value={cp.Date}>
        <input  type="hidden"  name="set"  value="1">
        {#each calGroups(cp.Lists) as l}
        <h2  class="listhead">{l.Title}</h2>
        <ul  class="callist"  data-list={l.Title}>
          {#each l.Items as it}
          <li>
            <input  type="color"  class="swatch"  value={it.Color}  aria-label={"Colour of " + it.Name}  title="Change colour"  onchange={(e) => pick(it.Key, e)}>
            <label  class="key"  title={it.Group ? it.Name + " (" + it.Group + ")" : it.Name}><input  type="checkbox"  name="cal"  value={it.Key}  checked={it.On}  style={"accent-color:" + it.Color}  onchange={(e) => e.currentTarget.form.requestSubmit()}><span  class="nm">{it.Name}</span></label>
          </li>
          {/each}
        </ul>
        {/each}
        <noscript><button  type="submit"  class="ghost small">Show</button></noscript>
      </form>
      <form  method="post"  action="/calendar/color"  bind:this={colorForm}  hidden  data-color-form>
        <input  name="target"  bind:this={colorTarget}><input  name="color"  bind:this={colorValue}><input  name="back"  value={hereQ}>
      </form>
      {/if}
      {/if}

      {#if dot?.Sharing && !view && !person}
      <details  class="card sharing"  data-sharing>
        <summary>Share my calendar</summary>
        <ul  data-my-shares  class="shares">
          {#each F.rng(dot?.Sharing?.Mine) as [km, m]}
          <li>
            <span  class="who"><span  class="nm">{m?.GranteeName}</span>{#if F.eq(m?.Kind, "team")} <span  class="tag">team</span>{/if}
              {#if F.t(m?.CanEdit)}
              <span  class="acc"  role="img"  data-access="edit"  title="Can read and write: add and remove events"  aria-label="Can read and write: add and remove events"><svg  viewBox="0 0 24 24"  width="16"  height="16"  fill="none"  stroke="currentColor"  stroke-width="2"  stroke-linecap="round"  stroke-linejoin="round"  aria-hidden="true"><path  d="M12 20h9"/><path  d="M16.5 3.5a2.1 2.1 0 0 1 3 3L7 19l-4 1 1-4Z"/></svg></span>
              {:else}
              <span  class="acc"  role="img"  data-access="view"  title="Can view only"  aria-label="Can view only"><svg  viewBox="0 0 24 24"  width="16"  height="16"  fill="none"  stroke="currentColor"  stroke-width="2"  stroke-linecap="round"  stroke-linejoin="round"  aria-hidden="true"><path  d="M2 12s3.6-7 10-7 10 7 10 7-3.6 7-10 7S2 12 2 12Z"/><circle  cx="12"  cy="12"  r="3"/></svg></span>
              {/if}
            </span>
            <form  method="post"  action={"/calendar/share/" + S(m?.ID) + "/remove"}><button  type="submit"  class="ghost iconbtn stopshare"  title="Stop sharing"  aria-label={"Stop sharing with " + S(m?.GranteeName)}><svg  viewBox="0 0 24 24"  width="16"  height="16"  fill="none"  stroke="currentColor"  stroke-width="2"  stroke-linecap="round"  aria-hidden="true"><circle  cx="12"  cy="12"  r="9"/><path  d="m5.6 5.6 12.8 12.8"/></svg></button></form></li>
          {:else}
          <li  class="muted">Your calendar is only yours.</li>
          {/each}
        </ul>
        <form  method="post"  action="/calendar/share"  class="stack"  data-share>
          <select  name="person"  aria-label="Colleague"><option  value="">A colleague</option>{#each F.rng(dot?.Sharing?.People) as [kp, p]}<option  value={S(p?.ID)}>{p?.Name}</option>{/each}</select>
          <select  name="team"  aria-label="Team"><option  value="">or a team</option>{#each F.rng(dot?.Sharing?.Teams) as [kt, t]}<option  value={S(t?.ID)}>{t?.Name}</option>{/each}</select>
          <select  name="edit"  aria-label="What they may do"><option  value="">See my events</option><option  value="1">See, add and remove events</option></select>
          <button  type="submit">Share</button>
        </form>
      </details>
      {/if}
    </aside>

    <div  class="calmain">
    {#if vw === "month"}
      <table  class="calgridtbl calendar"  data-grid="month">
        <thead>
          <tr>
            <th>Sun</th><th>Mon</th><th>Tue</th><th>Wed</th>
            <th>Thu</th><th>Fri</th><th>Sat</th>
          </tr>
        </thead>
        <tbody>
          {#each F.rng(dot?.Days) as [k1, d1]}
            <tr>
              {#each F.rng(d1) as [k2, d2]}
                <td  data-day={F.dateonly(d2?.Date)}  class={"calcell" + S((F.t(F.not(d2?.InMonth)) ? (" muted") : "")) + S((F.t(d2?.Today) ? (" on") : "")) + (F.dateonly(d2?.Date) === pickedDay ? " picked" : "")}>
                  <a  class="small daynum"  href={narrow ? monthDayHref(d2?.Date) : dayHref(d2?.Date)}  aria-label={F.dateonly(d2?.Date)}>{F.day(d2?.Date)}</a>
                  {#each (d2?.Entries ?? []).slice(0, MORE) as d3, k3}
                    {@render chip(d3, "m" + k1 + "-" + k2, true)}
                  {/each}
                  {#if (d2?.Entries ?? []).length > MORE}<a  class="more small"  href={dayHref(d2?.Date)}  data-more>+{(d2?.Entries ?? []).length - MORE} more</a>{/if}
                </td>
              {/each}
            </tr>
          {/each}
        </tbody>
      </table>
    {:else if cp}
      <div  class="tscroll"  bind:this={tscroll}>
        <div  class="tgrid"  data-grid={vw}  style={"--n:" + cp.Cols.length}>
          <div  class="tcorner"></div>
          {#each cp.Cols as c}
            <a  class={"thead" + (c.Today ? " on" : "")}  href={dayHref(c.Date)}><span  class="muted small">{dayName(c.Date)}</span> <b>{F.day(c.Date)}</b></a>
          {/each}
          <div  class="tlabel allday">all day</div>
          {#each cp.Cols as c, ci}
            <div  class="tallday">{#each (c.Entries ?? []).filter((x) => isAllDay(x)) as x}{@render chip(x, vw + "a" + ci)}{/each}</div>
          {/each}
          <div  class="thours">{#each hours as h}<span  style={"height:" + HOUR_PX + "px"}>{h}</span>{/each}</div>
          {#each cp.Cols as c, ci}
            <div  data-day={F.dateonly(c.Date)}  class={"tcol" + (c.Today ? " on" : "")}  style={"height:" + (24 * HOUR_PX) + "px"}>
              {#each place(c.Entries ?? [], F.dateonly(c.Date)) as p}
                {@const b = box(p)}
                <div  class={"tev" + (b.height < 40 ? " short" : "")}  style={"top:" + b.top + "px;height:" + b.height + "px;left:" + (p.col * 100 / p.cols) + "%;width:calc(" + (100 / p.cols) + "% - 2px)"}>{@render chip(p.e, vw + "t" + ci)}{#if dragOk(p.e)}<span  class="tresize"  data-resize={S(p.e?.ID)}  aria-hidden="true"  title="Drag to change the end"></span>{/if}</div>
              {/each}
            </div>
          {/each}
        </div>
      </div>
    {/if}
    </div>

    {#if cp}
    <aside  class="calagenda"  data-agenda  aria-label="The day"  hidden={!agendaOpen}>
      <h2>{#if cp.AgendaOf}{cp.AgendaOf}: {/if}{F.date(cp.Date)}{#if overlay}<button  type="button"  class="ghost iconbtn closeday"  aria-label="Close the day list"  data-agenda-close  onclick={toggleAgenda}>&times;</button>{/if}</h2>
      <ul  class="agenda">
        {#each cp.Agenda ?? [] as a}
        <li  style={"--c:" + colorFor(a)}>
          <span  class="when small muted">{when(a)}</span>
          {@render chip(a, "g")}
          {#if a.OwnerName && !a.Masked && S(a.Kind) !== "holiday"}<span  class="muted small">{a.OwnerName}</span>{/if}
        </li>
        {:else}
        <li  class="muted">Nothing on this day.</li>
        {/each}
      </ul>
    </aside>
    {/if}
  </div>

  <div  popover="auto"  id="caladd"  class="dialogpop"  bind:this={addEl}>
    <form  method="post"  action="/calendar"  class="stack addform"  data-add-form>
      <h3>Add event</h3>
      <input  name="title"  required placeholder="Add title"  aria-label="Title"  class="bigtitle">
      <div  class="row wrap">
        <input  id="starts"  name="starts"  type="datetime-local"  required aria-label="From"  bind:value={addStart}>
        <span  class="muted">to</span>
        <input  id="ends"  name="ends"  type="datetime-local"  aria-label="To"  bind:value={addEnd}>
        <label  class="key"  for="all_day"><input  id="all_day"  name="all_day"  type="checkbox"  value="1"  onchange={(e) => { const r = document.getElementById("reminder") as HTMLSelectElement | null; if (r) r.value = e.currentTarget.checked ? "-1" : "10"; }}> All day</label>
      </div>
      <div  class="row wrap"  data-repeat>
        <label  for="repeat">Repeat</label>
        <select  id="repeat"  name="repeat"  aria-label="Repeat">
          <option  value="none">Does not repeat</option>
          <option  value="daily">Daily</option>
          <option  value="weekdays">Every weekday</option>
          <option  value="weekly">Weekly</option>
          <option  value="monthly">Monthly</option>
          <option  value="yearly">Yearly</option>
        </select>
        <label  for="interval">every</label>
        <input  id="interval"  name="interval"  type="number"  min="1"  max="999"  value="1"  style="width:4.5rem"  aria-label="Every how many">
      </div>
      <details  class="small">
        <summary  class="muted">Custom repeat</summary>
        <div  class="row wrap">
          <span  class="muted small">Weekly on</span>
          {#each ["SU", "MO", "TU", "WE", "TH", "FR", "SA"] as dy}<label  class="key"><input  type="checkbox"  name="days"  value={dy}> {dy}</label>{/each}
          <select  name="month_mode"  aria-label="Monthly on">
            <option  value="day">Monthly on the same date</option>
            <option  value="weekday">Monthly on the same weekday</option>
          </select>
        </div>
        <div  class="row wrap">
          <label  for="end">Ends</label>
          <select  id="end"  name="end"  aria-label="Ends">
            <option  value="never">Never</option>
            <option  value="on">On a day</option>
            <option  value="after">After a number of times</option>
          </select>
          <input  name="until"  type="date"  aria-label="Last day">
          <input  name="count"  type="number"  min="1"  max="1000"  placeholder="Times"  style="width:6rem"  aria-label="How many times">
        </div>
      </details>
      {#if (cp?.Guests ?? []).length}
      <details  class="guests"  data-guests>
        <summary>Add guests {#if guestN}<span  class="tag">{guestN}</span>{/if}</summary>
        <input  type="search"  placeholder="Find a person"  aria-label="Find a person"  bind:value={guestQ}>
        <ul  class="guestlist"  onchange={(e) => countGuests(e.currentTarget)}>
          {#each cp.Guests as g}
          <li  hidden={!!(guestQ && !S(g.Name).toLowerCase().includes(guestQ.toLowerCase()))}><label  class="key"><input  type="checkbox"  name="guests"  value={g.ID}> {g.Name}</label>{#if picked.includes(g.ID) && fbOf(g.ID)}<span  class={"fbstat " + (fbOf(g.ID).free ? "free" : "busy")}  data-freebusy={fbOf(g.ID).free ? "free" : "busy"}>{fbOf(g.ID).free ? "Free" : "Busy then"}</span>{/if}</li>
          {/each}
        </ul>
      </details>
      <details  class="findtime"  data-find-time>
        <summary>Find a time</summary>
        {#if fb}
        <div  class="row spread fbnav"><button  type="button"  class="ghost small"  onclick={() => shiftDay(-1)}>&lsaquo; Day</button><b>{F.date(fb.date)}</b><button  type="button"  class="ghost small"  onclick={() => shiftDay(1)}>Day &rsaquo;</button></div>
        <div  class="fbscroll">
        <div  class="fbgrid"  style={"--n:" + fb.people.length}  data-fb-grid>
          <div  class="fbhours">{#each Array.from({ length: 12 }, (_, i) => FB_FROM + i) as h}<span  style={"height:" + FB_H + "px"}>{h}:00</span>{/each}</div>
          {#each fb.people as p}
          <div  class="fbcol"  style={"height:" + (12 * FB_H) + "px"}  title={p.name}>
            <span  class="fbname">{p.name}</span>
            {#each p.busy as b}<i  class="fbbusy"  style={"top:" + fbTop(b[0]) + "px;height:" + fbHeight(b[0], b[1]) + "px"}></i>{/each}
            {#if fbSameDay}<i  class="fbpick"  style={"top:" + fbTop(mins(addStart)) + "px;height:" + fbHeight(mins(addStart), mins(addEnd) || mins(addStart) + 60) + "px"}></i>{/if}
          </div>
          {/each}
        </div>
        </div>
        <p  class="muted small">Hatched blocks are busy. Private events show as busy with nothing else.</p>
        {#if (fb.slots ?? []).length}
        <div  class="row wrap fbslots"  data-fb-slots><span  class="muted small">Everybody is free:</span>{#each fb.slots as sl}<button  type="button"  class="ghost small"  onclick={() => useSlot(sl)}>{sl.label}</button>{/each}</div>
        {:else}<p  class="muted small">No time this week in working hours when everybody is free.</p>{/if}
        {:else}
        <p  class="muted small">Add guests to see when they are free.</p>
        {/if}
      </details>
      {/if}
      <input  name="location"  placeholder="Add location"  aria-label="Where">
      <input  name="notes"  placeholder="Add description"  aria-label="Notes">
      <div  class="row wrap"  data-reminder>
        <label  for="reminder">Reminder</label>
        <select  id="reminder"  name="reminder"  aria-label="Reminder">
          <option value="-1">None</option><option value="0">When it starts</option><option value="5">5 minutes before</option><option value="10" selected>10 minutes before</option><option value="15">15 minutes before</option><option value="30">30 minutes before</option><option value="60">1 hour before</option><option value="1440">1 day before</option>
        </select>
      </div>
      <div  class="row wrap">
        <select  name="department"  aria-label="Whose">
          <option  value="">Mine</option>
          {#each F.rng(dot?.Departments) as [k4, d4]}<option  value={S(d4?.ID)}  selected={view === "exec" && S(d4?.ID) === dot?.Exec?.SpaceID}>{d4?.Name}</option>{/each}
        </select>
        {#if dot?.Exec?.PrivateOn}<label  class="key"  title="Only you and a super admin see what it is; everybody else who can look sees busy"><input  type="checkbox"  name="private"  value="1"> Private</label>{/if}
        {#each [1] as _}{#if (dot?.Sharing?.Others ?? []).some((o) => o?.CanEdit)}
        <select  name="calendar"  aria-label="On whose calendar"><option  value="">On my calendar</option>{#each F.rng(dot?.Sharing?.Others) as [kc, c]}{#if F.t(c?.CanEdit)}<option  value={S(c?.OwnerID)}>{c?.OwnerName}'s calendar</option>{/if}{/each}</select>
        {/if}{/each}
      </div>
      <div  class="row end">
        <button  type="button"  class="ghost"  popovertarget="caladd"  popovertargetaction="hide">Cancel</button>
        <button  type="submit">Save</button>
      </div>
    </form>
  </div>

  <div  popover="auto"  id="calphone"  class="dialogpop"  bind:this={phoneEl}  data-phone>
    <h3>Add to your phone or desktop calendar</h3>
  {#if F.t(dot?.FeedToken)}
    
    <p  class="err">
      This is the only time this address is shown. Copy it now. Subscribing to
      it in a calendar application gives that application read access to
      everything on this page, so treat it like a password.
    </p>
    <p><code>{dot?.BaseURL}/calendar/feed/{dot?.FeedToken}.ics</code></p>
  {/if}

  <p  class="muted small">
    A subscription is read only and covers only what you can already see. If an
    address is ever shared by accident, replace it: the previous one stops
    working immediately.
  </p>
  <form  method="post"  action="/calendar/feed"  class="row">
    {#if F.t(dot?.HasFeed)}
      <span  class="muted small">A feed has existed since {F.date(dot?.FeedMadeAt)}.</span>
      <button  type="submit"  name="action"  value="issue"  class="ghost small">Replace the address</button>
      <button  type="submit"  name="action"  value="revoke"  class="ghost small">Turn it off</button>
    {:else}
      <button  type="submit"  name="action"  value="issue">Create a subscribable address</button>
    {/if}
  </form>
  {#if F.t(dot?.DAV?.On)}
    <h3>Phone and desktop calendar apps</h3>
    {#if F.t(dot?.DAV?.New)}
      <p  class="err">
        This is the only time this app password is shown. Copy it now.
      </p>
      <p>User name <code>{dot?.DAV?.New?.Username}</code></p>
      <p>Password <code>{dot?.DAV?.New?.Secret}</code></p>
    {/if}
    <p  class="muted small">
      Calendar address <code>{dot?.DAV?.CalURL}</code><br>
      Contacts address <code>{dot?.DAV?.CardURL}</code><br>
      Add either as a CalDAV or CardDAV account on your phone or computer, with an app password below. The app reads and changes
      your calendar and the contacts you can see, and nothing more. Make one for each device so you can end one on its own.
    </p>
    {#if F.t(dot?.DAV?.Passwords)}
      <ul  class="files">
        {#each F.rng(dot?.DAV?.Passwords) as [kd, p]}
          <li  class="row spread">
            <span>{p?.Label} <span  class="muted small">{p?.Username}{#if F.t(p?.LastUsed)} &middot; last used {F.date(p?.LastUsed)}{/if}</span></span>
            <form  method="post"  action={"/calendar/dav/" + S(p?.ID) + "/remove"}  class="inline">
              <button  type="submit"  class="ghost small"  title="Remove">&times;</button>
            </form>
          </li>
        {/each}
      </ul>
    {/if}
    <form  method="post"  action="/calendar/dav"  class="row">
      <input  name="label"  placeholder="Which device, such as My phone"  aria-label="Device name"  style="flex:1">
      <button  type="submit">Make an app password</button>
    </form>
  {/if}

    <div  class="row end"><button  type="button"  class="ghost"  popovertarget="calphone"  popovertargetaction="hide">Close</button></div>
  </div>
</section>
{/snippet}
{@render content(dot)}

<style>
  .calbar { display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem; margin-bottom: 0.5rem; }
  .calbar h1 { margin: 0 0.5rem 0 0; font-size: 1.35rem; }
  .calbar .when { font-size: 1.05rem; color: var(--fg); font-weight: 600; margin-right: auto; }
  .stepper { gap: 0.15rem; }
  .iconbtn { display: inline-flex; align-items: center; justify-content: center; min-width: 2.2rem; min-height: 2.2rem; padding: 0 0.5rem; border-radius: 999px; text-decoration: none; color: var(--fg); background: transparent; border: 0; font-size: 1.25rem; cursor: pointer; }
  .iconbtn:hover { background: var(--hover); }
  .pickmy { gap: 0.25rem; }
  .pickmy select { width: auto; min-width: 8.6rem; }
  :global(table.calgridtbl) { width: 100%; table-layout: fixed; border-collapse: collapse; border: 1px solid var(--line-strong); }
  :global(table.calgridtbl th), :global(table.calgridtbl td) { border: 1px solid var(--line); text-align: left; }
  :global(table.calgridtbl th) { padding: 0.4rem; font-size: 0.75rem; text-transform: uppercase; letter-spacing: 0.04em; color: var(--muted); text-align: center; }
  .views { gap: 0.25rem; }
  .plus { position: relative; }
  .plusbtn { list-style: none; display: inline-flex; align-items: center; justify-content: center; width: 2.6rem; height: 2.6rem; border-radius: 50%; background: var(--accent); color: var(--accent-fg, #fff); font-size: 1.7rem; line-height: 1; cursor: pointer; box-shadow: var(--shadow, 0 2px 6px rgba(0, 0, 0, 0.3)); }
  .plusbtn::-webkit-details-marker { display: none; }
  .plusmenu { position: absolute; right: 0; top: 3rem; z-index: 20; min-width: 17rem; padding: 0.35rem; display: grid; gap: 0.1rem; background: var(--panel); border: 1px solid var(--line-strong); border-radius: 10px; box-shadow: 0 8px 24px rgba(0, 0, 0, 0.35); }
  .plusmenu button { text-align: left; background: transparent; border: 0; color: var(--fg); padding: 0.55rem 0.7rem; border-radius: 6px; cursor: pointer; font: inherit; }
  .plusmenu button:hover { background: var(--hover); }
  .calgrid { display: grid; grid-template-columns: 16rem minmax(0, 1fr) 15rem; gap: 0.9rem; align-items: start; }
  .calgrid.noside { grid-template-columns: minmax(0, 1fr) 15rem; }
  .calgrid.noagenda { grid-template-columns: 16rem minmax(0, 1fr); }
  .calgrid.noside.noagenda { grid-template-columns: minmax(0, 1fr); }
  /* a middle width: the day panel floats over the month's right edge, so the month keeps its columns */
  .calgrid.over, .calgrid.over.noagenda { grid-template-columns: 16rem minmax(0, 1fr); }
  .calgrid.over.noside, .calgrid.over.noside.noagenda { grid-template-columns: minmax(0, 1fr); }
  .calgrid.over { position: relative; }
  .calgrid.over .calagenda { position: absolute; right: 0; top: 0; width: 17rem; max-height: calc(100vh - 12rem); overflow: auto; z-index: 30; box-shadow: 0 10px 30px rgba(0, 0, 0, 0.45); }
  .closeday { float: right; min-width: 1.8rem; min-height: 1.8rem; font-size: 1.1rem; }
  .rsvp { gap: 0.4rem; align-items: center; }
  .rsvp button.on { background: var(--accent) !important; color: var(--accent-fg, #fff) !important; border-color: var(--accent) !important; font-weight: 700; }
  .attendees { list-style: none; margin: 0.5rem 0 0; padding: 0; display: grid; gap: 0.15rem; }
  .attendees .dotans { display: inline-block; width: 0.55rem; height: 0.55rem; border-radius: 50%; margin-right: 0.4rem; border: 2px solid var(--muted); box-sizing: border-box; }
  .attendees .yes .dotans { background: #2e9e5b; border-color: #2e9e5b; }
  .attendees .no .dotans { background: #d1433f; border-color: #d1433f; }
  .attendees .maybe .dotans { border-color: #d19a1f; background: color-mix(in srgb, #d19a1f 40%, transparent); }
  .calagenda[hidden] { display: none; }
  .more { display: block; padding: 0 0.45rem; color: var(--muted); text-decoration: none; }
  .more:hover { color: var(--fg); }
  .tm { font-weight: 600; opacity: 0.8; }
  .calside { display: grid; grid-template-columns: minmax(0, 1fr); gap: 0.35rem; min-width: 0; width: 100%; overflow: hidden; align-content: start; }
  .calside > * { min-width: 0; max-width: 100%; }
  .calside .minihead { margin: 0 0 0.15rem; }
  .calside .minihead b { font-size: 0.85rem; font-weight: 600; color: var(--fg); white-space: nowrap; }
  .calside .listhead { margin: 0.55rem 0 0.1rem; }
  .calrows { display: grid; gap: 1px; }
  .calrow { display: block; padding: 0.3rem 0.5rem; border-radius: 6px; color: var(--fg); text-decoration: none; font-size: 0.88rem; }
  .calrow:hover { background: var(--hover); }
  .calrow.on { background: var(--tint, color-mix(in srgb, var(--accent) 12%, transparent)); color: var(--accent); font-weight: 650; }
  .calrows .picker select { width: 100%; font-size: 0.85rem; margin-top: 0.25rem; }
  .callist { list-style: none; margin: 0; padding: 0; display: grid; gap: 1px; }
  .callist li { display: flex; align-items: center; gap: 0.4rem; }
  .callist .key { flex: 1; min-width: 0; padding: 0.15rem 0.2rem; }
  .callist .key .nm { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .callist .nm { color: var(--fg); }
  .callist .swatch { flex: none; width: 0.9rem; height: 0.9rem; }
  .callist .key i { flex: none; width: 0.8rem; height: 0.8rem; border-radius: 50%; }
  .calside[hidden] { display: none; }
  .calmain { min-width: 0; }
  .calagenda { min-width: 0; border: 1px solid var(--line-strong); border-radius: 10px; padding: 0.7rem 0.8rem; background: var(--panel); position: sticky; top: 0.5rem; }
  .calagenda h2 { font-size: 1rem; margin: 0 0 0.5rem; }
  .agenda { list-style: none; margin: 0; padding: 0; display: grid; gap: 0.5rem; }
  .agenda > li { display: grid; gap: 0.1rem; border-left: 3px solid var(--c); padding-left: 0.5rem; }
  .minihead b { font-size: 0.95rem; }
  .minigrid { display: grid; grid-template-columns: repeat(7, 1fr); gap: 1px; text-align: center; }
  .minigrid .mname { font-size: 0.7rem; color: var(--muted); padding: 0.15rem 0; }
  .minigrid .mday { font-size: 0.78rem; width: 1.7rem; height: 1.7rem; display: grid; place-items: center; margin: 0 auto; padding: 0; border-radius: 50%; color: var(--fg); text-decoration: none; }
  .minigrid .mday:hover { background: var(--hover); }
  .minigrid .mday.other { color: var(--muted); opacity: 0.6; }
  .minigrid .mday.infocus { background: color-mix(in srgb, var(--accent) 14%, transparent); }
  .minigrid .mday.today { outline: 1px solid var(--accent); font-weight: 700; border-radius: 50%; }
  .minigrid .mday.picked { background: var(--accent); color: var(--accent-fg, #fff); border-radius: 50%; }
  .listhead { font-size: 0.78rem; text-transform: uppercase; letter-spacing: 0.05em; color: var(--muted); margin: 0.7rem 0 0.2rem; }
  .callist .nm { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .swatch { flex: none; min-height: 0; box-sizing: border-box; appearance: none; -webkit-appearance: none; width: 1rem; height: 1rem; padding: 0; border: 0; border-radius: 50%; background: none; cursor: pointer; }
  .swatch::-webkit-color-swatch-wrapper { padding: 0; }
  .swatch::-webkit-color-swatch { border: 0; border-radius: 50%; }
  .swatch::-moz-color-swatch { border: 0; border-radius: 50%; }
  .legend { gap: 0.9rem; margin: 0.5rem 0 0.75rem; align-items: center; }
  .key { display: inline-flex; align-items: center; gap: 0.35rem; font-size: 0.85rem; }
  .key i { width: 0.7rem; height: 0.7rem; border-radius: 3px; display: inline-block; }
  .sharing { padding: 0.5rem 0.7rem; }
  .sharing summary { cursor: pointer; font-weight: 600; font-size: 0.9rem; }
  .sharing .shares { list-style: none; padding: 0; margin: 0.6rem 0; display: grid; gap: 0.4rem; }
  .sharing .shares li { display: flex; justify-content: space-between; align-items: center; gap: 0.5rem; min-width: 0; }
  .sharing .shares .who { display: flex; align-items: center; gap: 0.4rem; min-width: 0; flex: 1 1 auto; flex-wrap: wrap; }
  .sharing .shares .nm { min-width: 0; overflow-wrap: anywhere; }
  .sharing .shares .acc { display: inline-flex; color: var(--muted, inherit); }
  .sharing .shares form { flex: 0 0 auto; margin: 0; }
  .sharing .shares .stopshare { flex: 0 0 auto; padding: 0.2rem; line-height: 0; }
  :global(table.calendar td.calcell) { vertical-align: top; padding: 0.35rem 0.4rem; height: 6.5rem; min-width: 0; }
  :global(table.calendar td.calcell .daynum) { display: inline-block; margin-bottom: 0.2rem; color: inherit; text-decoration: none; }
  :global(table.calendar td.calcell.on .daynum) { background: var(--accent); color: var(--accent-fg, #fff); border-radius: 50%; padding: 0.05rem 0.4rem; font-weight: 700; }
  /* hc-ev keeps the global tonal button style off the chip, which would wipe its colour */
  .evchip.hc-ev { display: block; width: 100%; text-align: left; margin: 0 0 0.2rem; padding: 0.1rem 0.3rem; font-size: 0.72rem; font-weight: 500; line-height: 1.3; color: var(--fg); background: color-mix(in srgb, var(--c) 20%, transparent); border: 0; border-left: 3px solid var(--c); border-radius: 4px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; cursor: pointer; }
  .evchip.hc-ev b { font-weight: 700; }
  /* every person's chip, swatch and key carries a thin line: black on the light page, white on the dark one, so a white person reads on white */
  .evchip.hc-ev, .key i, .swatch { --chipline: rgba(255, 255, 255, 0.85); outline: 1px solid var(--chipline); outline-offset: -1px; }
  :global(:root[data-theme='day']) .evchip.hc-ev, :global(:root[data-theme='day']) .key i, :global(:root[data-theme='day']) .swatch { --chipline: #000; }
  .evchip.hc-ev.hol { background: color-mix(in srgb, var(--c) 12%, transparent); font-style: italic; }
  .evchip.hc-ev.busy { color: var(--muted, var(--fg)); background: repeating-linear-gradient(135deg, color-mix(in srgb, var(--c) 18%, transparent) 0 6px, transparent 6px 12px); font-style: italic; }
  .tabs { gap: 0.4rem; margin: 0 0 0.25rem; }
  .tab { padding: 0.3rem 0.85rem; border-radius: 999px; border: 1px solid var(--line-strong); color: var(--fg); text-decoration: none; font-size: 0.9rem; }
  .tab.on { background: var(--accent); border-color: var(--accent); color: var(--accent-fg, #fff); font-weight: 600; }
  .evchip.hc-ev:hover { background: color-mix(in srgb, var(--c) 32%, transparent); }
  .evpop { margin: auto; min-width: min(20rem, 90vw); padding: 0.9rem 1.1rem; background: var(--panel); color: var(--fg); border: 1px solid var(--line-strong); border-top: 3px solid var(--c); border-radius: 10px; }
  .evpop h4 { margin: 0 0 0.3rem; }
  .evpop .row { gap: 0.5rem; margin-top: 0.6rem; }
  .evpop .notes { white-space: pre-line; }
  .dialogpop { margin: auto; width: min(34rem, 94vw); max-height: 92vh; overflow: auto; padding: 1rem 1.2rem; background: var(--panel); color: var(--fg); border: 1px solid var(--line-strong); border-radius: 12px; }
  .dialogpop::backdrop { background: rgba(0, 0, 0, 0.45); }
  .dialogpop h3 { margin: 0 0 0.5rem; }
  .addform { gap: 0.6rem; }
  .addform .bigtitle { font-size: 1.2rem; padding: 0.4rem 0.2rem; background: transparent; border: 0; border-bottom: 2px solid var(--line-strong); border-radius: 0; }
  .guestlist li { display: flex; justify-content: space-between; gap: 0.5rem; }
  .fbstat { font-size: 0.72rem; padding: 0 0.4rem; border-radius: 999px; border: 1px solid currentColor; }
  .fbstat.free { color: #2e9e5b; }
  .fbstat.busy { color: #d1433f; }
  .findtime { margin: 0.2rem 0; }
  .fbnav { justify-content: space-between; margin: 0.3rem 0; }
  .fbgrid { display: grid; grid-template-columns: 3rem repeat(var(--n), minmax(0, 1fr)); border: 1px solid var(--line-strong); border-radius: 8px; overflow: hidden; margin-top: 0.3rem; }
  .fbhours { padding-top: 1.4rem; }
  .fbhours span { display: block; font-size: 0.68rem; color: var(--muted); text-align: right; padding-right: 0.3rem; box-sizing: border-box; }
  .fbcol { position: relative; margin-top: 1.4rem; border-left: 1px solid var(--line); background-image: repeating-linear-gradient(to bottom, transparent 0 27px, var(--line) 27px 28px); }
  .fbname { position: absolute; top: -1.4rem; left: 0; right: 0; text-align: center; font-size: 0.72rem; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .fbbusy { position: absolute; left: 2px; right: 2px; border-radius: 3px; background: repeating-linear-gradient(135deg, color-mix(in srgb, #d1433f 55%, transparent) 0 5px, color-mix(in srgb, #d1433f 25%, transparent) 5px 10px); }
  .fbpick { position: absolute; left: 0; right: 0; border: 2px solid var(--accent); border-radius: 3px; pointer-events: none; }
  .fbslots { gap: 0.3rem; align-items: center; }
  .guestlist { list-style: none; margin: 0.4rem 0 0; padding: 0; max-height: 9rem; overflow: auto; display: grid; gap: 0.15rem; }
  .row.end { justify-content: flex-end; gap: 0.5rem; }
  /* the hours: a column of hour labels and one column a day, an hour being 48px */
  .tscroll { overflow: auto; max-height: calc(100vh - 14rem); border: 1px solid var(--line-strong); border-radius: 10px; }
  .tgrid { display: grid; grid-template-columns: 3.2rem repeat(var(--n), minmax(0, 1fr)); min-width: calc(3.2rem + var(--n) * 3.4rem); }
  .thead { text-align: center; padding: 0.35rem 0; text-decoration: none; color: var(--fg); position: sticky; top: 0; background: var(--panel); z-index: 2; border-bottom: 1px solid var(--line-strong); }
  .thead.on b { background: var(--accent); color: var(--accent-fg, #fff); border-radius: 50%; padding: 0.1rem 0.45rem; }
  .tcorner, .tlabel { background: var(--panel); position: sticky; top: 0; z-index: 3; }
  .tlabel { top: 2.35rem; }
  .tallday { position: sticky; top: 2.35rem; z-index: 2; background: var(--panel); }
  .tlabel { font-size: 0.7rem; color: var(--muted); padding: 0.2rem; text-align: right; }
  .tallday { padding: 0.15rem; border-left: 1px solid var(--line); border-bottom: 1px solid var(--line-strong); min-height: 1.4rem; min-width: 0; }
  .thours { display: grid; }
  .thours span { font-size: 0.7rem; color: var(--muted); text-align: right; padding-right: 0.3rem; transform: translateY(-0.5em); box-sizing: border-box; }
  .tcol { position: relative; border-left: 1px solid var(--line); background-image: repeating-linear-gradient(to bottom, transparent 0 47px, var(--line) 47px 48px); min-width: 0; }
  .tcol.on { background-color: color-mix(in srgb, var(--accent) 5%, transparent); }
  .tresize { position: absolute; left: 0; right: 0; bottom: 0; height: 7px; cursor: ns-resize; z-index: 3; touch-action: none; }
  .tev:hover .tresize::after, .tev:focus-within .tresize::after { content: ''; display: block; margin: 2px auto 0; width: 22px; height: 2px; border-radius: 2px; background: var(--fg); opacity: 0.4; }
  :global(.evchip[data-drag]) { cursor: grab; }
  :global(.tev.dragging) { z-index: 20; opacity: 0.85; box-shadow: 0 6px 18px rgba(0, 0, 0, 0.35); }
  :global(td.drop), :global(.tcol.drop) { outline: 2px solid var(--accent); outline-offset: -2px; }
  :global(.calsr) { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0 0 0 0); white-space: nowrap; }
  .tev { position: absolute; padding-right: 2px; min-width: 0; box-sizing: border-box; overflow: hidden; }
  /* min-height 0: the global button height would make a half hour event taller than its box and the box would cut off its bottom edge */
  .tev :global(.evchip.hc-ev) { height: 100%; min-height: 0; box-sizing: border-box; white-space: normal; margin: 0; }
  .tev.short :global(.evchip.hc-ev) { white-space: nowrap; }
  @media (max-width: 1100px) {
    .calgrid, .calgrid.noside { grid-template-columns: minmax(0, 1fr); }
    .calgrid.noside .calside { display: none; }
    .calagenda { position: static; }
    .calside { order: 3; }
    .calagenda { order: 2; }
    .calmain { order: 1; }
  }
  /* a title in the month reads on up to two lines before it is cut, as a narrow day cell has little room for one */
  @media (min-width: 701px) {
    :global(table.calendar .evchip.hc-ev) { display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; line-clamp: 2; white-space: normal; overflow-wrap: anywhere; text-overflow: clip; }
  }
  /* a tablet and a phone: the month and year pickers sit side by side, not one above the other */
  @media (max-width: 1100px) {
    .pickmy { display: flex; flex-direction: row; flex-wrap: nowrap; }
    .pickmy select { min-width: 8.6rem; flex: 0 0 auto; }
  }
  /* a finger: every control a person taps is at least 44 px */
  @media (pointer: coarse) {
    .iconbtn { min-width: 2.75rem; min-height: 2.75rem; }
    .tab { padding: 0.65rem 1rem; }
    .plusmenu button { min-height: 2.75rem; }
    .minigrid .mday { width: 2rem; height: 2rem; }
    .callist li { min-height: 2.75rem; }
    .swatch { width: 1.6rem; height: 1.6rem; }
    .evpop :global(button), .evpop :global(summary), .evpop :global(input), .dialogpop :global(button), .dialogpop :global(select), .dialogpop :global(input:not([type=checkbox]):not([type=radio])), .dialogpop :global(summary) { min-height: 2.75rem; }
    .evpop :global(label), .dialogpop :global(label.key) { min-height: 2.75rem; display: inline-flex; align-items: center; }
    .guestlist li { min-height: 2.75rem; align-items: center; }
  }
  @media (max-width: 700px) {
    .calbar h1 { font-size: 1.1rem; }
    .pickmy { flex-basis: 100%; }
    .pickmy select { min-width: 0; flex: 1 1 0; }
    .plusmenu { min-width: min(17rem, calc(100vw - 2rem)); }
    /* the month on a phone: a day is one big tap target (its number covers the cell), a dot is only a colour; the list under the month has the words */
    :global(table.calendar td.calcell) { position: relative; }
    :global(table.calendar td.calcell .daynum::after) { content: ''; position: absolute; inset: 0; }
    :global(table.calendar td.calcell.picked) { background: color-mix(in srgb, var(--accent) 12%, transparent); box-shadow: inset 0 0 0 2px var(--accent); }
    :global(table.calendar .evchip.hc-ev) { pointer-events: none; }
    /* a week is wider than the screen: seven columns of a readable width, the hours stay put while it slides */
    .tgrid { min-width: calc(3.2rem + var(--n) * 5.6rem); }
    .tcorner, .tlabel, .thours { position: sticky; left: 0; z-index: 4; background: var(--panel); }
    .tcorner { z-index: 6; }
    .thead { display: flex; flex-direction: column; align-items: center; justify-content: center; line-height: 1.2; height: 2.9rem; box-sizing: border-box; padding: 0; }
    /* the all-day strip sticks right under the two line day header, so it never covers the hour labels beneath it */
    .tlabel, .tallday { top: 2.9rem; }
    /* the event box and the add form rise from the bottom of the screen, as a phone's own calendar does */
    .evpop { margin: auto 0 0; width: 100vw; max-width: none; border-radius: 16px 16px 0 0; border-width: 3px 0 0; padding-bottom: calc(1rem + env(safe-area-inset-bottom, 0px)); max-height: 85dvh; overflow: auto; }
    .dialogpop { margin: auto 0 0; width: 100vw; max-width: none; max-height: 94dvh; border-radius: 16px 16px 0 0; border-width: 1px 0 0; padding-bottom: calc(1rem + env(safe-area-inset-bottom, 0px)); }
    .fbscroll { overflow-x: auto; }
    .fbgrid { min-width: calc(3rem + var(--n) * 4.8rem); }
    .addform :global(.row.wrap input[type=datetime-local]) { flex: 1 1 100%; width: 100%; min-width: 0; }
    .addform .row.wrap > .muted { display: none; }
    .calbar .when { flex-basis: 100%; order: 9; }
    :global(table.calendar td.calcell) { height: 3.4rem; padding: 0.2rem; }
    :global(table.calendar th) { font-size: 0.7rem; padding: 0.3rem 0; }
    /* a month on a phone shows each event as a dot of its colour; the day's list under it has the words */
    :global(table.calendar .evchip.hc-ev) { display: inline-block; width: 0.55rem; height: 0.55rem; min-height: 0; min-width: 0; line-height: 0; aspect-ratio: 1; padding: 0; margin: 0 1px; border: 0; border-radius: 50%; background: var(--c); font-size: 0; overflow: hidden; }
  }
</style>
