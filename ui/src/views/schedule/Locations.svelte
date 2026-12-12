<script lang="ts">
  // @ts-nocheck
  // A location's clock-in rules: where the fence is, how far it reaches, who is allowed in from where, and what happens to a
  // punch outside it. The location is the one chosen in the picker below.
  import Keep from './Keep.svelte';
  import { href } from './lib';
  let { s }: { s: any; pg?: any } = $props();
</script>

<section class="sched-block" aria-label="Locations">
  <h2>Geofence</h2>
  <form method="get" action="/schedule/locations" class="row" aria-label="Location">
    <label>Location
      <select name="site" onchange={(e) => e.currentTarget.form?.requestSubmit()}>
        {#each (s?.Sites ?? []) as x}
          <option value={x.ID} selected={x.ID === s?.Site?.ID}>{x.Name}</option>
        {/each}
      </select>
    </label>
    {#if s?.Everyone}<input type="hidden" name="person" value="all" />{:else if s?.PersonID && s?.PersonID !== s?.Me}<input type="hidden" name="person" value={s.PersonID} />{/if}
    <button type="submit" class="ghost small">Show</button>
  </form>
  {#if s?.Site}
    <p><strong>{s.Site.Name}</strong>{s.Site.Location ? ', ' + s.Site.Location : ''}</p>
    <svg class="sched-fence" viewBox="0 0 120 120" role="img" aria-label={'Geofence of ' + s.Site.Rules?.RadiusM + ' meters around ' + s.Site.Name}>
      <circle cx="60" cy="60" r="52" class="ring" />
      <circle cx="60" cy="60" r="3" class="pin" />
      <text x="60" y="114" text-anchor="middle">{s.Site.Rules?.RadiusM} m</text>
    </svg>
    <form method="post" action={'/schedule/sites/' + s.Site.ID} class="stack">
      <Keep {s} />
      <label class="row"><input type="checkbox" name="schedulable" value="1" checked={s.Site.Schedulable} /> Schedule people here</label>
      <label class="row"><input type="checkbox" name="geofence_on" value="1" checked={s.Site.Rules?.GeofenceOn} /> Geofence on</label>
      <div class="row">
        <label>Latitude <input name="lat" inputmode="decimal" value={s.Site.Rules?.Lat ?? ''} /></label>
        <label>Longitude <input name="lng" inputmode="decimal" value={s.Site.Rules?.Lng ?? ''} /></label>
      </div>
      <label>Radius, meters (25 to 1000) <input type="number" name="radius_m" min="25" max="1000" value={s.Site.Rules?.RadiusM} /></label>
      <label>Time zone <input name="timezone" placeholder="America/New_York" value={s.Site.Timezone} /></label>
      <label>Allowed Wi-Fi or public IPs, one per line
        <textarea name="allowed_ips" rows="3">{(s.Site.Rules?.AllowedIPs ?? []).join('\n')}</textarea>
      </label>
      <label>A punch passes when
        <select name="pass_rule">
          <option value="or" selected={s.Site.Rules?.PassRule === 'or'}>it is inside the radius or on an allowed IP</option>
          <option value="and" selected={s.Site.Rules?.PassRule === 'and'}>it is inside the radius and on an allowed IP</option>
        </select>
      </label>
      <label>The rules apply to
        <select name="applies_to">
          <option value="in" selected={s.Site.Rules?.AppliesTo === 'in'}>clock in only</option>
          <option value="both" selected={s.Site.Rules?.AppliesTo === 'both'}>clock in and out</option>
        </select>
      </label>
      <label>A punch outside the fence is
        <select name="outside_action">
          <option value="flag" selected={s.Site.Rules?.OutsideAction === 'flag'}>allowed and flagged for the manager</option>
          <option value="block" selected={s.Site.Rules?.OutsideAction === 'block'}>refused</option>
        </select>
      </label>
      <div class="row">
        <label>Earliest clock-in, minutes before the shift <input type="number" name="early_minutes" min="0" max="600" value={s.Site.Rules?.EarlyMinutes} /></label>
        <label>Auto clock-out, minutes after the shift <input type="number" name="auto_out_minutes" min="0" max="1440" value={s.Site.Rules?.AutoOutMins} /></label>
      </div>
      <button type="submit" class="primary small">Save the location</button>
    </form>
  {:else}
    <p class="muted small">No location is set up to schedule people at yet.</p>
  {/if}
</section>
