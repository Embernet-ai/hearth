<script lang="ts">
  // @ts-nocheck
  // Swaps, give-aways and claims: the shown person's requests with where each stands, a way to withdraw one, to decide one
  // when it is yours to decide, and to ask for a new one. Asking is the signed-in person's own act, so those forms appear when
  // you are looking at yourself.
  import Keep from './Keep.svelte';
  let { s }: { s: any; pg?: any } = $props();
  const own = $derived(!s?.Everyone && s?.PersonID === s?.Me);
  const myShifts = $derived((s?.Mine ?? []).filter((x) => !x.Draft));
</script>

<section class="sched-block" aria-label="Requests">
  <h2>{s?.Everyone ? 'Requests from the whole team' : 'Requests'}</h2>
  {#if (s?.MyRequest ?? []).length === 0}<p class="muted small">None.</p>{/if}
  <ul class="plain">
    {#each s?.MyRequest ?? [] as q}
      <li class="sched-item" id={'q-' + q.ID}>
        <strong>{q.Requester}</strong> <span class="tag">{q.KindLabel}</span> <span class="tag">{q.Status}</span>
        <p class="small">{q.Summary}</p>
        {#if q.Other}<p class="small">for {q.Other}</p>{/if}
        {#if q.Comment}<p class="muted small">{q.Comment}</p>{/if}
        {#each q.WarnText ?? [] as w}<p class="warn small">{w}</p>{/each}
        {#if q.Status === 'pending' && q.Mine}
          <form method="post" action={'/schedule/requests/' + q.ID + '/cancel'} class="inline"><Keep {s} /><button type="submit" class="ghost small">Withdraw</button></form>
        {/if}
        {#if q.Decide}
          <form method="post" action={'/schedule/requests/' + q.ID + '/decide'} class="stack">
            <Keep {s} />
            <input name="note" placeholder="Comment (optional)" />
            <div class="row">
              <button type="submit" name="approve" value="1" class="primary small">Approve</button>
              <button type="submit" name="approve" value="0" class="ghost small">Deny</button>
            </div>
          </form>
        {/if}
      </li>
    {/each}
  </ul>
</section>

{#if own}
  <section class="sched-block" aria-label="Ask for a change">
    <h2>Swap a shift</h2>
    <form method="post" action="/schedule/requests" class="stack">
      <Keep {s} />
      <input type="hidden" name="kind" value="swap" />
      <label>Your shift
        <select name="shift_id" required>
          {#each myShifts as sh}<option value={sh.ID}>{sh.DayLabel}, {sh.Label}</option>{/each}
        </select>
      </label>
      <label>For this shift of theirs
        <select name="other_shift_id" required>
          {#each s?.Swappable ?? [] as x}
            <option value={x.ID}>{x.PersonName}: {x.DayLabel}, {x.Label}</option>
          {/each}
        </select>
      </label>
      <input name="comment" placeholder="Comment (optional)" />
      <button type="submit" class="ghost small">Ask to swap</button>
    </form>

    <h2>Give a shift away</h2>
    {#if myShifts.length === 0}<p class="muted small">Nothing on your schedule in the next three weeks.</p>{/if}
    <ul class="plain">
      {#each myShifts as sh}
        <li class="sched-item">
          {sh.DayLabel}, {sh.Label} at {sh.SiteName}
          {#if s?.Settings?.AllowDrops}
            <form method="post" action="/schedule/requests" class="row">
              <Keep {s} />
              <input type="hidden" name="kind" value="drop" />
              <input type="hidden" name="shift_id" value={sh.ID} />
              <input name="comment" placeholder="Why (optional)" />
              <button type="submit" class="ghost small">Give away</button>
            </form>
          {/if}
        </li>
      {/each}
    </ul>

    <h2>Open shifts to take</h2>
    {#if (s?.Open ?? []).length === 0}<p class="muted small">No open shifts right now.</p>{/if}
    <ul class="plain">
      {#each (s?.Open ?? []).filter((x) => !x.Draft) as sh}
        <li class="sched-item">
          {sh.DayLabel}, {sh.Label} at {sh.SiteName}
          <form method="post" action="/schedule/requests" class="inline">
            <Keep {s} />
            <input type="hidden" name="kind" value="claim" />
            <input type="hidden" name="shift_id" value={sh.ID} />
            <button type="submit" class="ghost small">Ask to take it</button>
          </form>
        </li>
      {/each}
    </ul>
  </section>
{:else}
  <p class="muted small">Swaps, give-aways and claims are asked for by the person themselves. Pick yourself to ask for one.</p>
{/if}
<p class="muted small">Your manager decides every swap, give-away and claim.</p>
