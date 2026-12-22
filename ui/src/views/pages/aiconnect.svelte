<script lang="ts">
  // @ts-nocheck
  import { F, S, A } from '../../lib/gofuncs';
  let { pg }: { pg: any; onEnv?: any } = $props();
  const dot: any = $derived(pg);
  let copied = $state(false);
  async function copy(text: string) {
    try { await navigator.clipboard.writeText(text); copied = true; setTimeout(() => { copied = false; }, 2500); } catch { copied = false; }
  }
</script>

{#snippet content(dot: any)}
<section>
  <div  class="row spread"><h1>Connect your AI</h1><a  class="chip"  href={("/settings?tab=ai")}>Settings</a></div>
  {#if F.t(dot?.AIConnect?.Notice)}<p  class="card"  data-ai-notice>{dot?.AIConnect?.Notice}</p>{/if}
  <p  class="muted small">Hand your daily report, and anything else you do in Hearth, to the assistant you use. Hearth's own Assistant works out of the box, and Claude, ChatGPT and Grok connect to Hearth by its address below. Each one acts as you, with the access you have.</p>

  <div  class="card"  data-ai-status>
    <h3>Your daily report</h3>
    <p>{#if F.t(dot?.AIConnect?.ReportFiled)}Today ({dot?.AIConnect?.ReportDay}) is filed.{:else}Today ({dot?.AIConnect?.ReportDay}) is not filed yet.{/if} <a  href={("/reports/daily")}>Open daily reports</a></p>
  </div>

  <div  class="card"  data-ai-connect>
    <h3>Add Hearth to your assistant</h3>
    <table  class="list"  style="width:100%;table-layout:fixed">
      <tbody>
        <tr><th>Server URL</th><td  style="overflow-wrap:anywhere"><code  data-ai-url>{dot?.AIConnect?.MCPURL}</code></td></tr>
        <tr><th>OAuth client ID</th><td><code  data-ai-client>{dot?.AIConnect?.ClientID}</code> <span  class="muted small">public client, no secret</span></td></tr>
        {#if F.t(dot?.AIConnect?.Audience)}<tr><th>Scope</th><td><code>{dot?.AIConnect?.Audience}</code> <span  class="muted small">the assistant asks for it itself</span></td></tr>{/if}
        {#if F.t(dot?.AIConnect?.Role)}<tr><th>Role</th><td><code>{dot?.AIConnect?.Role}</code> <span  class="muted small">on your Vord account</span></td></tr>{/if}
      </tbody>
    </table>
    {#each F.rng(dot?.AIConnect?.Lines) as [k1, line]}
    <div  data-ai-line={line.Name}>
      <h4>{line.Name}</h4>
      <p>{line.Steps}</p>
      {#if F.t(line.DocsURL)}<p  class="muted small"><a  href={line.DocsURL}  rel="noopener">{line.DocsURL}</a></p>{/if}
    </div>
    {/each}
  </div>

  <div  class="card"  data-ai-prompt>
    <h3>The prompt for your daily report</h3>
    <p  class="muted small">Paste it into your assistant once, or save it as a project or custom instruction. At the end of the day, say "report".</p>
    <textarea  readonly  rows="16"  style="width:100%"  aria-label="Daily report prompt">{dot?.AIConnect?.Prompt}</textarea>
    <p><button  type="button"  onclick={() => copy(dot?.AIConnect?.Prompt)}>Copy the prompt</button> {#if copied}<span  class="muted small">Copied.</span>{/if}</p>
  </div>

  {#if F.t(dot?.AIConnect?.Admin)}
  <div  class="card"  data-ai-admin>
    <h3>Admin: assistants people bring</h3>
    <form  method="post"  action="/settings/ai/policy"  data-ai-policy>
      <label><input  type="checkbox"  name="allowed"  value="on"  checked={F.t(dot?.AIConnect?.BYOAllowed)}> Let people connect their own assistant (Claude, ChatGPT, Grok and others)</label>
      <p  class="muted small">Hearth's own Assistant is not affected. Every change is written to the audit log.</p>
      <button  type="submit">Save</button>
    </form>
    <h4>Connected assistants</h4>
    {#if F.t(dot?.AIConnect?.Connections)}
    <table  class="list"  style="width:100%"  data-ai-connections>
      <thead><tr><th>Person</th><th>Assistant</th><th>Last used</th><th>Calls</th><th></th></tr></thead>
      <tbody>
        {#each F.rng(dot?.AIConnect?.Connections) as [k2, c]}
        <tr>
          <td>{c.Person}</td><td>{c.Client}</td><td>{c.LastUsed}</td><td>{c.Calls}</td>
          <td>{#if F.t(c.Revoked)}<span  class="muted small">Revoked</span>{:else}<form  method="post"  action="/settings/ai/revoke"  style="display:inline"><input  type="hidden"  name="person"  value={c.PrincipalID}><input  type="hidden"  name="client"  value={c.Client}><button  type="submit">Revoke</button></form>{/if}</td>
        </tr>
        {/each}
      </tbody>
    </table>
    {:else}<p  class="muted">No assistant has connected yet.</p>{/if}
  </div>
  {/if}
</section>
{/snippet}
{@render content(dot)}
