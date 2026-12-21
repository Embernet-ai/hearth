<script lang="ts">
  // Draws nothing. It sits in a Documents, Sheets or Slides page and, when the person leaves the page, asks the server to archive the file if it is
  // empty (see editorexit.ts). The Back arrow itself is the one in the editor's header (internal/web/static/chrome.js, HC.goBack).
  import { onMount } from 'svelte';
  import { watchEditor } from '../lib/editorexit';

  let { id, host }: { id: string; host: string } = $props();

  // The Halyard desktop app shows an editor on its own (?embed=1) with a Back of its own in its tab bar, which also reports the leaving.
  const embedded = typeof window !== 'undefined' && new URLSearchParams(window.location.search).get('embed') === '1';

  onMount(() => (embedded ? undefined : watchEditor(id, host)));
</script>

<span hidden data-editor-leave={id}></span>
