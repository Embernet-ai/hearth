<script lang="ts">
  // @ts-nocheck
  import { F, S, A } from '../../lib/gofuncs';
  let { pg }: { pg: any; onEnv?: any } = $props();
  const dot: any = $derived(pg);
</script>

{#snippet content(dot: any)}
<section>
  <div  class="row spread"><h1>Devices</h1><a  class="chip"  href={("/settings")}>Settings</a></div>
  <p  class="muted small">{#if F.t(dot?.WS?.Admin)}Every browser and phone signed in to Hearth. Signing one out ends its session.{:else}The browsers and phones you are signed in on. Sign out any you do not use.{/if}</p>
  <table  class="list"  data-devices>
    <thead><tr>{#if F.t(dot?.WS?.Admin)}<th>Person</th>{/if}<th>Kind</th><th>Device</th><th>From</th><th>Since</th><th>Last seen</th><th></th></tr></thead>
    <tbody>
      {#each F.rng(dot?.WS?.Devices) as [k1, d1]}
      <tr  data-device={S(d1?.ID)}>
        {#if F.t(dot?.WS?.Admin)}<td>{d1?.Person}</td>{/if}
        <td>{#if F.eq(d1?.Kind, "push")}Phone or browser alerts{:else}Signed in{/if}{#if F.t(d1?.Impersonated)} (admin acting){/if}</td>
        <td  class="muted small">{d1?.Label}</td><td  class="muted small">{d1?.IP}</td>
        <td  class="muted small">{F.date(d1?.CreatedAt)}</td><td  class="muted small">{#if F.t(d1?.LastSeen)}{F.date(d1?.LastSeen)}{/if}</td>
        <td><form  method="post"  action="/settings/devices/revoke"><input  type="hidden"  name="device"  value={S(d1?.ID)}><button  type="submit"  class="ghost small">Sign out</button></form></td>
      </tr>
      {:else}
      <tr><td  colspan="7"  class="muted">No devices.</td></tr>
      {/each}
    </tbody>
  </table>
</section>
{/snippet}
{@render content(dot)}
