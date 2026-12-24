<script lang="ts">
  let { name, src = '', size = 'md' }: { name: string; src?: string; size?: 'sm' | 'md' } = $props();
  const initials = $derived(name.split(/\s+/).filter(Boolean).slice(0, 2).map((p) => p[0]!.toUpperCase()).join(''));
</script>
<span class="en-avatar {size === 'sm' ? 'en-avatar--sm' : ''}" role="img" aria-label={name}>{#if src}<img {src} alt="" />{:else}{initials}{/if}</span>
