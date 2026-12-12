<script lang="ts">
  // @ts-nocheck
  // The organization's scheduling rules: when the week starts, what counts as overtime, and what employees may do.
  import Keep from './Keep.svelte';
  import { weekdays } from './lib';
  let { s }: { s: any; pg?: any } = $props();
</script>

<section class="sched-block" aria-label="Rules and settings">
  <h2>Rules and settings</h2>
  <form method="post" action="/schedule/settings" class="stack">
    <Keep {s} />
    <label>First day of the week
      <select name="week_starts">
        {#each weekdays as d, i}<option value={i} selected={i === s?.Settings?.WeekStarts}>{d}</option>{/each}
      </select>
    </label>
    <label>Overtime over, hours a week <input type="number" name="overtime_hours" min="1" max="168" value={s?.Settings?.OvertimeHours} /></label>
    <label>Rest between shifts, hours <input type="number" name="clopening_rest_hours" min="0" max="48" value={s?.Settings?.ClopeningRestHours} /></label>
    <label class="row"><input type="checkbox" name="employees_see_all" value="1" checked={s?.Settings?.EmployeesSeeAll} /> Employees see everybody's schedule</label>
    <label class="row"><input type="checkbox" name="shift_acceptance" value="1" checked={s?.Settings?.ShiftAcceptance} /> Employees confirm or decline their shifts</label>
    <label class="row"><input type="checkbox" name="allow_drops" value="1" checked={s?.Settings?.AllowDrops} /> Employees can give shifts away</label>
    <label class="row"><input type="checkbox" name="allow_swaps" value="1" checked={s?.Settings?.AllowSwaps} /> Employees can swap shifts</label>
    <label class="row"><input type="checkbox" name="restrict_to_match" value="1" checked={s?.Settings?.RestrictToMatch} /> Offers and swaps need the same location and position</label>
    <button type="submit" class="primary small">Save the settings</button>
  </form>
</section>
