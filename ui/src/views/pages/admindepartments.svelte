<script lang="ts">
  // @ts-nocheck
  // Admin > Departments: every department and the folders inside them as one flat, dense list, a row each, with where it sits written out.
  // Admins make, rename, move and archive them and say who belongs to each; a department's manager works on their own part.
  // There is no tree here or in the rail. The markup keeps the contract static/spaces.js drags by (ul.spacetree, li[data-space, data-parent, data-depth]).
  let { pg }: { pg: any; onEnv?: any } = $props();
  const rows = $derived(pg.Spaces ?? []);
  const manage = (a: any) => !!pg.ManageableSpaces?.[a.ID];
  const isDept = (a: any) => !a.ParentID;
  // "in Executive" for a folder, "department" for a top-level one: where it sits, written out, instead of drawn as a tree.
  const where = (a: any) => (isDept(a) ? 'department' : `in ${String(a.Path ?? '').split(' / ').slice(0, -1).join(' / ')}`);
  const insideChoices = $derived(rows.filter(manage));
  // Who belongs is read when Edit opens, so the list is not carried on every row.
  let members = $state<Record<string, any[] | string>>({});
  async function load(id: string) {
    if (members[id] !== undefined) return;
    try {
      const r = await fetch(`/admin/departments/${id}/members`, { headers: { Accept: 'application/json' } });
      members[id] = r.ok ? (await r.json()).members ?? [] : 'Could not load the people.';
    } catch {
      members[id] = 'Could not load the people.';
    }
  }
</script>

<section class="admindepts">
  <div class="row spread"><h1>Departments</h1><a class="small" href="/admin">&larr; Admin</a></div>
  <p class="muted small">
    A department is the top level and a folder is anything inside one. Work, files and people are filed under them, and who can see what follows the department.
    Open one from the left to see its folders and files. Archiving keeps everything: an archived department or folder can be restored from Archive.
  </p>

  {#if pg.Message}<p class="card small" role="alert">{pg.Message}</p>{/if}

  {#if pg.CanManageSpaces}
    <form class="row addform" method="post" action="/spaces" data-add-department>
      <input type="hidden" name="kind" value="folder">
      <label class="small">Name <input name="name" required autocomplete="off" placeholder="Name" aria-label="Name" style="width:14rem"></label>
      <label class="small">Where
        <select name="parent" aria-label="Where it goes">
          {#if pg.CanAdminSpaces}<option value="">A new department (top level)</option>{/if}
          {#each insideChoices as a (a.ID)}<option value={a.ID} selected={a.ID === pg.SpaceParent}>A folder in {a.Path}</option>{/each}
        </select>
      </label>
      <button type="submit" class="primary small">Add</button>
    </form>
  {/if}

  {#if rows.length}
    <ul class="spacetree deptlist" data-dept-list>
      {#each rows as a (a.ID)}
        <li data-space={a.ID} data-parent={a.ParentID ?? ''} data-depth={a.Depth} draggable={manage(a) ? 'true' : undefined}>
          <div class="deptrow">
            {#if manage(a)}<span class="draghandle" title="Drag to reorder" aria-hidden="true">⠿</span>{:else}<span class="draghandle off"></span>{/if}
            <a class={'deptname ' + (isDept(a) ? 'isdept' : '')} href={`/documents?space=${a.ID}`}>{a.Name}</a>
            <span class="muted small deptwhere">{where(a)}</span>
            <span class="muted small deptnum">{a.Documents} file{a.Documents === 1 ? '' : 's'}</span>
            {#if manage(a)}
              <a class="small" href={`/spaces/${a.ID}/access`} title={`Give somebody ${a.Name} and what is in it`}>Access</a>
              <details class="rowedit" ontoggle={(e) => { if ((e.currentTarget as HTMLDetailsElement).open && pg.CanAdminSpaces) load(a.ID); }}>
                <summary class="ghost small">Edit</summary>
                <div class="editbody">
                  <form method="post" action={`/spaces/${a.ID}/rename`} class="row">
                    <input name="name" value={a.Name} aria-label="Name" style="width:12rem">
                    <button type="submit" class="ghost small">Rename</button>
                  </form>
                  <form method="post" action={`/spaces/${a.ID}/move`} class="row">
                    <select name="parent" aria-label="Move into">
                      {#if pg.CanAdminSpaces}<option value="">Top level</option>{/if}
                      {#each rows as b (b.ID)}{#if b.ID !== a.ID && manage(b)}<option value={b.ID} selected={b.ID === a.ParentID}>{b.Path}</option>{/if}{/each}
                    </select>
                    <button type="submit" class="ghost small">Move</button>
                  </form>
                  {#if pg.CanAdminSpaces}
                    <form method="post" action={`/spaces/${a.ID}/delete`} class="inline" data-confirm={`Archive ${a.Name}? It has to be empty first, and it can be restored.`}>
                      <button type="submit" class="ghost small danger">Archive</button>
                    </form>
                  {/if}
                </div>
                {#if pg.CanAdminSpaces}
                  <div class="editbody members" data-members={a.ID}>
                    <strong class="small">Who belongs</strong>
                    {#if typeof members[a.ID] === 'string'}<span class="muted small">{members[a.ID]}</span>
                    {:else if members[a.ID] === undefined}<span class="muted small">Loading.</span>
                    {:else}
                      {#each members[a.ID] as m (m.PersonID)}
                        <form method="post" action={`/admin/departments/${a.ID}/members/${m.PersonID}/remove`} class="inline member">
                          <span class="small">{m.Name}</span> <button type="submit" class="ghost small" aria-label={`Take ${m.Name} out of ${a.Name}`}>Remove</button>
                        </form>
                      {:else}<span class="muted small">Nobody is filed here yet.</span>{/each}
                    {/if}
                    <form method="post" action={`/admin/departments/${a.ID}/members`} class="row">
                      <input name="email" type="email" required autocomplete="off" placeholder="Email they sign in with" aria-label="Email they sign in with" style="width:14rem">
                      <button type="submit" class="ghost small">Add person</button>
                    </form>
                  </div>
                {/if}
              </details>
            {/if}
          </div>
        </li>
      {/each}
    </ul>
  {:else}
    <p class="muted">No departments yet.</p>
  {/if}

  {#if pg.CanManageSpaces}
    <div id="spaceorderbar" class="orderbar" hidden>
      <span>You rearranged things. Save the new order?</span>
      <button type="button" id="spaceorder-save" class="primary small">Save order</button>
      <button type="button" id="spaceorder-cancel" class="ghost small">Cancel</button>
    </div>
  {/if}

  {#if pg.CanAdminSpaces}<p class="muted small">Archived departments and folders are in <a href="/archive">Archive</a>, each with Restore.</p>{/if}

  {#if !pg.CanAdminSpaces}<p class="muted small">Only an admin makes a new department. A manager adds and changes folders in their own.</p>{/if}
</section>

<style>
  .admindepts button { border-radius: 4px; }
  .addform { align-items: end; gap: var(--s-3); margin: var(--s-3) 0; flex-wrap: wrap; }
  .deptlist { list-style: none; margin: var(--s-2) 0; padding: 0; border-top: 1px solid var(--line); }
  .deptlist > li { padding: 0; border-bottom: 1px solid var(--line); }
  .deptrow { display: flex; flex-wrap: wrap; align-items: baseline; gap: var(--s-1) var(--s-3); padding: var(--s-1) var(--s-1); }
  .deptname { font-weight: 500; color: var(--fg); text-decoration: none; flex: 0 1 16rem; overflow-wrap: anywhere; min-width: 0; }
  .deptname.isdept { font-weight: 700; }
  .deptwhere { flex: 1 1 8rem; min-width: 0; overflow-wrap: anywhere; }
  .deptnum { flex: none; min-width: 4.5rem; text-align: right; font-variant-numeric: tabular-nums; }
  .draghandle.off { display: inline-block; width: 0.8rem; }
  .rowedit > summary { display: inline; }
  .members { flex-direction: column; align-items: flex-start; }
  .member { display: flex; gap: var(--s-2); align-items: baseline; }
  .adminhead { font-size: 0.8rem; text-transform: uppercase; letter-spacing: 0.06em; color: var(--muted); margin: 1.1rem 0 0.25rem; }
  @media (max-width: 40rem) { .deptname { flex: 1 1 auto; } .deptwhere { flex: 0 1 auto; } .deptnum { min-width: 0; text-align: left; } .deptrow { gap: var(--s-1) var(--s-2); } }
</style>
