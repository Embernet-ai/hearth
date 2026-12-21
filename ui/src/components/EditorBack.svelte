<script lang="ts">
  // The back arrow at the start of a Documents, Sheets or Slides editor's top bar, where Google Docs keeps it. It goes back to
  // where the person came from (the list, Files, or the page that opened the file) and to the editor's own list when the file
  // was opened straight from a link. Leaving also asks the server to archive the file if it is empty (see editorexit.ts).
  import { onMount } from 'svelte';
  import { watchEditor } from '../lib/editorexit';

  let { id, list, host, noun = 'files' }: { id: string; list: string; host: string; noun?: string } = $props();

  // The Halyard desktop app shows an editor on its own (?embed=1) with a Back of its own in its tab bar, which also reports the leaving.
  const embedded = typeof window !== 'undefined' && new URLSearchParams(window.location.search).get('embed') === '1';

  onMount(() => (embedded ? undefined : watchEditor(id, host)));

  // The router reads the address bar when it loads, so it is fetched here, in the browser, and not when the page is drawn on the server.
  async function back(e: MouseEvent) {
    if (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
    e.preventDefault();
    const { router } = await import('../lib/router.svelte');
    if (router.depth > 0) history.back();
    else router.go(list, true);
  }
</script>

{#if !embedded}
<a class="editor-back" href={list} onclick={back} aria-label="Back" title={`Back to ${noun}`} data-editor-back>
  <svg viewBox="0 0 24 24" width="20" height="20" aria-hidden="true" focusable="false"><path d="M20 11H7.83l5.59-5.59L12 4l-8 8 8 8 1.41-1.41L7.83 13H20v-2z" fill="currentColor" /></svg>
</a>
{/if}
