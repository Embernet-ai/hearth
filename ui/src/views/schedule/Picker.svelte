<script lang="ts">
  // @ts-nocheck
  // Whose schedule and time every subscreen shows. A manager picks anybody they manage (or the whole team); the signed-in
  // person is first and the default. Everybody else only ever sees themselves, so they get a plain line and no choice.
  import { sections, keepOf } from './lib';
  let { s, pg }: { s: any; pg: any } = $props();
  const path = $derived(sections.find((x) => x.key === s?.Section)?.path ?? '/schedule');
  const k = $derived(keepOf(s));
  const mine = $derived(pg?.Identity?.DisplayName || 'me');
  const choice = $derived(s?.Everyone ? 'all' : s?.PersonID);
  const label = (p) => (p.Name || mine) + (p.ID === s?.Me ? ' (me)' : '');
</script>

{#if s?.Caps?.Manage && (s?.Picker ?? []).length}
  <form method="get" action={path} class="row sched-picker" aria-label="Whose schedule and time" data-picker>
    <label>Showing
      <select name="person" onchange={(e) => e.currentTarget.form?.requestSubmit()}>
        {#each s.Picker as p}
          <option value={p.ID} selected={p.ID === choice}>{label(p)}</option>
        {/each}
        <option value="all" selected={choice === 'all'}>Everyone I manage</option>
      </select>
    </label>
    {#if k.site}<input type="hidden" name="site" value={k.site} />{/if}
    <input type="hidden" name="view" value={k.view} />
    <input type="hidden" name="group" value={k.group} />
    {#if k.d}<input type="hidden" name="d" value={k.d} />{/if}
    <button type="submit" class="ghost small">Show</button>
  </form>
{:else}
  <p class="muted small sched-picker" data-picker-self>Showing: {mine}</p>
{/if}
