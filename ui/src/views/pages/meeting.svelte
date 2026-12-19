<script lang="ts">
  // @ts-nocheck
  import { S } from '../../lib/gofuncs';
  import MeetingRoom from '../../components/MeetingRoom.svelte';
  let { pg }: { pg: any; onEnv?: any } = $props();
  const j: any = $derived(pg?.Meet?.Join);
</script>

<section>
  <div class="row spread"><h1>{j?.Title}</h1><a class="chip" href="/meetings">All meetings</a></div>
  {#if j}
    {#key j.Room}
      <MeetingRoom url={S(j.URL)} token={S(j.Token)} name={S(pg?.Identity?.DisplayName)} />
    {/key}
    {#if j.Host}
      <div class="row wrap" style="gap:.5rem;margin-top:.5rem" data-host-controls><span class="muted small">As the host:</span>
        {#if j.Recording}
          <form method="post" action={"/meetings/" + S(j.ID) + "/record-stop"}><button type="submit" class="ghost">Stop recording</button></form>
        {:else}
          <form method="post" action={"/meetings/" + S(j.ID) + "/record"}><button type="submit" class="ghost">Record</button></form>
        {/if}
        <form method="post" action={"/meetings/" + S(j.ID) + "/end"} data-confirm="End the meeting for everybody?"><button type="submit" class="ghost">End for everybody</button></form>
      </div>
    {/if}
    {#if j.DialIn && j.Pin}
      <p class="muted small" style="margin-top:.75rem" data-dialin>Join by phone: call {j.DialIn} and enter {j.Pin}.</p>
    {/if}
  {/if}
</section>
