<script lang="ts">
  // @ts-nocheck
  import { F, S, A } from '../../lib/gofuncs';
  let { pg }: { pg: any; onEnv?: any } = $props();
  const dot: any = $derived(pg);
</script>

{#snippet content(dot: any)}
<section>
  <div  class="row spread"><h1>Mail server</h1><a  class="chip"  href={("/settings")}>Settings</a></div>
  <p  class="muted small">Where the company's mail lives: Mox, the EmberNet mail app, or any server that speaks IMAP and SMTP. Each person then connects their own mailbox on the Mail page.</p>
  {#if F.t(dot?.MX?.Notice)}<p  class="muted"  data-mail-notice>{dot?.MX?.Notice}</p>{/if}
  {#if F.t(dot?.MX?.Error)}<p  class="error"  data-mail-error>{dot?.MX?.Error}</p>{/if}
  <form  method="post"  action="/settings/mailserver"  class="fields"  data-mail-server>
    <label  for="ih">Reading (IMAP) server</label><input  id="ih"  name="imap_host"  value={S(dot?.MX?.Server?.IMAPHost)}  required>
    <label  for="ip">Port</label><input  id="ip"  name="imap_port"  type="number"  value={S(dot?.MX?.Server?.IMAPPort)}>
    <label  for="is">Security</label>
    <select  id="is"  name="imap_security"><option  value="tls"  selected={F.eq(dot?.MX?.Server?.IMAPSecurity, "tls")}>TLS</option><option  value="starttls"  selected={F.eq(dot?.MX?.Server?.IMAPSecurity, "starttls")}>STARTTLS</option><option  value="none"  selected={F.eq(dot?.MX?.Server?.IMAPSecurity, "none")}>None</option></select>
    <label  for="sh">Sending (SMTP) server</label><input  id="sh"  name="smtp_host"  value={S(dot?.MX?.Server?.SMTPHost)}  required>
    <label  for="sp">Port</label><input  id="sp"  name="smtp_port"  type="number"  value={S(dot?.MX?.Server?.SMTPPort)}>
    <label  for="ss">Security</label>
    <select  id="ss"  name="smtp_security"><option  value="tls"  selected={F.eq(dot?.MX?.Server?.SMTPSecurity, "tls")}>TLS</option><option  value="starttls"  selected={F.eq(dot?.MX?.Server?.SMTPSecurity, "starttls")}>STARTTLS</option><option  value="none"  selected={F.eq(dot?.MX?.Server?.SMTPSecurity, "none")}>None</option></select>
    <div  class="row"><button  type="submit">Save</button></div>
  </form>
</section>
{/snippet}
{@render content(dot)}
