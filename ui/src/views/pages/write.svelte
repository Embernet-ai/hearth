<script lang="ts">
  // @ts-nocheck
  import { F, S } from '../../lib/gofuncs';
  let { pg }: { pg: any; onEnv?: any } = $props();
  const dot: any = $derived(pg);
</script>

{#snippet content(dot: any)}
<section  class="write-page">
  <div  class="row spread write-head">
    {#if F.t(dot?.Write?.CanEdit)}
    <form  method="post"  action={"/write/" + S(dot?.Write?.Doc?.ID) + "/title"}  class="row"><input  name="title"  class="write-title"  value={S(dot?.Write?.Doc?.Title)}  aria-label="Name of the document"><button  type="submit"  class="ghost small">Rename</button></form>
    {:else}
    <h1>{dot?.Write?.Doc?.Title}</h1>
    {/if}
    <span  class="row small">
      <a  class="chip"  href="/documents">All documents</a>
      <a  class="chip"  href={"/documents/" + S(dot?.Write?.Doc?.ID)}>Details, comments and people</a>
      <a  class="chip"  href={("/documents/" + S(dot?.Write?.Doc?.ID) + "/history")}>History</a>
    </span>
  </div>
  <div  class="rd"  data-richdoc={S(dot?.Write?.Doc?.ID)}  data-edit={F.t(dot?.Write?.CanEdit) ? "1" : "0"}  aria-label="Document"></div>
</section>
{/snippet}
{@render content(dot)}
