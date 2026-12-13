<script lang="ts">
  // @ts-nocheck
  import { F, S, A } from '../../lib/gofuncs';
  let { pg }: { pg: any; onEnv?: any } = $props();
  const dot: any = $derived(pg);
</script>

{#snippet content(dot: any)}
<section>
  <div  class="row spread"><h1>Assistant model</h1><a  class="chip"  href={("/settings")}>Settings</a></div>
  <p  class="muted small">Where Hearth's assistant gets its answers. It is a model your company runs; Hearth with Private AI finds the Private AI model app for you. Nothing here is sent to a cloud.</p>
  <table  class="list"  data-assistant-endpoint  style="width:100%;table-layout:fixed">
    <tbody>
      <tr><th>State</th><td>{#if F.t(dot?.AI?.On)}On{:else}Off: no endpoint is set{/if}</td></tr>
      <tr><th>Endpoint</th><td  style="overflow-wrap:anywhere">{#if F.t(dot?.AI?.Endpoint)}{dot?.AI?.Endpoint}{:else}<span  class="muted">none</span>{/if}</td></tr>
      <tr><th>Model</th><td>{#if F.t(dot?.AI?.Model)}{dot?.AI?.Model}{:else}<span  class="muted">none</span>{/if}</td></tr>
      <tr><th>API key</th><td>{#if F.t(dot?.AI?.KeySet)}set{:else}none{/if}</td></tr>
    </tbody>
  </table>
  <p  class="muted small">It is set when Hearth is installed (assistant.baseUrl, model and apiKeySecret, or Hearth with Private AI), so it survives every upgrade.</p>
  <form  method="post"  action="/settings/assistant/test"  data-assistant-test><button  type="submit">Test the model</button></form>
  {#if F.t(dot?.AI?.Test)}
  <div  class="card"  data-assistant-result>
    {#if F.t(dot?.AI?.Test?.OK)}
    <p><strong>It answered.</strong> Model {dot?.AI?.Test?.Model} replied "{dot?.AI?.Test?.Reply}" in {dot?.AI?.Test?.Latency}.</p>
    {:else}
    <p  class="error"><strong>It did not answer.</strong> {dot?.AI?.Test?.Error}</p>
    {/if}
    {#if F.t(dot?.AI?.Test?.Models)}<p  class="muted small">The server offers: {#each F.rng(dot?.AI?.Test?.Models) as [k1, d1]}{#if F.t(k1)}, {/if}{d1}{/each}</p>{/if}
  </div>
  {/if}
</section>
{/snippet}
{@render content(dot)}
