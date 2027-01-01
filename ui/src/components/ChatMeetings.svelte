<script lang="ts">
  // @ts-nocheck
  import { F, S } from '../lib/gofuncs';
  // Meetings, inside Chat: start one, join one that is going, schedule one on the calendar.
  let { dot }: { dot: any } = $props();
</script>

<section class="chatpane">
  <div class="row spread"><h1 class="withicon"><svg viewBox="0 0 24 24" width="26" height="26" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect x="2" y="6" width="14" height="12" rx="2"/><path d="M22 8l-6 4 6 4z"/></svg>Meetings</h1><a class="chip" href="/calendar">Calendar</a></div>
  {#if !F.t(dot?.Meet?.On)}
    <p class="muted" data-meetings-off>Video meetings are not set up on this install yet. An admin installs the Video meetings app from the Store beside Hearth, and this page lights up.</p>
  {:else}
    <p class="muted small">Video, screen share and recording on your own hardware. Start one here, from an event on your calendar, or from a chat room, and send the link to whoever should join.</p>
    {#if F.t(dot?.Meet?.Notice)}<p class="muted" data-meetings-notice>{dot?.Meet?.Notice}</p>{/if}
    <form method="post" action="/meetings" class="row wrap" data-start-meeting>
      <input name="title" placeholder="What is it about" aria-label="Meeting title" maxlength="200">
      <button type="submit">Start meeting</button>
    </form>
    <details class="card" data-schedule-meeting>
      <summary>Schedule a meeting</summary>
      <form method="post" action="/calendar" class="stack">
        <input name="title" required placeholder="What it is" aria-label="Title">
        <div class="row wrap"><label for="sm-starts">From</label><input id="sm-starts" name="starts" type="datetime-local" required><label for="sm-ends">To</label><input id="sm-ends" name="ends" type="datetime-local"></div>
        <p class="muted small">It goes on your calendar, and everyone on it gets a Join meeting button on the event.</p>
        <div class="row"><button type="submit">Schedule</button></div>
      </form>
    </details>
    <h2>Going on now</h2>
    {#if F.len(dot?.Meet?.Open) === 0}
    <div class="card nomeet" data-no-meetings>
      <p><strong>No meetings right now.</strong></p>
      <p class="muted small">Start one and share the link, or start it from an event on your calendar.</p>
      <form method="post" action="/meetings"><button type="submit">Start meeting</button></form>
    </div>
    {:else}
    <table class="list" data-open-meetings>
      <thead><tr><th>Meeting</th><th>Started by</th><th>Started</th><th></th></tr></thead>
      <tbody>
        {#each F.rng(dot?.Meet?.Open) as [k1, m]}
        <tr data-meeting={S(m?.ID)}><td>{m?.Title}{#if F.t(m?.Recording)} <span class="rec"><i></i>Recording</span>{/if}</td><td>{m?.StartedByName}</td><td>{F.timeofday(m?.StartedAt)}</td><td class="row"><a class="chip" href={"/meetings/" + S(m?.ID)}>Join</a>{#if F.t(dot?.Meet?.Admin) || S(m?.StartedBy) === S(dot?.Meet?.Me)}<form method="post" action={"/meetings/" + S(m?.ID) + "/end"} data-confirm="End this meeting for everybody?"><button type="submit" class="ghost small" data-end-meeting>End</button></form>{/if}</td></tr>
        {/each}
      </tbody>
    </table>
    {/if}
    {#if F.t(dot?.Meet?.DialIn)}<p class="muted small" style="margin-top:.75rem" data-dialin>Dial in: call {dot?.Meet?.DialIn} and key the meeting's PIN, shown inside the meeting.</p>{/if}
    <h2>Recent</h2>
    <table class="list" data-recent-meetings>
      <thead><tr><th>Meeting</th><th>Started by</th><th>When</th><th>Recording</th></tr></thead>
      <tbody>
        {#each F.rng(dot?.Meet?.Recent) as [k2, m]}
        <tr><td>{m?.Title}</td><td>{m?.StartedByName}</td><td>{F.dateat(m?.StartedAt)} {F.timeofday(m?.StartedAt)}</td><td class="muted small">{#if F.t(m?.RecordingFile)}{m?.RecordingFile}{/if}</td></tr>
        {:else}
        <tr><td colspan="4" class="muted">No meetings yet.</td></tr>
        {/each}
      </tbody>
    </table>
  {/if}
</section>

<style>
  .withicon { display: inline-flex; align-items: center; gap: 0.6rem; }
  .rec { display: inline-flex; align-items: center; gap: 0.35rem; margin-left: 0.4rem; padding: 0.05rem 0.5rem; border-radius: 999px; background: #3a1e1e; color: #fca5a5; font-size: 0.75rem; }
  .rec i { width: 0.5rem; height: 0.5rem; border-radius: 50%; background: #ef4444; }
  .nomeet { text-align: center; padding: 1.5rem 1rem; display: grid; gap: 0.5rem; justify-items: center; }
  .nomeet p { margin: 0; }
</style>
