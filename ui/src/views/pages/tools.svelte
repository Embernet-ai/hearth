<script lang="ts">
  // @ts-nocheck
  import { F, S, A } from '../../lib/gofuncs';
  let { pg }: { pg: any; onEnv?: any } = $props();
  const dot: any = $derived(pg);
  const list = $derived(dot?.ToolsList?.Tools ?? []);
  // Cards under one heading, in the order the headings first appear; cards with no category lead, under no heading.
  const groups = $derived.by(() => {
    const out: { name: string; tools: any[] }[] = [];
    for (const t of list) {
      const name = S(t.Category).trim();
      let g = out.find((x) => x.name === name);
      if (!g) { g = { name, tools: [] }; out.push(g); }
      g.tools.push(t);
    }
    return out.sort((a, b) => (a.name === '' ? 0 : 1) - (b.name === '' ? 0 : 1));
  });
</script>

{#snippet content(dot: any)}
<section  class="toolspage">
  <h1>Tools</h1>
  {#if list.length}
    {#each groups as g}
    {#if g.name}<h2  class="toolgroup">{g.name}</h2>{/if}
    <ul  class="toolsgrid"  data-tools>
      {#each g.tools as t}
        <li  class="toolcard"  data-tool={t.Name}>
          <span  class="toolicon"  aria-hidden="true">{#if /^(https?:)?\//.test(S(t.Icon))}<img  src={t.Icon}  alt="">{:else}{S(t.Icon).trim() || S(t.Name).trim().charAt(0).toUpperCase()}{/if}</span>
          <h3  class="toolname">{t.Name}</h3>
          <p  class="tooldesc">{t.Description}</p>
          {#if t.Note}<p  class="toolnote">{t.Note}</p>{/if}
          <a  class="button toolopen"  href={t.Href}  target="_blank"  rel="noopener noreferrer"><span>Open {t.Name}</span><span  class="toolarrow"  aria-hidden="true">&#8599;</span></a>
        </li>
      {/each}
    </ul>
    {/each}
  {:else}
    <p  class="muted"  data-not-set-up>No tools are set up on this installation. Set <code>HEARTH_TOOLS</code> to a list of cards, each with a name, a description and an address.</p>
  {/if}
</section>
{/snippet}
{@render content(dot)}
