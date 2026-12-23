<script lang="ts">
  // The numbers at the top of a department's page. The server counted every one as the viewer (internal/web/depttiles.go) and each
  // tile links to the list it counts. A department with no tiles for this viewer draws nothing.
  interface Tile { Label: string; Value: string; Detail?: string; Period: string; Href: string; Tone?: string; Of?: string; Exact?: string }
  let { tiles }: { tiles: Tile[] | null | undefined } = $props();
  const list = $derived(tiles ?? []);
</script>

{#if list.length}
  <section class="depttiles" aria-label="Department numbers">
    <div class="stats" style:--cols={Math.min(list.length, 5)} data-n={list.length}>
      {#each list as t, i (t.Label + '#' + i)}
        <a class={'stat ' + (t.Tone ?? '')} href={t.Href} title={t.Exact || undefined}>
          <dt>{t.Label}</dt>
          <dd>{t.Value}{#if t.Of}<span class="of"> of {t.Of}</span>{/if}</dd>
          <small class="period">{t.Detail ? t.Detail + ' \u00b7 ' : ''}{t.Period}</small>
        </a>
      {/each}
    </div>
  </section>
{/if}

<style>
  .depttiles { margin: 0 0 var(--s-4); }
  .depttiles .stats { margin: 0; gap: var(--s-2); }
  .depttiles .stat { padding: var(--s-2) var(--s-3); gap: 2px; min-width: 0; container-type: inline-size; }
  .depttiles .stat dd { font-size: clamp(1.1rem, 12cqi, var(--t-lg)); overflow-wrap: anywhere; }
  .depttiles .stat .period { overflow-wrap: anywhere; line-height: 1.3; }
  @media (max-width: 40rem) {
    .depttiles .stats { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  }
</style>
