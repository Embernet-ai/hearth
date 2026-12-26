<script lang="ts">
  // @ts-nocheck
  import { F, S, A } from '../../lib/gofuncs';
  import Avatar from '../../components/Avatar.svelte';
  let { pg }: { pg: any; onEnv?: any } = $props();
  const dot: any = $derived(pg);
</script>

{#snippet content(dot: any)}
<section  class="card">
  <h1>Your account</h1>
  {#if F.t(dot?.Identity)}
    
    <div  class="row avatarset">
      <Avatar  id={S(dot?.Identity?.PrincipalID)}  name={S(dot?.Identity?.DisplayName)}  cls="lg"  />
      <form  method="post"  action="/account/avatar"  enctype="multipart/form-data"  class="row">
        <label  for="avatar"  class="muted">Profile picture</label>
        <input  id="avatar"  type="file"  name="avatar"  accept="image/png,image/jpeg,image/gif,image/webp"  required>
        <button  type="submit">Upload</button>
      </form>
      <form  method="post"  action="/account/avatar/remove"  class="inline">
        <button  type="submit"  class="ghost small">Remove picture</button>
      </form>
    </div>
    <p  class="muted small">PNG, JPEG, GIF or WebP, up to 2 MB. It is cut to a square from the middle, so a picture of your face with some room around it works best; it shows as a circle. This is your picture everywhere: chat, tasks, documents, EmberOps, Thoth and the University.</p>
  {/if}
  {#if F.t(dot?.MustChange)}
    <p  class="warn">
      This account is still on a password somebody else chose for it. Choose
      your own below before you carry on, because until you do, they know it
      too. Hearth will not open anything else until you have.
    </p>
  {/if}
  {#if F.t(dot?.Message)}<p  class="err">{dot?.Message}</p>{/if}

  <form  method="post"  action="/account/password"  class="stack">
    <label  for="current">Current password</label>
    <input  id="current"  name="current"  type="password"  required autocomplete="current-password">
    <label  for="next">New password</label>
    <input  id="next"  name="next"  type="password"  required minlength="12"             autocomplete="new-password">
    <p  class="muted small">
      Twelve characters at least. Length rather than a symbol rule, because a
      rule that demands punctuation produces Passw0rd! and nothing safer.
    </p>
    <div  class="row"><button  type="submit"  class="primary">Change password</button></div>
  </form>
</section>

{#if F.t(dot?.Identity)}
<section  class="card">
  <h2>Who you are here</h2>
  
  <p  class="muted small">Your identifier, which is what the audit log records
    and what a token acts as.</p>
  <p><code  data-principal={S(dot?.Identity?.PrincipalID)}>{dot?.Identity?.PrincipalID}</code></p>
  <p  class="muted small">
    <a  href={("/audit?actor=" + S(dot?.Identity?.PrincipalID))}>Everything you have done</a>
  </p>

  {#if F.t(dot?.GoogleOn)}
    <h3>Google</h3>
    {#if F.t(dot?.Google)}
      {#if F.t(dot?.Google?.Live)}
        <p  class="muted small">
          Connected as <strong>{dot?.Google?.Email}</strong> since {F.date(dot?.Google?.ConnectedAt)}.
          Hearth reads this as you, so it sees only what you can see, and
          disconnecting here or in your Google account ends it immediately.
        </p>
      {:else}
        <p  class="err">
          This connection was revoked in Google{#if F.t(dot?.Google?.LastError)}: {dot?.Google?.LastError}{/if}.
          Connect again to restore it.
        </p>
      {/if}
      <div  class="row">
        <form  method="post"  action="/integrations/google/sync"  class="inline">
          <button  type="submit"  class="ghost small">Sync my calendar now</button>
        </form>
        <form  method="post"  action="/integrations/google/disconnect"  class="inline"                data-confirm="Disconnect Google? Hearth forgets the connection and the events it pulled in.">
          <button  type="submit"  class="ghost small">Disconnect</button>
        </form>
      </div>
    {:else}
      
      <p  class="muted small">
        Connect your own Google account. Every request Hearth makes is made as
        you, so it sees only what you see, and nobody else can read your mail or
        your calendar through it.
      </p>
      <form  method="post"  action="/integrations/google/connect"  class="stack">
        <label><input  type="checkbox"  name="scope"            value="https://www.googleapis.com/auth/calendar"  checked>
          My calendar, read and write</label>
        <label><input  type="checkbox"  name="scope"            value="https://mail.google.com/"  checked>
          My mail, read, send and organise</label>
        <div  class="row"><button  type="submit"  class="primary">Connect Google</button></div>
      </form>
    {/if}
  {/if}
</section>
{/if}

{#if F.t(dot?.TokensOn)}
<section  class="card"  id="api-tokens"  data-api-tokens>
  <h2>API tokens</h2>
  <p  class="muted small">
    A token lets another app act as you, with your permissions and nothing more.
    Make one to connect Halyard, an assistant, or a script. Revoke it here at
    any time.
  </p>

  {#if F.t(dot?.NewToken)}
    <div  class="card"  data-new-token>
      <h3>Here is your token</h3>
      <p  class="muted small">
        Copy it now. It is shown once and there is nowhere to read it back from.
      </p>
      <pre  class="schema"  data-token-value>{dot?.NewToken}</pre>
      <div  class="row">
        <button  type="button"  class="primary small"  data-copy-token  onclick={(e) => { navigator.clipboard?.writeText(dot?.NewToken); e.currentTarget.textContent = 'Copied'; }}>Copy token</button>
      </div>
      <p  class="muted small">
        <code>curl -H "Authorization: Bearer &lt;token&gt;" {dot?.APIBase}/documents</code>
      </p>
    </div>
  {/if}

  <h3>Connect Halyard</h3>
  <p  class="muted small">
    Makes a token named Halyard that can read and write as you. Paste it into
    Halyard when it asks for your Hearth token.
  </p>
  <form  method="post"  action="/account/tokens/halyard"  class="row"  data-connect-halyard>
    <button  type="submit"  class="primary">Connect Halyard</button>
  </form>

  <h3>Your tokens</h3>
  {#if F.t(dot?.APITokens)}
    <table  class="list">
      <thead><tr><th>Token</th><th>Scopes</th><th>Last used</th><th></th></tr></thead>
      <tbody>
        {#each F.rng(dot?.APITokens) as [k1, d1]}
          <tr  data-api-token={S(d1?.ID)}>
            <td>{d1?.Name}</td>
            <td>{#each F.rng(d1?.Scopes) as [k2, d2]}<span  class="tag">{d2}</span> {/each}</td>
            <td  class="muted small">
              {#if F.t(d1?.LastUsedAt)}{F.ago(d1?.LastUsedAt)}{:else}never{/if}
              {#if F.t(d1?.ExpiresAt)} · expires {F.date(d1?.ExpiresAt)}{/if}
            </td>
            <td>
              <form  method="post"  action={"/account/tokens/" + S(d1?.ID) + "/revoke"}  class="inline"  data-confirm="Revoke this token? Anything using it stops working.">
                <button  type="submit"  class="ghost small">Revoke</button>
              </form>
            </td>
          </tr>
        {/each}
      </tbody>
    </table>
  {:else}
    <p  class="muted"  data-no-tokens>You have no tokens.</p>
  {/if}

  <h3>Make a token</h3>
  <form  method="post"  action="/account/tokens"  class="row wrap">
    <input  name="name"  placeholder="what it is for"  required aria-label="Token name">
    {#each F.rng(dot?.APIScopes) as [k4, d4]}
      <label  class="row small">
        <input  type="checkbox"  name="scopes"  value={S(d4)}                 {...(F.t(F.eq(d4, "read")) ? {"checked": true} : {})}> {d4}
      </label>
    {/each}
    <input  name="days"  type="number"  min="1"  placeholder="days"  style="width:6rem"             aria-label="Expires in days">
    <button  type="submit">Make a token</button>
  </form>
  {#if F.t(dot?.IsAdmin)}
    <p  class="muted small">
      As an admin you can also see every token and the webhooks on
      <a  href="/integrations">Integrations</a>.
    </p>
  {/if}
</section>
{/if}
{/snippet}
{@render content(dot)}
