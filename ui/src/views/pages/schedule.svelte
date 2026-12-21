<script lang="ts">
  // @ts-nocheck
  // Schedule & Time. One tool, a screen for each part of it, each at its own address under /schedule. The picker at the top
  // says whose schedule and time every screen shows; it starts as the signed-in person.
  import Picker from '../schedule/Picker.svelte';
  import Grid from '../schedule/Grid.svelte';
  import Shifts from '../schedule/Shifts.svelte';
  import Positions from '../schedule/Positions.svelte';
  import Requests from '../schedule/Requests.svelte';
  import Availability from '../schedule/Availability.svelte';
  import Clock from '../schedule/Clock.svelte';
  import Approvals from '../schedule/Approvals.svelte';
  import Locations from '../schedule/Locations.svelte';
  import Settings from '../schedule/Settings.svelte';
  import Payroll from '../schedule/Payroll.svelte';
  import { visibleSections, extraTabs, href } from '../schedule/lib';
  let { pg }: { pg: any; onEnv?: any } = $props();
  const s: any = $derived(pg?.Schedule);
  const section = $derived(s?.Section || 'schedule');
  const nav = $derived(visibleSections(s));
  const waiting = $derived((s?.Requests ?? []).length + (s?.TimeOffToDecide ?? []).length + (s?.Availability ?? []).length);
  // A subscreen's link keeps the person and the location, and the range only for the screens drawn over one.
  const link = (x) => (x.plain ? x.path : x.key === 'schedule' || x.key === 'shifts' ? href(s, x.path) : href(s, x.path, { view: '', d: '', group: '', filter: '' }));
</script>

<section class="card schedule" data-view={s?.View} data-section={section}>
  <h1>Schedule &amp; Time</h1>
  {#if pg?.Message}<p class="ok">{pg.Message}</p>{/if}
  {#if s?.Message}<p class="ok">{s.Message}</p>{/if}

  <Picker {s} {pg} />

  <nav class="tabs sched-subnav" aria-label="Schedule and Time">
    {#each nav as x}
      <a class={section === x.key ? 'on' : ''} href={link(x)} aria-current={section === x.key ? 'page' : undefined} data-section-link={x.key}>{x.label}{#if x.key === 'approvals' && waiting}<span class="ncount">{waiting}</span>{/if}</a>
    {/each}
    {#each extraTabs(pg) as x}<a href={x.href} data-section-link={x.href}>{x.label}</a>{/each}
  </nav>

  {#if section === 'schedule'}<Grid {s} {pg} />
  {:else if section === 'shifts'}<Shifts {s} {pg} />
  {:else if section === 'positions'}<Positions {s} {pg} />
  {:else if section === 'requests'}<Requests {s} {pg} />
  {:else if section === 'availability'}<Availability {s} {pg} />
  {:else if section === 'clock'}<Clock {s} {pg} />
  {:else if section === 'approvals'}<Approvals {s} {pg} />
  {:else if section === 'locations'}<Locations {s} {pg} />
  {:else if section === 'settings'}<Settings {s} {pg} />
  {:else if section === 'payroll'}<Payroll {s} {pg} />
  {/if}
</section>
