<script lang="ts">
  // @ts-nocheck
  import { F, S } from '../../lib/gofuncs';
  let { pg }: { pg: any; onEnv?: any } = $props();
  const mx = $derived(pg?.MX);
</script>

<section>
  <div class="row spread"><h1>Mail templates and merge</h1><a class="chip" href="/settings/mail">Mail settings</a></div>
  <p class="muted small">Save the mail you write again and again, and send one to many people with each person's own name in it. Use {"{{first_name}}"}, {"{{name}}"} and {"{{email}}"}. A merge sends from your own mailbox, one message each, to 1,500 people at most.</p>
  {#if F.t(mx?.Notice)}<p class="muted" data-mail-notice>{mx?.Notice}</p>{/if}
  {#if F.t(mx?.Error)}<p class="error" data-mail-error>{mx?.Error}</p>{/if}
  {#if F.t(mx?.Merged) && F.len(mx?.Merged?.Failed) > 0}<p class="error" data-merge-failed>Did not reach: {F.join(mx?.Merged?.Failed)}</p>{/if}
  <h2>Templates</h2>
  <table class="list" data-templates>
    <thead><tr><th>Name</th><th>Subject</th><th>Kept</th><th></th></tr></thead>
    <tbody>
      {#each F.rng(mx?.Templates) as [k1, t]}
      <tr data-template={S(t?.ID)}>
        <td>{t?.Name}</td><td>{t?.Subject}</td><td class="muted small">{#if F.t(t?.Shared)}Everybody{:else}Mine{/if}</td>
        <td><span class="row">
          <a class="chip" href={"/mail/write?template=" + S(t?.ID)}>Write</a>
          {#if F.t(t?.Mine) || F.t(mx?.Admin)}<form method="post" action={"/mail/templates/" + S(t?.ID) + "/archive"} data-confirm="Remove this template?"><button type="submit" class="ghost small">Remove</button></form>{/if}
        </span></td>
      </tr>
      {:else}
      <tr><td colspan="4" class="muted">No templates yet.</td></tr>
      {/each}
    </tbody>
  </table>
  <h3>Save a template</h3>
  <form method="post" action="/mail/templates" class="fields" data-new-template>
    <label for="tn">Name</label><input id="tn" name="name" required>
    <label for="ts">Subject</label><input id="ts" name="subject">
    <label for="tb">Message</label><textarea id="tb" name="body" rows="8"></textarea>
    {#if F.t(mx?.Admin)}<label for="tk">Kept for</label><select id="tk" name="shared"><option value="">Me</option><option value="1">Everybody</option></select>{/if}
    <div class="row"><button type="submit">Save</button></div>
  </form>
  <h2>Send to many</h2>
  <form method="post" action="/mail/merge" class="fields" data-merge>
    <label for="mt">Template</label>
    <select id="mt" name="template"><option value="">None, I write it here</option>{#each F.rng(mx?.Templates) as [k2, t]}<option value={S(t?.ID)} selected={F.eq(mx?.TemplateID, t?.ID)}>{t?.Name}</option>{/each}</select>
    <label for="ms">Subject</label><input id="ms" name="subject" value={S(mx?.Subject)}>
    <label for="mb">Message</label><textarea id="mb" name="body" rows="8">{mx?.Body}</textarea>
    <label for="ma">Audience list</label>
    <select id="ma" name="audience"><option value="">None</option>{#each F.rng(mx?.Audiences) as [k3, a]}<option value={S(a?.Key)}>{a?.Name} ({a?.Members})</option>{/each}</select>
    <label for="mr">And these people</label><textarea id="mr" name="recipients" rows="4" placeholder="Ada Lovelace <ada@example.com>, one per line">{mx?.Recipients}</textarea>
    <div class="row"><button type="submit" data-confirm="Send this to everybody listed?">Send</button></div>
  </form>
</section>
