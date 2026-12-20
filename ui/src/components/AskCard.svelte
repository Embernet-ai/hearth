<script lang="ts">
  // The Notebook, answered from the search panel: a question gets a cited answer from what the person may open, beside the
  // ordinary results. Earlier questions stay reachable here, each with its sources.
  import { router } from '../lib/router.svelte';
  import { closeSearch } from '../lib/usearch.svelte';
  import { F } from '../lib/gofuncs';
  import { ask, asked, asksItself, parts, ASK_DELAY_MS, type AAnswer, type AHistory } from '../lib/ask';

  let { query, ready, onUse, askNow = 0 }: { query: string; ready: boolean; onUse: (q: string) => void; askNow?: number } = $props();

  let hist = $state<AHistory | null>(null);
  let answer = $state<AAnswer | null>(null);
  let error = $state('');
  let working = $state(false);
  let seconds = $state(0);
  let askedFor = $state('');
  let card = $state<HTMLElement | null>(null);

  const q = $derived(query.trim());
  const on = $derived(!!hist?.On);
  const old = $derived((hist?.History ?? []).filter((h) => h.ID !== answer?.ID));

  // What was asked before and whether there is a model: read when the panel opens, and again after each answer.
  $effect(() => {
    const ctl = new AbortController();
    void asked(ctl.signal).then((h) => { if (h && !ctl.signal.aborted) hist = h; });
    return () => ctl.abort();
  });

  // A change to the text is a new question: the last answer, and any wait for it, are given up. It stays in the history.
  $effect(() => {
    void q;
    answer = null;
    error = '';
    working = false;
    askedFor = '';
  });

  let ctl: AbortController | null = null;
  async function run(text: string) {
    ctl?.abort();
    ctl = new AbortController();
    const mine = ctl;
    askedFor = text;
    working = true;
    seconds = 0;
    error = '';
    answer = null;
    const rep = await ask(text, mine.signal);
    if (!rep || mine.signal.aborted) return;
    working = false;
    if (rep.Error) error = rep.Error;
    else if (rep.Answer) answer = rep.Answer;
    const h = await asked(mine.signal);
    if (h && !mine.signal.aborted) hist = h;
  }

  // The wait, counted in seconds: a cold model can take a while.
  $effect(() => {
    if (!working) return;
    const t = setInterval(() => (seconds += 1), 1000);
    return () => clearInterval(t);
  });

  // A question that ends in "?" is asked after the typing rests. Anything else waits for the button or Ctrl+Enter.
  $effect(() => {
    if (!ready || !on || !asksItself(q) || askedFor === q) return;
    const t = setTimeout(() => void run(q), ASK_DELAY_MS);
    return () => clearTimeout(t);
  });

  // Ctrl or Cmd with Enter in the search field asks whatever is typed.
  let lastNow = 0;
  $effect(() => {
    if (askNow === lastNow) return;
    lastNow = askNow;
    if (ready && on && q && !working && askedFor !== q) void run(q);
  });

  $effect(() => () => ctl?.abort());

  function toSource(e: MouseEvent, key: string, n: number) {
    e.preventDefault();
    const el = card?.querySelector<HTMLElement>(`[data-src="${CSS.escape(key + '-' + n)}"]`);
    el?.scrollIntoView({ block: 'nearest' });
    el?.querySelector<HTMLElement>('a')?.focus();
  }

  function open(e: MouseEvent, href: string) {
    if (e.button !== 0 || e.ctrlKey || e.metaKey || e.shiftKey || e.altKey) return;
    e.preventDefault();
    closeSearch();
    router.go(href);
  }
</script>

{#snippet shown(a: AAnswer, key: string)}
  <p class="us-ask-text">{#each parts(a.Text) as p}{#if 'n' in p}<a class="notebook-cite" href={'#' + key + '-src-' + p.n} aria-label={'Source ' + p.n} onclick={(e) => toSource(e, key, Number(p.n))}>{p.n}</a>{:else}{p.t}{/if}{/each}</p>
  {#if a.Sources && a.Sources.length}
    <h4 class="us-ask-h">Sources</h4>
    <ol class="us-ask-sources">
      {#each a.Sources as s (s.N)}
        <li value={s.N} data-src={key + '-' + s.N}>
          <a href={s.Link} onclick={(e) => open(e, s.Link)}>{s.Title}</a>
          <span class="us-ask-tag">{s.EntityType === 'file' ? 'file' : s.EntityType === 'mail' ? 'mail' : 'document'}</span>
          {#if !s.Cited}<span class="us-ask-quiet">read, not cited</span>{/if}
          <p class="us-ask-quiet">{s.Excerpt}</p>
        </li>
      {/each}
    </ol>
    <p class="us-ask-quiet">Passages were picked {a.Ranked === 'meaning' ? 'by meaning' : 'by the words they share with the question'}, from what you can open.</p>
  {/if}
{/snippet}

{#if hist}
  <div class="us-ask" bind:this={card}>
    {#if ready}
      <section class="us-ask-card" aria-label="Notebook answer" data-notebook-answer={answer ? '' : undefined}>
        <h3 class="us-gh us-ask-gh"><span>Notebook</span><span class="us-count">{on ? 'from what you can open' : ''}</span></h3>
        {#if !on}
          <p class="us-ask-quiet" data-notebook-off>The Notebook is not set up yet. An admin points Hearth at a model your company runs, in the assistant model settings, and the Notebook starts answering from your documents, files and mail.</p>
        {:else if working}
          <p class="us-ask-quiet us-ask-wait" role="status">Reading what you can open and asking the model<span class="notebook-dots"></span> <span>{seconds} s</span></p>
        {:else if error}
          <p class="us-ask-error" data-notebook-error>{error}</p>
          <button type="button" class="us-ask-btn" onclick={() => run(q)}>Ask again</button>
        {:else if answer}
          <p class="us-ask-q">{answer.Question}</p>
          {@render shown(answer, 'now')}
        {:else}
          <button type="button" class="us-ask-btn" onclick={() => run(q)}>Ask the Notebook: {q}</button>
          <p class="us-ask-quiet">The answer comes from a model your company runs, only from what you are allowed to open, and every answer names its sources. Ends in a question mark and it is asked for you. <kbd>Ctrl</kbd> <kbd>Enter</kbd> asks too.</p>
        {/if}
      </section>
    {/if}
    {#if old.length}
      <section class="us-ask-old" aria-label="Earlier questions">
        <h3 class="us-gh"><span>Earlier questions</span><span class="us-count">{old.length}</span></h3>
        {#each old as h, i (h.ID)}
          <details class="us-ask-fold">
            <summary>{h.Question} <span class="us-ask-quiet">{F.ago(h.When)}</span></summary>
            {@render shown(h, 'h' + i)}
            <button type="button" class="us-ask-btn small" onclick={() => onUse(h.Question)}>Ask again</button>
          </details>
        {/each}
      </section>
    {/if}
  </div>
{/if}
