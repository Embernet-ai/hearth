<script lang="ts">
  // @ts-nocheck
  let { pg }: { pg: any; onEnv?: any } = $props();
  const s: any = $derived(pg?.Schedule);
</script>

<section class="card kiosk">
  <h1>Time clock</h1>
  {#if pg?.Message}<p class="ok">{pg.Message}</p>{/if}
  {#if s?.Message}<p class="ok">{s.Message}</p>{/if}
  <p class="muted small">Pick your name and type your PIN to clock in or out. This tablet has to be on the location's own network.</p>
  <form method="post" action="/schedule/kiosk" class="stack">
    <label>Location
      <select name="site_id" required>
        {#each (s?.Sites ?? []).filter((x) => x.Schedulable) as x}<option value={x.ID} selected={x.ID === s?.SiteID}>{x.Name}</option>{/each}
      </select>
    </label>
    <label>Your name
      <select name="person_id" required>
        <option value="">Choose your name</option>
        {#each s?.People ?? [] as p}<option value={p.ID}>{p.Name}</option>{/each}
      </select>
    </label>
    <label>PIN <input name="pin" type="password" inputmode="numeric" autocomplete="off" required /></label>
    <button type="submit" class="primary">Clock in or out</button>
  </form>
  {#if !s?.Caps?.Manage}<p class="warn small">Sign this tablet in with a manager account so the name list can load.</p>{/if}
</section>
