<script lang="ts">
  import type { Snippet } from 'svelte';
  let { variant = 'default', size = 'md', icon = false, loading = false, type = 'button', href, class: cls = '', children, ...rest }: {
    variant?: 'default' | 'primary' | 'tonal' | 'ghost' | 'danger'; size?: 'sm' | 'md'; icon?: boolean; loading?: boolean;
    type?: 'button' | 'submit' | 'reset'; href?: string; class?: string; children?: Snippet; [k: string]: unknown;
  } = $props();
  const klass = $derived(['en-btn', variant !== 'default' && `en-btn--${variant}`, size === 'sm' && 'en-btn--sm', icon && 'en-btn--icon', loading && 'is-loading', cls].filter(Boolean).join(' '));
</script>
{#if href}
  <a class={klass} {href} {...rest}>{@render children?.()}</a>
{:else}
  <button class={klass} {type} disabled={loading || (rest.disabled as boolean | undefined)} aria-busy={loading || undefined} {...rest}>{@render children?.()}</button>
{/if}
