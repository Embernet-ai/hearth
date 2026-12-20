<script lang="ts">
  // The page itself lives in components/SearchPage.svelte, loaded when it is shown, because it drives the router.
  let { pg }: { pg: any; onEnv?: any } = $props();
  const load = import('../../components/SearchPage.svelte');
</script>

{#await load then m}
  {@const Page = m.default}
  <Page {pg} />
{/await}
