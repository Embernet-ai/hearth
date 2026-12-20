<script lang="ts">
  // @ts-nocheck
  // The page itself lives in components/SearchPage.svelte, loaded when it is shown, because it drives the router. Until it arrives
  // (and for anything that reads the page without running scripts) the server's own answer is drawn, one row per hit, with the
  // data-hit identity the acceptance suite and other readers rely on.
  import { F, S } from '../../lib/gofuncs';
  let { pg }: { pg: any; onEnv?: any } = $props();
  const load = import('../../components/SearchPage.svelte');
</script>

{#await load}
  <section>
    <h1>Search</h1>
    {#if F.t(pg?.Hits)}
      <ul class="hits">
        {#each F.rng(pg?.Hits) as [k, h]}
          <li data-hit={S(h?.EntityType) + ":" + S(h?.EntityID)}>
            <a href={S(h?.Href)}>{#if F.t(h?.Title)}{h?.Title}{:else}Untitled{/if}</a>
            <span class="tag">{#if F.t(h?.Kind)}{h?.Kind}{:else}{h?.EntityType}{/if}</span>
            {#if F.t(h?.HTML)}<p class="snippet">{h?.HTML}</p>{/if}
          </li>
        {/each}
      </ul>
    {:else if F.t(pg?.SearchText)}
      <p class="muted">Nothing matched. Attachments are searchable by their contents once they have been read, which happens in the background shortly after upload.</p>
    {/if}
  </section>
{:then m}
  {@const Page = m.default}
  <Page {pg} />
{/await}
