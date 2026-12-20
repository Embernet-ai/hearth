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
    <table class="list adminlist" data-admin-group={g}>
      <tbody>
        {#each shown.filter((i) => i.group === g) as i (i.href)}
          {@const n = i.badge?.(pg)}
          <tr data-admin-row={i.href}>
            <td class="adminname"><a href={i.href} data-admin-item={i.href}>{i.label}</a>{#if n}<span class="unread">{n}</span>{/if}</td>
            <td class="muted small">{i.about}</td>
          </tr>
        {/each}
      </tbody>
    </table>
  {/each}
</section>

<style>
  .adminhead { font-size: 0.8rem; text-transform: uppercase; letter-spacing: 0.06em; color: var(--muted); margin: 1.1rem 0 0.25rem; }
  .adminlist td { padding: 0.45rem 0.6rem; }
  .adminname { white-space: nowrap; width: 11rem; font-weight: 600; }
  @media (max-width: 800px) { .adminname { width: auto; } .adminlist tr { display: grid; } .adminlist td { padding: 0.3rem 0.6rem; } }
</style>
