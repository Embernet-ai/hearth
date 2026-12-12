<script lang="ts">
  // @ts-nocheck
  // When a person can and cannot work. A manager may enter it for anybody they manage and it counts at once; a person's own
  // change waits for their manager.
  import Keep from './Keep.svelte';
  import { weekdays } from './lib';
  let { s, pg }: { s: any; pg: any } = $props();
  const forWho = $derived(s?.Everyone ? '' : s?.PersonID);
  const nameOf = (p) => p.Name || pg?.Identity?.DisplayName || '';
</script>

<section class="sched-block" aria-label="Availability">
  <h2>{s?.Everyone ? 'Availability, everyone I manage' : 'Availability'}</h2>
  {#if (s?.PersonAvail ?? []).length === 0}<p class="muted small">No availability is set.</p>{/if}
  <ul class="plain">
    {#each s?.PersonAvail ?? [] as a}
      <li class="sched-item">
        {#if s?.Everyone}<strong>{a.Person}</strong>{/if}
        {a.Text} <span class="tag">{a.Status}</span>
        {#if a.Decide}
          <form method="post" action={'/schedule/availability/' + a.ID} class="row">
            <Keep {s} />
            <button type="submit" name="approve" value="1" class="primary small">Approve</button>
            <button type="submit" name="approve" value="0" class="ghost small">Deny</button>
          </form>
        {/if}
      </li>
    {/each}
  </ul>
</section>

<section class="sched-block" aria-label="Set availability">
  <h2>{forWho && forWho !== s?.Me ? 'Set availability' : 'My availability'}</h2>
  <form method="post" action="/schedule/availability" class="stack">
    <Keep {s} />
    {#if s?.Everyone}
      <label>Person
        <select name="person_id" required>
          {#each s?.Picker ?? [] as p}<option value={p.ID} selected={p.ID === s?.Me}>{nameOf(p)}{p.ID === s?.Me ? ' (me)' : ''}</option>{/each}
        </select>
      </label>
    {:else if forWho && forWho !== s?.Me}
      <input type="hidden" name="person_id" value={forWho} />
    {/if}
    <label>Day
      <select name="weekday">
        <option value="">A one-off date range</option>
        {#each weekdays as d, i}<option value={i}>{d}</option>{/each}
      </select>
    </label>
    <div class="row">
      <label>First date <input type="date" name="starts_on" /></label>
      <label>Last date <input type="date" name="ends_on" /></label>
    </div>
    <div class="row">
      <label>From <input type="time" name="from_time" /></label>
      <label>To <input type="time" name="to_time" /></label>
    </div>
    <label>{forWho && forWho !== s?.Me ? 'They are' : 'I am'}
      <select name="available"><option value="0">Not available</option><option value="1">Available</option></select>
    </label>
    <button type="submit" class="ghost small">Save</button>
  </form>
</section>
