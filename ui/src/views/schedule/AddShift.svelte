<script lang="ts">
  // @ts-nocheck
  // Add a shift, one day or repeating, for any of the people picked or for nobody (an open shift).
  import Keep from './Keep.svelte';
  let { s, date = '', rowKey = '', cls = 'sched-pop sched-detail' }: { s: any; date?: string; rowKey?: string; cls?: string } = $props();
  const preset = $derived(rowKey || (s?.PersonID && !s?.Everyone ? 'e:' + s.PersonID : ''));
</script>

<div class={cls}>
  <form method="post" action="/schedule/shifts" class="stack">
    {#if date}<input type="hidden" name="date" value={date} />{:else}<label>Date <input type="date" name="date" value={s?.Anchor} required /></label>{/if}
    <Keep {s} />
    <div class="row">
      <label>Start <input type="time" name="start" value="08:00" required /></label>
      <label>End <input type="time" name="end" value="16:00" required /></label>
      <label>Break
        <select name="break_minutes">
          {#each [0, 15, 30, 45, 60] as b}<option value={b}>{b === 0 ? 'None' : b + ' min'}</option>{/each}
        </select>
      </label>
    </div>
    <label>Location
      <select name="site_id" required>
        {#each (s?.Sites ?? []).filter((x) => x.Schedulable) as x}<option value={x.ID} selected={x.ID === s?.SiteID}>{x.Name}</option>{/each}
      </select>
    </label>
    <label>Position
      <select name="position_id">
        <option value="">None</option>
        {#each s?.Positions ?? [] as p}<option value={p.ID}>{p.Name}</option>{/each}
      </select>
    </label>
    <label>Employees (leave empty for an open shift)
      <select name="person_id" multiple size="4">
        {#each s?.People ?? [] as p}<option value={p.ID} selected={preset === 'e:' + p.ID}>{p.Name}</option>{/each}
      </select>
    </label>
    <div class="row">
      <label>Repeat
        <select name="repeat">
          <option value="">This day only</option>
          <option value="weeks">Every N weeks</option>
          <option value="weekdays">Weekdays</option>
        </select>
      </label>
      <label>Every <input type="number" name="every_weeks" min="1" max="8" value="1" /> weeks</label>
      <label>Until <input type="date" name="repeat_until" /></label>
    </div>
    <label>Notes <textarea name="notes" rows="2"></textarea></label>
    <label class="row"><input type="checkbox" name="publish" value="1" /> Publish now</label>
    <label class="row"><input type="checkbox" name="override" value="1" /> Schedule anyway if a certification has expired (logged)</label>
    <button type="submit" class="primary small">Add shift</button>
  </form>
</div>
