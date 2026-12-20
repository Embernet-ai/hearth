<script lang="ts">
  // @ts-nocheck
  import { F, S, A } from '../lib/gofuncs';
  // Room booking, inside Chat: rooms and equipment, who has them this week, and a form to book one.
  let { dot }: { dot: any } = $props();
</script>

<section class="chatpane">
  <div  class="row spread"><h1>Room booking</h1><a  class="chip"  href={("/settings/booking")}>My booking pages</a></div>
  <p  class="muted small">Book a room or a piece of equipment. A booking lands on your calendar, and a time that is taken cannot be booked twice.</p>
  <h2>This week from {dot?.WS?.Day}</h2>
  <form  method="get"  action="/chat/booking"  class="row"><input  name="day"  type="date"  value={S(dot?.WS?.Day)}  aria-label="Week starting"><button  type="submit"  class="ghost small">Go</button></form>
  <table  class="list"  data-bookings>
    <thead><tr><th>When</th><th>Room</th><th>For</th><th>By</th><th></th></tr></thead>
    <tbody>
      {#each F.rng(dot?.WS?.Bookings) as [k1, d1]}
      <tr  data-booking={S(d1?.ID)}><td>{F.date(d1?.Starts)}</td><td>{d1?.Resource}</td><td>{d1?.Title}</td><td  class="muted small">{d1?.Host}{d1?.GuestName}</td>
        <td><form  method="post"  action={"/bookings/" + S(d1?.ID) + "/cancel"}><button  type="submit"  class="ghost small">Cancel</button></form></td></tr>
      {:else}
      <tr><td  colspan="5"  class="muted">Nothing is booked this week.</td></tr>
      {/each}
    </tbody>
  </table>
  <h2>Rooms and equipment</h2>
  {#each F.rng(dot?.WS?.Rooms) as [k2, d2]}
  <div  class="card"  data-room={S(d2?.ID)}>
    <h3>{d2?.Name} <span  class="tag">{d2?.Kind}</span></h3>
    <p  class="muted small">{#if F.t(d2?.Capacity)}Seats {d2?.Capacity}. {/if}{d2?.Location}</p>
    <form  method="post"  action={"/rooms/" + S(d2?.ID) + "/book"}  class="row wrap">
      <input  name="title"  placeholder="What for"  required  aria-label="What for">
      <input  name="starts"  type="datetime-local"  required  aria-label="Starts">
      <input  name="ends"  type="datetime-local"  required  aria-label="Ends">
      <button  type="submit">Book</button>
    </form>
    {#if F.t(dot?.WS?.Admin)}<form  method="post"  action={"/rooms/" + S(d2?.ID) + "/archive"}><button  type="submit"  class="ghost small">Archive</button></form>{/if}
  </div>
  {:else}
  <p  class="muted">No rooms yet.{#if F.not(dot?.WS?.Admin)} An admin adds them.{/if}</p>
  {/each}
  {#if F.t(dot?.WS?.Admin)}
  <h3>Add a room</h3>
  <form  method="post"  action="/rooms"  class="row wrap"  data-new-room>
    <input  name="name"  placeholder="Name"  required  aria-label="Name">
    <select  name="kind"  aria-label="Kind"><option  value="room">Room</option><option  value="equipment">Equipment</option><option  value="vehicle">Vehicle</option><option  value="desk">Desk</option></select>
    <input  name="capacity"  type="number"  min="0"  placeholder="Seats"  aria-label="Seats">
    <input  name="location"  placeholder="Where"  aria-label="Where">
    <button  type="submit">Add</button>
  </form>
  {/if}
</section>
