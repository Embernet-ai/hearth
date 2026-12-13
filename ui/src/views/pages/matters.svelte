<script lang="ts">
  // @ts-nocheck
  // Matters: the folders, people, words and dates that make one client matter, one search that speaks for all of it, and a
  // retention period of its own. Admins only.
  let { pg }: { pg: any; onEnv?: any } = $props();
  const ws = $derived(pg?.WS);
  const m = $derived(ws?.Matter);
  const day = (t) => (t ? String(t).slice(0, 10) : '');
  const has = (list, id) => (list ?? []).includes(id);
</script>

<section>
  <div class="row spread"><h1>Matters</h1><span><a class="chip" href="/settings/retention">Retention and holds</a> <a class="chip" href="/settings/ediscovery">eDiscovery</a> <a class="chip" href="/settings">Settings</a></span></div>
  <p class="muted small">A matter gathers everything for one client matter: its folders, its people, its words and its dates. One search returns every message, document, file and email the matter takes in, archived ones included, and the matter can keep its own retention period. Every search is written to the audit log.</p>
  {#if ws?.Ran}<p class="ok" role="status" data-done>{ws.Ran}</p>{/if}

  <h2>Matters</h2>
  <table class="list" data-matters>
    <thead><tr><th>Matter</th><th>Client</th><th>Reference</th><th>Retention</th><th>State</th><th></th></tr></thead>
    <tbody>
      {#each ws?.Matters ?? [] as x}
        <tr data-matter={x.ID}>
          <td><a href={'/settings/matters?matter=' + x.ID}>{x.Name}</a></td>
          <td class="muted small">{x.Client}</td>
          <td class="muted small">{x.Reference}</td>
          <td>{#if x.RetentionDays}{x.RetentionDays} days{:else}Organisation's policy{/if}</td>
          <td>{#if x.ClosedAt}Closed {day(x.ClosedAt)}{:else}Open{/if}</td>
          <td>
            <form method="post" action={'/settings/matters/' + x.ID + (x.ClosedAt ? '/reopen' : '/close')}><button type="submit" class="ghost small">{x.ClosedAt ? 'Reopen' : 'Close'}</button></form>
          </td>
        </tr>
      {:else}
        <tr><td colspan="6" class="muted">No matters yet.</td></tr>
      {/each}
    </tbody>
  </table>

  <h2>{m ? 'Matter: ' + m.Name : 'Open a matter'}</h2>
  <form method="post" action={m ? '/settings/matters/' + m.ID : '/settings/matters'} class="fields" data-matter-form>
    <label for="mname">Name</label><input id="mname" name="name" value={m?.Name ?? ''} required>
    <label for="mclient">Client</label><input id="mclient" name="client" value={m?.Client ?? ''}>
    <label for="mref">Reference</label><input id="mref" name="reference" value={m?.Reference ?? ''}>
    <label for="mspace">Folders</label>
    <select id="mspace" name="space" multiple size="6">
      {#each ws?.Folders ?? [] as f}<option value={f.ID} selected={has(m?.Spaces, f.ID)}>{f.Path}</option>{/each}
    </select>
    <p class="muted small">Everything in a folder, and in the folders below it, is the matter's.</p>
    <label for="mcust">People</label>
    <select id="mcust" name="custodian" multiple size="5">
      {#each ws?.People ?? [] as p}<option value={p.PrincipalID} selected={has(m?.Custodians, p.PrincipalID)}>{p.DisplayName}</option>{/each}
    </select>
    <label for="mterms">Words</label>
    <textarea id="mterms" name="terms" rows="3" placeholder="one per line: a client name, a case number">{(m?.Terms ?? []).join('\n')}</textarea>
    <p class="muted small">Anything outside the folders that has one of these words, and belongs to one of the people (or to anybody, when no person is named), is the matter's too.</p>
    <label for="mfrom">From</label><input id="mfrom" name="from" type="date" value={day(m?.From)}>
    <label for="mto">To</label><input id="mto" name="to" type="date" value={day(m?.To)}>
    <label for="mret">Keep for, days</label><input id="mret" name="retention_days" type="number" min="1" value={m?.RetentionDays ?? ''} placeholder="follow the organisation's policy">
    <p class="muted small">After this many days the matter's content is archived, not deleted, whatever the organisation's policy says. A legal hold still keeps it.</p>
    <div class="row"><button type="submit" class="primary">{m ? 'Save the matter' : 'Open the matter'}</button>{#if m}<a class="chip" href="/settings/matters">New matter</a>{/if}</div>
  </form>

  {#if m}
    <h2>Search the matter</h2>
    <form method="get" action="/settings/matters" class="row wrap" data-matter-search>
      <input type="hidden" name="matter" value={m.ID}>
      <input type="hidden" name="search" value="1">
      <input name="term" value={ws?.Term ?? ''} placeholder="narrow by a word (optional)" aria-label="Search term">
      <button type="submit">Find everything for this matter</button>
      {#if ws?.CSVURL}<a class="chip" href={ws.CSVURL}>Download CSV</a>{/if}
    </form>
    {#if ws?.Searched}
      <table class="list" data-hits>
        <thead><tr><th>Kind</th><th>Author</th><th>When</th><th>Title</th><th>Excerpt</th><th>State</th></tr></thead>
        <tbody>
          {#each ws?.Hits ?? [] as h}
            <tr data-hit={h.ID}><td>{h.Kind}</td><td>{h.Author}</td><td class="muted small">{day(h.When)}</td><td>{h.Title}</td><td class="muted small">{h.Excerpt}</td><td>{h.Archived ? 'Archived' : 'Live'}</td></tr>
          {:else}
            <tr><td colspan="6" class="muted">Nothing found.</td></tr>
          {/each}
        </tbody>
      </table>
    {/if}
  {/if}
</section>
