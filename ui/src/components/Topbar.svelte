<script lang="ts">
  import type { Page } from '../lib/types';
  import { currentTheme, toggleTheme } from '../lib/store';
  import { F } from '../lib/gofuncs';
  import { post } from '../lib/api';
  import AppBar from '../vendor/ember-ui/svelte/AppBar.svelte';
  import UniSearch from './UniSearch.svelte';
  import NotesMenu from './NotesMenu.svelte';
  import Avatar from './Avatar.svelte';

  let { pg, onMenu, onSignOut, onEnv, railHidden = false, onRail = () => {} }: { pg: Page; onMenu: () => void; onSignOut: () => void; onEnv: (e: any, url: string) => void; railHidden?: boolean; onRail?: () => void } = $props();
  let theme = $state(currentTheme());
  // A contractor account is offered the work in its folder and nothing else (lib/rail.ts contractorHrefs), so no Assistant or Notes button.
  const contractor = $derived(!!pg.Identity?.Contractor);
  const name = $derived(pg.Identity?.DisplayName || pg.Identity?.PrincipalID?.slice(0, 8) || '');

  async function stopTimer(e: SubmitEvent) {
    e.preventDefault();
    const r = await post('/timer/stop', new FormData());
    onEnv(r.env, r.url);
  }
</script>

<AppBar cls="topbar" assistantHref={contractor ? '' : '/assistant'} bellHref="/inbox" unread={pg.Unread || 0} {name} accountHref="/account" onTheme={() => (theme = toggleTheme())} onSignOut={onSignOut}>
  {#snippet lead()}
    <button type="button" class="menubtn en-ab" aria-label="Open the menu" onclick={onMenu}>&#9776;</button>
    <button type="button" class="railbtn en-ab" aria-expanded={!railHidden} aria-controls="sidepanel" onclick={onRail}
      aria-label={railHidden ? 'Show menu' : 'Hide menu'} data-tip={railHidden ? 'Show the side panel' : 'Hide the side panel'}>
      <svg viewBox="0 0 20 20" width="18" height="18" aria-hidden="true" focusable="false"><rect x="2.5" y="3.5" width="15" height="13" rx="2" fill="none" stroke="currentColor" stroke-width="1.6"/><path d="M8 3.5v13" stroke="currentColor" stroke-width="1.6" fill="none"/></svg>
    </button>
    <div class="titleblock">
      {#if pg.Crumbs && pg.Crumbs.length}
        <nav class="breadcrumb" aria-label="Location">
          {#each pg.Crumbs as c, i (c.ID)}{#if i}<span class="sep">/</span>{/if}<a href={`/documents?space=${c.ID}`}>{c.Name}</a>{/each}
        </nav>
      {/if}
      <h1 class="pagetitle">{pg.Title}</h1>
    </div>
  {/snippet}
  {#snippet search()}<div class="topsearch"><UniSearch /></div>{/snippet}
  {#snippet notes()}
    {#if pg.Timer}
      <form class="timer" onsubmit={stopTimer}>
        {#if pg.Timer.DocumentID}<a href={`/documents/${pg.Timer.DocumentID}`}>{pg.Timer.DocTitle}</a>{:else}<a href={'/time'}>Working</a>{/if}
        <span class="elapsed">{F.hours(pg.Timer.Elapsed)}</span>
        <button type="submit">Stop</button>
      </form>
    {/if}
    {#if !contractor}<NotesMenu />{/if}
  {/snippet}
  {#snippet avatar()}<Avatar id={pg.Identity?.PrincipalID} name={name} cls="sm" />{/snippet}
</AppBar>
