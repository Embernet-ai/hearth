<script lang="ts">
  import type { Page } from '../lib/types';
  import { currentTheme, toggleTheme } from '../lib/store';
  import { F } from '../lib/gofuncs';
  import { post } from '../lib/api';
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

<header class="topbar">
  <button type="button" class="menubtn" aria-label="Open the menu" onclick={onMenu}>&#9776;</button>
  <button type="button" class="railbtn ib ghost" aria-expanded={!railHidden} aria-controls="sidepanel" onclick={onRail}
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
  {#if !contractor}
    <a class="ib ghost assistbtn" href={'/assistant'} aria-label="Assistant" data-tip="Assistant" title="Assistant">
      <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M12 3l1.8 4.7L18.5 9.5l-4.7 1.8L12 16l-1.8-4.7L5.5 9.5l4.7-1.8L12 3zM19 15l.8 2.2L22 18l-2.2.8L19 21l-.8-2.2L16 18l2.2-.8L19 15z"/></svg>
    </a>
  {/if}
  <div class="topsearch"><UniSearch /></div>
  {#if pg.Timer}
    <form class="timer" onsubmit={stopTimer}>
      {#if pg.Timer.DocumentID}<a href={`/documents/${pg.Timer.DocumentID}`}>{pg.Timer.DocTitle}</a>{:else}<a href={'/time'}>Working</a>{/if}
      <span class="elapsed">{F.hours(pg.Timer.Elapsed)}</span>
      <button type="submit">Stop</button>
    </form>
  {/if}
  {#if !contractor}<NotesMenu />{/if}
  <a class="bell" href={'/inbox'} aria-label={pg.Unread ? `Alerts, ${pg.Unread} unread` : 'Alerts'} title="Alerts">
    <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M6 8a6 6 0 0112 0c0 7 3 8 3 8H3s3-1 3-8M10.3 21a1.9 1.9 0 003.4 0"/></svg>
    {#if pg.Unread}<span class="unread bellbadge">{pg.Unread > 99 ? '99+' : pg.Unread}</span>{/if}
  </a>
  <div class="signout">
    <button type="button" class="ib ghost" onclick={() => (theme = toggleTheme())} aria-label="Switch between the dark and daylight palettes" data-tip={theme === 'day' ? 'Dark palette' : 'Daylight palette'}>
      {#if theme === 'day'}<svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M21 12.8A9 9 0 1 1 11.2 3 7 7 0 0 0 21 12.8z"/></svg>{:else}<svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><circle cx="12" cy="12" r="4"/><path d="M12 2v2M12 20v2M4.9 4.9l1.4 1.4M17.7 17.7l1.4 1.4M2 12h2M20 12h2M4.9 19.1l1.4-1.4M17.7 6.3l1.4-1.4"/></svg>{/if}
    </button>
    <a class="who" href={'/account'}><Avatar id={pg.Identity?.PrincipalID} name={name} cls="sm" /> {name}</a>
    <button type="button" class="ib ghost" onclick={onSignOut} aria-label="Sign out" data-tip="Sign out"><svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4M16 17l5-5-5-5M21 12H9"/></svg></button>
  </div>
</header>
