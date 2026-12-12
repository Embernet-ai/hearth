<script lang="ts">
  // @ts-nocheck
  // The hours file for payroll: approved time for a pay period, in the layout Gusto imports.
  let { s }: { s: any; pg?: any } = $props();
</script>

<section class="sched-block" aria-label="Payroll export">
  <h2>Payroll</h2>
  <form method="get" action="/schedule/gusto.csv" class="stack">
    <p class="muted small">Approved time for a pay period as the hours file Gusto imports. Hours over the weekly limit go in the overtime column.</p>
    <div class="row">
      <label>First day <input type="date" name="from" value={s?.PayFrom} required /></label>
      <label>Last day <input type="date" name="to" value={s?.PayTo} required /></label>
    </div>
    <button type="submit" class="ghost small">Download the Gusto file</button>
  </form>
</section>
