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
  import Tabs from '../schedule/Tabs.svelte';
  import { sections } from '../schedule/lib';
  let { pg }: { pg: any; onEnv?: any } = $props();
  const s: any = $derived(pg?.Schedule);
  const section = $derived(s?.Section || 'schedule');
  // The heading is the screen's own name, the same as My time and Time off, which sit under the same tab strip; the first screen is named for the tool.
  const title = $derived(section === 'schedule' ? 'Schedule & Time' : (sections.find((x) => x.key === section)?.label ?? 'Schedule & Time'));
</script>

<section class="schedule schedpage" data-view={s?.View} data-section={section}>
  <Tabs {pg} {s} />

  <header class="schedhead">
    <h1>{title}</h1>
    {#if section !== 'locations'}<Picker {s} {pg} />{/if}
  </header>
  {#if pg?.Message}<p class="ok">{pg.Message}</p>{/if}
  {#if s?.Message}<p class="ok">{s.Message}</p>{/if}

  {#if section === 'schedule'}<Grid {s} {pg} />
  {:else}
    <div class="sched-body">
      {#if section === 'shifts'}<Shifts {s} {pg} />
      {:else if section === 'positions'}<Positions {s} {pg} />
      {:else if section === 'requests'}<Requests {s} {pg} />
      {:else if section === 'availability'}<Availability {s} {pg} />
      {:else if section === 'clock'}<Clock {s} {pg} />
      {:else if section === 'approvals'}<Approvals {s} {pg} />
      {:else if section === 'locations'}<Locations {s} {pg} />
      {:else if section === 'settings'}<Settings {s} {pg} />
      {:else if section === 'payroll'}<Payroll {s} {pg} />
      {/if}
    </div>
  {/if}
</section>
