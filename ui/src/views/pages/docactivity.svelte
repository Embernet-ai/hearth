<script lang="ts">
  // @ts-nocheck
  // Activity on one document: who edited it, commented, shared it, opened it or downloaded it, and when, newest first.
  import { onMount } from 'svelte';
  import { S } from '../../lib/gofuncs';
  import { stamp as companyStamp } from '../../lib/companytime';
  let { pg }: { pg: any; onEnv?: any } = $props();
  const d: any = $derived(pg?.Doc);
  let events = $state<{ at: string; who: string; kind: string; detail?: string }[]>([]);
  let kind = $state('');
  let err = $state('');
  let loaded = $state(false);
  onMount(async () => {
    const res = await fetch('/documents/' + S(d?.ID) + '/activity.json', { credentials: 'same-origin', headers: { Accept: 'application/json' } });
    const j = await res.json().catch(() => ({}));
    if (!res.ok) err = j.error || 'The activity could not be read.'; else events = j.events || [];
    loaded = true;
  });
  const kinds = $derived([...new Set(events.map((e) => e.kind))].sort());
  const shown = $derived(kind ? events.filter((e) => e.kind === kind) : events);
  const when = (t: string) => companyStamp(t);
  const words: Record<string, string> = { created: 'created it', edited: 'edited it', commented: 'commented', replied: 'replied to a comment', shared: 'shared it', opened: 'opened it', downloaded: 'downloaded it', archived: 'archived it', restored: 'restored it' };
</script>

<section data-doc-activity>
  <div class="row spread"><h1>Activity on {d?.Title}</h1><a class="chip" href={'/write/' + S(d?.ID)}>Back to the document</a></div>
  {#if err}<p class="muted" role="alert">{err}</p>{/if}
  {#if kinds.length > 1}
    <div class="row" role="group" aria-label="Filter the activity">
      <button type="button" class="chip" class:on={!kind} onclick={() => (kind = '')}>All</button>
      {#each kinds as k}<button type="button" class="chip" class:on={kind === k} onclick={() => (kind = k)}>{words[k] ? k : k}</button>{/each}
    </div>
  {/if}
  <ul class="act-list">
    {#each shown as e}
      <li data-activity-event><span class="muted small">{when(e.at)}</span> <b>{e.who}</b> {words[e.kind] || e.kind}{#if e.detail}: <span class="muted">{e.detail}</span>{/if}</li>
    {:else}
      {#if loaded && !err}<li class="muted">Nothing has happened to this document yet.</li>{/if}
    {/each}
  </ul>
</section>

<style>
  .act-list { list-style: none; margin: 0.8rem 0; padding: 0; display: grid; gap: 0.5rem; }
  .act-list li { padding: 0.5rem 0.7rem; border: 1px solid var(--line); border-radius: 8px; background: var(--panel); overflow-wrap: anywhere; }
</style>
