<script lang="ts">
  // @ts-nocheck
  import { F, S, A } from '../../lib/gofuncs';
  import EditorLeave from '../../components/EditorLeave.svelte';
  let { pg }: { pg: any; onEnv?: any } = $props();
  const dot: any = $derived(pg);
</script>

{#snippet content(dot: any)}
<section  class="deck-page">
  <div  class="row deck-head">
    {#if F.t(dot?.Decks?.CanEdit)}
    <form  method="post"  action={"/slides/" + S(dot?.Decks?.Doc?.ID) + "/title"}  class="row"><input  name="title"  class="sheet-title deck-title"  value={S(dot?.Decks?.Doc?.Title)}  aria-label="Name of the presentation. Press Enter to rename." ></form>
    {:else}
    <h1>{dot?.Decks?.Doc?.Title}</h1>
    {/if}
  </div>
  <div  class="deck"  data-deck={S(dot?.Decks?.Doc?.ID)}  data-edit={F.t(dot?.Decks?.CanEdit) ? "1" : "0"}  aria-label="Presentation"></div>
  <EditorLeave id={S(dot?.Decks?.Doc?.ID)} host=".deck" />
</section>
{/snippet}
{@render content(dot)}
