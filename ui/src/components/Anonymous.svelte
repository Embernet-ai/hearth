<script lang="ts">
  import type { Envelope } from '../lib/types';
  import { view } from '../views';
  import SettingsTrail from './SettingsTrail.svelte';

  // The view for a page that is shown before anybody is signed in. Kept apart so the app and the acceptance suite's renderer
  // draw it the same way.
  let { env, setEnv, epoch = 0 }: { env: Envelope; setEnv: (e: Envelope, url: string) => void; epoch?: number } = $props();
  const View = $derived(view(env.template));
</script>

<SettingsTrail title={env.page?.Title} {epoch} />
<View pg={env.page} onEnv={setEnv} />
