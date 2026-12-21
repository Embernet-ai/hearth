<script lang="ts">
  // @ts-nocheck
  // Sites: small websites a team builds from blocks, shown to the public at /s/<address> once published.
  import { onMount } from 'svelte';
  let { pg }: { pg: any; onEnv?: any } = $props();
  let list = $state(pg?.SitesSeed ?? []);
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

<section data-sites class="sl">
  <div class="row spread"><h1>Sites</h1></div>
  <p class="muted">A small website your team builds from blocks: headings, text, pictures, buttons, columns and video. Published, it is at <code>/s/your-address</code> for anybody with the link.</p>
  {#if err}<p class="muted" role="alert">{err}</p>{/if}
  <div class="sl-grid">
    <ul class="sl-list">
      {#each list as s (s.id)}
        <li class="card row spread wrap"><a href={'/sites/' + s.id}><b>{s.title}</b></a><span class={'sb-state ' + (s.published ? 'live' : 'draft')}>{s.published ? 'Published at /s/' + s.slug : 'Draft, not published'}</span></li>
      {:else}<li class="muted">No sites yet.</li>{/each}
    </ul>
    <aside class="sl-make card">
      <h2>Make a site</h2>
      <div class="stack">
        <label>Name<input type="text" bind:value={title} maxlength="120" data-site-title></label>
        <label>Address<input type="text" bind:value={slug} placeholder={guess(title)} maxlength="40" data-site-slug></label>
        <div class="row"><button type="button" onclick={make} data-site-make>Make the site</button></div>
      </div>
    </aside>
  </div>
</section>

<style>
  .sl-grid { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 22rem); gap: 1rem; align-items: start; }
  .sl-list { list-style: none; margin: 0; padding: 0; display: grid; gap: 0.5rem; grid-template-columns: repeat(auto-fill, minmax(min(22rem, 100%), 1fr)); }
  .sl-make h2 { margin-top: 0; }
  .sb-state { font-size: 0.8rem; border-radius: 999px; padding: 0.1rem 0.6rem; border: 1px solid var(--line); }
  .sb-state.live { border-color: var(--accent); }
  @media (max-width: 900px) { .sl-grid { grid-template-columns: 1fr; } }
</style>
