<script lang="ts">
  // @ts-nocheck
  // Everything waiting on the signed-in person to decide: time off, swaps, give-aways and claims, availability changes, and
  // punches outside the fence. Pick one person to see only what they asked for.
  import Keep from './Keep.svelte';
  let { s }: { s: any; pg?: any } = $props();
  const nothing = $derived((s?.Requests ?? []).length + (s?.TimeOffToDecide ?? []).length + (s?.Availability ?? []).length + (s?.Flagged ?? []).length === 0);
</script>

<section class="sched-block" aria-label="Needs approval">
  <h2>Needs approval</h2>
  {#if s?.Narrowed}<p class="muted small">Only what {s?.PersonName || 'this person'} asked for. Pick "Everyone I manage" to see the whole queue.</p>{/if}
  {#if nothing}<p class="muted small">Nothing is waiting on you.</p>{/if}
  <ul class="plain">
    {#each s?.TimeOffToDecide ?? [] as t}
      <li class="sched-item" id={'r-' + t.ID}>
        <strong>{t.RequesterName}</strong> <span class="tag">Time off</span>
        <p class="small">{t.Days} working day{t.Days === 1 ? '' : 's'}: {t.StartsOn?.slice?.(0, 10)} to {t.EndsOn?.slice?.(0, 10)}</p>
        <a class="ghost small" href={'/time-off#r-' + t.ID}>Open to decide</a>
      </li>
    {/each}
    {#each s?.Requests ?? [] as q}
      {#if q.Status === 'pending'}
        <li class="sched-item" id={'q-' + q.ID}>
          <strong>{q.Requester}</strong> <span class="tag">{q.KindLabel}</span>
          <p class="small">{q.Summary}</p>
          {#if q.Other}<p class="small">for {q.Other}</p>{/if}
          {#if q.Comment}<p class="muted small">{q.Comment}</p>{/if}
          {#each q.WarnText ?? [] as w}<p class="warn small">{w}</p>{/each}
          <form method="post" action={'/schedule/requests/' + q.ID + '/decide'} class="stack">
            <Keep {s} />
            <input name="note" placeholder="Comment (optional)" />
            <div class="row">
              <button type="submit" name="approve" value="1" class="primary small">Approve</button>
              <button type="submit" name="approve" value="0" class="ghost small">Deny</button>
            </div>
          </form>
        </li>
      {/if}
    {/each}
    {#each s?.Availability ?? [] as a}
      <li class="sched-item">
        <strong>{a.Person}</strong> <span class="tag">Availability</span>
        <p class="small">{a.Text}</p>
        <form method="post" action={'/schedule/availability/' + a.ID} class="row">
          <Keep {s} />
          <button type="submit" name="approve" value="1" class="primary small">Approve</button>
          <button type="submit" name="approve" value="0" class="ghost small">Deny</button>
        </form>
      </li>
    {/each}
    {#each s?.Flagged ?? [] as p}
      <li class="sched-item">
        <strong>{p.Person}</strong> <span class="tag warn">Flagged punch</span>
        <p class="small">{p.InLabel}: {p.FlagReason}{p.Distance ? ' (' + p.Distance + ')' : ''}</p>
        <form method="post" action={'/schedule/punches/' + p.EntryID + '/review'} class="inline">
          <Keep {s} />
          <button type="submit" class="ghost small">Reviewed</button>
        </form>
      </li>
    {/each}
  </ul>
  <p class="small"><a href="/time/approvals">Open the hours to approve</a></p>
</section>
