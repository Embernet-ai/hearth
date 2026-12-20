<script lang="ts">
  // The Notebook, answered from the search panel: a question gets a cited answer from what the person may open, beside the
  // ordinary results. Earlier questions stay reachable here, each with its sources.
  import { router } from '../lib/router.svelte';
  import { closeSearch } from '../lib/usearch.svelte';
  import { F } from '../lib/gofuncs';
  import { ask, asked, asksItself, looksLikeQuestion, parts, ASK_DELAY_MS, type AAnswer, type AHistory } from '../lib/ask';
  import { dedupeBy } from '../lib/usearch';

  let { query, ready, onUse, askNow = 0, page = false }: { query: string; ready: boolean; onUse: (q: string) => void; askNow?: number; page?: boolean } = $props();

  let hist = $state<AHistory | null>(null);
  let answer = $state<AAnswer | null>(null);
  let error = $state('');
  let working = $state(false);
  let seconds = $state(0);
  let askedFor = $state('');
  let card = $state<HTMLElement | null>(null);

  const q = $derived(query.trim());
  const on = $derived(!!hist?.On);
  // Earlier questions show only while the box is empty, and never the one being asked.
  const old = $derived(q ? [] : dedupeBy(hist?.History ?? [], (h) => h.Question.trim().toLowerCase()).slice(0, 5));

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
  {@const srcs = a.Sources ? dedupeBy(a.Sources, (x) => x.Link) : []}
  <p class="us-ask-text">{#each parts(a.Text) as p}{#if 'n' in p}<a class="notebook-cite" href={'#' + key + '-src-' + p.n} aria-label={'Source ' + p.n} onclick={(e) => toSource(e, key, Number(p.n))}>{p.n}</a>{:else}{p.t}{/if}{/each}</p>
  {#if srcs.length}
    <ol class="us-ask-sources" aria-label="Sources">
      {#each srcs as s (s.N)}
        <li value={s.N} data-src={key + '-' + s.N}>
          <a href={s.Link} onclick={(e) => open(e, s.Link)}>{s.Title}</a>
          <span class="us-ask-tag">{s.EntityType === 'file' ? 'file' : s.EntityType === 'mail' ? 'mail' : 'document'}</span>
          <p class="us-ask-quiet">{s.Excerpt}</p>
        </li>
      {/each}
    </ol>
  {/if}
{/snippet}

{#if hist}
  <div class="us-ask" class:pg={page} bind:this={card}>
    {#if ready && on && (working || error || answer || looksLikeQuestion(q))}
      <section class="us-ask-card" aria-label="Notebook answer" data-notebook-answer={answer ? '' : undefined}>
        {#if working}
          <p class="us-ask-quiet us-ask-wait" role="status">Reading what you can open and asking the model<span class="notebook-dots"></span> <span>{seconds} s</span></p>
        {:else if error}
          <p class="us-ask-error" data-notebook-error>{error}</p>
          <button type="button" class="us-ask-btn" onclick={() => run(q)}>Ask again</button>
        {:else if answer}
          {@render shown(answer, 'now')}
        {:else}
          <button type="button" class="us-ask-btn" onclick={() => run(q)}>Get an answer to “{q}”</button>
          <p class="us-ask-quiet">From what you can open, with sources. <kbd>Ctrl</kbd> <kbd>Enter</kbd> asks too.</p>
        {/if}
      </section>
    {/if}
    {#if old.length}
      <section class="us-recent" aria-label="Earlier questions">
        <h3 class="us-gh"><span>Earlier questions</span></h3>
        {#each old as h (h.ID)}
          <button type="button" class="us-recent-row" onclick={() => onUse(h.Question)}>
            <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true"><circle cx="12" cy="12" r="9"/><path d="M12 7v5l3 2"/></svg>
            <span>{h.Question}</span><span class="us-ask-quiet">{F.ago(h.When)}</span>
          </button>
        {/each}
      </section>
    {/if}
  </div>
{/if}
