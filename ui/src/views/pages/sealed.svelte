<script lang="ts">
  // @ts-nocheck
  // An encrypted document: the Documents editor with its text locked in the browser (editor/src/sealed-ui.js draws the editor, the banner and the dialogs).
  import { S } from '../../lib/gofuncs';
  let { pg }: { pg: any; onEnv?: any } = $props();
  const dot: any = $derived(pg);
</script>

<section class="write-page sealed-page">
  <div class="row spread sealed-head">
    <input class="write-title sealed-title" aria-label="Name of the document" placeholder="Name of the document" value="Encrypted document" disabled>
    <span class="row small sealed-actions">
      <a class="chip" href="/files">All files</a>
      <button type="button" class="ghost small sealed-revs">Revisions</button>
      <button type="button" class="ghost small sealed-keys">Keys</button>
      <button type="button" class="primary small sealed-share">Share</button>
    </span>
  </div>
  <p class="sealed-banner" role="note"><strong>Encrypted on your device.</strong> Hearth's server only stores scrambled text.</p>
  <div class="rd" data-sealed={S(dot?.Sealed?.Doc?.ID)} data-edit={dot?.Sealed?.CanEdit ? "1" : "0"} aria-label="Encrypted document"></div>
</section>
