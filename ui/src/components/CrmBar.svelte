<script lang="ts">
  import type { Page } from '../lib/types';
  import { crmBarItems } from '../lib/crmbar';

  let { pg }: { pg: Page } = $props();
  const items = $derived(crmBarItems(pg));
</script>

{#if items.length > 1}
  <nav class="crmbar" aria-label="CRM tools" data-crmbar>
    <span class="crmbar-title">CRM tools</span>
    <div class="crmbar-items">
      {#each items as i (i.href)}
        <a class="chip" class:on={i.on} aria-current={i.on ? 'page' : undefined} href={i.href}>{i.label}</a>
      {/each}
    </div>
  </nav>
{/if}
