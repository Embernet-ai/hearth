<script lang="ts">
  // @ts-nocheck
  // The roles people are scheduled in: a color, a name, and the certification the role needs, if any.
  import Keep from './Keep.svelte';
  let { s }: { s: any; pg?: any } = $props();
</script>

<section class="sched-block" aria-label="Positions">
  <h2>Positions</h2>
  {#if (s?.Positions ?? []).length === 0}<p class="muted small">No positions yet. Add the first one below.</p>{/if}
  <ul class="plain">
    {#each s?.Positions ?? [] as p}
      <li class="sched-item">
        <form method="post" action={'/schedule/positions/' + p.ID} class="row">
          <Keep {s} />
          <input type="color" name="color" value={p.Color} aria-label={'Color for ' + p.Name} />
          <input name="name" value={p.Name} required aria-label="Position name" />
          <input name="requires_document" value={p.RequiresDocument} placeholder="Certification needed" aria-label="Certification needed" />
          <button type="submit" class="ghost small">Save</button>
          <button type="submit" name="archive" value="1" class="ghost small">Archive</button>
        </form>
      </li>
    {/each}
  </ul>
  <h3>New position</h3>
  <form method="post" action="/schedule/positions" class="row">
    <Keep {s} />
    <input type="color" name="color" value="#2563eb" aria-label="Color for the new position" />
    <input name="name" placeholder="New position" required aria-label="New position" />
    <input name="requires_document" placeholder="Certification needed" aria-label="Certification needed" />
    <button type="submit" class="primary small">Add</button>
  </form>
</section>
