<script lang="ts">
  // @ts-nocheck
  import ChatView from '../../components/ChatView.svelte';
  let { pg }: { pg: any; onEnv?: any } = $props();
  const dot: any = $derived(pg);
</script>
<section class="chatpage">
  {#key dot?.ArchivedView}<ChatView {dot} />{/key}
</section>
