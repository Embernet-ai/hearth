<script lang="ts">
  // @ts-nocheck
  // The location, the grouping, the range and the view, for the screens that are drawn over a range of days.
  import { href, sections } from './lib';
  import Keep from './Keep.svelte';
  import { anchored } from '../../lib/anchored';
  let { s, pg, group = true }: { s: any; pg: any; group?: boolean } = $props();
  const path = $derived(sections.find((x) => x.key === s?.Section)?.path ?? '/schedule');
  const go = (over: Record<string, string>) => href(s, path, over);
</script>

<div class="sched-toolbar">
  <form method="get" action={path} class="row" aria-label="Location and view">
    <label>Location
      <select name="site">
        <option value="">All locations</option>
        {#each s?.Sites ?? [] as x}
          <option value={x.ID} selected={x.ID === s?.SiteID}>{x.Name}</option>
        {/each}
      </select>
    </label>
    {#if group}
      <label>Group by
        <select name="group">
          <option value="employee" selected={s?.Group === 'employee'}>Employee</option>
          <option value="position" selected={s?.Group === 'position'}>Position</option>
          <option value="location" selected={s?.Group === 'location'}>Location</option>
        </select>
      </label>
    {:else}
      <input type="hidden" name="group" value={s?.Group} />
    {/if}
    <input type="hidden" name="view" value={s?.View} />
    <input type="hidden" name="d" value={s?.Anchor} />
    {#if s?.Everyone}<input type="hidden" name="person" value="all" />{:else if s?.PersonID && s?.PersonID !== s?.Me}<input type="hidden" name="person" value={s.PersonID} />{/if}
    <button type="submit" class="ghost small">Show</button>
  </form>
  <div class="row sched-nav">
    <a class="ghost small" href={go({ d: s?.Prev })} aria-label="Previous">&lsaquo; Previous</a>
    <strong class="sched-range">{s?.RangeLabel}</strong>
    <a class="ghost small" href={go({ d: s?.Next })} aria-label="Next">Next &rsaquo;</a>
    <a class="ghost small" href={go({ d: pg?.Today })}>Today</a>
  </div>
  <div class="row sched-views" role="group" aria-label="View">
    <a class={'ghost small' + (s?.View === 'day' ? ' on' : '')} href={go({ view: 'day' })}>Day</a>
    <a class={'ghost small' + (s?.View === 'week' ? ' on' : '')} href={go({ view: 'week' })}>Week</a>
    <a class={'ghost small' + (s?.View === 'month' ? ' on' : '')} href={go({ view: 'month' })}>Month</a>
  </div>
  {#if s?.Caps?.Manage}
    <div class="row sched-actions">
      <details class="sched-pop">
        <summary class="ghost small">Templates</summary>
        <form method="post" action="/schedule/templates" class="stack" use:anchored={{ prefer: 'below', align: 'start' }}>
          <input type="hidden" name="week" value={s?.WeekISO} />
          <input type="hidden" name="site" value={s?.SiteID} />
          <Keep {s} />
          <label>Lay a template on this week
            <select name="apply">
              <option value="">Choose a template</option>
              {#each s?.Templates ?? [] as t}<option value={t}>{t}</option>{/each}
            </select>
          </label>
          <label>Or save this week as a template <input name="save_as" placeholder="Name" /></label>
          <button type="submit" class="primary small">Go</button>
        </form>
      </details>
      <details class="sched-pop">
        <summary class="ghost small">Copy week</summary>
        <form method="post" action="/schedule/copy-week" class="stack" use:anchored={{ prefer: 'below', align: 'start' }}>
          <input type="hidden" name="site" value={s?.SiteID} />
          <input type="hidden" name="to" value={s?.WeekISO} />
          <Keep {s} />
          <label>Copy the week starting <input type="date" name="from" required /></label>
          <p class="muted small">onto the week starting {s?.WeekISO}. The copies stay unpublished.</p>
          <button type="submit" class="primary small">Copy</button>
        </form>
      </details>
      <form method="post" action="/schedule/publish" class="inline">
        <input type="hidden" name="from" value={s?.RangeFrom} />
        <input type="hidden" name="to" value={s?.RangeTo} />
        <input type="hidden" name="site" value={s?.SiteID} />
        <Keep {s} />
        <button type="submit" class="primary small" disabled={!s?.Unpublished}>Publish {s?.Unpublished} change{s?.Unpublished === 1 ? '' : 's'}</button>
      </form>
    </div>
  {/if}
</div>
