<script lang="ts">
  // @ts-nocheck
  // Admin: the management pages in one place, each behind the same gate it always had. The list is the rail's own (lib/rail.ts).
  import { adminItems } from '../../lib/rail';
  let { pg }: { pg: any; onEnv?: any } = $props();
  const shown = $derived(adminItems.filter((i) => !i.show || i.show(pg)));
  const groups = $derived([...new Set(shown.map((i) => i.group))]);
</script>

<section class="admin">
  <div class="row spread"><h1>Admin</h1></div>
  <p class="muted small">Reports, approvals, templates, tags and the other pages that run the place. Settings has its own entry.</p>
  {#each groups as g}
    <h2>{g}</h2>
    <div class="adminlist" data-admin-group={g}>
      {#each shown.filter((i) => i.group === g) as i (i.href)}
        {@const n = i.badge?.(pg)}
        <a class="card admincard" href={i.href} data-admin-item={i.href}>
          <strong>{i.label}</strong>{#if n}<span class="unread">{n}</span>{/if}
          <span class="muted small">{i.about}</span>
        </a>
      {/each}
    </div>
  {/each}
</section>

<style>
  .adminlist { display: grid; grid-template-columns: repeat(auto-fill, minmax(15rem, 1fr)); gap: 0.75rem; margin-bottom: 1rem; }
  .admincard { display: grid; gap: 0.25rem; text-decoration: none; color: inherit; }
  .admincard:hover { background: var(--hover); }
</style>
