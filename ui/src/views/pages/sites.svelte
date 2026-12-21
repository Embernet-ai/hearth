<script lang="ts">
  // @ts-nocheck
  // Sites: small websites a team builds from blocks, shown to the public at /s/<address> once published.
  import { onMount } from 'svelte';
  let { pg }: { pg: any; onEnv?: any } = $props();
  let list = $state([]);
  let err = $state('');
  let title = $state('');
  let slug = $state('');
  async function load() { const r = await fetch('/sites/api', { credentials: 'same-origin', headers: { Accept: 'application/json' } }); const j = await r.json().catch(() => ({})); list = j.sites || []; }
  onMount(load);
  const guess = (t: string) => t.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-+|-+$/g, '').slice(0, 38);
  async function make() {
    const res = await fetch('/sites/api', { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json', Accept: 'application/json' }, body: JSON.stringify({ title, slug: slug || guess(title) }) });
    const j = await res.json().catch(() => ({}));
    if (!res.ok) { err = j.error || 'That did not work.'; return; }
    location.assign('/sites/' + j.id);
  }
</script>

<section data-sites>
  <h1>Sites</h1>
  <p class="muted">A small website your team builds from blocks: headings, text, pictures, buttons, columns and video. Published, it is at <code>/s/your-address</code> for anybody with the link.</p>
  {#if err}<p class="muted" role="alert">{err}</p>{/if}
  <ul class="stack">
    {#each list as s (s.id)}
      <li class="card row spread"><a href={'/sites/' + s.id}><b>{s.title}</b></a><span class="muted small">{s.published ? 'Published at /s/' + s.slug : 'Not published'}</span></li>
    {:else}<li class="muted">No sites yet.</li>{/each}
  </ul>
  <h2>Make a site</h2>
  <div class="stack" style="max-width:28rem">
    <label>Name<input type="text" bind:value={title} maxlength="120" data-site-title></label>
    <label>Address<input type="text" bind:value={slug} placeholder={guess(title)} maxlength="40" data-site-slug></label>
    <div class="row"><button type="button" onclick={make} data-site-make>Make the site</button></div>
  </div>
</section>
