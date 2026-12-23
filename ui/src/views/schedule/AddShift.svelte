<script lang="ts">
  // @ts-nocheck
  // Add a shift, one day or repeating, for any of the people picked or for nobody (an open shift). When the server refused a form it
  // sends it back with everything that was in it and the reason, and this draws it again as it was.
  import Keep from './Keep.svelte';
  import { anchored } from '../../lib/anchored';
  let { s, date = '', rowKey = '', cls = 'sched-pop sched-detail' }: { s: any; date?: string; rowKey?: string; cls?: string } = $props();
  const back = $derived(s?.Add ?? null);
  // Who starts picked: the people of a refused form; else the row of the grid's cell (when it is a person's); else the person
  // chosen at the top of the screen.
  const picked = $derived(
    back ? (back.People ?? []) : rowKey.startsWith('e:') ? [rowKey.slice(2)] : s?.PersonID && !s?.Everyone ? [s.PersonID] : [],
  );
  let repeat = $state('');
  $effect(() => { repeat = back?.Repeat ?? ''; });
  const site = $derived(back?.Site || s?.SiteID);
  const mins = [0, 15, 30, 45, 60];
</script>

<div class={cls} use:anchored={{ prefer: 'below', align: 'start', off: cls.includes('sched-inline') }}>
  {#if back?.Error}<p class="err" role="alert" data-add-error>{back.Error}</p>{/if}
  <form method="post" action="/schedule/shifts" class="stack">
    {#if date}<input type="hidden" name="date" value={date} />{:else}<label>Date <input type="date" name="date" value={back?.Date || s?.Anchor} required /></label>{/if}
    <Keep {s} />
    <div class="row">
      <label>Start <input type="time" name="start" value={back?.Start || '08:00'} required /></label>
      <label>End <input type="time" name="end" value={back?.End || '16:00'} required /></label>
      <label>Break
        <select name="break_minutes">
          {#each mins as b}<option value={b} selected={String(b) === (back?.Break ?? '0')}>{b === 0 ? 'None' : b + ' min'}</option>{/each}
        </select>
      </label>
    </div>
    <label>Location
      <select name="site_id" required>
        {#each (s?.Sites ?? []).filter((x) => x.Schedulable) as x}<option value={x.ID} selected={x.ID === site}>{x.Name}</option>{/each}
      </select>
    </label>
    <label>Position
      <select name="position_id">
        <option value="">None</option>
        {#each s?.Positions ?? [] as p}<option value={p.ID} selected={p.ID === back?.Position}>{p.Name}</option>{/each}
      </select>
    </label>
    <label>Employees (leave empty for an open shift)
      <select name="person_id" multiple size="4">
        {#each s?.People ?? [] as p}<option value={p.ID} selected={picked.includes(p.ID)}>{p.Name}</option>{/each}
      </select>
    </label>
    <div class="row">
      <label>Repeat
        <select name="repeat" bind:value={repeat}>
          <option value="">This day only</option>
          <option value="weeks">Every N weeks</option>
          <option value="weekdays">Weekdays</option>
        </select>
      </label>
      <label>Every <input type="number" name="every_weeks" min="1" max="8" value={back?.Every || '1'} /> weeks</label>
      <label>Until <input type="date" name="repeat_until" value={back?.Until ?? ''} required={repeat !== ''} /></label>
    </div>
    {#if repeat !== ''}<p class="muted small">A repeating shift needs the date it stops on.</p>{/if}
    <label>Notes <textarea name="notes" rows="2">{back?.Notes ?? ''}</textarea></label>
    <label class="row"><input type="checkbox" name="publish" value="1" checked={back?.Publish} /> Publish now</label>
    <label class="row"><input type="checkbox" name="override" value="1" checked={back?.Override} /> Schedule anyway if a certification has expired (logged)</label>
    <button type="submit" class="primary small">Add shift</button>
  </form>
</div>
