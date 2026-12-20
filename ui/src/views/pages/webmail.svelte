<script lang="ts">
  // @ts-nocheck
  import { F, S, A } from '../../lib/gofuncs';
  let { pg }: { pg: any; onEnv?: any } = $props();
  const dot: any = $derived(pg);
</script>

{#snippet content(dot: any)}
<section>
  <div  class="row spread"><h1>Mail</h1>{#if F.t(dot?.MX?.Connected)}<span  class="row"><a  class="chip"  href={("/mail/write")}>Write</a><a  class="chip"  href="/mail/templates">Templates</a><a  class="chip"  href="/mail/lists">Group addresses</a><form  method="post"  action="/mail/disconnect"><button  type="submit"  class="ghost small">Disconnect</button></form></span>{/if}</div>
  {#if F.t(dot?.MX?.Notice)}<p  class="muted"  data-mail-notice>{dot?.MX?.Notice}</p>{/if}
  {#if F.t(dot?.MX?.Error)}<p  class="error"  data-mail-error>{dot?.MX?.Error}</p>{/if}
  {#if !F.t(dot?.MX?.Configured)}
  <p  class="muted"  data-mail-notset>Mail is not set up yet. {#if F.t(dot?.MX?.Admin)}Add your mail server in <a  href={("/settings/mailserver")}>Settings, Mail server</a>.{:else}An admin adds the company mail server in settings.{/if}</p>
  {:else if !F.t(dot?.MX?.Connected)}
  <p  class="muted small">Connect your mailbox on the company mail server. Your password is kept sealed and is used only to read and send your mail.</p>
  <form  method="post"  action="/mail/connect"  class="fields"  data-mail-connect>
    <label  for="mxa">Address</label><input  id="mxa"  name="address"  type="email"  required>
    <label  for="mxp">Password</label><input  id="mxp"  name="password"  type="password"  required  autocomplete="current-password">
    <div  class="row"><button  type="submit">Connect</button></div>
  </form>
  {:else if F.t(dot?.MX?.Compose)}
  <form  method="post"  action="/mail/send"  class="fields"  data-mail-write>
    {#if F.len(dot?.MX?.Templates) > 0}<label  for="mxtp">Template</label><select  id="mxtp"  onchange={(e) => { if (e.currentTarget.value) location.assign("/mail/write?template=" + e.currentTarget.value); }}><option  value="">None</option>{#each F.rng(dot?.MX?.Templates) as [kt, tt]}<option  value={S(tt?.ID)}  selected={F.eq(dot?.MX?.TemplateID, tt?.ID)}>{tt?.Name}</option>{/each}</select>{/if}
    <label  for="mxt">To</label><input  id="mxt"  name="to"  value={S(dot?.MX?.To)}  required>
    <label  for="mxc">Cc</label><input  id="mxc"  name="cc"  value={S(dot?.MX?.Cc)}>
    <label  for="mxs">Subject</label><input  id="mxs"  name="subject"  value={S(dot?.MX?.Subject)}>
    <label  for="mxb">Message</label><textarea  id="mxb"  name="body"  rows="12">{dot?.MX?.Body}</textarea>
    <div  class="row"><button  type="submit">Send</button><a  class="chip"  href={("/mail/box")}>Cancel</a></div>
  </form>
  {:else if F.t(dot?.MX?.Message)}
  <div  class="card"  data-mail-message>
    <h2>{dot?.MX?.Message?.Subject}</h2>
    <p  class="muted small">From {dot?.MX?.Message?.From}{#if F.t(dot?.MX?.Message?.To)}, to {#each F.rng(dot?.MX?.Message?.To) as [k1, d1]}{#if F.t(k1)}, {/if}{d1}{/each}{/if}</p>
    <pre  style="white-space:pre-wrap">{dot?.MX?.Message?.Text}</pre>
    {#if F.t(dot?.MX?.Message?.Attachments)}<p  class="muted small">Attachments: {#each F.rng(dot?.MX?.Message?.Attachments) as [k2, d2]}{#if F.t(k2)}, {/if}{d2}{/each}</p>{/if}
    <div  class="row">
      <a  class="chip"  href={"/mail/write?to=" + S(dot?.MX?.Message?.From) + "&subject=Re: " + S(dot?.MX?.Message?.Subject)}>Reply</a>
      <form  method="post"  action="/mail/archive"><input  type="hidden"  name="folder"  value={S(dot?.MX?.Folder)}><input  type="hidden"  name="uid"  value={S(dot?.MX?.Message?.UID)}><button  type="submit"  class="ghost small">Archive</button></form>
      <a  class="chip"  href={"/mail/box?folder=" + S(dot?.MX?.Folder)}>Back</a>
    </div>
  </div>
  {:else}
  <p  class="muted small">{dot?.MX?.Address}</p>
  <div  class="row wrap"  data-mail-folders>
    {#each F.rng(dot?.MX?.Folders) as [k3, d3]}
    <a  class="chip"  href={"/mail/box?folder=" + S(d3?.Name)}>{d3?.Name}{#if F.t(d3?.Unseen)} ({d3?.Unseen}){/if}</a>
    {/each}
    <a  class="chip"  href="/outbox"  class:on={F.t(F.eq(dot?.Path, "/outbox"))}>Outbox{#if F.t(dot?.Undecided)} ({dot?.Undecided}){/if}</a>
  </div>
  <table  class="list"  data-mail-list>
    <thead><tr><th>From</th><th>Subject</th><th>Date</th></tr></thead>
    <tbody>
      {#each F.rng(dot?.MX?.Messages) as [k4, d4]}
      <tr  data-uid={S(d4?.UID)}><td>{#if !F.t(d4?.Seen)}<strong>{d4?.From}</strong>{:else}{d4?.From}{/if}</td><td><a  href={"/mail/message?folder=" + S(dot?.MX?.Folder) + "&uid=" + S(d4?.UID)}>{d4?.Subject}</a></td><td  class="muted small">{F.date(d4?.Date)}</td></tr>
      {:else}
      <tr><td  colspan="3"  class="muted">No messages in {dot?.MX?.Folder}.</td></tr>
      {/each}
    </tbody>
  </table>
  <div  class="row">{#if F.t(dot?.MX?.HasPrev)}<a  class="chip"  href={"/mail/box?folder=" + S(dot?.MX?.Folder) + "&offset=" + S(dot?.MX?.Prev)}>Newer</a>{/if}{#if F.t(dot?.MX?.HasNext)}<a  class="chip"  href={"/mail/box?folder=" + S(dot?.MX?.Folder) + "&offset=" + S(dot?.MX?.Next)}>Older</a>{/if}</div>
  {/if}
</section>
{/snippet}
{@render content(dot)}
