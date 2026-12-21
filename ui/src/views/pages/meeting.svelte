<script lang="ts">
  // @ts-nocheck
  import { S } from '../../lib/gofuncs';
  import MeetingRoom from '../../components/MeetingRoom.svelte';
  let { pg }: { pg: any; onEnv?: any } = $props();
  const j: any = $derived(pg?.Meet?.Join);
</script>

<section>
  <div class="row spread"><h1>{j?.Title}</h1><a class="chip" href="/chat/meetings">All meetings</a></div>
  {#if j}
    {#key j.Room}
      <MeetingRoom url={S(j.URL)} token={S(j.Token)} name={S(pg?.Identity?.DisplayName)} host={!!j.Host} recording={!!j.Recording}
        dialIn={S(j.DialIn)} pin={S(j.Pin)} meetingId={S(j.ID)} captions={!!pg?.Meet?.Captions} audioOnly={!!pg?.Meet?.AudioOnly} seed={pg?.Meet?.Seed ?? null} />
    {/key}
  {/if}
</section>
