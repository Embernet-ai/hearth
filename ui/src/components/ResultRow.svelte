<script lang="ts">
  // One result, drawn the same in the dropdown and on the search page: icon, title, where it lives, the matching passage.
  import { iconPaths } from '../lib/usearchicons';
  import { marked, ago, type Hit } from '../lib/usearch';

  let { hit, active = false, id = '', compact = false, onopen, onhover }: { hit: Hit; active?: boolean; id?: string; compact?: boolean; onopen: (e: MouseEvent) => void; onhover?: () => void } = $props();
</script>

<a class="rr" class:active class:compact class:ops={hit.app === 'ops'} {id} role="option" aria-selected={active} data-id={hit.id}
  href={hit.url} target={hit.external ? '_blank' : undefined} rel={hit.external ? 'noopener noreferrer' : undefined} tabindex="-1" onmousemove={onhover} onclick={onopen}>
  <span class="rr-ico"><svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">{@html iconPaths(hit.icon)}</svg></span>
  <span class="rr-main">
    <span class="rr-line">
      <span class="rr-title">{@html marked(hit.title)}</span>
      {#if hit.breadcrumb}<span class="rr-crumb">{hit.breadcrumb}</span>{/if}
    </span>
    {#if hit.snippet}<span class="rr-snip">{@html marked(hit.snippet)}</span>{/if}
  </span>
  {#if !compact}
    <span class="rr-side">
      {#if hit.owner}<span class="rr-owner">{hit.owner}</span>{/if}
      {#if hit.updated}<span class="rr-when">{ago(hit.updated)}</span>{/if}
    </span>
  {:else if hit.external}
    <span class="rr-side"><span class="rr-when">{hit.app === 'public' ? (hit.breadcrumb.split(' / ')[0] || hit.appLabel) : 'EmberOps'}</span></span>
  {/if}
</a>
