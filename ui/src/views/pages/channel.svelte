<script lang="ts">
  // @ts-nocheck
  import ChatView from '../../components/ChatView.svelte';
  let { pg }: { pg: any; onEnv?: any } = $props();
  const dot: any = $derived(pg);
</script>
<section class="channelpage">
  {#key dot?.Channel?.ID}<ChatView {dot} />{/key}
</section>
