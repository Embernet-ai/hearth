<script lang="ts">
  // @ts-nocheck
  import { F, S, A } from '../../lib/gofuncs';
  let { pg }: { pg: any; onEnv?: any } = $props();
  const dot: any = $derived(pg);
</script>

{#snippet content(dot: any)}
<section>
  <div  class="row spread"><h1>{dot?.WS?.Wiki?.Title}: history</h1><a  class="chip"  href={("/wiki/" + S(dot?.WS?.Wiki?.Slug))}>Back to the page</a></div>
  <p  class="muted small">Every save is kept. Open the page and copy from an older version to bring it back.</p>
  {#each F.rng(dot?.WS?.History) as [k1, d1]}
  <details  data-revision={S(d1?.Version)}><summary>Version {d1?.Version}, {F.date(d1?.EditedAt)} by {d1?.EditedBy}</summary><pre  class="wrap">{d1?.Body}</pre></details>
  {/each}
</section>
{/snippet}
{@render content(dot)}
