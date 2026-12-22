<script lang="ts">
  // @ts-nocheck
  // Admin: the management pages in one dense, grouped list: a row per page with its one-line purpose, each behind the same gate it always
  // had. The list is the rail's own (lib/rail.ts), so the rail and this page cannot disagree.
  import { adminItems } from '../../lib/rail';
  let { pg }: { pg: any; onEnv?: any } = $props();
  const shown = $derived(adminItems.filter((i) => !i.show || i.show(pg)));
  const groups = $derived([...new Set(shown.map((i) => i.group))]);
</script>

<section class="admin">
  <div class="row spread"><h1>Admin</h1></div>
  {#each groups as g}
    <h2 class="adminhead">{g}</h2>
    <ul class="adminlist" data-admin-group={g}>
        {#each shown.filter((i) => i.group === g) as i (i.href)}
          {@const n = i.badge?.(pg)}
          <li data-admin-row={i.href}>
            <span class="adminname"><a href={i.href} data-admin-item={i.href}>{i.label}</a>{#if n}<span class="unread">{n}</span>{/if}</span>
            <span class="muted small">{i.about}</span>
          </li>
        {/each}
    </ul>
  {/each}
</section>

<style>
  .adminhead { font-size: 0.8rem; text-transform: uppercase; letter-spacing: 0.06em; color: var(--muted); margin: 1.1rem 0 0.25rem; }
  .adminlist { list-style: none; margin: 0; padding: 0; display: grid; grid-template-columns: repeat(auto-fill, minmax(min(100%, 26rem), 1fr)); column-gap: 2rem; }
  .adminlist li { display: flex; gap: 0.25rem 1rem; align-items: baseline; flex-wrap: wrap; padding: 0.45rem 0.25rem; border-bottom: 1px solid var(--line); }
  .adminname { flex: 0 0 11rem; font-weight: 600; }
  @media (max-width: 800px) { .adminname { flex-basis: 100%; } }
</style>
