<script lang="ts">
  // @ts-nocheck
  // Shifts and open shifts as lists with room: the person's shifts in the range, the next three weeks, and every open shift to
  // fill or claim. A manager adds a shift here with every field in view.
  import { gridShifts } from './lib';
  import Toolbar from './Toolbar.svelte';
  import ShiftDetail from './ShiftDetail.svelte';
  import AddShift from './AddShift.svelte';
  let { s, pg }: { s: any; pg: any } = $props();
  const manage = $derived(!!s?.Caps?.Manage);
  const inRange = $derived(gridShifts(s).filter((x) => !x.Open));
</script>

<Toolbar {s} {pg} group={false} />

{#if manage}
  <section class="sched-block" aria-label="Add a shift">
    <h2>Add a shift</h2>
    <AddShift {s} cls="sched-inline" />
  </section>
{/if}

<section class="sched-block" aria-label="Shifts in this range">
  <h2>Shifts, {s?.RangeLabel}</h2>
  {#if inRange.length === 0}<p class="muted small">No shifts in this range.</p>{/if}
  <ul class="plain">
    {#each inRange as sh}
      <li class="sched-item" id={'s-' + sh.ID}>
        <details class={'sched-line' + (sh.Draft ? ' draft' : '')}>
          <summary><strong>{sh.DayLabel}</strong>, {sh.Label} at {sh.SiteName}{sh.PositionName ? ' (' + sh.PositionName + ')' : ''} for {sh.PersonName}{sh.Draft ? ' · not published' : ''}</summary>
          <ShiftDetail {s} {sh} cls="sched-inline" />
        </details>
      </li>
    {/each}
  </ul>
</section>

<section class="sched-block" aria-label="Open shifts">
  <h2>Open shifts</h2>
  {#if (s?.Open ?? []).length === 0}<p class="muted small">No open shifts in the next three weeks.</p>{/if}
  <ul class="plain">
    {#each s?.Open ?? [] as sh}
      <li class="sched-item" id={'o-' + sh.ID}>
        <details class={'sched-line' + (sh.Draft ? ' draft' : '')}>
          <summary><strong>{sh.DayLabel}</strong>, {sh.Label} at {sh.SiteName}{sh.PositionName ? ' (' + sh.PositionName + ')' : ''}{sh.Draft ? ' · not published' : ''}</summary>
          <ShiftDetail {s} {sh} cls="sched-inline" />
        </details>
      </li>
    {/each}
  </ul>
</section>

<section class="sched-block" aria-label="Upcoming shifts">
  <h2>{s?.Everyone ? 'Everybody\'s next three weeks' : 'The next three weeks'}</h2>
  {#if (s?.Upcoming ?? []).length === 0}<p class="muted small">Nothing on the schedule in the next three weeks.</p>{/if}
  <ul class="plain">
    {#each s?.Upcoming ?? [] as sh}
      <li class="sched-item"><strong>{sh.DayLabel}</strong>, {sh.Label} at {sh.SiteName}{sh.PositionName ? ' (' + sh.PositionName + ')' : ''}{s?.Everyone ? ' for ' + sh.PersonName : ''}{sh.Draft ? ' · not published' : ''}</li>
    {/each}
  </ul>
</section>
