<script lang="ts">
  let { items }: { items: { label: string; href?: string }[] } = $props();
</script>
<nav class="en-crumbs" aria-label="Breadcrumb"><ol>
  {#each items as it, i}<li>{#if it.href && i < items.length - 1}<a href={it.href}>{it.label}</a>{:else}<span aria-current={i === items.length - 1 ? 'page' : undefined}>{it.label}</span>{/if}</li>{/each}
</ol></nav>
