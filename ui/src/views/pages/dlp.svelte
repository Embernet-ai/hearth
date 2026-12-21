<script lang="ts">
  // @ts-nocheck
  // Data loss rules: what a document may not carry out of the company when it is published to the web, shared with a guest or emailed. A rule either warns
  // (it goes through and is written to the audit log) or blocks. A rule may cover the whole company or one department's folder and everything under it.
  import { onMount } from 'svelte';
  let { pg }: { pg: any; onEnv?: any } = $props();
  let rules = $state([]);
  let detectors = $state<Record<string, string>>({});
  let spaces = $state<{ id: string; name: string }[]>([]);
  let err = $state('');
  let draft = $state({ name: '', detector: 'card', pattern: '', action: 'block', space_id: '' });
  let probe = $state('');
  let probeAnswer = $state('');

  async function api(url: string, body?: any) {
    const res = await fetch(url, { method: body ? 'POST' : 'GET', credentials: 'same-origin', headers: { Accept: 'application/json', ...(body ? { 'Content-Type': 'application/json' } : {}) }, body: body ? JSON.stringify(body) : undefined });
    const j = await res.json().catch(() => ({}));
    if (!res.ok) { err = j.error || 'That did not work.'; throw new Error(err); }
    err = '';
    return j;
  }
  async function load() { const j = await api('/admin/dlp/api'); rules = j.rules; detectors = j.detectors; spaces = j.spaces || []; }
  onMount(load);
  async function add() { await api('/admin/dlp/api', draft); draft = { name: '', detector: 'card', pattern: '', action: 'block', space_id: '' }; await load(); }
  const act = async (r, what: string) => { await api('/admin/dlp/api/' + r.id, { do: what }); await load(); };
  async function test() { const j = await api('/admin/dlp/api/test', { detector: draft.detector, pattern: draft.pattern, text: probe }); probeAnswer = j.match ? 'This text would be caught.' : 'This text would not be caught.'; }
</script>

<section data-dlp>
  <h1>Data loss rules</h1>
  <p class="muted">What a document may not carry out of the company. The rules are checked when a document is published to the web, shared with a guest or emailed. A rule that blocks stops the action and says which rule; a rule that warns lets it through and writes it to the audit log. Nothing ever shows the text that matched.</p>
  {#if err}<p class="muted" role="alert">{err}</p>{/if}

  <table class="list" data-dlp-rules>
    <thead><tr><th>Rule</th><th>Looks for</th><th>Covers</th><th>When found</th><th></th></tr></thead>
    <tbody>
      {#each rules as r (r.id)}
        <tr class:muted={!r.enabled}>
          <td>{r.name}</td>
          <td>{detectors[r.detector] || r.detector}{#if r.detector === 'custom'}: <code>{r.pattern}</code>{/if}</td>
          <td>{r.space_name || 'The whole company'}</td>
          <td>{r.action === 'block' ? 'Block' : 'Warn'}</td>
          <td class="row"><button type="button" class="ghost small" onclick={() => act(r, r.enabled ? 'disable' : 'enable')}>{r.enabled ? 'Turn off' : 'Turn on'}</button>
            <button type="button" class="ghost small" onclick={() => act(r, 'archive')}>Archive</button></td>
        </tr>
      {:else}
        <tr><td colspan="5" class="muted">No rules yet.</td></tr>
      {/each}
    </tbody>
  </table>

  <h2>Add a rule</h2>
  <div class="stack dlp-form">
    <label>Name<input type="text" bind:value={draft.name} maxlength="80" data-dlp-name></label>
    <label>Look for
      <select bind:value={draft.detector} data-dlp-detector>{#each Object.entries(detectors) as [k, v]}<option value={k}>{v}</option>{/each}</select></label>
    {#if draft.detector === 'custom'}<label>Pattern<input type="text" bind:value={draft.pattern} maxlength="500" placeholder="project\s+falcon" data-dlp-pattern></label>{/if}
    <label>Cover
      <select bind:value={draft.space_id}><option value="">The whole company</option>{#each spaces as s}<option value={s.id}>{s.name}</option>{/each}</select></label>
    <label>When found
      <select bind:value={draft.action} data-dlp-action><option value="block">Block it</option><option value="warn">Let it through and log it</option></select></label>
    <label>Try it on some text<textarea rows="3" bind:value={probe} data-dlp-probe></textarea></label>
    <div class="row"><button type="button" class="ghost" onclick={test} data-dlp-test>Try it</button><span class="muted" data-dlp-answer>{probeAnswer}</span></div>
    <div class="row"><button type="button" onclick={add} data-dlp-add>Add the rule</button></div>
  </div>
</section>

<style>
  .dlp-form { max-width: 34rem; display: grid; gap: 0.6rem; }
  .dlp-form label { display: grid; gap: 0.2rem; }
</style>
