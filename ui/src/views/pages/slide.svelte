<script lang="ts">
  // @ts-nocheck
  import { F, S, A } from '../../lib/gofuncs';
  let { pg }: { pg: any; onEnv?: any } = $props();
  const dot: any = $derived(pg);
</script>

{#snippet content(dot: any)}
<section  class="deck-page">
  <div  class="row spread">
    {#if F.t(dot?.Decks?.CanEdit)}
    <form  method="post"  action={"/slides/" + S(dot?.Decks?.Doc?.ID) + "/title"}  class="row"><input  name="title"  class="sheet-title"  value={S(dot?.Decks?.Doc?.Title)}  aria-label="Name of the presentation"><button  type="submit"  class="ghost small">Rename</button></form>
    {:else}
    <h1>{dot?.Decks?.Doc?.Title}</h1>
    {/if}
    <span  class="row small">
      <a  class="chip"  href="/files?kind=deck">All presentations</a>
      <a  class="chip"  href={("/slides/" + S(dot?.Decks?.Doc?.ID) + "/export/pptx")}>Download PowerPoint</a>
      <a  class="chip"  href={("/slides/" + S(dot?.Decks?.Doc?.ID) + "/export/odp")}>Download OpenDocument</a>
      <a  class="chip"  href={("/documents/" + S(dot?.Decks?.Doc?.ID) + "/history")}>History</a>
      {#if F.t(dot?.Decks?.CanEdit)}<form  method="post"  action={"/documents/" + S(dot?.Decks?.Doc?.ID) + "/delete"}><button  type="submit"  class="ghost small">Archive</button></form>{/if}
    </span>
  </div>
  <div  class="deck"  data-deck={S(dot?.Decks?.Doc?.ID)}  data-edit={F.t(dot?.Decks?.CanEdit) ? "1" : "0"}  aria-label="Presentation"></div>
</section>
{/snippet}
{@render content(dot)}
