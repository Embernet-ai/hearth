<script lang="ts">
  // @ts-nocheck
  // A location's clock-in rules: where the fence is, how far it reaches, who is allowed in from where, and what happens to a
  // punch outside it. The location is the one chosen in the picker below.
  import { untrack } from 'svelte';
  import Keep from './Keep.svelte';
  import LocationPicker from './LocationPicker.svelte';
  import { sendSite } from './siteform';
  import { href } from './lib';
  import { DEFAULT_RADIUS } from './geo';
  let { s }: { s: any; pg?: any } = $props();

  // Add a location: the company that owns it is always picked, never assumed.
  let adding = $state(untrack(() => !!s?.AddOpen));
  let addErrors = $state<Record<string, string>>({});
  let addNote = $state('');
  let busy = $state(false);
  let aName = $state('');
  let aLat = $state('');
  let aLng = $state('');
  let aRadius = $state(DEFAULT_RADIUS);
  let aZone = $state('');
  let aAddr = $state('');

  // Edit: the same picker, starting from what is saved.
  let eErrors = $state<Record<string, string>>({});
  let eNote = $state('');
  let eName = $state(untrack(() => s?.Site?.Name ?? ''));
  let eAddr = $state(untrack(() => s?.Site?.Location ?? ''));
  let eLat = $state(untrack(() => s?.Site?.Rules?.Lat ?? ''));
  let eLng = $state(untrack(() => s?.Site?.Rules?.Lng ?? ''));
  let eRadius = $state(untrack(() => s?.Site?.Rules?.RadiusM ?? DEFAULT_RADIUS));
  let eZone = $state(untrack(() => s?.Site?.Timezone ?? ''));

  // The list of every location, and the one panel beside it: a new location, or the one picked (?site=). The panel closes to give the width back.
  const sites = $derived(s?.Sites ?? []);
  const editing = $derived(!!s?.SiteID && !!s?.Site && !adding);
  const panel = $derived(adding || editing);
  const fenceOf = (x: any) => (x?.Rules?.Lat != null && x?.Rules?.GeofenceOn ? x.Rules.RadiusM + ' m' : '');

  async function submit(e: SubmitEvent, set: (f: Record<string, string>, n: string) => void) {
    e.preventDefault();
    busy = true;
    const r = await sendSite(e.currentTarget as HTMLFormElement);
    busy = false;
    if (r.ok) {
      location.href = r.next!;
      return;
    }
    set(r.fields ?? {}, r.error ?? '');
    queueMicrotask(() => (document.querySelector('.sched-locations [aria-invalid=true]') as HTMLElement | null)?.focus());
  }
</script>

<section class="sched-block sched-locations loc" aria-label="Locations">
  <div class="loc-head">
    <p class="muted small loc-count">{sites.length} {sites.length === 1 ? 'location' : 'locations'}</p>
    <button type="button" class="primary small" aria-expanded={adding} onclick={() => (adding = !adding)}>{adding ? 'Close' : 'New location'}</button>
  </div>

  <div class={'loc-body' + (panel ? ' open' : '')}>
    <div class="loc-list">
      {#if sites.length === 0}
        <p class="muted small">No location yet. Use New location to add the first one.</p>
      {:else}
        <ul class="loc-rows" aria-label="Every location">
          <li class="loc-row loc-cols" aria-hidden="true"><span>Location</span><span>Address</span><span>Fence</span></li>
          {#each sites as x}
            <li>
              <a class={'loc-row' + (editing && x.ID === s?.Site?.ID ? ' on' : '')} href={href(s, '/schedule/locations', { site: x.ID, add: '' })} aria-current={editing && x.ID === s?.Site?.ID ? 'true' : undefined}>
                <span class="loc-name"><strong>{x.Name}</strong><span class="muted small">{x.Company}</span></span>
                <span class="loc-addr">{x.Location || ''}</span>
                <span class="loc-fence">
                  {#if fenceOf(x)}<span class="tag">{fenceOf(x)}</span>{:else}<span class="muted small">No fence</span>{/if}
                  {#if !x.Schedulable}<span class="tag warn">Not scheduled</span>{/if}
                </span>
              </a>
            </li>
          {/each}
        </ul>
      {/if}
    </div>

    {#if adding}
      <aside class="loc-panel" aria-label="New location">
        <div class="loc-panel-head">
          <h3>New location</h3>
          <button type="button" class="ib ghost" aria-label="Close" onclick={() => (adding = false)}>&times;</button>
        </div>
        <form method="post" action="/schedule/sites" class="loc-form" aria-label="Add a location" onsubmit={(e) => submit(e, (f, n) => ((addErrors = f), (addNote = n)))}>
          <Keep {s} section="locations" />
          <input type="hidden" name="geofence_sent" value="1" />
          {#if (s?.Companies ?? []).length === 0}
            <p class="muted small">A location belongs to a company. <a href="/companies">Add a company</a> first, then come back here.</p>
          {/if}
          <label>Company that owns it
            <select name="company_id" required aria-invalid={addErrors.company_id ? 'true' : undefined} aria-describedby={addErrors.company_id ? 'err-company' : undefined}>
              <option value="">Choose a company</option>
              {#each (s?.Companies ?? []) as c}<option value={c.ID ?? c.id}>{c.Name ?? c.name}</option>{/each}
            </select>
          </label>
          {#if addErrors.company_id}<p class="sched-error" id="err-company" role="alert">{addErrors.company_id}</p>{/if}
          <label>Name
            <input name="name" bind:value={aName} required placeholder="Cleveland plant" aria-invalid={addErrors.name ? 'true' : undefined} aria-describedby={addErrors.name ? 'err-name' : undefined} />
          </label>
          {#if addErrors.name}<p class="sched-error" id="err-name" role="alert">{addErrors.name}</p>{/if}
          <LocationPicker bind:lat={aLat} bind:lng={aLng} bind:radius={aRadius} bind:timezone={aZone} bind:address={aAddr} errors={addErrors} name={aName} />
          <div class="loc-checks">
            <label class="loc-check"><input type="checkbox" name="schedulable" value="1" checked /> Schedule people here</label>
            <label class="loc-check"><input type="checkbox" name="geofence_on" value="1" checked /> Geofence on</label>
          </div>
          {#if addNote && Object.keys(addErrors).length === 0}<p class="sched-error" role="alert">{addNote}</p>{/if}
          <div class="loc-foot">
            <button type="submit" class="primary small" disabled={busy}>{busy ? 'Adding' : 'Add location'}</button>
            <button type="button" class="ghost small" onclick={() => (adding = false)}>Cancel</button>
          </div>
        </form>
      </aside>
    {:else if editing}
      <aside class="loc-panel" aria-label={'Edit ' + s.Site.Name}>
        <div class="loc-panel-head">
          <div><h3>{s.Site.Name}</h3><p class="muted small">{s.Site.Company}</p></div>
          <a class="button ib ghost" aria-label="Close" href={href(s, '/schedule/locations', { site: '', add: '' })}>&times;</a>
        </div>
        <form method="post" action={'/schedule/sites/' + s.Site.ID} class="loc-form" onsubmit={(e) => submit(e, (f, n) => ((eErrors = f), (eNote = n)))}>
          <Keep {s} />
          <label>Name
            <input name="name" bind:value={eName} required aria-invalid={eErrors.name ? 'true' : undefined} aria-describedby={eErrors.name ? 'err-ename' : undefined} />
          </label>
          {#if eErrors.name}<p class="sched-error" id="err-ename" role="alert">{eErrors.name}</p>{/if}
          <LocationPicker bind:lat={eLat} bind:lng={eLng} bind:radius={eRadius} bind:timezone={eZone} bind:address={eAddr} errors={eErrors} name={s.Site.Name} />
          <div class="loc-checks">
            <label class="loc-check"><input type="checkbox" name="schedulable" value="1" checked={s.Site.Schedulable} /> Schedule people here</label>
            <label class="loc-check"><input type="checkbox" name="geofence_on" value="1" checked={s.Site.Rules?.GeofenceOn} /> Geofence on</label>
          </div>
          <h4>Clock-in rules</h4>
          <label>Allowed Wi-Fi or public IPs, one per line
            <textarea name="allowed_ips" rows="3">{(s.Site.Rules?.AllowedIPs ?? []).join('\n')}</textarea>
          </label>
          <label>A punch passes when
            <select name="pass_rule">
              <option value="or" selected={s.Site.Rules?.PassRule === 'or'}>it is inside the radius or on an allowed IP</option>
              <option value="and" selected={s.Site.Rules?.PassRule === 'and'}>it is inside the radius and on an allowed IP</option>
            </select>
          </label>
          <div class="loc-two">
            <label>The rules apply to
              <select name="applies_to">
                <option value="in" selected={s.Site.Rules?.AppliesTo === 'in'}>clock in only</option>
                <option value="both" selected={s.Site.Rules?.AppliesTo === 'both'}>clock in and out</option>
              </select>
            </label>
            <label>A punch outside the fence is
              <select name="outside_action">
                <option value="flag" selected={s.Site.Rules?.OutsideAction === 'flag'}>allowed and flagged</option>
                <option value="block" selected={s.Site.Rules?.OutsideAction === 'block'}>refused</option>
              </select>
            </label>
          </div>
          <div class="loc-two">
            <label>Earliest clock-in, minutes before
              <input type="number" name="early_minutes" min="0" max="600" value={s.Site.Rules?.EarlyMinutes} />
            </label>
            <label>Auto clock-out, minutes after
              <input type="number" name="auto_out_minutes" min="0" max="1440" value={s.Site.Rules?.AutoOutMins} />
            </label>
          </div>
          {#if eNote && Object.keys(eErrors).length === 0}<p class="sched-error" role="alert">{eNote}</p>{/if}
          <div class="loc-foot">
            <button type="submit" class="primary small" disabled={busy}>{busy ? 'Saving' : 'Save location'}</button>
            <a class="button ghost small" href={href(s, '/schedule/locations', { site: '', add: '' })}>Cancel</a>
          </div>
        </form>
      </aside>
    {/if}
  </div>
</section>
