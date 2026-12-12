<script lang="ts">
  // @ts-nocheck
  // The time clock: clock in or out with the phone's location, who is in now, who is late, and the punches that were outside
  // the fence waiting for a manager to look.
  import Keep from './Keep.svelte';
  let { s }: { s: any; pg?: any } = $props();
  const manage = $derived(!!s?.Caps?.Manage);
  const own = $derived(s?.Everyone || s?.PersonID === s?.Me);
</script>

<section class="sched-block" aria-label="Time clock">
  <h2>Time clock</h2>
  {#if own}
    <form method="post" action="/schedule/clock" class="stack sched-clock" data-geo="1">
      <input type="hidden" name="do" value={s?.ClockedIn ? 'out' : 'in'} />
      <input type="hidden" name="lat" value="" />
      <input type="hidden" name="lng" value="" />
      <input type="hidden" name="accuracy_m" value="" />
      <Keep {s} />
      {#if !s?.ClockedIn}
        <label>Location
          <select name="site_id">
            <option value="">The location of my shift</option>
            {#each (s?.Sites ?? []).filter((x) => x.Schedulable) as x}<option value={x.ID}>{x.Name}</option>{/each}
          </select>
        </label>
      {/if}
      <button type="submit" class="primary">{s?.ClockedIn ? 'Clock out' : 'Clock in'}</button>
      <p class="muted small" data-geo-note>Your phone's location is sent with the punch. A punch away from the location is still counted and goes to your manager to look at.</p>
    </form>
  {:else}
    <p class="muted small">A person clocks themselves in and out. Pick yourself to use your own clock.</p>
  {/if}
</section>

<section class="sched-block" aria-label="Clocked in now">
  <h2>Clocked in now</h2>
  {#if (s?.NowIn ?? []).length === 0}<p class="muted small">Nobody.</p>{/if}
  <ul class="plain">
    {#each s?.NowIn ?? [] as p}
      <li class="sched-item">
        <strong>{p.Person}</strong> at {p.Site || 'no location'} since {p.InLabel}
        {#if p.Flagged}<span class="tag warn">Flagged: {p.FlagReason}</span>{/if}
        {#if p.Distance}<span class="muted small"> {p.Distance}</span>{/if}
      </li>
    {/each}
  </ul>
</section>

{#if manage}
  <section class="sched-block" aria-label="Late">
    <h2>Late</h2>
    {#if (s?.NowLate ?? []).length === 0}<p class="muted small">Nobody is late.</p>{/if}
    <ul class="plain">
      {#each s?.NowLate ?? [] as l}<li class="sched-item"><strong>{l.PersonName}</strong> was due {l.Label} at {l.SiteName}</li>{/each}
    </ul>
  </section>
{/if}

{#if (s?.Flagged ?? []).length}
  <section class="sched-block" aria-label="Flagged punches">
    <h2>Flagged punches</h2>
    <ul class="plain">
      {#each s.Flagged as p}
        <li class="sched-item">
          <strong>{p.Person}</strong> {p.InLabel}: {p.FlagReason}{p.Distance ? ' (' + p.Distance + ')' : ''}
          <form method="post" action={'/schedule/punches/' + p.EntryID + '/review'} class="inline">
            <Keep {s} />
            <button type="submit" class="ghost small">Reviewed</button>
          </form>
        </li>
      {/each}
    </ul>
    <p class="small"><a href="/time/approvals">Open the hours to approve</a></p>
  </section>
{/if}
<p class="small"><a href="/schedule/kiosk">Open the kiosk</a></p>
