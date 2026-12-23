<script lang="ts">
  // @ts-nocheck
  // One shift: what it is, and what the signed-in person may do with it. A manager changes or removes it, its person confirms
  // or declines it or gives it away, and anybody else asks to take it when it is open.
  import Keep from './Keep.svelte';
  import { anchored } from '../../lib/anchored';
  let { s, sh, cls = 'sched-pop sched-detail' }: { s: any; sh: any; cls?: string } = $props();
  const manage = $derived(!!s?.Caps?.Manage);
</script>

<div class={cls} use:anchored={{ prefer: 'below', align: 'start', off: cls.includes('sched-inline') }}>
  <p class="small">{sh.DayLabel} at {sh.SiteName} · {sh.HoursText}{sh.BreakMinutes ? ' with a ' + sh.BreakMinutes + ' min break' : ''}{sh.Draft ? ' · not published' : ''}</p>
  {#if sh.Notes}<p class="muted small">{sh.Notes}</p>{/if}
  {#if manage}
    <form method="post" action={'/schedule/shifts/' + sh.ID + '/change'} class="stack">
      <input type="hidden" name="site_id" value={sh.SiteID} />
      <Keep {s} />
      <div class="row">
        <label>Date <input type="date" name="date" value={sh.Date} required /></label>
        <label>Start <input type="time" name="start" value={sh.Start} required /></label>
        <label>End <input type="time" name="end" value={sh.End} required /></label>
      </div>
      <div class="row">
        <label>Position
          <select name="position_id">
            <option value="">None</option>
            {#each s?.Positions ?? [] as p}<option value={p.ID} selected={p.ID === sh.PositionID}>{p.Name}</option>{/each}
          </select>
        </label>
        <label>Who
          <select name="person_id">
            <option value="" selected={!sh.PersonID}>Open shift</option>
            {#each s?.People ?? [] as p}<option value={p.ID} selected={p.ID === sh.PersonID}>{p.Name}</option>{/each}
          </select>
        </label>
        <label>Break
          <select name="break_minutes">
            {#each [0, 15, 30, 45, 60] as b}<option value={b} selected={b === sh.BreakMinutes}>{b === 0 ? 'None' : b + ' min'}</option>{/each}
          </select>
        </label>
      </div>
      <label>Notes <textarea name="notes" rows="2">{sh.Notes}</textarea></label>
      <label class="row"><input type="checkbox" name="override" value="1" /> Schedule anyway if a certification has expired (logged)</label>
      <div class="row"><button type="submit" class="primary small">Save</button></div>
    </form>
    {#if sh.Series}
      <details class="sched-remove">
        <summary class="ghost small">Remove</summary>
        <form method="post" action={'/schedule/shifts/' + sh.ID + '/archive'} class="stack" role="group" aria-label="Remove a long-term shift">
          <Keep {s} />
          <p class="small"><strong>Long-term shift</strong>{sh.Repeats ? ' · ' + sh.Repeats : ''}. What should come off the schedule?</p>
          <label class="row"><input type="radio" name="scope" value="one" checked /> This day only ({sh.DayLabel})</label>
          <label class="row"><input type="radio" name="scope" value="following" /> This and following days</label>
          <label class="row"><input type="radio" name="scope" value="all" /> The whole shift</label>
          <label class="row"><input type="radio" name="scope" value="range" /> A date range</label>
          <div class="row">
            <label>From <input type="date" name="from" value={sh.Date} /></label>
            <label>To <input type="date" name="to" value={sh.Date} /></label>
          </div>
          <p class="muted small">Removed days can be restored from the archive.</p>
          <div class="row"><button type="submit" class="primary small">Remove from schedule</button></div>
        </form>
      </details>
    {:else}
      <form method="post" action={'/schedule/shifts/' + sh.ID + '/archive'} class="inline" data-confirm="Take this shift off the schedule? It can be restored from the archive.">
        <Keep {s} />
        <button type="submit" class="ghost small">Remove</button>
      </form>
    {/if}
  {/if}
  {#if sh.Mine && s?.Settings?.ShiftAcceptance}
    <form method="post" action={'/schedule/shifts/' + sh.ID + '/respond'} class="row">
      <Keep {s} />
      <button type="submit" name="confirm" value="1" class="primary small">Confirm</button>
      <button type="submit" name="confirm" value="0" class="ghost small">Decline</button>
    </form>
  {/if}
  {#if sh.Mine && !sh.Draft && s?.Settings?.AllowDrops}
    <form method="post" action="/schedule/requests" class="row">
      <Keep {s} />
      <input type="hidden" name="kind" value="drop" />
      <input type="hidden" name="shift_id" value={sh.ID} />
      <input name="comment" placeholder="Why (optional)" />
      <button type="submit" class="ghost small">Give away</button>
    </form>
  {/if}
  {#if sh.Open && !sh.Draft && !manage}
    <form method="post" action="/schedule/requests" class="row">
      <Keep {s} />
      <input type="hidden" name="kind" value="claim" />
      <input type="hidden" name="shift_id" value={sh.ID} />
      <button type="submit" class="primary small">Ask to take this shift</button>
    </form>
  {/if}
</div>
