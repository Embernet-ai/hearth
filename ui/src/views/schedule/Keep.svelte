<script lang="ts">
  // @ts-nocheck
  // The hidden fields every form in the tool carries, so the server sends the person back to the same subscreen, the same
  // location, the same range and the same person's schedule.
  import { keepOf } from './lib';
  let { s, section = '' }: { s: any; section?: string } = $props();
  const k = $derived(keepOf(s));
</script>
<input type="hidden" name="keep_site" value={k.site} />
<input type="hidden" name="keep_view" value={k.view} />
<input type="hidden" name="keep_group" value={k.group} />
<input type="hidden" name="keep_d" value={k.d} />
<input type="hidden" name="keep_filter" value={k.filter} />
<input type="hidden" name="keep_person" value={k.person} />
<input type="hidden" name="keep_section" value={section || s?.Section || ''} />
