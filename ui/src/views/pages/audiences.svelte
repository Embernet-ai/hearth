<script lang="ts">
  // @ts-nocheck
  let { pg }: { pg: any; onEnv?: any } = $props();
  const d: any = $derived(pg.Desk);
</script>

<section>
  <h1>Audience lists</h1>
  <p class="muted small">The lists a press release or a mailing goes to. Put people on a list from the contacts list, tick them and choose Add to list. A release names the lists it goes to, and the press list is where a release goes when it names none. Rename a list here any time: its key stays the same, so nothing that sends to it breaks.</p>
  {#if d.Notice}<p class="notice" data-notice>{d.Notice}</p>{/if}
  <table class="list" data-audience-lists>
    <thead><tr><th>List</th><th>Key</th><th>People</th><th></th></tr></thead>
    <tbody>
      {#each d.Audiences || [] as l}
        <tr>
          <td>
            <form method="post" action={'/crm/audiences/' + l.Key + '/rename'} class="row">
              <input name="name" value={l.Name} aria-label={'Name of ' + l.Key} required />
              <button type="submit" class="ghost small">Rename</button>
            </form>
          </td>
          <td><code>{l.Key}</code></td>
          <td><a href={'/contacts?pk=notify_lists&pv=' + l.Key}>{l.Members}</a></td>
          <td></td>
        </tr>
      {/each}
    </tbody>
  </table>
  <h2>Add a list</h2>
  <form method="post" action="/crm/audiences" class="fields" data-new-audience>
    <label>Name<input name="name" required /></label>
    <div class="row"><button type="submit">Add list</button></div>
  </form>
</section>
