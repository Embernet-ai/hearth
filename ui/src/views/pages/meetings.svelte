<script lang="ts">
  // @ts-nocheck
  import { F, S } from '../../lib/gofuncs';
  let { pg }: { pg: any; onEnv?: any } = $props();
  const dot: any = $derived(pg);
</script>

<section>
  <div class="row spread"><h1>Meetings</h1><a class="chip" href="/calendar">Calendar</a></div>
  {#if !F.t(dot?.Meet?.On)}
    <p class="muted" data-meetings-off>Video meetings are not set up on this install yet. An admin installs the Video meetings app from the Store beside Hearth, and this page lights up.</p>
  {:else}
    <p class="muted small">Video, screen share and recording on your own hardware. Start one here, from an event on your calendar, or from a chat room, and send the link to whoever should join.</p>
    {#if F.t(dot?.Meet?.Notice)}<p class="muted" data-meetings-notice>{dot?.Meet?.Notice}</p>{/if}
    <form method="post" action="/meetings" class="row wrap" data-start-meeting>
      <input name="title" placeholder="What is it about" aria-label="Meeting title" maxlength="200">
      <button type="submit">Start meeting</button>
    </form>
    <h2>Going on now</h2>
    <table class="list" data-open-meetings>
      <thead><tr><th>Meeting</th><th>Started by</th><th>Started</th><th></th></tr></thead>
      <tbody>
        {#each F.rng(dot?.Meet?.Open) as [k1, m]}
        <tr data-meeting={S(m?.ID)}><td>{m?.Title}{#if F.t(m?.Recording)} <span class="tag">recording</span>{/if}</td><td>{m?.StartedByName}</td><td>{F.timeofday(m?.StartedAt)}</td><td><a class="chip" href={"/meetings/" + S(m?.ID)}>Join</a></td></tr>
        {:else}
        <tr><td colspan="4" class="muted">Nothing is going on right now.</td></tr>
        {/each}
      </tbody>
    </table>
    {#if F.t(dot?.Meet?.DialIn)}<p class="muted small" style="margin-top:.75rem" data-dialin>Dial in: call {dot?.Meet?.DialIn} and key the meeting's PIN, shown inside the meeting.</p>{/if}
    <h2>Recent</h2>
    <table class="list" data-recent-meetings>
      <thead><tr><th>Meeting</th><th>Started by</th><th>When</th><th>Recording</th></tr></thead>
      <tbody>
        {#each F.rng(dot?.Meet?.Recent) as [k2, m]}
        <tr><td>{m?.Title}</td><td>{m?.StartedByName}</td><td>{F.date(m?.StartedAt)} {F.timeofday(m?.StartedAt)}</td><td class="muted small">{#if F.t(m?.RecordingFile)}{m?.RecordingFile}{/if}</td></tr>
        {:else}
        <tr><td colspan="4" class="muted">No meetings yet.</td></tr>
        {/each}
      </tbody>
    </table>
  {/if}
</section>
