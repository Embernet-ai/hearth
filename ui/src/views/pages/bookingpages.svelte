<script lang="ts">
  // @ts-nocheck
  import { F, S, A } from '../../lib/gofuncs';
  let { pg }: { pg: any; onEnv?: any } = $props();
  const dot: any = $derived(pg);
</script>

{#snippet content(dot: any)}
<section>
  <div  class="row spread"><h1>Booking pages</h1><a  class="chip"  href={("/chat/booking")}>Room booking</a></div>
  <p  class="muted small">A booking page is a public link where anybody picks a time with you, without an account. The times come from your hours and your calendar, a taken time disappears, and the guest gets a link to cancel.</p>
  <table  class="list"  data-pages>
    <thead><tr><th>Title</th><th>Link</th><th>Length</th><th>State</th><th></th></tr></thead>
    <tbody>
      {#each F.rng(dot?.WS?.Pages) as [k1, d1]}
      <tr  data-page={S(d1?.ID)}><td>{d1?.Title}</td><td  class="small"><a  href={("/book/" + S(d1?.Slug))}>{dot?.WS?.BookBase}{d1?.Slug}</a></td><td>{d1?.Minutes} min</td>
        <td>{#if F.t(d1?.Archived)}Archived{:else}Open{/if}</td>
        <td><form  method="post"  action={"/settings/booking/" + S(d1?.ID) + "/" + (F.t(d1?.Archived) ? "restore" : "archive")}><button  type="submit"  class="ghost small">{#if F.t(d1?.Archived)}Restore{:else}Archive{/if}</button></form></td></tr>
      {:else}
      <tr><td  colspan="5"  class="muted">You have no booking pages.</td></tr>
      {/each}
    </tbody>
  </table>
  <h2>Make one</h2>
  <form  method="post"  action="/settings/booking"  class="fields"  data-new-page>
    <label  for="bt">Title</label><input  id="bt"  name="title"  required  placeholder="Talk to Sam">
    <label  for="bs">Address</label><input  id="bs"  name="slug"  required  pattern="[a-z0-9][a-z0-9-]+"  placeholder="sam-intro">
    <label  for="bd">About</label><input  id="bd"  name="description">
    <label  for="bm">Minutes</label><input  id="bm"  name="minutes"  type="number"  min="5"  max="480"  value="30">
    <label  for="bb">Gap between</label><input  id="bb"  name="buffer"  type="number"  min="0"  max="240"  value="0">
    <label  for="ba">Days ahead</label><input  id="ba"  name="ahead"  type="number"  min="1"  max="365"  value="30">
    <label  for="bst">Day starts</label><input  id="bst"  name="start"  type="time"  value="09:00">
    <label  for="ben">Day ends</label><input  id="ben"  name="end"  type="time"  value="17:00">
    <label  for="btz">Time zone</label><input  id="btz"  name="tz"  value="America/New_York">
    <label>Days</label>
    <div  class="row wrap">{#each [1,2,3,4,5,6,0] as d}<label  class="small"><input  type="checkbox"  name="weekday"  value={d}  checked={d >= 1 && d <= 5}> {["Sun","Mon","Tue","Wed","Thu","Fri","Sat"][d]}</label>{/each}</div>
    <label  for="br">Room</label>
    <select  id="br"  name="room"><option  value="">None</option>{#each F.rng(dot?.WS?.Rooms) as [k2, d2]}<option  value={S(d2?.ID)}>{d2?.Name}</option>{/each}</select>
    <div  class="row"><button  type="submit"  class="primary">Make the page</button></div>
  </form>
</section>
{/snippet}
{@render content(dot)}
