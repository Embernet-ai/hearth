<script lang="ts">
  // @ts-nocheck
  // Moving a Google Workspace or Microsoft 365 account over: the whole drive as folders and documents, and the whole calendar's
  // history, and all of the mail. Each run is listed with what it brought over and what it left.
  let { pg }: { pg: any; onEnv?: any } = $props();
  const w = $derived(pg?.WSImport);
  const day = (t) => (t ? String(t).replace('T', ' ').slice(0, 16) : '');
</script>

<section>
  <div class="row spread"><h1>Import from Google Workspace or Microsoft 365</h1><span><a class="chip" href="/settings/connectors">Connectors</a> <a class="chip" href="/settings">Settings</a></span></div>
  <p class="muted small">Bring what is already in your account into Hearth, once. A drive becomes folders and documents with the files attached, dated as the files were. A calendar's whole history is read in. Your mail is filed into your mailbox on the company mail server, in its own folders, as it was received and read. It runs in the background, and running it again skips what is already here.</p>
  {#if w?.Notice}<p class="ok" role="status" data-notice>{w.Notice}</p>{/if}

  <h2>Your accounts</h2>
  {#each w?.Choices ?? [] as c}
    <div class="card" data-choice={c.Provider}>
      <h3>{c.Label}</h3>
      <div class="stack">
        {#if c.Files}
          <form method="post" action="/settings/import-workspace"><input type="hidden" name="provider" value={c.Provider}><input type="hidden" name="kind" value="files"><button type="submit" class="primary">Copy my drive into Hearth</button></form>
        {/if}
        {#if c.Mail}
          <form method="post" action="/settings/import-workspace"><input type="hidden" name="provider" value={c.Provider}><input type="hidden" name="kind" value="mail"><button type="submit" class="primary">Bring in all my mail</button></form>
        {/if}
        {#if c.Calendar}
          <form method="post" action="/settings/import-workspace"><input type="hidden" name="provider" value={c.Provider}><input type="hidden" name="kind" value="calendar"><button type="submit" class="primary">Bring in my whole calendar history</button></form>
        {/if}
      </div>
    </div>
  {:else}
    <p class="muted" data-none>Nothing to import from yet. Connect your account under Connectors and tick Files, Calendar or Mail. An administrator turns each connector on first.</p>
  {/each}

  <h2>Your imports</h2>
  <p class="small"><a href="/settings/import-workspace">Reload</a> to see how a running import is doing.</p>
  <div class="table-scroll">
  <table class="list" data-imports>
    <thead><tr><th>Started</th><th>What</th><th>State</th><th>Folders</th><th>Files</th><th>Events</th><th>Mail</th><th>Left</th><th>Failed</th></tr></thead>
    <tbody>
      {#each w?.Imports ?? [] as i}
        <tr data-import={i.ID}>
          <td class="muted small">{day(i.StartedAt)}</td>
          <td>{i.Provider} {i.Kind}</td>
          <td>{#if i.Status === 'running'}Running{:else if i.Status === 'done'}Done{:else if i.Status === 'interrupted'}Stopped{:else}Stopped with an error{/if}</td>
          <td>{i.Folders}</td><td>{i.Files}</td><td>{i.Events}</td><td>{i.Messages}</td><td>{i.Skipped}</td><td>{i.Failed}</td>
        </tr>
        {#if (i.Notes ?? []).length}
          <tr><td colspan="9" class="muted small">{(i.Notes ?? []).join(' / ')}</td></tr>
        {/if}
      {:else}
        <tr><td colspan="9" class="muted">No imports yet.</td></tr>
      {/each}
    </tbody>
  </table>
  </div>
</section>
