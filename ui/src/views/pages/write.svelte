<script lang="ts">
  // @ts-nocheck
  import { F, S } from '../../lib/gofuncs';
  import EditorBack from '../../components/EditorBack.svelte';
  import { shortcut } from '../../lib/kbd';
  // The editor keeps Tab for tabs, so the way out is listed on the "?" sheet. The editor answers these keys itself (editor/src/indent.js).
  $effect(() => {
    const off = [
      shortcut({ keys: 'tab', label: 'Insert a tab in a paragraph', group: 'In the document' }),
      shortcut({ keys: 'mod+shift+m', label: 'Leave the editor for the toolbar', group: 'In the document' }),
      shortcut({ keys: 'escape', label: 'Escape, then Tab, to leave the editor', group: 'In the document' }),
      shortcut({ keys: 'mod+]', label: 'Increase indent', group: 'In the document' }),
      shortcut({ keys: 'mod+[', label: 'Decrease indent', group: 'In the document' }),
    ];
    return () => off.forEach((f) => f());
  });
  let { pg }: { pg: any; onEnv?: any } = $props();
  const dot: any = $derived(pg);
</script>

{#snippet content(dot: any)}
<section  class="write-page">
  <div  class="row spread write-head">
    <span  class="row editor-lead">
      <EditorBack id={S(dot?.Write?.Doc?.ID)} list="/files?kind=doc" host=".rd" noun="documents" />
      {#if F.t(dot?.Write?.CanEdit)}
      <form  method="post"  action={"/write/" + S(dot?.Write?.Doc?.ID) + "/title"}  class="row"><input  name="title"  class="write-title"  value={S(dot?.Write?.Doc?.Title)}  aria-label="Name of the document"><button  type="submit"  class="ghost small">Rename</button></form>
      {:else}
      <h1>{dot?.Write?.Doc?.Title}</h1>
      {/if}
    </span>
    <span  class="row small">
      <a  class="chip"  href="/documents">All documents</a>
      <a  class="chip"  href={"/documents/" + S(dot?.Write?.Doc?.ID)}>Details, comments and people</a>
      <a  class="chip"  href={("/documents/" + S(dot?.Write?.Doc?.ID) + "/history")}>History</a>
    </span>
  </div>
  <div  class="rd"  data-richdoc={S(dot?.Write?.Doc?.ID)}  data-edit={F.t(dot?.Write?.CanEdit) ? "1" : "0"}  data-comment={F.t(dot?.Write?.CanComment) ? "1" : "0"}  aria-label="Document"></div>
</section>
{/snippet}
{@render content(dot)}
