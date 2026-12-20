<script lang="ts">
  // @ts-nocheck
  import { F, S } from '../../lib/gofuncs';
  let { pg }: { pg: any; onEnv?: any } = $props();
  const mx = $derived(pg?.MX);
</script>

<section>
  <div class="row spread"><h1>Group addresses</h1><a class="chip" href="/settings/mail">Mail settings</a></div>
  <p class="muted small">One address that reaches a whole team or audience: sales@, support@, a department. The mail server app serves them, and the members follow the team or list they come from.</p>
  {#if F.t(mx?.Notice)}<p class="muted" data-mail-notice>{mx?.Notice}</p>{/if}
  {#if F.t(mx?.Error)}<p class="error" data-mail-error>{mx?.Error}</p>{/if}
  {#if !F.t(mx?.ListsOn)}
    <p class="muted" data-lists-off>Group addresses need the mail server app. An admin installs it from the Store beside Hearth and this page fills in.</p>
  {:else}
    <table class="list" data-mail-lists>
      <thead><tr><th>Address</th><th>Name</th><th>Members</th><th>Kept up to date from</th><th></th></tr></thead>
      <tbody>
        {#each F.rng(mx?.Lists) as [k1, l]}
        <tr data-list={S(l?.ID)}>
          <td>{l?.Address}{#if F.t(l?.Archived)} <span class="tag">archived</span>{/if}</td><td>{l?.Name}</td><td><button type="button" class="linkbtn" popovertarget={"mem-" + S(l?.ID)}>{F.len(l?.Members)} {F.len(l?.Members) === 1 ? "member" : "members"}</button>
            <div popover="auto" id={"mem-" + S(l?.ID)} class="mempop"><h4>{l?.Address}</h4><ul>{#each F.rng(l?.Members) as [km, a]}<li>{a}</li>{/each}</ul></div></td><td class="muted small">{#if S(l?.Source).startsWith("team:")}From a team{:else if S(l?.Source).startsWith("audience:")}From an audience list{:else}Typed addresses{/if}</td>
          <td>
            {#if F.t(mx?.Admin)}
              {#if F.t(l?.Archived)}
                <form method="post" action={"/mail/lists/" + S(l?.ID) + "/restore"}><button type="submit" class="ghost small">Restore</button></form>
              {:else}
                <span class="acts">
                  <form method="post" action={"/mail/lists/" + S(l?.ID) + "/sync"}><button type="submit" class="ghost small">Update members</button></form>
                  <form method="post" action={"/mail/lists/" + S(l?.ID) + "/archive"} data-confirm="Take this address off the mail server? It can be restored."><button type="submit" class="ghost small">Archive</button></form>
                </span>
              {/if}
            {/if}
          </td>
        </tr>
        {:else}
        <tr><td colspan="5" class="muted">No group addresses yet.</td></tr>
        {/each}
      </tbody>
    </table>
    {#if F.t(mx?.Admin)}
      <h2>Make a group address</h2>
      <form method="post" action="/mail/lists" class="fields" data-new-list>
        <label for="mla">Address</label><span class="row"><input id="mla" name="address" required placeholder="sales"><span class="muted">@{mx?.Domain}</span></span>
        <label for="mln">Name</label><input id="mln" name="name" placeholder="Sales">
        <label for="mls">Members from</label>
        <select id="mls" name="source">
          <option value="emails">Addresses I type</option>
          {#each F.rng(mx?.Teams) as [k2, t]}<option value={"team:" + S(t?.ID)}>Team: {t?.Name}</option>{/each}
          {#each F.rng(mx?.Audiences) as [k3, a]}<option value={"audience:" + S(a?.Key)}>Audience: {a?.Name}</option>{/each}
        </select>
        <label for="mlm">Addresses</label><textarea id="mlm" name="members" rows="3" placeholder="Only for typed addresses, one per line"></textarea>
        <label for="mlp">Who may write to it</label>
        <select id="mlp" name="public"><option value="">Its members</option><option value="1">Anybody</option></select>
        <div class="row"><button type="submit">Make it</button></div>
      </form>
      <h2>Give somebody another address</h2>
      <form method="post" action="/mail/aliases" class="fields" data-new-alias>
        <label for="mlq">Mailbox</label>
        <select id="mlq" name="person" required>{#each F.rng(mx?.Mailboxes) as [k4, m]}<option value={S(m?.PrincipalID)}>{m?.Name} ({m?.Address})</option>{/each}</select>
        <label for="mlr">New address</label><span class="row"><input id="mlr" name="address" required placeholder="billing"><span class="muted">@{mx?.Domain}</span></span>
        <div class="row"><button type="submit">Add address</button></div>
      </form>
    {/if}
    {#if F.t(mx?.Connected)}
      <h2>Your addresses</h2>
      <p class="muted small">{mx?.Address}</p>
      <ul data-my-aliases>
        {#each F.rng(mx?.Aliases) as [k5, a]}
        <li>{a}{#if F.t(mx?.Admin)} <form method="post" action="/mail/aliases/remove"><input type="hidden" name="address" value={S(a)}><input type="hidden" name="person" value={S(pg?.Identity?.PrincipalID)}><button type="submit" class="ghost small">Remove</button></form>{/if}</li>
        {:else}
        <li class="muted">Only your own address.</li>
        {/each}
      </ul>
    {/if}
  {/if}
</section>

<style>
  .acts { display: inline-flex; gap: 0.4rem; align-items: center; }
  .acts :global(form) { margin: 0; display: inline-flex; }
  .acts :global(button), :global(table[data-mail-lists] td button.ghost) { height: 2rem; padding-top: 0; padding-bottom: 0; }
  :global(table[data-mail-lists] td) { vertical-align: middle; }
  .linkbtn { background: none; border: 0; padding: 0; height: auto; color: var(--accent); cursor: pointer; font: inherit; text-decoration: underline dotted; }
  .mempop { margin: auto; min-width: min(20rem, 90vw); max-height: 70vh; overflow: auto; padding: 0.9rem 1.1rem; background: var(--panel); color: var(--fg); border: 1px solid var(--line-strong); border-radius: 10px; }
  .mempop h4 { margin: 0 0 0.4rem; }
  .mempop ul { margin: 0; padding-left: 1.1rem; }
</style>
