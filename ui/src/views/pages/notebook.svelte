<script lang="ts">
  // @ts-nocheck
  import { F, S, A } from '../../lib/gofuncs';
  let { pg }: { pg: any; onEnv?: any } = $props();
  const dot: any = $derived(pg);
  // The answer text with each [n] turned into a link to the source below it.
  function parts(text) {
    const out = [];
    const re = /\[(\d{1,3})\]/g;
    let at = 0, m;
    const t = String(text ?? '');
    while ((m = re.exec(t))) {
      if (m.index > at) out.push({ t: t.slice(at, m.index) });
      out.push({ n: m[1] });
      at = m.index + m[0].length;
    }
    if (at < t.length) out.push({ t: t.slice(at) });
    return out;
  }
</script>

{#snippet answer(a, key)}
<div  class="card notebook-answer"  data-notebook-answer>
  <p  class="muted small">{a?.Question}</p>
  <p  class="notebook-text">{#each parts(a?.Text) as p}{#if p.n}<a  class="notebook-cite"  href={"#" + key + "-src-" + p.n}  aria-label={"Source " + p.n}>{p.n}</a>{:else}{p.t}{/if}{/each}</p>
  {#if F.t(a?.Sources)}
  <h3  class="notebook-h">Sources</h3>
  <ol  class="notebook-sources">
    {#each F.rng(a?.Sources) as [k, s]}
    <li  id={key + "-src-" + S(s?.N)}  value={S(s?.N)}>
      <a  href={S(s?.Link)}>{s?.Title}</a>
      <span  class="tag small">{#if F.eq(s?.EntityType, "file")}file{:else if F.eq(s?.EntityType, "mail")}mail{:else}document{/if}</span>
      {#if !F.t(s?.Cited)}<span  class="muted small">read, not cited</span>{/if}
      <p  class="muted small">{s?.Excerpt}</p>
    </li>
    {/each}
  </ol>
  <p  class="muted small">Passages were picked {#if F.eq(a?.Ranked, "meaning")}by meaning{:else}by the words they share with the question{/if}, from what you can open.</p>
  {/if}
</div>
{/snippet}

{#snippet content(dot: any)}
<section  class="notebook">
  <div  class="row spread"><h1>Notebook</h1></div>
  {#if !F.t(dot?.Notebook?.On)}
  <p  class="muted"  data-notebook-off>The Notebook is not set up yet. An admin points Hearth at a model your company runs, in the assistant model settings, and the Notebook starts answering from your documents, files and mail.</p>
  {:else}
  <p  class="muted small">Ask about anything in your documents, files and your own mail. The answer comes from a model your company runs, only from what you are allowed to open, and every answer names its sources.</p>
  {/if}
  {#if F.t(dot?.Notebook?.Error)}<p  class="error"  data-notebook-error>{dot?.Notebook?.Error}</p>{/if}
  <form  method="post"  action="/notebook"  class="card stack notebook-form"  data-notebook-form>
    <label  for="nq">Your question</label>
    <textarea  id="nq"  name="question"  rows="3"  required placeholder="For example: what torque check does the line three gearbox need?">{dot?.Notebook?.Question}</textarea>
    <div  class="row"><button  type="submit"  class="primary">Ask the Notebook</button><span  class="muted small notebook-wait"  data-notebook-wait  hidden role="status">Reading what you can open and asking the model<span  class="notebook-dots"></span> <span  data-notebook-time></span></span></div>
  </form>
  {#if F.t(dot?.Notebook?.Answer)}{@render answer(dot?.Notebook?.Answer, "now")}{/if}
  {#if F.t(dot?.Notebook?.History)}
  <h2  class="notebook-h">Earlier questions</h2>
  {#each F.rng(dot?.Notebook?.History) as [k2, h]}
  <details  class="fold notebook-old">
    <summary>{h?.Question} <span  class="muted small">{F.ago(h?.When)}</span></summary>
    {@render answer(h, "h" + S(k2))}
  </details>
  {/each}
  {/if}
</section>
{/snippet}
{@render content(dot)}
