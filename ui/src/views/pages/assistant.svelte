<script lang="ts">
  // @ts-nocheck
  import { F, S, A } from '../../lib/gofuncs';
  let { pg }: { pg: any; onEnv?: any } = $props();
  const dot: any = $derived(pg);
</script>

{#snippet content(dot: any)}
<section>
  <div  class="row spread"><h1>Assistant</h1>{#if F.t(dot?.AI?.Admin)}<a  class="chip"  href={("/settings/assistant")}>Model settings</a>{/if}</div>
  {#if !F.t(dot?.AI?.On)}
  <p  class="muted"  data-assistant-off>The assistant is not set up yet. An admin points Hearth at a model your company runs, in the model settings, and it starts answering from your tasks, work orders, documents, contacts and chat.</p>
  {:else}
  <p  class="muted small">Answers come from a model your company runs, and only from what you are allowed to see. Nothing leaves your network.</p>
  {/if}
  <div  class="stack"  data-assistant-turns>
    {#each F.rng(dot?.AI?.Turns) as [k1, d1]}
    <div  class="card"  data-turn={S(d1?.Role)}><p  class="muted small">{#if F.eq(d1?.Role, "user")}You{:else}Assistant{/if}</p><p  style="white-space:pre-wrap">{d1?.Text}</p></div>
    {/each}
  </div>
  {#if F.t(dot?.AI?.Error)}<p  class="error"  data-assistant-error>{dot?.AI?.Error}</p>{/if}
  <form  method="post"  action="/assistant"  class="stack"  data-assistant-form>
    <input  type="hidden"  name="history"  value={S(dot?.AI?.History)}>
    <label  for="aq">Ask</label>
    <textarea  id="aq"  name="question"  rows="3"  required>{dot?.AI?.Question}</textarea>
    <div  class="row"><button  type="submit">Ask</button></div>
  </form>
</section>
{/snippet}
{@render content(dot)}
