<script lang="ts">
  // @ts-nocheck
  // The Schedule & Time tab strip: the one list of screens, the same on every screen of the tool (the schedule, shifts, the clock, My time, Time off,
  // the hours to approve and the reports), so going from one to the next never changes the menu. A screen of the tool passes the schedule it is drawing (s) and
  // its links keep the person and the location; any other screen passes its own path.
  import { sections, visibleSections, extraTabs, href } from './lib';
  let { path = '', pg, s = undefined }: { path?: string; pg: any; s?: any } = $props();
  // The screens of the tool that are their own addresses, so the strip knows which one is lit.
  const own = { '/time': 'mytime', '/time-off': 'timeoff' };
  const section = $derived(s?.Section ?? own[path] ?? '');
  // Who may open what. The schedule page knows exactly (s.Caps); every other screen reads the same answer from the page.
  const caps = $derived(s?.Caps ?? { Manage: !!pg?.ScheduleManage, Admin: !!pg?.ScheduleAdmin });
  const nav = $derived(visibleSections({ Caps: caps }));
  const waiting = $derived(s ? (s?.Requests ?? []).length + (s?.TimeOffToDecide ?? []).length + (s?.Availability ?? []).length : (pg?.SchedulePending ?? 0));
  // A subscreen's link keeps the person and the location, and the range only for the screens drawn over one.
  const link = (x) => (!s || x.plain ? x.path : x.key === 'schedule' || x.key === 'shifts' ? href(s, x.path) : href(s, x.path, { view: '', d: '', group: '', filter: '' }));
  const more = $derived(extraTabs(pg));
</script>
<nav class="tabs sched-subnav" aria-label="Schedule and Time">
  {#each nav as x}
    <a class={section === x.key ? 'on' : ''} href={link(x)} aria-current={section === x.key ? 'page' : undefined} data-section-link={x.key}>{x.label}{#if x.key === 'approvals' && waiting}<span class="ncount">{waiting}</span>{/if}{#if x.key === 'timeoff' && pg?.TimeOffPending}<span class="ncount">{pg.TimeOffPending}</span>{/if}</a>
  {/each}
  {#each more as x}<a class={path === x.href ? 'on' : ''} href={x.href} aria-current={path === x.href ? 'page' : undefined} data-section-link={x.href}>{x.label}</a>{/each}
</nav>
