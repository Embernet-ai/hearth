<script lang="ts">
  // @ts-nocheck
  import { F, S, A } from '../../lib/gofuncs';
  let { pg }: { pg: any; onEnv?: any } = $props();
  const dot: any = $derived(pg);
  const list = $derived(dot?.ToolsList?.Tools ?? []);
</script>

{#snippet content(dot: any)}
<section  class="toolspage">
  <h1>Tools</h1>
  {#if list.length}
    <ul  class="toolsgrid"  data-tools>
      {#each list as t}
        <li  class="toolcard"  data-tool={t.Name}>
          <span  class="toolicon"  aria-hidden="true">{#if /^(https?:)?\//.test(S(t.Icon))}<img  src={t.Icon}  alt="">{:else}{S(t.Icon).trim() || S(t.Name).trim().charAt(0).toUpperCase()}{/if}</span>
          <h3  class="toolname">{t.Name}</h3>
          <p  class="tooldesc">{t.Description}</p>
          {#if t.Note}<p  class="toolnote">{t.Note}</p>{/if}
          <a  class="button toolopen"  href={t.Href}  target="_blank"  rel="noopener noreferrer"><span>Open {t.Name}</span><span  class="toolarrow"  aria-hidden="true">&#8599;</span></a>
        </li>
      {/each}
    </ul>
  {:else}
    <p  class="muted"  data-not-set-up>No tools are set up on this installation. Set <code>HEARTH_TOOLS</code> to a list of cards, each with a name, a description and an address.</p>
  {/if}
</section>
{/snippet}
{@render content(dot)}
