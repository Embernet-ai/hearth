<script lang="ts">
  // @ts-nocheck
  import { F, S, A } from '../../lib/gofuncs';
  let { pg }: { pg: any; onEnv?: any } = $props();
  const dot: any = $derived(pg);
</script>

{#snippet content(dot: any)}
<section>
  <h1>{#if F.t(dot?.ArchivedView)}Archived channels{:else}Chat{/if}</h1>
  <p  class="small">{#if F.t(dot?.ArchivedView)}<a  href="/channels">Back to channels</a> · These are out of the list and read only. Search still finds what was said in them.{:else}<a  href="/channels?archived=1">Archived channels</a>, the chats brought from ClickUp among them{/if}</p>
  <p  class="muted small">
    Every department has its own channel, and the people in a department are in it. There is nothing to set up. Joining a channel gives you
    everything attached to it, and leaving takes it away again.
  </p>
  {#if F.t(dot?.Message)}<p  class="err">{dot?.Message}</p>{/if}

  <div  class="chpage">
  <div  class="chlist">
  {#if F.t(dot?.Channels)}
    <table  class="list">
      <thead>
        <tr><th>Channel</th><th>Topic</th><th>People</th><th>Grants</th><th>Unread</th><th></th></tr>
      </thead>
      <tbody>
        {#each F.rng(dot?.Channels) as [k1, d1]}
          <tr>
            <td>
              <a  href={("/channels/" + S(d1?.ID))}>{d1?.Name}</a>
              {#if F.t(F.eq(d1?.Visibility, "private"))}<span  class="tag">private</span>{/if}
            </td>
            <td  class="muted small">{d1?.Topic}</td>
            <td  class="muted">{d1?.Members}</td>
            
            <td  class="muted">{d1?.Attached}</td>
            <td>{#if F.t(d1?.Unread)}<span  class="unread">{d1?.Unread}</span>{:else}<span  class="muted nounread">0</span>{/if}</td>
            <td>
              {#if F.t(d1?.Member)}
                <form  method="post"  action={"/channels/" + S(d1?.ID) + "/leave"}  class="inline"                        data-confirm={"Leave " + S(d1?.Name) + "? You lose access to everything attached to it."}>
                  <button  type="submit"  class="ghost small">Leave</button>
                </form>
              {:else}
                <form  method="post"  action={"/channels/" + S(d1?.ID) + "/join"}  class="inline">
                  <button  type="submit"  class="ghost small">Join</button>
                </form>
              {/if}
            </td>
          </tr>
        {/each}
      </tbody>
    </table>
  {:else}
    <p  class="muted">No channels yet.</p>
  {/if}
  </div>

  </div>
</section>
{/snippet}
{@render content(dot)}
