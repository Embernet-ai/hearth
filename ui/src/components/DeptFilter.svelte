<script lang="ts">
  // The Department filter in the toolbar of a list of one kind (Tasks, Work orders): the departments the side panel lists, as links that
  // keep the list you are on. It replaces the folder row that used to sit above the toolbar and said the same thing twice.
  import type { OrgNode } from '../lib/types';
  let { pg }: { pg: any } = $props();
  const entries = $derived<OrgNode[]>(pg.Org ?? []);
  const show = $derived(!!pg.Kind && !pg.SpaceID && entries.length > 0);
  const base = $derived(pg.Base ?? '/documents');
  const href = (id: string) => `${base}?space=${id}`;
</script>
{#if show}
  <button type="button" class="chip tb" popovertarget="pop-dept" data-dept-filter><svg viewBox="0 0 16 16" width="14" height="14" aria-hidden="true" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><path d="M2 4.5h4l1.2 1.5H14v6.5H2z"/></svg> Department</button>
  <div id="pop-dept" popover class="popover" data-dept-list>
    <p class="muted small">Show one department's {pg.Kind === 'task' ? 'tasks' : 'list'}</p>
    <ul class="deptpick">
      {#each entries as n (n.ID)}
        <li><a href={href(n.ID)}>{n.Name}{#if n.Documents} <span class="muted small">{n.Documents}</span>{/if}</a></li>
      {/each}
    </ul>
  </div>
{/if}
<style>
  .deptpick { list-style: none; margin: 0; padding: 0; min-width: 12rem; }
  .deptpick a { display: flex; justify-content: space-between; gap: var(--s-3); padding: var(--s-1) var(--s-2); text-decoration: none; color: var(--fg); border-radius: 4px; }
  .deptpick a:hover { background: var(--line); }
</style>
